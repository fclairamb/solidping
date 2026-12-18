// Package checkhttp provides HTTP/HTTPS endpoint monitoring checks.
package checkhttp

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	checkconfig "github.com/fclairamb/solidping/server/internal/checkers/checkhttp/config"
	"github.com/fclairamb/solidping/server/internal/egress"
	"github.com/fclairamb/solidping/server/internal/version"
)

// Status pattern validation errors.
var ()

const (
	maxRedirects  = checkerdef.DefaultMaxRedirects // Maximum number of HTTP redirects to follow
	maxBodySizeMB = 10                             // Maximum response body size in MB
	maxBodySize   = maxBodySizeMB * 1024 * 1024    // Maximum response body size in bytes

	// errJSONAssertionFailed is the output message for a violated
	// `json_path_assertions` tree; the tree itself rides along under the
	// "json_path_assertions" output key. Named so tests assert the same
	// string the checker emits.
	errJSONAssertionFailed = "JSON assertion failed"

	// errBodyAssertionFailed is the output message for a violated
	// `bodyAssertions` tree; the evaluated tree rides along under the
	// outputKeyBodyAssertions key, carrying what was expected AND what the
	// body actually was, so a check that went down is debuggable.
	errBodyAssertionFailed = "Body assertion failed"

	// outputKeyBodyAssertions is the Output key the evaluated body-assertion
	// tree is attached to on failure. The dashboard renders it by this name.
	outputKeyBodyAssertions = "body_assertions"

	// errHeaderAssertionFailed is the output message for a violated
	// `headerAssertions` tree, with the evaluated tree under
	// outputKeyHeaderAssertions.
	errHeaderAssertionFailed = "Header assertion failed"

	// outputKeyHeaderAssertions is the Output key of the evaluated
	// header-assertion tree. The dashboard renders it by this name.
	outputKeyHeaderAssertions = "header_assertions"

	// outputKeyRedirectChain is the Output key the URLs of every followed (or
	// refused) redirect hop are attached under, so an operator can see where
	// a chain went without turning on capture_failure_response. Absent when
	// the request never redirected.
	outputKeyRedirectChain = "redirect_chain"
	// outputKeyDroppedSecretHeaders lists the secret header names withheld
	// from a cross-host redirect hop (names only, never values).
	outputKeyDroppedSecretHeaders = checkerdef.OutputKeyRedirectDroppedSecretHeaders
	// outputKeyRedirectBodyWithheld is true when a cross-origin 307/308 would
	// have replayed the request body: the hop was not followed and the result
	// reports the redirect response itself (spec 2026-11-14-02).
	outputKeyRedirectBodyWithheld = "redirect_body_withheld"

	// outputKeyFinalURL is the Output key carrying the raw URL the last
	// request was sent to, set when an expectedFinalUrl assertion fails.
	outputKeyFinalURL = "final_url"

	// outputKeyHTTPProtocol is the Output key holding the protocol the
	// response came over (resp.Proto: "HTTP/1.1", "HTTP/2.0", "HTTP/3.0"),
	// on every result that got a response, up or down (spec 2026-10-03-01).
	outputKeyHTTPProtocol = "http_protocol"

	// outputKeyAltSvc is the Output key holding the response's Alt-Svc
	// header when the server sent one, so a user can see whether h3 is
	// advertised.
	outputKeyAltSvc = "alt_svc"
)

// responseInfo is what executeRequest learned about the response, for
// Execute to stamp onto the result whatever branch produced it.
type responseInfo struct {
	proto  string
	altSvc string

	// captureBody is the opt-in body capture the health check type uses (spec
	// 2026-10-03-05). Off for every http check: with it false nothing below
	// reads or keeps a body that no assertion asked for.
	captureBody bool
	// body, statusCode and contentType are filled only when captureBody is set
	// and a response was received.
	body        []byte
	statusCode  int
	contentType string

	// downloaded and downloadTime record the body read; set only when the
	// probe actually read the body (assertions, failure capture, health).
	downloaded   bool
	downloadTime time.Duration
	// verdictReached is set once every post-response failure branch (protocol
	// assertion, unreadable body, header patterns) has passed, just before the
	// status code is judged. A caller that judges the body itself acts on the
	// body only when this is true; otherwise the http result stands as is.
	verdictReached bool

	// timer is the probe's phase timer, so a reusing probe can record the
	// lookup it runs itself; keepAlive is set when the probe ran on its
	// check's pooled transport (issue 1291).
	timer     *phaseTimer
	keepAlive *keepAliveProbe
}

// Response is what ExecuteCapturingBody learned about the HTTP response.
type Response struct {
	// StatusCode is the HTTP status of the final response.
	StatusCode int
	// ContentType is the Content-Type header of the final response.
	ContentType string
	// Body is the response body, capped at 10 MB.
	Body []byte
	// Reached is true when a response was received and passed every
	// request-level check (negotiated protocol, readable body, header
	// patterns). When false, the returned result already carries the failure.
	Reached bool
}

// ExecuteCapturingBody runs the HTTP probe exactly as Execute does, with the
// response body kept for the caller. The returned result is the http verdict
// (which judges the status code only, never the body); a caller that judges
// the body itself overrides the status when Response.Reached is true. Network
// failures, timeouts and their diagnostics are those of an http check.
func (c *HTTPChecker) ExecuteCapturingBody(
	ctx context.Context, cfg *HTTPConfig,
) (*checkerdef.Result, *Response, error) {
	info := &responseInfo{captureBody: true}

	result, err := c.execute(ctx, cfg, info)
	if err != nil || result == nil {
		return result, nil, err
	}

	return result, &Response{
		StatusCode:  info.statusCode,
		ContentType: info.contentType,
		Body:        info.body,
		Reached:     info.verdictReached,
	}, nil
}

// HTTPChecker implements the Checker interface for HTTP checks.
type HTTPChecker struct {
	// probeTransport overrides checkerdef.HTTPProbeTransportFor. Nil in
	// production; tests set it to reach the response-protocol assertion with a
	// round-tripper that answers over a different version than the one forced.
	probeTransport func(
		ctx context.Context, skipTLSVerify bool, httpVersion checkerdef.HTTPVersion,
	) (http.RoundTripper, func())

	// MaxRedirects caps the redirects followed; 0 means the default (a chain
	// of 10 requests). The public tools endpoint (spec 2026-10-14-02) runs
	// with 5.
	MaxRedirects int

	// RedirectGuard, when set, judges every redirect hop before it is
	// followed; an error refuses the hop and ends the request with it. The
	// public tools endpoint uses it to refuse SolidPing's own hosts.
	RedirectGuard func(req *http.Request) error
}

