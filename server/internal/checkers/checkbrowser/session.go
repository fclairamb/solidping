package checkbrowser

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	neturl "net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/cdproto/page"
	cdpruntime "github.com/chromedp/cdproto/runtime"
	cdptarget "github.com/chromedp/cdproto/target"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkers/checkersession"
	"github.com/fclairamb/solidping/server/internal/egress"
)

// MaxPayloadBytes caps what a single page read hands back to a caller — the
// text of a selector, the JSON of an evaluated expression.
//
// It is checkerdef's shared payload cap, the same number an HTTP body is
// truncated to in the JS runtime, deliberately expressed as ONE constant: a
// script that can read a megabyte of response body and a script that can read
// a megabyte of page text are the same memory risk, and two numbers would
// drift.
const MaxPayloadBytes = checkerdef.MaxPayloadBytes

// ErrSlotTimeout is the slot wait giving up: every one of the
// MaxConcurrentBrowsers slots was busy for as long as the caller's context
// allowed. It is deliberately NOT an infrastructure failure — the browser is
// fine, this worker is simply full — so it maps to a timeout verdict and
// records nothing on the availability cache.
var ErrSlotTimeout = checkersession.NewSlotTimeoutError("timed out waiting for a free browser slot " +
	"(at most 4 browser checks run at a time on one worker)")

// errSessionClosed is a page method called after Close. Infrastructure by
// classification: there is no browser left to drive.
var errSessionClosed = errors.New("the browser page is closed")

// errBrowserStart is the generic "the browser did not come up" failure, used
// when the underlying error matches none of the recognized shapes.
var errBrowserStart = errors.New("failed to start a browser")

// infraError is "we could not run a browser at all", carrying the
// operator-facing message verbatim.
//
// A type rather than errors.New at the failure site (err113: no dynamic
// errors) — and a useful one: Infra recognizes it directly, so every error
// Open returns is classified as infrastructure BY CONSTRUCTION rather than by
// re-matching its message downstream.
type infraError struct {
	msg string
}

func (e *infraError) Error() string { return e.msg }

// Infra declares the class to checkersession.Classifier.
func (e *infraError) Infra() bool { return true }

// infraClassifier is the browser's instance of the shared classification:
// a closed page or a never-allocated browser is ours; anything that survives
// the shared rules is ours only if it reads like a lost CDP transport.
//
//nolint:gochecknoglobals // immutable rule set
var infraClassifier = checkersession.Classifier{
	InfraSentinels: []error{errSessionClosed, errNoBrowserAllocated},
	Fallback:       func(err error) bool { return isCDPTransportError(err.Error()) },
}

// Session is ONE live headless-Chrome page plus the concurrency slot it holds.
//
// It is the single way this codebase opens, drives and tears down a Chrome:
// the `browser` check type is a verdict layer over it, and the JS runtime's
// `browser` global is a set of goja bindings over it. Anything that changes
// how a page is opened (the pre-flight, the isolated context, the eager
// allocate, the slot) changes both by construction.
type Session struct {
	// browserCtx is the chromedp context the page lives on. Every action runs
	// on a CHILD of it, never on it directly — see run.
	browserCtx context.Context //nolint:containedctx // the session IS a context-bound resource
	// cancels tears the chromedp contexts down, innermost first.
	cancels []context.CancelFunc
	// launch records Chrome's command line, to explain a start failure.
	launch *launchRecorder
	// release returns the concurrency slot. Called exactly once, by Close.
	release func()

	mu     sync.Mutex
	closed bool

	// egressDenied is the first non-public remote address a response came
	// from under an enforcing egress policy (see watchEgress). Once set, the
	// session only ever answers with it.
	egressDenied atomic.Pointer[egress.DeniedError]

	// popupRefused is set when a page of the session opened a second page
	// (window.open, a target=_blank link) under an enforcing policy. The
	// popup is closed at once (see onTargetCreated) and, like an egress
	// refusal, the session only ever answers with errPopupRefused.
	popupRefused atomic.Bool

	// ownTarget and browserContextID identify the session's own page and
	// its browser context, recorded by watchEgress: a page target in that
	// context that is not ownTarget is a popup. browserContextID is empty
	// on the exec path, whose whole Chrome belongs to the session.
	ownTarget        cdptarget.ID
	browserContextID cdp.BrowserContextID

	// auth is the HTTP Basic credentials armed by BasicAuth, if any.
	auth basicAuth

	// proxy is the guarded egress proxy this session's Chrome sends all its
	// traffic through, nil when the policy is not enforcing or the browser
	// cannot reach it (see proxyReachableFrom).
	proxy *egressProxy

	// envProxy is the environment's HTTP proxy (spec 2026-12-01-01) this
	// session's Chrome goes through, nil under an enforcing policy (the
	// guarded egress proxy then wins, never chained) or when none is set.
	envProxy *envProxy
	// proxyAuth counts the proxy challenges answered with envProxy's
	// credentials.
	proxyAuth proxyAuth
	// documentResponses counts the main-document responses the page got, so
	// a navigation that timed out can tell "never connected" from "slow page".
	documentResponses atomic.Int64

	// webRTCScript is the new-document script that removes WebRTC from the
	// page under an enforcing policy, empty otherwise (see disableWebRTC).
	webRTCScript page.ScriptIdentifier
}

