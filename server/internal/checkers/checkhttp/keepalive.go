package checkhttp

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"sync"
	"time"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/egress"
)

// metricConnectionReused is 1 when a `reuseConnections` probe rode a
// connection an earlier probe opened, 0 when it opened one. Written only on
// checks that reuse connections (issue 1291).
const metricConnectionReused = "connection_reused"

// maxKeepAliveDrain is how much of an unread body a reusing probe reads after
// the verdict so the connection can go back to the pool. A longer body closes
// the connection instead: the next probe dials fresh, which is correct, only
// slower.
const maxKeepAliveDrain = 256 << 10

// keepAliveProbe is one probe's use of its check's pooled transport.
type keepAliveProbe struct {
	pool *checkerdef.KeepAlive

	mu sync.Mutex
	// firstConn: the connection of the FIRST request (the check's own URL).
	// Redirect hops always close theirs, so it is the one left in the pool.
	firstConnSeen   bool
	firstConnReused bool
	firstConnAddr   string
	// dialedAddr: the first successful dial, for HTTP/3 where GotConn does
	// not fire.
	dialedAddr string
	// connectedBeforeFirstByte: a dial completed before the first response
	// byte, so the HTTP/3 probe did not reuse a connection.
	connectedBeforeFirstByte bool
	gotFirstByte             bool
}

// startKeepAlive returns the pooled transport the probe runs on, or nil when
// the probe opens a fresh connection as usual: reuse is off, the method is not
// GET/HEAD, or the execution cannot reuse (no check UID, tunnel, socket).
func startKeepAlive(
	ctx context.Context, cfg *HTTPConfig, method string, skipTLSVerify bool, httpVersion checkerdef.HTTPVersion,
) *keepAliveProbe {
	if !cfg.ReuseConnections || cfg.UnixSocket != "" ||
		(method != http.MethodGet && method != http.MethodHead) {
		return nil
	}

	pool, ok := checkerdef.KeepAliveFor(ctx, skipTLSVerify, httpVersion)
	if !ok {
		return nil
	}

	return &keepAliveProbe{pool: pool}
}

// revalidate re-resolves the target before a probe that may ride a pooled
// connection. When the lookup fails, or the connection's address is no longer
// in the answer, the pool is thrown away so the probe dials fresh: a broken
// DNS record or a failover shows on this probe, with the usual error and
// classification, not when the connection eventually dies. The lookup is
// recorded as the probe's DNS phase.
func (k *keepAliveProbe) revalidate(
	ctx context.Context, req *http.Request, timer *phaseTimer, skipTLSVerify bool, httpVersion checkerdef.HTTPVersion,
) {
	if !k.pool.Existing {
		return
	}

	host := req.URL.Hostname()
	remote := k.pool.RemoteIP()

	if net.ParseIP(host) != nil || remote == "" || k.pool.Proxied(req) {
		return
	}

	start := time.Now()
	ips, err := lookupTarget(ctx, host)

	if timer != nil {
		timer.preResolved(start, time.Now())
	}

	if err == nil && containsIP(ips, remote) {
		return
	}

	k.pool.Discard()

	if fresh, ok := checkerdef.KeepAliveFor(ctx, skipTLSVerify, httpVersion); ok {
		k.pool = fresh
	}
}

func lookupTarget(ctx context.Context, host string) ([]net.IP, error) {
	if guard := egress.FromContext(ctx); guard.Enforcing() {
		return guard.Resolve(ctx, host) //nolint:wrapcheck // only success matters here
	}

	addrs, err := checkerdef.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, err //nolint:wrapcheck // only success matters here
	}

	ips := make([]net.IP, 0, len(addrs))
	for i := range addrs {
		ips = append(ips, addrs[i].IP)
	}

	return ips, nil
}

func containsIP(ips []net.IP, want string) bool {
	for _, ip := range ips {
		if ip.String() == want {
			return true
		}
	}

	return false
}

func (k *keepAliveProbe) clientTrace() *httptrace.ClientTrace {
	return &httptrace.ClientTrace{
		GotConn: func(info httptrace.GotConnInfo) {
			k.mu.Lock()
			defer k.mu.Unlock()

			if k.firstConnSeen || info.Conn == nil {
				return
			}

			k.firstConnSeen = true
			k.firstConnReused = info.Reused
			k.firstConnAddr = checkerdef.IPOfAddr(info.Conn.RemoteAddr().String())
		},
		ConnectDone: func(_, addr string, err error) {
			k.mu.Lock()
			defer k.mu.Unlock()

			if err != nil {
				return
			}

			if k.dialedAddr == "" {
				k.dialedAddr = checkerdef.IPOfAddr(addr)
			}

			if !k.gotFirstByte {
				k.connectedBeforeFirstByte = true
			}
		},
		GotFirstResponseByte: func() {
			k.mu.Lock()
			defer k.mu.Unlock()

			k.gotFirstByte = true
		},
	}
}

// reused reports whether the probe rode a connection an earlier probe opened.
func (k *keepAliveProbe) reused() bool {
	k.mu.Lock()
	defer k.mu.Unlock()

	// A fresh pool transport has no connection to reuse, whatever the trace
	// says: quic-go's HTTP/3 transport reports a first dial as reused when the
	// handshake completes before the request looks at it (a fast loopback).
	if k.firstConnSeen {
		return k.pool.Existing && k.firstConnReused
	}

	// HTTP/3: no GotConn, so judge by whether a dial preceded the response.
	return k.pool.Existing && k.gotFirstByte && !k.connectedBeforeFirstByte
}

// finish records what the next probe needs and throws the pool away after a
// probe that did not end cleanly (error, timeout, failed assertion): the next
// probe then starts from a fresh connection, and nothing a failed probe left
// behind (a stranded HTTP/2 stream, a half-read response) can reach it.
func (k *keepAliveProbe) finish(result *checkerdef.Result) {
	if result == nil || (result.Status != checkerdef.StatusUp && result.Status != checkerdef.StatusWarning) {
		k.pool.Discard()

		return
	}

	k.mu.Lock()
	addr := k.firstConnAddr
	if addr == "" {
		addr = k.dialedAddr
	}
	k.mu.Unlock()

	if addr != "" {
		k.pool.SetRemoteIP(addr)
	}

	if result.Metrics == nil {
		result.Metrics = make(map[string]any, 1)
	}

	reused := 0.0
	if k.reused() {
		reused = 1
	}

	result.Metrics[metricConnectionReused] = reused
}

// drain reads what is left of a body (up to maxKeepAliveDrain) so the
// connection can be reused.
func drain(body io.Reader) {
	_, _ = io.Copy(io.Discard, io.LimitReader(body, maxKeepAliveDrain))
}