// maxVia is the longest chain of previous requests CheckRedirect lets grow.
// The default keeps its historical meaning (a chain of maxRedirects requests);
// MaxRedirects counts followed redirects, so the chain is one longer.
func (c *HTTPChecker) maxVia() int {
	if c.MaxRedirects > 0 {
		return c.MaxRedirects + 1
	}

	return maxRedirects
}

// Type returns the check type identifier.
func (c *HTTPChecker) Type() checkerdef.CheckType {
	return checkerdef.CheckTypeHTTP
}

// Validate checks if the configuration is valid. Every rule lives in the light
// `config` sub-package so an offline validator (`sp checks validate`) can run it
// without linking this checker's execution client.
func (c *HTTPChecker) Validate(spec *checkerdef.CheckSpec) error {
	return checkconfig.ValidateSpec(spec)
}

// Execute performs the HTTP check and returns the result.
//
// Unlike every other checker, HTTP never picks an address itself: http.Transport
// dials by name, which is what gives it Go's Happy Eyeballs. So the address
// family is pinned on the transport (see buildTransport) rather than through
// checkerdef.SelectIPAddr, and the family actually used is observed after the
// fact with httptrace — which is a pure observer, so an `ipVersion: auto` check
// still runs on the shared check transport (pooled, HTTP/1.1 — spec
// 2026-09-28-04) exactly as before.
func (c *HTTPChecker) Execute(ctx context.Context, config checkerdef.Config) (*checkerdef.Result, error) {
	return c.execute(ctx, config, &responseInfo{})
}

// execute is Execute with the response bookkeeping supplied by the caller.
func (c *HTTPChecker) execute(
	ctx context.Context, config checkerdef.Config, info *responseInfo,
) (*checkerdef.Result, error) {
	tracker := &connFamilyTracker{}
	ctx = httptrace.WithClientTrace(ctx, tracker.clientTrace())

	fallback := &checkerdef.FamilyFallbackObserver{}
	ctx = httptrace.WithClientTrace(ctx, fallback.ClientTrace())

	timer := newPhaseTimer(time.Now())
	ctx = httptrace.WithClientTrace(ctx, timer.clientTrace())
	info.timer = timer

	result, err := c.executeRequest(ctx, config, info)

	// A pooled transport is thrown away after a probe that did not end
	// cleanly, and told where its connection went otherwise.
	if info.keepAlive != nil {
		info.keepAlive.finish(result)
	}

	if err != nil || result == nil {
		return result, err
	}

	stampResponseInfo(result, info)
	stampTimings(result, timer, info)

	if version := tracker.version(); version != checkerdef.IPVersionAuto {
		if result.Output == nil {
			result.Output = make(map[string]any)
		}

		result.Output[checkerdef.OutputKeyIPVersion] = version.String()
	}

	// An auto-family probe that only got through on its fallback family is up
	// but worth reporting; a failure keeps its status.
	fallback.Fallback().Apply(result)

	// The resolved peer address is only observable from the trace, so it is
	// stamped onto the capture here rather than inside executeRequest.
	if result.Diagnostics != nil && result.Diagnostics.FailureResponse != nil {
		result.Diagnostics.FailureResponse.RemoteAddr = tracker.remoteAddr()
	}

	// Same reason for the path-trace marker: executeRequest knows the failure
	// CLASS, only the httptrace observer knows which address was dialed — and
	// how far the request got before the clock ran out.
	refineHTTPNetworkFailure(result, tracker.lastPhase())
	locateHTTPNetworkFailure(result, tracker.dialedAddr())

	return result, nil
}

// refineHTTPNetworkFailure corrects the timeout class using what the httptrace
// observer saw, and DROPS the marker when the deadline fired after the target
// had already answered the network.
//
// executeRequest cannot make this call: from where it stands, `ctx.Err() ==
// DeadlineExceeded` is the only fact available, and it is the same fact for a
// SYN that vanished into a black hole and for a server that completed the
// handshake and then sat on the request for fifteen seconds. Those are opposite
// diagnoses. The first is a path problem worth tracing; the second is an
// application stall whose path is provably fine, and tracing it would attach a
// hop list labeled `connect-timeout` that is simply false.
//
// Only the timeout class is touched. A refusal or an unreachable is already
// unambiguous — the transport told us what happened — so this never
// second-guesses one.
func refineHTTPNetworkFailure(result *checkerdef.Result, phase requestPhase) {
	if result == nil || result.Diagnostics == nil || result.Diagnostics.NetworkFailure == nil {
		return
	}

	failure := result.Diagnostics.NetworkFailure
	if failure.Class != checkerdef.NetFailureConnectTimeout {
		return
	}

	switch phase {
	case phaseNone, phaseConnectFailed:
		// Nothing ever came up, or the last attempt failed outright. A genuine
		// connect timeout: keep it as classified.
	case phaseTLSHandshaking:
		// The connection came up and the handshake never finished — still a
		// reachability class, and one the spec names, but a different one.
		failure.Class = checkerdef.NetFailureTLSHandshakeTimeout
	case phaseConnected:
		// The target answered the network and then stopped answering the
		// request. Its path is fine; there is nothing for a trace to say.
		checkerdef.DropNetworkFailure(result)
	}
}

// locateHTTPNetworkFailure fills the endpoint on a marker executeRequest
// classified, splitting the observed `ip:port` back into its parts.
//
// A marker whose address could not be observed is DROPPED rather than kept with
// an empty address: there is nothing to trace to, and a trace to a re-resolved
// name could point at a different machine than the one that failed.
func locateHTTPNetworkFailure(result *checkerdef.Result, dialed string) {
	if result == nil || result.Diagnostics == nil || result.Diagnostics.NetworkFailure == nil {
		return
	}

	host, portText, err := net.SplitHostPort(dialed)
	if err != nil || host == "" {
		checkerdef.DropNetworkFailure(result)

		return
	}

	port, err := strconv.Atoi(portText)
	if err != nil {
		checkerdef.DropNetworkFailure(result)

		return
	}

	result.Diagnostics.NetworkFailure.Address = host
	result.Diagnostics.NetworkFailure.Port = port
}