// NavResult is what a navigation reports back. Deliberately no HTTP status
// code: chromedp.Navigate does not surface the main-frame response status, and
// inferring one would mean subscribing to Network.responseReceived. A script
// that needs the status reads it with page.evaluate or hits the URL with
// http.get (spec 2026-09-12-06, Open questions).
type NavResult struct {
	// URL is the top-frame URL AFTER the navigation, so a redirect is visible.
	URL string
	// Title is the document title.
	Title string
	// Duration is how long the navigation plus the body-ready wait took.
	Duration time.Duration
}

// Cookie is one cookie of the page's browsing context, in the shape a script
// reads it. Expires is CDP's own representation: seconds since the epoch, 0
// for a session cookie.
type Cookie struct {
	Name     string  `json:"name"`
	Value    string  `json:"value"`
	Domain   string  `json:"domain"`
	Path     string  `json:"path"`
	Secure   bool    `json:"secure"`
	HTTPOnly bool    `json:"httpOnly"`
	Expires  float64 `json:"expires"`
}

// Open acquires a browser slot, pre-flights the CDP endpoint on the remote
// path, opens a fresh isolated context and tab, and allocates the browser
// EAGERLY with an empty chromedp.Run.
//
// The eager allocate is what makes the browserWasAllocated hazard a non-issue
// for page methods: a Session that exists has a browser attached, and one
// whose allocation failed is disposed here and never Run again.
//
// Every error it returns is infrastructure by construction — "we could not run
// a browser at all" — except ErrSlotTimeout, which is "this worker is full".
// Both are things the caller must never report as the target being down.
func Open(ctx context.Context) (*Session, error) {
	return openSession(ctx, ctx)
}

// openSession is Open with the browser check's two budgets kept apart:
// sessionCtx bounds the BROWSER (and so outlives the probe by the screenshot
// budget when a capture is configured), probeCtx bounds the slot wait and the
// pre-flight, which are work the check's own timeout must pay for.
//
// Open collapses the two for every other caller, which is the honest default:
// a JS script has one budget.
func openSession(sessionCtx, probeCtx context.Context) (*Session, error) {
	return openSessionPinned(sessionCtx, probeCtx, nil)
}

// openSessionPinned is openSession with the main host pinned, for Chrome's own
// resolver, to the address the egress pre-flight approved. The pin only takes
// effect on the exec path, where this session starts its own Chrome: a remote
// (CDP) Chrome is shared and its flags are fixed when it was launched.
func openSessionPinned(sessionCtx, probeCtx context.Context, pin *hostPin) (*Session, error) {
	release, acquired := acquireSlot(probeCtx)
	if !acquired {
		// Nothing is recorded on the availability cache: a full worker says
		// nothing about whether a browser could have been driven.
		return nil, ErrSlotTimeout
	}

	current := CurrentSettings()

	if current.Remote() {
		// Pre-flight the endpoint before touching chromedp. This is what keeps
		// "our sidecar is down" from being reported as "the customer's site is
		// down": once the endpoint answers, every later failure is genuinely
		// about the target.
		if err := probeCDP(probeCtx, current.CDPURL); err != nil {
			release()

			failure := &infraError{msg: cdpUnreachableMessage(current.CDPURL, err)}
			recordOpenOutcome(failure)

			return nil, failure
		}
	}

	session := &Session{release: release, launch: &launchRecorder{}}
	guard := egress.FromContext(probeCtx)

	if err := session.startProxy(probeCtx, guard, current); err != nil {
		release()
		recordOpenOutcome(err)

		return nil, err
	}

	if session.proxy == nil && !guard.Enforcing() {
		session.envProxy = envProxyFromEnvironment()
	}

	allocCtx, allocCancel := allocator(
		sessionCtx, current, pin, session.proxy, session.envProxy, session.launch,
	)
	browserCtx, browserCancel := browserContext(allocCtx, current, session.proxy, session.envProxy)

	session.browserCtx = browserCtx
	session.cancels = []context.CancelFunc{browserCancel, allocCancel}

	if session.proxy != nil {
		session.cancels = append(session.cancels, session.proxy.Close)
	}

	// The eager allocate. An empty Run does nothing but bring the browser up,
	// which is exactly what turns "the browser is missing" into an error from
	// Open rather than a mysterious failure of the first real action.
	if err := chromedp.Run(browserCtx); err != nil {
		for _, cancel := range session.cancels {
			cancel()
		}

		release()

		err = recoverStartOutput(probeCtx, session.launch, err)

		failure := &infraError{msg: openFailureMessage(current, err)}
		recordOpenOutcome(failure)

		return nil, failure
	}

	if err := session.preparePage(probeCtx, guard); err != nil {
		session.Close()
		recordOpenOutcome(err)

		return nil, err
	}

	recordOpenOutcome(nil)

	if guard.Enforcing() {
		session.watchEgress(probeCtx, guard)
	}

	return session, nil
}

// errAllowlistUnreachableProxy refuses a browser a host allowlist cannot be
// applied to.
const errAllowlistUnreachableProxy = "allowedHosts cannot be applied to this browser: " +
	"a remote browser must run on this node's loopback to use the egress proxy"

