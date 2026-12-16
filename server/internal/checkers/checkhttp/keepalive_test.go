package checkhttp

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/quic-go/quic-go"
	"github.com/quic-go/quic-go/http3"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
)

// countingServer is an httptest server that counts the TCP connections it
// accepted, so a test can tell a reused connection from a fresh one without
// trusting the checker's own metric.
func countingServer(t *testing.T, handler http.HandlerFunc, tls bool) (*httptest.Server, *atomic.Int32) {
	t.Helper()

	var conns atomic.Int32

	server := httptest.NewUnstartedServer(handler)
	server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			conns.Add(1)
		}
	}

	if tls {
		server.EnableHTTP2 = true
		server.StartTLS()
	} else {
		server.Start()
	}

	t.Cleanup(server.Close)

	return server, &conns
}

// keepAliveCtx is the context the worker builds: one check UID per test, so
// parallel tests never share a pool.
func keepAliveCtx() context.Context {
	return checkerdef.WithCheckUID(context.Background(), uuid.NewString())
}

func runHTTP(ctx context.Context, t *testing.T, cfg *HTTPConfig) *checkerdef.Result {
	t.Helper()

	result, err := (&HTTPChecker{}).Execute(ctx, cfg)
	require.NoError(t, err)
	require.NotNil(t, result)

	return result
}

func TestReuseConnectionsKeepsTheConnection(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	server, conns := countingServer(t, okServerHandler, false)
	ctx := keepAliveCtx()
	cfg := &HTTPConfig{URL: server.URL, ReuseConnections: true}

	first := runHTTP(ctx, t, cfg)
	r.Equal(checkerdef.StatusUp, first.Status)
	r.InDelta(0.0, metricFloat(t, first, metricConnectionReused), 0)
	r.Contains(first.Metrics, metricConnectTime)

	second := runHTTP(ctx, t, cfg)
	r.Equal(checkerdef.StatusUp, second.Status)
	r.InDelta(1.0, metricFloat(t, second, metricConnectionReused), 0)
	r.NotContains(second.Metrics, metricConnectTime, "no connect on a reused connection")
	r.Contains(second.Metrics, metricTTFBTime)
	r.Equal(int32(1), conns.Load())
}

func TestReuseConnectionsOffOpensAConnectionPerProbe(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	server, conns := countingServer(t, okServerHandler, false)
	ctx := keepAliveCtx()
	cfg := &HTTPConfig{URL: server.URL}

	runHTTP(ctx, t, cfg)
	second := runHTTP(ctx, t, cfg)

	r.NotContains(second.Metrics, metricConnectionReused)
	r.Contains(second.Metrics, metricConnectTime)
	r.Equal(int32(2), conns.Load())
}

func TestReuseConnectionsNeedsACheckUID(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	server, conns := countingServer(t, okServerHandler, false)
	cfg := &HTTPConfig{URL: server.URL, ReuseConnections: true}

	runHTTP(context.Background(), t, cfg)
	second := runHTTP(context.Background(), t, cfg)

	r.NotContains(second.Metrics, metricConnectionReused)
	r.Equal(int32(2), conns.Load())
}

func TestReuseConnectionsSkipsPost(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	server, conns := countingServer(t, okServerHandler, false)
	ctx := keepAliveCtx()
	cfg := &HTTPConfig{URL: server.URL, Method: http.MethodPost, ReuseConnections: true}

	runHTTP(ctx, t, cfg)
	runHTTP(ctx, t, cfg)

	r.Equal(int32(2), conns.Load())
}

func TestReuseConnectionsDiscardsAfterAFailedProbe(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	var failing atomic.Bool

	server, conns := countingServer(t, func(w http.ResponseWriter, _ *http.Request) {
		if failing.Load() {
			w.WriteHeader(http.StatusInternalServerError)

			return
		}

		_, _ = w.Write([]byte("ok"))
	}, false)

	ctx := keepAliveCtx()
	cfg := &HTTPConfig{URL: server.URL, ReuseConnections: true}

	runHTTP(ctx, t, cfg)

	failing.Store(true)
	down := runHTTP(ctx, t, cfg)
	r.Equal(checkerdef.StatusDown, down.Status)
	r.NotContains(down.Metrics, metricConnectionReused)
	r.Equal(int32(1), conns.Load(), "the failing probe itself still rode the pooled connection")

	failing.Store(false)
	after := runHTTP(ctx, t, cfg)
	r.Equal(checkerdef.StatusUp, after.Status)
	r.InDelta(0.0, metricFloat(t, after, metricConnectionReused), 0)
	r.Equal(int32(2), conns.Load(), "a failed probe throws the pool away")
}