// executeRequest is the HTTP probe proper.
//
//nolint:funlen,gocognit,cyclop // HTTP checking with pattern matching requires comprehensive validation
func (c *HTTPChecker) executeRequest(
	ctx context.Context, config checkerdef.Config, info *responseInfo,
) (*checkerdef.Result, error) {
	cfg, err := checkerdef.AssertConfig[*HTTPConfig](config)
	if err != nil {
		return nil, err
	}

	// Apply defaults
	method := cfg.Method
	if method == "" {
		method = http.MethodGet
	} else {
		method = strings.ToUpper(method)
	}

	start := time.Now()

	// Create request with body if provided
	var bodyReader *strings.Reader
	if cfg.Body != "" {
		bodyReader = strings.NewReader(cfg.Body)
	}

	var req *http.Request

	if bodyReader != nil {
		req, err = http.NewRequestWithContext(ctx, method, cfg.URL, bodyReader)
	} else {
		req, err = http.NewRequestWithContext(ctx, method, cfg.URL, nil)
	}

	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	// A fresh connection per probe, so every result has a full DNS/connect/TLS
	// breakdown whatever the check period (spec 2026-10-12-08). A check with
	// reuseConnections lifts it below, once its pooled transport is known.
	req.Close = true

	// Add basic auth if configured (before headers, so explicit Authorization
	// overrides). Prefers the folded `basicAuth` credential, falling back to the
	// legacy `username`/`password` pair.
	if username, password, ok := cfg.BasicAuthCredentials(); ok {
		req.SetBasicAuth(username, password)
	}

	// Add default User-Agent header
	req.Header.Set("User-Agent", version.UserAgent)

	// Add custom headers (can override User-Agent and Authorization)
	for key, value := range cfg.Headers {
		req.Header.Set(key, value)
	}

	// Add secret headers last so they always win over plain headers on conflict
	for key, value := range cfg.SecretHeaders {
		req.Header.Set(key, value)
	}

	// Execute the request
	skipRedirects := cfg.SkipRedirects()
	skipTLSVerify := cfg.SkipTLSVerify()
	sameHostOnly := cfg.SameHostRedirectsOnly()

	// redirectChain records every hop CheckRedirect saw, followed or refused —
	// see withRedirectChain. CheckRedirect runs synchronously on the goroutine
	// blocked in client.Do below, so a plain slice needs no locking (same
	// reasoning as checkjs's redirects slice).
	redirectChain := make([]string, 0)

	// droppedSecretHeaders lists the names (never the values) of the secret
	// headers withheld from a hop that left the original request's host.
	droppedSecretHeaders := make([]string, 0)

	// bodyWithheld is set when a cross-origin 307/308 hop was refused because
	// it would have replayed the request body (spec 2026-11-14-02).
	bodyWithheld := false

	// refValues are the values the config's ${param:…} / ${env:…} references
	// resolved to: a header carrying one stays with the original origin.
	refValues := checkerdef.ResolvedReferenceValuesFrom(ctx)

	client := &http.Client{
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			// followRedirects: false stops at the first response, regardless
			// of maxRedirects.
			if skipRedirects {
				return http.ErrUseLastResponse
			}

			// Allow up to maxRedirects redirects
			if len(via) >= c.maxVia() {
				return http.ErrUseLastResponse
			}

			redirectChain = append(redirectChain, req.URL.String())
			req.Close = true

			// Secret headers and Authorization (basic auth, or one set as a
			// plain header) only go to the original request's origin: same
			// host, and the same scheme and port or an http -> https upgrade.
			// net/http strips Authorization on a host change only, so a
			// same-host https -> http downgrade would resend it in cleartext.
			//
			// The same hop never carries Referer (the previous URL, whose query
			// can hold a resolved secret parameter), and a 307/308 that would
			// replay the body to it is not followed: the redirect response is
			// the result (checkerdef.ApplyRedirectHop, spec 2026-11-14-02).
			if hop := checkerdef.ApplyRedirectHop(via[0].URL, req); hop.CrossOrigin {
				droppedSecretHeaders = stripSecretHeaders(req.Header, cfg.SecretHeaders, droppedSecretHeaders)
				droppedSecretHeaders = stripSecretHeaders(req.Header, authorizationHeader, droppedSecretHeaders)
				// A plain header holding a resolved ${param:…} / ${env:…}
				// value is a secret header too (spec 2026-11-15-01).
				droppedSecretHeaders = stripReferenceHeaders(req.Header, refValues, droppedSecretHeaders)

				if hop.WithholdBody {
					bodyWithheld = true

					return http.ErrUseLastResponse
				}
			}

			// A sub-check of a js check held to its allowedHosts (spec
			// 2026-12-17-33) follows no hop outside the list.
			if listErr := egress.HostAllowlistFrom(ctx).Check(req.URL.Hostname()); listErr != nil {
				return listErr
			}

			if c.RedirectGuard != nil {
				if guardErr := c.RedirectGuard(req); guardErr != nil {
					return guardErr
				}
			}

			// redirect_host_policy: same-host — refuse any hop whose host
			// differs from the PREVIOUS hop's. Checked here, before the
			// request is ever built, which is what keeps the refused hop from
			// dialing at all: the egress guard on the transport (below) only
			// ever sees hops this policy already let through.
			// A socket check follows only redirects that stay on the url's
			// host: any other Location would be sent down the socket.
			if cfg.UnixSocket != "" && req.URL.Host != via[0].URL.Host {
				return &redirectHostMismatchError{from: via[0].URL.Hostname(), to: req.URL.Hostname()}
			}

			if sameHostOnly {
				prevHost := via[len(via)-1].URL.Hostname()
				nextHost := req.URL.Hostname()

				if prevHost != nextHost {
					return &redirectHostMismatchError{from: prevHost, to: nextHost}
				}
			}

			return nil
		},
	}

	// Tunneled check: route every connection through the dialer the worker put
	// on the context (an SSH port-forward today). Only the transport's dial step
	// changes — http.Transport still performs its own TLS handshake over the
	// tunneled conn, with ServerName taken from the URL host, so https targets
	// keep verifying exactly as they do untunneled. Redirects, auth, headers:
	// all unchanged. With nothing to customize, client.Transport is the shared
	// check transport — pooled, HTTP/1.1 (spec 2026-09-28-04).
	//
	// verifySsl: false composes with the tunnel dialer on the same transport:
	// whichever of DialContext/TLSClientConfig applies gets set on one shared
	// http.Transport, so the shared check transport comes back whenever neither
	// is in play: connection pooling in the common case is preserved, and no
	// check ever falls through to http.DefaultTransport's HTTP/2.
	//
	// The egress guard (spec 2026-09-25-19) rides the same transport: under an
	// enforcing policy every dial — redirect hops included — resolves once,
	// refuses a non-public address and connects to the pinned IP.
	//
	// httpVersion "2" / "3" (spec 2026-10-03-01) swap in a transport built for
	// this probe only and released right after it, so nothing it opened can
	// outlive the probe.
	httpVersion := cfg.RequiredHTTPVersion()

	probeTransport := checkerdef.HTTPProbeTransportFor
	if c.probeTransport != nil {
		probeTransport = c.probeTransport
	}

	transport, releaseTransport := probeTransport(ctx, skipTLSVerify, httpVersion)
	if cfg.UnixSocket != "" {
		// Every connection goes down the socket, whatever the URL host; the
		// timeout and the body cap are the ctx's and the reader's, as usual.
		releaseTransport()

		socketTransport := checkerdef.SocketHTTPTransport(ctx, cfg.UnixSocket)
		transport, releaseTransport = socketTransport, socketTransport.CloseIdleConnections
	}

	// reuseConnections (issue 1291): the probe runs on its check's own pooled
	// transport and keeps its connection, after re-resolving the target. A
	// test-injected transport and a socket keep the fresh connection.
	if c.probeTransport == nil {
		if keepAlive := startKeepAlive(ctx, cfg, method, skipTLSVerify, httpVersion); keepAlive != nil {
			keepAlive.revalidate(ctx, req, info.timer, skipTLSVerify, httpVersion)

			releaseTransport()

			transport, releaseTransport = keepAlive.pool.Transport, func() {}
			req = req.WithContext(httptrace.WithClientTrace(ctx, keepAlive.clientTrace()))
			req.Close = false
			info.keepAlive = keepAlive
		}
	}

	defer releaseTransport()

	client.Transport = transport

	resp, err := client.Do(req)
	duration := time.Since(start)

	if err != nil {
		// A forced HTTP/2 or HTTP/3 the target refused at the handshake is
		// the protocol assertion failing, not a reachability problem.
		if httpVersion != checkerdef.HTTPVersion11 && ctx.Err() == nil &&
			checkerdef.IsProtocolNegotiationError(err) {
			return &checkerdef.Result{
				Status:   checkerdef.StatusDown,
				Duration: duration,
				Output: withRedirectChain(withTLSVerifySkipped(map[string]any{
					checkerdef.OutputKeyError: fmt.Sprintf(
						"expected %s, but the server did not negotiate it: %v", httpVersion.Label(), err),
					checkerdef.OutputKeyURL: cfg.URL,
				}, skipTLSVerify), redirectChain, droppedSecretHeaders, bodyWithheld),
			}, nil
		}

		// redirect_host_policy: same-host refused a hop. This is a policy
		// decision, not a reachability problem — no NetworkFailure marker, and
		// deliberately checked before the timeout/dial branches below so a
		// slow-to-refuse chain still reports the policy reason rather than a
		// generic timeout.
		var hostMismatch *redirectHostMismatchError
		if errors.As(err, &hostMismatch) {
			return &checkerdef.Result{
				Status:   checkerdef.StatusDown,
				Duration: duration,
				Output: withRedirectChain(withTLSVerifySkipped(map[string]any{
					checkerdef.OutputKeyError: hostMismatch.Error(),
					checkerdef.OutputKeyURL:   cfg.URL,
				}, skipTLSVerify), redirectChain, droppedSecretHeaders, bodyWithheld),
			}, nil
		}

		// Check if context was canceled or timed out
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			out := &checkerdef.Result{
				Status:   checkerdef.StatusTimeout,
				Duration: duration,
				Output: withRedirectChain(withTLSVerifySkipped(map[string]any{
					checkerdef.OutputKeyError: "request timed out",
					checkerdef.OutputKeyURL:   cfg.URL,
				}, skipTLSVerify), redirectChain, droppedSecretHeaders, bodyWithheld),
			}
			out.SetNetworkFailure(checkerdef.NewNetworkFailure(
				checkerdef.ClassifyDialError(err, true), hostFromURL(cfg.URL), "", 0))

			return out, nil
		}

		// An address-family failure is cataloged, not a generic dial error:
		// "the host has no AAAA record" and "this worker has no IPv6 egress"
		// must not read the same as "your service is down".
		out := &checkerdef.Result{
			Status:   checkerdef.IPVersionFailureStatus(err),
			Duration: duration,
			Output: withRedirectChain(withTLSVerifySkipped(map[string]any{
				checkerdef.OutputKeyError: err.Error(),
				checkerdef.OutputKeyURL:   cfg.URL,
			}, skipTLSVerify), redirectChain, droppedSecretHeaders, bodyWithheld),
		}
		out.SetNetworkFailure(checkerdef.NewNetworkFailure(
			checkerdef.ClassifyDialError(err, false), hostFromURL(cfg.URL), "", 0))

		return out, nil
	}

	defer func() {
		// A reusing probe reads the rest of the body first, or net/http
		// closes the connection instead of pooling it.
		if info.keepAlive != nil {
			drain(resp.Body)
		}

		_ = resp.Body.Close()
	}()

	info.proto = resp.Proto
	info.altSvc = resp.Header.Get("Alt-Svc")

	if info.captureBody {
		info.statusCode = resp.StatusCode
		info.contentType = resp.Header.Get("Content-Type")
	}

	// bodyDrivesAssertions is the read gate: it must list EVERY config key
	// whose evaluation needs the response body, because respBody below is
	// populated only when it is true, and every body-reading assertion keys
	// off respBody.
	//
	// JSONPathAssertions belongs here and was missing until spec
	// 2026-08-20-04: a check configured with only `json_path_assertions` and
	// no `body_*` key never read the body, so `respBody` stayed empty and the
	// JSONPath block below — guarded by `respBody != ""` — was skipped without
	// an error or a log, reporting UP whatever the endpoint returned. It is a
	// pointer, so the term is a nil check and not a len().
	//
	// Anything added to HTTPConfig that reads the body goes in this list too;
	// forgetting it fails open, silently, exactly as that bug did.
	bodyDrivesAssertions := cfg.BodyExpect != "" || cfg.BodyReject != "" ||
		cfg.BodyPattern != "" || cfg.BodyPatternReject != "" ||
		cfg.JSONPathAssertions != nil || cfg.BodyAssertions != nil

	// The capture needs the same bytes, so they are read once and shared — the
	// whole point of this feature is that the failing response is ALREADY in
	// memory at failure time, so a capture costs no second request and no
	// extra I/O.
	//
	// The read runs before the regex-compile blocks below so that a check whose
	// pattern fails to compile still captures what the probe saw — a
	// misconfigured regex is exactly when you want the evidence.
	var bodyBytes []byte

	if bodyDrivesAssertions || cfg.CaptureFailureResponse || info.captureBody {
		// Limit body size to prevent memory issues
		limitedReader := io.LimitReader(resp.Body, maxBodySize)

		var readErr error

		readStart := time.Now()
		bodyBytes, readErr = io.ReadAll(limitedReader)
		if readErr != nil {
			return &checkerdef.Result{
				Status:   checkerdef.StatusDown,
				Duration: duration,
				Output: map[string]any{
					checkerdef.OutputKeyError:      fmt.Sprintf("failed to read response body: %v", readErr),
					checkerdef.OutputKeyURL:        cfg.URL,
					checkerdef.OutputKeyStatusCode: resp.StatusCode,
					checkerdef.OutputKeyMethod:     method,
				},
				// A body we could not read is a body we cannot show: the
				// capture degrades to the partial bytes we did get, which is
				// still the most useful evidence available here.
				Diagnostics: buildFailureCapture(cfg, resp, bodyBytes),
			}, nil
		}

		info.downloaded = true
		info.downloadTime = time.Since(readStart)
	}

	// THE CAPTURE MUST BE OBSERVATIONALLY INERT ON THE VERDICT. respBody is the
	// single value every assertion block keys off (`body_expect`, the regexes,
	// and — via its `respBody != ""` guard — `json_path_assertions`), so it is
	// populated ONLY when bodyDrivesAssertions says so, never merely because
	// the capture asked for the same bytes. The capture reads
	// bodyBytes directly and never touches respBody: enabling
	// `capture_failure_response` therefore cannot make an assertion start (or
	// stop) running, and cannot move a check between UP and DOWN.
	var respBody string

	if bodyDrivesAssertions {
		respBody = string(bodyBytes)
	}

	// failed builds a post-response failure result, attaching the capture when
	// the check opted in. Every failure return below this point goes through
	// it, so no future branch can silently forget the capture.
	failed := func(output map[string]any) *checkerdef.Result {
		return &checkerdef.Result{
			Status:      checkerdef.StatusDown,
			Duration:    duration,
			Output:      withRedirectChain(output, redirectChain, droppedSecretHeaders, bodyWithheld),
			Diagnostics: buildFailureCapture(cfg, resp, bodyBytes),
		}
	}

	// Protocol assertion (spec 2026-10-03-01): a forced version must be the
	// one the response came over. Checked before every body/header assertion,
	// since a response over the wrong protocol answers the wrong question.
	if resp.ProtoMajor != httpVersion.ProtoMajor() {
		return failed(map[string]any{
			checkerdef.OutputKeyError:      fmt.Sprintf("expected %s, got %s", httpVersion.Label(), resp.Proto),
			checkerdef.OutputKeyURL:        cfg.URL,
			checkerdef.OutputKeyStatusCode: resp.StatusCode,
			checkerdef.OutputKeyMethod:     method,
		}), nil
	}

	// Final-URL assertion: where the redirect chain ended. Before the body
	// blocks so "landed on the login page" is the reported reason rather than
	// a body mismatch it caused.
	if cfg.ExpectedFinalURL != "" {
		if out := checkFinalURL(cfg, resp, method); out != nil {
			return failed(out), nil
		}
	}

	// Compile regex patterns if not already compiled
	if cfg.BodyPattern != "" && cfg.BodyPatternRegex == nil {
		regex, err := regexp.Compile(cfg.BodyPattern)
		if err != nil {
			return failed(map[string]any{
				checkerdef.OutputKeyError:      fmt.Sprintf("invalid body_pattern regex: %v", err),
				checkerdef.OutputKeyURL:        cfg.URL,
				checkerdef.OutputKeyStatusCode: resp.StatusCode,
				checkerdef.OutputKeyMethod:     method,
			}), nil
		}
		cfg.BodyPatternRegex = regex
	}

	if cfg.BodyPatternReject != "" && cfg.BodyPatternRejectRegex == nil {
		regex, err := regexp.Compile(cfg.BodyPatternReject)
		if err != nil {
			return failed(map[string]any{
				checkerdef.OutputKeyError:      fmt.Sprintf("invalid body_pattern_reject regex: %v", err),
				checkerdef.OutputKeyURL:        cfg.URL,
				checkerdef.OutputKeyStatusCode: resp.StatusCode,
				checkerdef.OutputKeyMethod:     method,
			}), nil
		}
		cfg.BodyPatternRejectRegex = regex
	}

	if len(cfg.HeadersPattern) > 0 && len(cfg.HeadersPatternRegex) == 0 {
		cfg.HeadersPatternRegex = make(map[string]*regexp.Regexp, len(cfg.HeadersPattern))
		for headerName, pattern := range cfg.HeadersPattern {
			regex, err := regexp.Compile(pattern)
			if err != nil {
				return failed(map[string]any{
					checkerdef.OutputKeyError:      fmt.Sprintf("invalid headers_pattern regex for header %q: %v", headerName, err),
					checkerdef.OutputKeyURL:        cfg.URL,
					checkerdef.OutputKeyStatusCode: resp.StatusCode,
					checkerdef.OutputKeyMethod:     method,
				}), nil
			}
			cfg.HeadersPatternRegex[headerName] = regex
		}
	}

	// Apply body pattern matching
	if cfg.BodyExpect != "" {
		if !strings.Contains(respBody, cfg.BodyExpect) {
			return failed(map[string]any{
				checkerdef.OutputKeyError:      fmt.Sprintf("Expected string %q not found in response body", cfg.BodyExpect),
				checkerdef.OutputKeyURL:        cfg.URL,
				checkerdef.OutputKeyStatusCode: resp.StatusCode,
				checkerdef.OutputKeyMethod:     method,
			}), nil
		}
	}

	if cfg.BodyReject != "" {
		if strings.Contains(respBody, cfg.BodyReject) {
			return failed(map[string]any{
				checkerdef.OutputKeyError:      fmt.Sprintf("Rejected string %q found in response body", cfg.BodyReject),
				checkerdef.OutputKeyURL:        cfg.URL,
				checkerdef.OutputKeyStatusCode: resp.StatusCode,
				checkerdef.OutputKeyMethod:     method,
			}), nil
		}
	}

	if cfg.BodyPatternRegex != nil {
		if !cfg.BodyPatternRegex.MatchString(respBody) {
			return failed(map[string]any{
				checkerdef.OutputKeyError:      fmt.Sprintf("Expected pattern %q not found in response body", cfg.BodyPattern),
				checkerdef.OutputKeyURL:        cfg.URL,
				checkerdef.OutputKeyStatusCode: resp.StatusCode,
				checkerdef.OutputKeyMethod:     method,
			}), nil
		}
	}

	if cfg.BodyPatternRejectRegex != nil {
		if cfg.BodyPatternRejectRegex.MatchString(respBody) {
			return failed(map[string]any{
				checkerdef.OutputKeyError:      fmt.Sprintf("Rejected pattern %q found in response body", cfg.BodyPatternReject),
				checkerdef.OutputKeyURL:        cfg.URL,
				checkerdef.OutputKeyStatusCode: resp.StatusCode,
				checkerdef.OutputKeyMethod:     method,
			}), nil
		}
	}

	// Apply header pattern matching
	if len(cfg.HeadersPatternRegex) > 0 {
		for headerName, headerRegex := range cfg.HeadersPatternRegex {
			headerValue := resp.Header.Get(headerName)
			if headerValue == "" {
				return failed(map[string]any{
					checkerdef.OutputKeyError:      fmt.Sprintf("Required header %q not found in response", headerName),
					checkerdef.OutputKeyURL:        cfg.URL,
					checkerdef.OutputKeyStatusCode: resp.StatusCode,
					checkerdef.OutputKeyMethod:     method,
				}), nil
			}
			if !headerRegex.MatchString(headerValue) {
				errMsg := fmt.Sprintf(
					"Header %q value does not match pattern %q",
					headerName, cfg.HeadersPattern[headerName],
				)
				return failed(map[string]any{
					checkerdef.OutputKeyError:      errMsg,
					checkerdef.OutputKeyURL:        cfg.URL,
					checkerdef.OutputKeyStatusCode: resp.StatusCode,
					checkerdef.OutputKeyMethod:     method,
				}), nil
			}
		}
	}

	// Apply header assertions. No body read needed.
	if cfg.HeaderAssertions != nil {
		assertionResult := cfg.HeaderAssertions.EvaluateHeaders(resp.Header)
		if !assertionResult.Pass {
			return failed(map[string]any{
				checkerdef.OutputKeyError:      errHeaderAssertionFailed,
				checkerdef.OutputKeyURL:        cfg.URL,
				checkerdef.OutputKeyStatusCode: resp.StatusCode,
				checkerdef.OutputKeyMethod:     method,
				outputKeyHeaderAssertions:      assertionResult,
			}), nil
		}
	}

	// Apply body (plain text) assertions.
	//
	// No `respBody != ""` guard here, unlike the JSONPath block below: an
	// EMPTY body is a perfectly meaningful subject for a text assertion
	// (`eq "OK"` against an empty response must FAIL, not be skipped), and a
	// skip would be exactly the fail-open shape spec 2026-08-20-04 was about.
	if cfg.BodyAssertions != nil {
		assertionResult := cfg.BodyAssertions.EvaluateBody(respBody)
		if !assertionResult.Pass {
			return failed(map[string]any{
				checkerdef.OutputKeyError:      errBodyAssertionFailed,
				checkerdef.OutputKeyURL:        cfg.URL,
				checkerdef.OutputKeyStatusCode: resp.StatusCode,
				checkerdef.OutputKeyMethod:     method,
				outputKeyBodyAssertions:        assertionResult,
			}), nil
		}
	}

	// Apply JSONPath assertions
	if cfg.JSONPathAssertions != nil && respBody != "" {
		var jsonData any
		if unmarshalErr := json.Unmarshal([]byte(respBody), &jsonData); unmarshalErr != nil {
			return failed(map[string]any{
				checkerdef.OutputKeyError:      "response body is not valid JSON for assertion evaluation",
				checkerdef.OutputKeyURL:        cfg.URL,
				checkerdef.OutputKeyStatusCode: resp.StatusCode,
				checkerdef.OutputKeyMethod:     method,
			}), nil
		}

		assertionResult := cfg.JSONPathAssertions.Evaluate(jsonData)
		if !assertionResult.Pass {
			return failed(map[string]any{
				checkerdef.OutputKeyError:      errJSONAssertionFailed,
				checkerdef.OutputKeyURL:        cfg.URL,
				checkerdef.OutputKeyStatusCode: resp.StatusCode,
				checkerdef.OutputKeyMethod:     method,
				"json_path_assertions":         assertionResult,
			}), nil
		}
	}

	info.verdictReached = true
	if info.captureBody {
		info.body = bodyBytes
	}

	// Determine status based on expected status code(s)
	status := checkerdef.StatusUp
	switch {
	case len(cfg.ExpectedStatusCodes) > 0:
		// Pattern-based matching.
		if !MatchStatusCode(resp.StatusCode, cfg.ExpectedStatusCodes) {
			status = checkerdef.StatusDown
		}
	case cfg.ExpectedStatus != 0:
		// Legacy single exact status code.
		if resp.StatusCode != cfg.ExpectedStatus {
			status = checkerdef.StatusDown
		}
	default:
		// Nothing set: any 2xx passes.
		if !MatchStatusCode(resp.StatusCode, []string{DefaultExpectedStatusPattern}) {
			status = checkerdef.StatusDown
		}
	}

	finalResult := &checkerdef.Result{
		Status:   status,
		Duration: duration,
		Output: withRedirectChain(withTLSVerifySkipped(map[string]any{
			checkerdef.OutputKeyURL:        cfg.URL,
			checkerdef.OutputKeyStatusCode: resp.StatusCode,
			checkerdef.OutputKeyMethod:     method,
		}, skipTLSVerify), redirectChain, droppedSecretHeaders, bodyWithheld),
	}

	// The unexpected-status case is the single most common HTTP failure, and
	// the only one that reaches here. A successful check never carries a
	// capture: the whole feature exists to explain failures.
	if status != checkerdef.StatusUp {
		finalResult.Diagnostics = buildFailureCapture(cfg, resp, bodyBytes)
	}

	return finalResult, nil
}