// startProxy starts the session's guarded egress proxy when the policy is
// enforcing and the browser can reach it: every connection Chrome makes then
// goes through the guard (spec 2026-11-19-04), so a non-public destination is
// refused BEFORE it is contacted, WebSockets included.
//
// A run held to a host allowlist (a js check's allowedHosts, spec
// 2026-12-17-33) gets the proxy too, guard or not: it is what holds Chrome to
// the list. A browser that cannot reach the proxy cannot be held, so it is
// refused rather than run unrestricted.
func (s *Session) startProxy(probeCtx context.Context, guard *egress.Guard, current Settings) error {
	held := egress.HostAllowlistFrom(probeCtx) != nil

	if !guard.Enforcing() && !held {
		return nil
	}

	if !proxyReachableFrom(current) {
		if held {
			return &infraError{msg: errAllowlistUnreachableProxy}
		}

		return nil
	}

	proxy, err := startEgressProxy(probeCtx, guard, func(denied *egress.DeniedError) {
		s.egressDenied.CompareAndSwap(nil, denied)
	})
	if err != nil {
		return &infraError{msg: "failed to start the browser egress proxy: " + err.Error()}
	}

	s.proxy = proxy

	return nil
}

// preparePage sets up the session's page before it is handed to anyone.
//
// Under an enforcing policy WebRTC is removed from every page before any of
// its scripts runs (spec 2026-11-20-01), on both backends: a shared remote
// Chrome takes no per-check flag, so this is the one control that reaches it
// whatever its sidecar was started with.
//
// The viewport is set so the first Navigate lays the page out at
// ViewportWidth from the start instead of resizing it after load (spec
// 2026-09-27-01). Both the browser check and the JS runtime open through
// openSessionPinned, so both get it.
func (s *Session) preparePage(probeCtx context.Context, guard *egress.Guard) error {
	// A proxied session (enforcing, or held to an allowlist) never lets
	// WebRTC send UDP around the proxy.
	if guard.Enforcing() || s.proxy != nil {
		if err := s.run(probeCtx, s.disableWebRTC()); err != nil {
			return &infraError{msg: "failed to disable WebRTC in the browser: " + err.Error()}
		}
	}

	if err := s.run(probeCtx, viewportParams()); err != nil {
		return &infraError{msg: "failed to set the browser viewport: " + err.Error()}
	}

	s.watchDocumentResponses()

	// The proxy's 407 is answered through Fetch.authRequired, which Chrome
	// only raises once the Fetch domain handles auth requests.
	if s.envProxy.hasCredentials() {
		if err := s.enableAuthHandling(probeCtx); err != nil {
			return &infraError{msg: "failed to enable proxy authentication: " + err.Error()}
		}
	}

	return nil
}

// watchDocumentResponses counts the page's main-document responses (see
// documentResponses).
func (s *Session) watchDocumentResponses() {
	chromedp.ListenTarget(s.browserCtx, func(ev any) {
		if event, ok := ev.(*network.EventResponseReceived); ok && event.Type == network.ResourceTypeDocument {
			s.documentResponses.Add(1)
		}
	})
}

// recordOpenOutcome feeds an attempted open back into the capability cache,
// the same event-driven correction recordOutcome applies to a finished
// execution:
//
//   - a successful open really allocated a browser, which is stronger evidence
//     than the probe and makes RECOVERY prompt;
//   - an infrastructure failure drops the capability at once rather than up to
//     one TTL later;
//   - a slot timeout says NOTHING either way — the browser is fine, this
//     worker is merely full — and must leave the verdict alone.
func recordOpenOutcome(err error) {
	switch {
	case err == nil:
		MarkAvailable()
	case errors.Is(err, ErrSlotTimeout):
	default:
		MarkUnavailable()
	}
}

// cdpUnreachableMessage is the pre-flight failure, worded so an operator reads
// the fix and not just the symptom.
func cdpUnreachableMessage(cdpURL string, err error) string {
	return "cannot reach the remote Chrome (CDP) endpoint " + cdpURL + ": " + err.Error() +
		" — check that the headless-shell sidecar is running and that " +
		"SP_CHECKERS_BROWSER_CDP_URL points at it"
}

// recoverStartOutput restores the output chromedp lost for a Chrome that died
// at once (see emptyStartFailure) by running the same command line again.
func recoverStartOutput(ctx context.Context, launch *launchRecorder, err error) error {
	if err.Error() != emptyStartFailure {
		return err
	}

	if output := launch.diagnose(ctx); output != "" {
		return errors.New(emptyStartFailure + output) //nolint:err113 // carries Chrome's output
	}

	return err
}

// openFailureMessage classifies a failed eager allocate into the two messages
// operators can act on, falling back to the raw error.
func openFailureMessage(current Settings, err error) string {
	errMsg := err.Error()

	switch {
	case current.Remote():
		if isCDPTransportError(errMsg) {
			return "lost the remote Chrome (CDP) connection to " + current.CDPURL + ": " + errMsg +
				" — check that the headless-shell sidecar is running and reachable"
		}
	case isNoSandboxError(errMsg):
		return noUsableSandboxMessage
	case isChromeMissingError(errMsg):
		return chromeMissingMessage
	}

	return errBrowserStart.Error() + ": " + errMsg
}

// chromeMissingMessage is the exec path's "there is no binary to run", naming
// every way to give this worker one.
const chromeMissingMessage = "Chrome/Chromium not found: install headless Chrome on this worker, " +
	"set checkers.browser.chrome_path (SP_CHECKERS_BROWSER_CHROME_PATH), or point " +
	"checkers.browser.cdp_url (SP_CHECKERS_BROWSER_CDP_URL) at a headless-shell container"

// noUsableSandboxMessage is the exec path's "Chrome cannot sandbox itself
// here", naming the ways out. A custom container that relied on the server
// passing --no-sandbox by default gets this instead of a bare start failure.
const noUsableSandboxMessage = "Chrome failed to start: no usable sandbox on this worker. " +
	"Use the -chrome image (its wrapper runs Chrome without the sandbox), point " +
	"checkers.browser.cdp_url (SP_CHECKERS_BROWSER_CDP_URL) at a separate headless-shell container, " +
	"or, if every check author is trusted, set checkers.browser.no_sandbox (SP_CHECKERS_BROWSER_NO_SANDBOX=true)"