func TestReuseConnectionsRedialsWhenTheAddressMoved(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	server, conns := countingServer(t, okServerHandler, false)
	ctx := keepAliveCtx()
	// A host name, so the probe re-resolves before riding the connection.
	cfg := &HTTPConfig{URL: "http://" + localhostURL(t, server.URL), ReuseConnections: true}

	runHTTP(ctx, t, cfg)

	// Positive control: same answer, the connection is reused and the lookup
	// is reported as the DNS phase.
	reused := runHTTP(ctx, t, cfg)
	r.InDelta(1.0, metricFloat(t, reused, metricConnectionReused), 0)
	r.Contains(reused.Metrics, metricDNSTime)
	r.Equal(int32(1), conns.Load())

	// The pooled connection now claims an address the name no longer
	// resolves to: the probe must drop it and dial fresh.
	pool, ok := checkerdef.KeepAliveFor(ctx, false, checkerdef.HTTPVersion11)
	r.True(ok)
	pool.SetRemoteIP("192.0.2.1")

	moved := runHTTP(ctx, t, cfg)
	// "localhost" may resolve to ::1 first while the server listens on
	// 127.0.0.1 only: the fresh dial then gets through on its fallback family,
	// which reports a warning rather than up.
	r.Contains([]checkerdef.Status{checkerdef.StatusUp, checkerdef.StatusWarning}, moved.Status)
	r.InDelta(0.0, metricFloat(t, moved, metricConnectionReused), 0)
	r.Contains(moved.Metrics, metricConnectTime)
	r.Equal(int32(2), conns.Load())
}

func TestReuseConnectionsHTTP2(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	server, conns := countingServer(t, okServerHandler, true)
	ctx := keepAliveCtx()
	verify := false
	cfg := &HTTPConfig{URL: server.URL, ReuseConnections: true, HTTPVersion: "2", VerifySsl: &verify}

	first := runHTTP(ctx, t, cfg)
	r.Equal(checkerdef.StatusUp, first.Status, first.Output)
	r.Contains(first.Metrics, metricTLSTime)

	second := runHTTP(ctx, t, cfg)
	r.Equal(checkerdef.StatusUp, second.Status, second.Output)
	r.InDelta(1.0, metricFloat(t, second, metricConnectionReused), 0)
	r.NotContains(second.Metrics, metricTLSTime, "no handshake on a reused connection")
	r.Equal(int32(1), conns.Load())
}

func TestReuseConnectionsHTTP2DiscardsAfterTimeout(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	var stall atomic.Bool

	release := make(chan struct{})
	t.Cleanup(func() { close(release) })

	server, conns := countingServer(t, func(w http.ResponseWriter, req *http.Request) {
		if stall.Load() {
			select {
			case <-release:
			case <-req.Context().Done():
			}

			return
		}

		_, _ = w.Write([]byte("ok"))
	}, true)

	ctx := keepAliveCtx()
	verify := false
	cfg := &HTTPConfig{URL: server.URL, ReuseConnections: true, HTTPVersion: "2", VerifySsl: &verify}

	runHTTP(ctx, t, cfg)

	// A probe that times out leaves a stranded stream on its connection
	// (spec 2026-09-28-04): the pool must not hand that connection out again.
	stall.Store(true)

	timeoutCtx, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
	timedOut := runHTTP(timeoutCtx, t, cfg)

	cancel()
	r.Equal(checkerdef.StatusTimeout, timedOut.Status)

	stall.Store(false)
	after := runHTTP(ctx, t, cfg)
	r.Equal(checkerdef.StatusUp, after.Status, after.Output)
	r.InDelta(0.0, metricFloat(t, after, metricConnectionReused), 0)
	r.Equal(int32(2), conns.Load())
}

func TestReuseConnectionsHTTP3(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	certSource := httptest.NewTLSServer(http.NotFoundHandler())
	tlsConfig := certSource.TLS.Clone()
	certSource.Close()

	udpConn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	r.NoError(err)

	var conns atomic.Int32

	h3Server := &http3.Server{
		Handler:   http.HandlerFunc(okServerHandler),
		TLSConfig: http3.ConfigureTLSConfig(tlsConfig),
		ConnContext: func(ctx context.Context, _ *quic.Conn) context.Context {
			conns.Add(1)

			return ctx
		},
	}

	go func() { _ = h3Server.Serve(udpConn) }()

	t.Cleanup(func() {
		_ = h3Server.Close()
		_ = udpConn.Close()
	})

	ctx := keepAliveCtx()
	cfg := httpVersionCheck("https://"+udpConn.LocalAddr().String()+"/", checkerdef.HTTPVersion3)
	cfg.ReuseConnections = true

	first := runHTTP(ctx, t, cfg)
	r.Equal(checkerdef.StatusUp, first.Status, first.Output)
	r.InDelta(0.0, metricFloat(t, first, metricConnectionReused), 0)

	second := runHTTP(ctx, t, cfg)
	r.Equal(checkerdef.StatusUp, second.Status, second.Output)
	r.InDelta(1.0, metricFloat(t, second, metricConnectionReused), 0)
	r.Equal(int32(1), conns.Load())
}

// TestKeepAliveReusedNeedsAnExistingPool covers quic-go reporting a first HTTP/3
// dial as reused when its handshake finishes before the request checks it.
func TestKeepAliveReusedNeedsAnExistingPool(t *testing.T) {
	t.Parallel()

	fresh := &keepAliveProbe{pool: &checkerdef.KeepAlive{}, firstConnSeen: true, firstConnReused: true}
	require.False(t, fresh.reused())

	existing := &keepAliveProbe{pool: &checkerdef.KeepAlive{Existing: true}, firstConnSeen: true, firstConnReused: true}
	require.True(t, existing.reused())

	dialed := &keepAliveProbe{pool: &checkerdef.KeepAlive{Existing: true}, firstConnSeen: true}
	require.False(t, dialed.reused())
}