// stampResponseInfo records the negotiated protocol and the Alt-Svc header on
// a result, up or down. A result produced before any response (dial error,
// timeout) has neither and gains no key.
func stampResponseInfo(result *checkerdef.Result, info *responseInfo) {
	if info.proto == "" && info.altSvc == "" {
		return
	}

	if result.Output == nil {
		result.Output = make(map[string]any)
	}

	if info.proto != "" {
		result.Output[outputKeyHTTPProtocol] = info.proto
	}

	if info.altSvc != "" {
		result.Output[outputKeyAltSvc] = info.altSvc
	}
}

// withTLSVerifySkipped adds the tls_verify_skipped marker to a result output
// map when the check ran with certificate verification disabled, so the
// reduced trust is visible in result details rather than only in checkconfig.
func withTLSVerifySkipped(output map[string]any, skipped bool) map[string]any {
	if skipped {
		output[checkerdef.OutputKeyTLSVerifySkipped] = true
	}

	return output
}

// withRedirectChain attaches the URLs of every hop CheckRedirect saw — followed
// or refused — so a result explains where a redirect chain went without
// requiring capture_failure_response. Absent (not merely empty) when the
// request never redirected, so a check that never bounces gains no new key.
func withRedirectChain(
	output map[string]any, chain, droppedSecrets []string, bodyWithheld bool,
) map[string]any {
	if len(chain) > 0 {
		output[outputKeyRedirectChain] = chain
	}

	if len(droppedSecrets) > 0 {
		output[outputKeyDroppedSecretHeaders] = droppedSecrets
	}

	if bodyWithheld {
		output[outputKeyRedirectBodyWithheld] = true
	}

	return output
}