// isNoSandboxError recognizes Chrome refusing to start because the host
// gives it no sandbox ("No usable sandbox!").
func isNoSandboxError(errMsg string) bool {
	return strings.Contains(errMsg, "No usable sandbox")
}

// Infra reports whether err means the BROWSER is gone (the CDP socket closed,
// the target crashed, the page was closed under us) as opposed to a
// target-side failure such as a selector that never appeared.
//
// It is the split the JS runtime turns into throw-vs-return: infrastructure
// throws and becomes status `error` ("our worker is broken"), everything else
// comes back as `{ ok: false }` and lets the script decide the target is down.
// A context deadline is deliberately NOT infrastructure: that is the check's
// own timeout expiring, which the runtime reports as `timeout`.
func Infra(err error) bool {
	return infraClassifier.Infra(err)
}

// run executes chromedp actions on a child of the session's browser context
// that dies with the CALLER's context.
//
// This is the load-bearing rule of the whole design (spec 2026-09-12-06 §3).
// The context must be a chromedp DESCENDANT (a detached one races the
// allocator's teardown — see browserWasAllocated) and it must ALSO end when
// the caller's does, because goja's Interrupt is only observed when control
// returns to JavaScript: a binding blocked forever inside chromedp.Run would
// hold a script past its own timeout. context.AfterFunc is what bridges the
// two, since a plain child of browserCtx knows nothing about the caller.
//
//nolint:contextcheck // deriving from browserCtx is the POINT — see the doc above
func (s *Session) run(ctx context.Context, actions ...chromedp.Action) error {
	s.mu.Lock()
	closed := s.closed
	s.mu.Unlock()

	if closed {
		return errSessionClosed
	}

	if err := s.deniedByEgress(); err != nil {
		return err
	}

	// The cheap defense the eager allocate already makes redundant: never call
	// Run on a context with no browser attached (it would allocate a second
	// one and can close an already-closed channel inside chromedp).
	if !browserWasAllocated(s.browserCtx) {
		return errNoBrowserAllocated
	}

	runCtx, cancel := context.WithCancel(s.browserCtx)
	defer cancel()

	stop := context.AfterFunc(ctx, cancel)
	defer stop()

	runErr := chromedp.Run(runCtx, actions...)

	// A response from a refused address poisons whatever this action read.
	if err := s.deniedByEgress(); err != nil {
		return err
	}

	if err := runErr; err != nil {
		// A cancel that came from the CALLER must surface as the caller's own
		// error, not as chromedp's "context canceled" — that is what lets the
		// runtime tell "the check timed out" from "the page misbehaved".
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}

		return err
	}

	return nil
}

// Navigate goes to url and waits for the document body to be ready — exactly
// what the browser check does with no waitSelector — then reads the title and
// the (post-redirect) location. A navigation cut by a network change on the
// Chrome host (net::ERR_NETWORK_CHANGED) is tried once more.
func (s *Session) Navigate(ctx context.Context, url string) (NavResult, error) {
	var (
		title    string
		location string
	)

	start := time.Now()

	if _, err := preflightEgress(ctx, url); err != nil {
		return NavResult{}, err
	}

	authOrigin, rejectionsBefore := s.bindBasicAuthOrigin(url)
	proxyRejectionsBefore := s.proxyRejections()
	responsesBefore := s.documentResponses.Load()

	navigate := func() error {
		return s.run(ctx,
			chromedp.Navigate(url),
			chromedp.WaitReady("body"),
			chromedp.Title(&title),
			chromedp.Location(&location),
		)
	}

	err := navigate()
	if networkChanged(err) && ctx.Err() == nil {
		err = navigate()
	}

	// Canceling a challenge lets Chrome render the 401 page, which reads as a
	// successful navigation: the refusal has to be reported from here. An
	// egress refusal still wins, it is the more serious of the two.
	if s.basicAuthRejectedSince(rejectionsBefore) && s.deniedByEgress() == nil {
		return NavResult{}, basicAuthRejectedError(authOrigin)
	}

	// Same for a proxy that keeps refusing its credentials: over plain http
	// Chrome renders its 407 page.
	if s.proxyRejections() > proxyRejectionsBefore && s.deniedByEgress() == nil {
		return NavResult{}, s.navigationError(url, ErrProxyAuthRejected, false)
	}

	if err != nil {
		return NavResult{}, s.navigationError(url, err, s.documentResponses.Load() == responsesBefore)
	}

	return NavResult{URL: location, Title: title, Duration: time.Since(start)}, nil
}

// networkChanged reports whether a navigation failed because an IP address
// changed on the machine running Chrome. Chrome then cancels every connection
// in flight with net::ERR_NETWORK_CHANGED. That is a local event, not a sign
// the target is down: on a host-network Chrome, any container starting or
// stopping on the host adds or removes a veth address and triggers it.
// chromedp only gives the error text, hence the string match.
func networkChanged(err error) bool {
	return err != nil && strings.Contains(err.Error(), "net::ERR_NETWORK_CHANGED")
}

// errNavigationRefused is a navigation the egress policy cannot vouch for:
// no host, a scheme Chrome would not fetch over the network, or a host that
// does not parse. Under an enforcing policy those fail closed.
var errNavigationRefused = errors.New("navigation refused by the egress policy")

// hostPin is the address the pre-flight approved for a navigation's host.
type hostPin struct {
	host string
	ip   net.IP
}

// resolverRule is the Chrome --host-resolver-rules entry pinning the host to
// the approved address, so Chrome's own resolver cannot be rebound between
// the pre-flight and the connection.
func (p *hostPin) resolverRule() string {
	ip := p.ip.String()
	if p.ip.To4() == nil {
		ip = "[" + ip + "]"
	}

	return "MAP " + p.host + " " + ip
}

// preflightEgress judges a navigation under an enforcing egress policy (spec
// 2026-09-25-19) and returns the address it approved for the host, or nil
// when the host is already an IP literal or the policy is not enforcing.
//
// Chrome has its own network stack and resolver, so it cannot be handed the
// guard's dialer. This pre-flight therefore reads the URL THE WAY CHROME
// DOES and fails closed on anything it cannot vouch for:
//
//   - only http/https URLs with a non-empty host (a hostless
//     "http:127.0.0.1/" is Chrome's "http://127.0.0.1/");
//   - the host is parsed with the WHATWG IPv4 rules, so 2130706433,
//     0x7f000001, 0177.0.0.1 and 127.1 are all judged as 127.0.0.1;
//   - a name that does not resolve here is refused rather than handed to
//     Chrome's resolver.
//
// Two more layers cover what a pre-flight cannot: the approved address is
// pinned for Chrome's own resolver where the browser is started per check
// (hostPin.resolverRule), and every response's actual remote address is
// checked while the page loads (watchEgress).
func preflightEgress(ctx context.Context, rawURL string) (*hostPin, error) {
	if !checkerdef.EgressEnforcing(ctx) {
		return nil, nil //nolint:nilnil // not enforcing: nothing to pin, nothing to refuse
	}

	parsed, err := neturl.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("%w: unparseable URL", errNavigationRefused)
	}

	if scheme := strings.ToLower(parsed.Scheme); scheme != schemeHTTP && scheme != schemeHTTPS {
		return nil, fmt.Errorf("%w: only http and https URLs can be checked", errNavigationRefused)
	}

	host := parsed.Hostname()
	if host == "" {
		return nil, fmt.Errorf("%w: the URL has no host", errNavigationRefused)
	}

	literal, err := egress.ParseURLHost(host)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errNavigationRefused, err)
	}

	if literal != nil {
		if denyErr := checkerdef.CheckEgressIP(ctx, host, literal); denyErr != nil {
			return nil, denyErr
		}

		return nil, nil //nolint:nilnil // an approved IP literal needs no pin
	}

	pinned, err := checkerdef.PinTargetHost(ctx, host)
	if err != nil {
		if errors.Is(err, egress.ErrDenied) {
			return nil, err
		}

		return nil, fmt.Errorf("%w: cannot resolve %s: %w", errNavigationRefused, host, err)
	}

	return &hostPin{host: host, ip: net.ParseIP(pinned)}, nil
}

// watchEgress checks the address Chrome ACTUALLY connected to for every
// response and every redirect of the session — the main document,
// subresources, fetch/XHR — against the guard, and the host of every
// WebSocket the page opens. It cannot stop a request that is already on the
// wire (the egress proxy does that, where the browser can reach it), but the
// first refusal poisons the session: every later action (title, text,
// evaluate, screenshot) returns the refusal instead of the page, so nothing
// read from an internal address ever reaches a result.
//
// It also closes every popup the page opens (see onTargetCreated): a popup is
// a separate top-level target, which neither this listener nor the WebRTC
// removal script reaches.
//
//nolint:contextcheck // the listener belongs to the session's browser context, not the caller's
func (s *Session) watchEgress(recordCtx context.Context, guard *egress.Guard) {
	if c := chromedp.FromContext(s.browserCtx); c != nil {
		s.browserContextID = c.BrowserContextID
		if c.Target != nil {
			s.ownTarget = c.Target.TargetID
		}
	}

	chromedp.ListenTarget(s.browserCtx, func(ev any) {
		s.onEgressEvent(recordCtx, guard, ev)
	})
}

// onEgressEvent is watchEgress's listener body, split out so it can be fed
// events without a browser.
func (s *Session) onEgressEvent(recordCtx context.Context, guard *egress.Guard, ev any) {
	switch event := ev.(type) {
	case *network.EventResponseReceived:
		if event.Response != nil {
			s.checkRemote(recordCtx, guard, event.Response.URL,
				event.Response.RemoteIPAddress, event.Response.RemotePort)
		}
	case *network.EventRequestWillBeSent:
		if event.RedirectResponse != nil {
			s.checkRemote(recordCtx, guard, event.RedirectResponse.URL,
				event.RedirectResponse.RemoteIPAddress, event.RedirectResponse.RemotePort)
		}
	case *network.EventWebSocketCreated:
		// The creation is the only WebSocket event naming the URL, and it
		// fires before the handshake is sent: the session is poisoned before
		// a frame can be read.
		s.checkWebSocket(recordCtx, guard, event.URL)
	case *cdptarget.EventTargetCreated:
		s.onTargetCreated(event.TargetInfo) //nolint:contextcheck // the close runs on the session's browser context
	}
}

// errPopupRefused is what a session that opened a popup answers with.
var errPopupRefused = errors.New("the page opened a new window or tab, which a check may not do " +
	"under the egress policy: it was closed")

// prerenderSubtype is the target subtype of a speculation-rules prerender.
const prerenderSubtype = "prerender"