// redirectHostMismatchError is CheckRedirect's refusal when
// redirect_host_policy: same-host meets a hop whose host differs from the
// previous one (spec 2026-09-25-21). Its Error() carries the exact phrase the
// spec pins ("redirect to different host refused") so a caller or a test can
// match on it without depending on the surrounding wording.
type redirectHostMismatchError struct {
	from, to string
}

func (e *redirectHostMismatchError) Error() string {
	return fmt.Sprintf("redirect to different host refused: %s -> %s", e.from, e.to)
}

// buildTransport delegates to the shared checkerdef helper. It stays here as a
// named seam so this package's tests (and the Execute path) keep reading the
// same way after the helper moved to checkerdef for reuse by checkprometheus.
func buildTransport(
	dialer checkerdef.ContextDialer, skipTLSVerify bool, version checkerdef.IPVersion,
) http.RoundTripper {
	return checkerdef.BuildHTTPTransport(dialer, skipTLSVerify, version)
}

// familyDialContext delegates to checkerdef.FamilyDialContext.
func familyDialContext(version checkerdef.IPVersion) func(context.Context, string, string) (net.Conn, error) {
	return checkerdef.FamilyDialContext(version)
}

// connFamilyTracker observes which address family the request actually
// connected over. It is a pure httptrace observer — it never influences dialing
// — so an `ipVersion: auto` check keeps Go's Happy Eyeballs behavior untouched
// and merely reports the outcome.
type connFamilyTracker struct {
	mu     sync.Mutex
	family checkerdef.IPVersion
	// addr is the peer address the request actually reached, used only to
	// annotate a failure capture ("which of the CDN's edges served me this
	// challenge page?"). Empty when no connection was established.
	addr string
	// dialed is the address the transport last ATTEMPTED, recorded at dial
	// START and refreshed on completion.
	//
	// This is the one the path trace needs, and GotConn cannot supply it: a
	// connect timeout or a refusal never produces a connection, so `addr` stays
	// empty in precisely the cases worth tracing.
	dialed string
	// phase records how far the CURRENT connection attempt got. It is what
	// separates a genuine reachability failure from an application STALL, and
	// the distinction is not cosmetic: a target that completes the handshake
	// and then hangs has a perfectly good path, so tracing it produces noise
	// labeled `connect-timeout`, which is simply false.
	//
	// The LAST attempt wins, not the first — enforced by ConnectStart resetting
	// this to phaseNone, not merely intended. A redirect chain can connect
	// successfully to one host and then fail to reach the next, and that second
	// failure is a real one.
	phase requestPhase
}

// requestPhase is how far the last connection attempt got.
type requestPhase int

const (
	// phaseNone means the current dial attempt has not completed: either the
	// transport never got as far as one, or a dial is in flight and the
	// deadline fired first. Set at every ConnectStart, so it also means "forget
	// what the previous hop of a redirect chain achieved".
	phaseNone requestPhase = iota
	// phaseConnectFailed means the last connect attempt returned an error:
	// refused, unreachable, or timed out en route. A real path failure.
	phaseConnectFailed
	// phaseConnected means the last TCP connection came up. Anything that
	// fails after this is the target answering (or refusing to), not the path.
	phaseConnected
	// phaseTLSHandshaking means the connection came up and the TLS handshake
	// started but never finished — a middlebox, an MTU black hole, or a server
	// that accepts and never speaks. Still a reachability class.
	phaseTLSHandshaking
)

// clientTrace returns the httptrace hooks to attach to the request context.
func (t *connFamilyTracker) clientTrace() *httptrace.ClientTrace {
	return &httptrace.ClientTrace{
		GotConn: func(info httptrace.GotConnInfo) {
			if info.Conn == nil {
				return
			}

			remote := info.Conn.RemoteAddr()

			addr, ok := remote.(*net.TCPAddr)
			if !ok || addr.IP == nil {
				return
			}

			t.mu.Lock()
			defer t.mu.Unlock()

			t.family = checkerdef.IPVersionOf(addr.IP)
			t.addr = remote.String()
		},
		ConnectStart: func(_, addr string) {
			t.mu.Lock()
			defer t.mu.Unlock()

			// BOTH assignments here are load-bearing, and for the same reason:
			// ConnectDone is not guaranteed to have run by the time we read
			// this.
			//
			// It is not that ConnectDone never fires — net.sysDialer.dialSingle
			// defers it before dialing, so it does fire even on a failure. The
			// problem is a RACE: http.Transport.getConn returns the instant the
			// request context is done, without waiting for the abandoned dial
			// goroutine, so the deferred ConnectDone may land after Execute has
			// already read the tracker. Recording at dial start removes the
			// race in both directions.
			//
			// `dialed`: without this, a black-holed connect — the single case
			// this whole feature exists for — would intermittently reach the
			// marker with no address and be dropped for having nothing to trace
			// to.
			//
			// `phase`: a new dial has begun and nothing about it has completed,
			// so whatever an EARLIER hop achieved is no longer true of the
			// current attempt. Without the reset, a redirect chain whose first
			// hop connects and whose second hop black-holes would still read
			// phaseConnected and have its marker dropped as an application
			// stall — the everyday http→https upgrade with 443 filtered.
			t.dialed = addr
			t.phase = phaseNone
		},
		ConnectDone: func(_, addr string, err error) {
			t.mu.Lock()
			defer t.mu.Unlock()

			t.dialed = addr

			if err != nil {
				t.phase = phaseConnectFailed

				return
			}

			t.phase = phaseConnected
		},
		TLSHandshakeStart: func() {
			t.mu.Lock()
			defer t.mu.Unlock()

			if t.phase == phaseConnected {
				t.phase = phaseTLSHandshaking
			}
		},
		TLSHandshakeDone: func(_ tls.ConnectionState, err error) {
			t.mu.Lock()
			defer t.mu.Unlock()

			if err != nil {
				return
			}

			t.phase = phaseConnected
		},
	}
}