// popupCloseTimeout bounds the Target.closeTarget of a popup.
const popupCloseTimeout = 5 * time.Second

// onTargetCreated closes a popup of the session's page (spec 2026-11-22-03).
//
// window.open and target=_blank links open a separate top-level target: it
// gets a fresh document without disableWebRTCScript, and its responses never
// reach watchEgress. On a remote Chrome started without the WebRTC policy
// flags, its RTCPeerConnection could send STUN to any internal address. A
// check never needs a second tab, so the popup is closed at once and the
// session poisoned BEFORE the close is sent, so that nothing read afterwards
// reaches a result. Targets of another browser context (another session on a
// shared Chrome) and non-page targets (iframes, workers) are left alone.
func (s *Session) onTargetCreated(info *cdptarget.Info) {
	if info == nil || info.Type != "page" || info.TargetID == s.ownTarget {
		return
	}

	if s.browserContextID != "" && info.BrowserContextID != s.browserContextID {
		return
	}

	// A speculation-rules prerender is a page target the browser opens on
	// its own, not the page: it is closed, but the check is not failed for it.
	if info.Subtype != prerenderSubtype {
		s.popupRefused.Store(true)
	}

	chromedpCtx := chromedp.FromContext(s.browserCtx)
	if chromedpCtx == nil || chromedpCtx.Browser == nil {
		return
	}

	browser := chromedpCtx.Browser

	// Listeners run on chromedp's event loop: a CDP command sent from it
	// would deadlock, so the close goes out from its own goroutine.
	go func() {
		ctx, cancel := context.WithTimeout(s.browserCtx, popupCloseTimeout)
		defer cancel()

		if err := cdptarget.CloseTarget(info.TargetID).Do(cdp.WithExecutor(ctx, browser)); err != nil {
			slog.DebugContext(ctx, "Failed to close a popup of a browser check", "error", err)
		}
	}()
}

// webSocketCheckTimeout bounds the lookup of a WebSocket's host. It runs on
// the browser's event loop, so it must stay short.
const webSocketCheckTimeout = 2 * time.Second

// checkWebSocket judges the host of a WebSocket the page opened.
//
// Page JavaScript can open a socket to any host (WebSockets have no CORS),
// and Chrome reports no remote address for one, so the host is resolved here
// and EVERY answer must be public: Chrome may connect to any of them. Behind
// the egress proxy this is redundant (the proxy refuses the connection
// itself) and skipped, so a public host with a stray private record does not
// fail a check whose connection was in fact safe.
func (s *Session) checkWebSocket(recordCtx context.Context, guard *egress.Guard, rawURL string) {
	if s.proxy != nil {
		return
	}

	parsed, err := neturl.Parse(rawURL)
	if err != nil || parsed.Hostname() == "" {
		return
	}

	host := parsed.Hostname()

	if literal, litErr := egress.ParseURLHost(host); litErr == nil && literal != nil {
		s.deny(guard.CheckAddr(recordCtx, host, literal))

		return
	}

	lookupCtx, cancel := context.WithTimeout(recordCtx, webSocketCheckTimeout)
	defer cancel()

	// A name that does not resolve here is left alone: Chrome resolves with
	// the same system resolver and cannot connect to it either.
	s.deny(guard.CheckHost(lookupCtx, host))
}

// checkRemote judges one remote address Chrome reported for a response and
// poisons the session on the first refusal. The egress proxy's own address
// is not judged: what went through it was checked by the guard already.
func (s *Session) checkRemote(recordCtx context.Context, guard *egress.Guard, rawURL, remote string, port int64) {
	ip := net.ParseIP(strings.TrimSuffix(strings.TrimPrefix(remote, "["), "]"))
	if ip == nil {
		return // served from cache or a service worker: no connection was made
	}

	if s.proxy.isProxyAddr(ip, port) {
		return
	}

	host := rawURL
	if parsed, err := neturl.Parse(rawURL); err == nil && parsed.Hostname() != "" {
		host = parsed.Hostname()
	}

	s.deny(guard.CheckAddr(recordCtx, host, ip))
}

// deny poisons the session when err is an egress refusal.
func (s *Session) deny(err error) {
	var denied *egress.DeniedError
	if errors.As(err, &denied) {
		s.egressDenied.CompareAndSwap(nil, denied)
	}
}

// deniedByEgress returns the refusal watchEgress recorded, if any.
func (s *Session) deniedByEgress() error {
	if denied := s.egressDenied.Load(); denied != nil {
		return denied
	}

	if s.popupRefused.Load() {
		return errPopupRefused
	}

	return nil
}

// Every selector action queries with chromedp.ByQuery: a CSS selector
// through querySelector, elements only. chromedp's default, BySearch, also
// matches the selector as PLAIN TEXT, so "h1" on a page whose inline <style>
// says "h1 { ... }" resolved to that text node, and page.text("h1") failed
// with "encountered an undefined value" (a text node has no innerText).

// WaitVisible waits for a selector to become visible. A prefixed selector
// (text=, label=, name=, auto=, aria/, xpath/, pierce/, text/) or a list of
// fallbacks polls its resolver until exactly one visible
// element matches or ctx ends.
func (s *Session) WaitVisible(ctx context.Context, sel string) error {
	if needsResolver(sel) {
		return s.waitResolved(ctx, sel)
	}

	_, value := parseSelector(sel)

	return s.run(ctx, chromedp.WaitVisible(value, chromedp.ByQuery))
}