// version reports the observed family, or IPVersionAuto when no connection was
// established (DNS failure, a redirect chain that never dialed, a non-TCP
// transport in a test).
func (t *connFamilyTracker) version() checkerdef.IPVersion {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.family != checkerdef.IPVersionIPv4 && t.family != checkerdef.IPVersionIPv6 {
		return checkerdef.IPVersionAuto
	}

	return t.family
}

// remoteAddr reports the peer address of the last established connection, or
// "" when none was established.
func (t *connFamilyTracker) remoteAddr() string {
	t.mu.Lock()
	defer t.mu.Unlock()

	return t.addr
}

// dialedAddr reports the last `ip:port` the transport tried to connect to,
// established or not, or "" when it never got as far as a connect.
func (t *connFamilyTracker) dialedAddr() string {
	t.mu.Lock()
	defer t.mu.Unlock()

	return t.dialed
}

// lastPhase reports how far the last connection attempt got.
func (t *connFamilyTracker) lastPhase() requestPhase {
	t.mu.Lock()
	defer t.mu.Unlock()

	return t.phase
}

// hostFromURL is the display hostname for a path-trace marker. Best-effort: an
// unparseable URL never reaches here (Validate rejects it), and an empty result
// only costs the marker its label, never its address.
func hostFromURL(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil {
		return ""
	}

	return parsed.Hostname()
}