// Click clicks the node sel designates, scrolling it into view first
// (chromedp.Click's own default).
func (s *Session) Click(ctx context.Context, sel string) error {
	return s.withTarget(ctx, sel, func(tgt target) error {
		return s.run(ctx, chromedp.Click(tgt.sel, tgt.opt))
	})
}

// Fill clears the field and SENDS KEYS into it.
//
// Never SetValue: writing `.value` directly bypasses the input events a
// controlled React/Vue input listens for, so a login form would submit fields
// its own framework still believes are empty.
func (s *Session) Fill(ctx context.Context, sel, text string) error {
	return s.withTarget(ctx, sel, func(tgt target) error {
		return s.run(ctx, chromedp.Clear(tgt.sel, tgt.opt), chromedp.SendKeys(tgt.sel, text, tgt.opt))
	})
}

// Press sends one key to the element — "Enter" to submit a form, "Tab" to move
// on. Key names are the familiar DOM ones; anything else is sent verbatim, so
// a single character works too.
func (s *Session) Press(ctx context.Context, sel, key string) error {
	return s.withTarget(ctx, sel, func(tgt target) error {
		return s.run(ctx, chromedp.SendKeys(tgt.sel, keySequence(key), tgt.opt))
	})
}

// keySequence maps the handful of named keys a form flow needs onto the
// literal runes chromedp's keyboard encoder understands. An unrecognized name
// is passed through untouched, which is what makes `press(sel, "a")` work.
func keySequence(key string) string {
	switch strings.ToLower(key) {
	case "enter", "return":
		return kb.Enter
	case "tab":
		return kb.Tab
	case "escape", "esc":
		return kb.Escape
	case "backspace":
		return kb.Backspace
	case "delete":
		return kb.Delete
	case "arrowdown", "down":
		return kb.ArrowDown
	case "arrowup", "up":
		return kb.ArrowUp
	case "arrowleft", "left":
		return kb.ArrowLeft
	case "arrowright", "right":
		return kb.ArrowRight
	default:
		return key
	}
}

// Text returns the visible text of the first node matching sel, capped at
// MaxPayloadBytes.
func (s *Session) Text(ctx context.Context, sel string) (string, error) {
	var text string

	err := s.withTarget(ctx, sel, func(tgt target) error {
		return s.run(ctx, chromedp.Text(tgt.sel, &text, tgt.opt))
	})
	if err != nil {
		return "", err
	}

	return capPayload(text), nil
}

// Evaluate runs expr INSIDE the page (real DOM, page origin) and returns its
// JSON-serialisable value. A returned Promise is awaited by chromedp, bounded
// by ctx like every other action. The result is capped at MaxPayloadBytes.
func (s *Session) Evaluate(ctx context.Context, expr string) (any, error) {
	var raw any

	// AwaitPromise so `page.evaluate("fetch(...).then(r => r.status)")` works
	// the way a reader expects; a non-promise value is unaffected.
	if err := s.run(ctx, chromedp.Evaluate(expr, &raw, awaitPromise)); err != nil {
		return nil, err
	}

	if str, ok := raw.(string); ok {
		return capPayload(str), nil
	}

	return raw, nil
}

// URL reports the current top-frame URL — how a script asserts it landed on
// /dashboard rather than back on /login.
func (s *Session) URL(ctx context.Context) (string, error) {
	var location string

	if err := s.run(ctx, chromedp.Location(&location)); err != nil {
		return "", err
	}

	return location, nil
}

// Cookies returns the cookies of the page's browsing context, so a script can
// hand a browser-established session to a plain http.* call.
func (s *Session) Cookies(ctx context.Context) ([]Cookie, error) {
	var cookies []Cookie

	err := s.run(ctx, chromedp.ActionFunc(func(actionCtx context.Context) error {
		raw, err := network.GetCookies().Do(actionCtx)
		if err != nil {
			return err
		}

		cookies = make([]Cookie, 0, len(raw))
		for _, cookie := range raw {
			cookies = append(cookies, Cookie{
				Name:     cookie.Name,
				Value:    cookie.Value,
				Domain:   cookie.Domain,
				Path:     cookie.Path,
				Secure:   cookie.Secure,
				HTTPOnly: cookie.HTTPOnly,
				Expires:  cookie.Expires,
			})
		}

		return nil
	}))
	if err != nil {
		return nil, err
	}

	return cookies, nil
}

// Capture is an encoded image and the format it is encoded in.
//
// The pair is the point (spec 2026-09-13-01): the format used to be implied by
// a constant nobody re-read, which is how a JPEG ended up in a field named
// PNG. Carrying it as a value means the attachment upload can declare the
// truth and the store's sniff can agree with it.
type Capture struct {
	// Image is the encoded image bytes.
	Image []byte
	// Format is the encoding Image is in.
	Format checkerdef.ImageFormat
}

// Empty reports whether the capture holds no bytes.
func (c Capture) Empty() bool { return len(c.Image) == 0 }

// cdpScreenshotFormat maps a checkerdef format onto the CDP enum. Unknown
// formats fall back to PNG: an unrecognized value must not silently become the
// encoder's own default, because that default is what this spec exists to fix.
func cdpScreenshotFormat(format checkerdef.ImageFormat) page.CaptureScreenshotFormat {
	switch format {
	case checkerdef.ImageFormatJPEG:
		return page.CaptureScreenshotFormatJpeg
	case checkerdef.ImageFormatWebP:
		return page.CaptureScreenshotFormatWebp
	case checkerdef.ImageFormatPNG:
		return page.CaptureScreenshotFormatPng
	default:
		return page.CaptureScreenshotFormatPng
	}
}