// checkFinalURL compares the URL of the last request sent (resp.Request.URL)
// with cfg.ExpectedFinalURL after normalising both. It returns nil on a match,
// else the failure output.
func checkFinalURL(cfg *HTTPConfig, resp *http.Response, method string) map[string]any {
	expected, err := checkconfig.NormalizeFinalURL(cfg.ExpectedFinalURL)
	if err != nil {
		return map[string]any{
			checkerdef.OutputKeyError:      fmt.Sprintf("invalid expectedFinalUrl: %v", err),
			checkerdef.OutputKeyURL:        cfg.URL,
			checkerdef.OutputKeyStatusCode: resp.StatusCode,
			checkerdef.OutputKeyMethod:     method,
		}
	}

	rawActual := cfg.URL
	if resp.Request != nil && resp.Request.URL != nil {
		rawActual = resp.Request.URL.String()
	}

	actual, err := checkconfig.NormalizeFinalURL(rawActual)
	if err != nil {
		actual = rawActual
	}

	if actual == expected {
		return nil
	}

	return map[string]any{
		checkerdef.OutputKeyError:      fmt.Sprintf("expected final URL %q, got %q", expected, actual),
		checkerdef.OutputKeyURL:        cfg.URL,
		checkerdef.OutputKeyStatusCode: resp.StatusCode,
		checkerdef.OutputKeyMethod:     method,
		outputKeyFinalURL:              rawActual,
	}
}

// authorizationHeader is the credential header stripped, like the secret
// headers, from a hop that leaves the original origin. Only its name matters
// to stripSecretHeaders.
var authorizationHeader = map[string]string{"Authorization": ""} //nolint:gochecknoglobals // read-only lookup

// stripSecretHeaders deletes every secret header from header (case-insensitive,
// as http.Header canonicalizes) and appends the names it removed to dropped.
// stripReferenceHeaders deletes every header whose value contains one of the
// resolved reference values and appends its name (never the value) to dropped.
func stripReferenceHeaders(header http.Header, refValues []string, dropped []string) []string {
	if len(refValues) == 0 {
		return dropped
	}

	for name, values := range header {
		if !slices.ContainsFunc(values, func(value string) bool {
			return checkerdef.ContainsResolvedReferenceValue(value, refValues)
		}) {
			continue
		}

		header.Del(name)

		if !slices.Contains(dropped, name) {
			dropped = append(dropped, name)
		}
	}

	slices.Sort(dropped)

	return dropped
}

func stripSecretHeaders(header http.Header, secrets map[string]string, dropped []string) []string {
	for name := range secrets {
		if header.Get(name) == "" {
			continue
		}

		header.Del(name)

		if !slices.Contains(dropped, name) {
			dropped = append(dropped, name)
		}
	}

	slices.Sort(dropped)

	return dropped
}