// viewportParams is the device-metrics override every session opens with:
// ViewportWidth x ViewportHeight CSS pixels, scale factor 1, not mobile. A
// function rather than an inline literal so a test can assert on exactly what
// openSession sends.
func viewportParams() *emulation.SetDeviceMetricsOverrideParams {
	return emulation.SetDeviceMetricsOverride(ViewportWidth, ViewportHeight, 1, false)
}

// screenshotParams is the ONE capture request this process sends: the current
// viewport only, in ScreenshotFormat at screenshotQuality, from the surface so
// an offscreen tab still renders.
//
// Viewport-only on purpose (spec 2026-09-27-01). A full-page capture
// (captureBeyondViewport) makes the renderer rasterize the whole document
// height; on a ~10k px page that sometimes never finished inside
// screenshotTimeout, and the hung captures pushed the browser sidecar past its
// memory limit. The viewport is also what Playwright and Puppeteer capture by
// default for page.screenshot().
func screenshotParams() *page.CaptureScreenshotParams {
	return page.CaptureScreenshot().
		WithFromSurface(true).
		WithFormat(cdpScreenshotFormat(ScreenshotFormat)).
		WithQuality(screenshotQuality)
}

// Screenshot captures the current viewport of the tab (ViewportWidth x
// ViewportHeight, set when the session opened) in ScreenshotFormat,
// time-boxed by the same screenshotTimeout the browser check's capture uses.
//
// It drives page.CaptureScreenshot directly rather than going through
// chromedp.Screenshot/FullScreenshot, which is NOT a style preference: those
// pick PNG or JPEG from their quality argument, so WebP is unreachable through
// them. See screenshotParams for the request itself.
//
// This is the ONE capture call in the process: the browser check and the JS
// runtime's page.screenshot() both land here, so the format and the framing
// cannot drift between them.
func (s *Session) Screenshot(ctx context.Context) (Capture, error) {
	shotCtx, cancel := context.WithTimeout(ctx, screenshotTimeout)
	defer cancel()

	var buf []byte

	action := chromedp.ActionFunc(func(actionCtx context.Context) error {
		data, err := screenshotParams().Do(actionCtx)
		if err != nil {
			return err
		}

		buf = data

		return nil
	})

	if err := s.run(shotCtx, action); err != nil {
		return Capture{}, err
	}

	return Capture{Image: buf, Format: ScreenshotFormat}, nil
}

// Close disposes the isolated context and its tab and returns the concurrency
// slot. Idempotent: the JS runtime calls it from a defer AND lets a script
// call page.close() explicitly.
func (s *Session) Close() {
	s.mu.Lock()

	if s.closed {
		s.mu.Unlock()

		return
	}

	s.closed = true
	s.mu.Unlock()

	// Innermost first: the browser context, then the allocator.
	for _, cancel := range s.cancels {
		cancel()
	}

	if s.release != nil {
		s.release()
	}
}

// awaitPromise makes chromedp wait for a returned Promise to settle before
// reading the value. It is bounded by the same context every other action runs
// on, so a promise that never settles ends with the caller's deadline.
func awaitPromise(p *cdpruntime.EvaluateParams) *cdpruntime.EvaluateParams {
	return p.WithAwaitPromise(true)
}

// capPayload truncates a page read to the shared payload cap. Truncation
// rather than refusal keeps a script that greps a huge page working; the cap
// exists to bound memory, not to police the target.
func capPayload(value string) string {
	if len(value) <= MaxPayloadBytes {
		return value
	}

	return value[:MaxPayloadBytes]
}

// disableWebRTCScript removes WebRTC from a document before any of its own
// scripts runs (spec 2026-11-20-01). WebRTC does not go through the egress
// proxy (its ICE checks are UDP, sent straight to whatever IP literal the
// page names), so under an enforcing policy a page must not be able to build
// a peer connection at all. A monitoring browser has no use for one.
//
// Page.addScriptToEvaluateOnNewDocument runs it in every frame of the page:
// a srcdoc iframe, the initial about:blank document of an iframe created by
// script and a cross-site iframe all get it (TestBrowserWebRTCToAPrivate…
// checks each). RTCPeerConnection is not exposed to workers. The properties
// are redefined as non-configurable undefined so a page cannot put them back.
//
// It also makes window.open return null (spec 2026-11-22-03): a popup is a
// separate target the script does not reach, and the opener of a
// window.open popup holds its window synchronously, before the popup can be
// closed. A popup opened any other way (a target=_blank link, a form) has no
// such handle and is closed by onTargetCreated.
const disableWebRTCScript = `(() => {
  for (const name of ["RTCPeerConnection", "webkitRTCPeerConnection", "RTCDataChannel"]) {
    try { delete window[name]; } catch (e) {}
    try {
      Object.defineProperty(window, name, { value: undefined, writable: false, configurable: false });
    } catch (e) {}
  }
  try {
    Object.defineProperty(window, "open", { value: () => null, writable: false, configurable: false });
  } catch (e) {}
})();`

// disableWebRTC installs disableWebRTCScript on every new document of the
// session's page.
func (s *Session) disableWebRTC() chromedp.Action {
	return chromedp.ActionFunc(func(ctx context.Context) error {
		id, err := page.AddScriptToEvaluateOnNewDocument(disableWebRTCScript).Do(ctx)
		s.webRTCScript = id

		return err
	})
}
