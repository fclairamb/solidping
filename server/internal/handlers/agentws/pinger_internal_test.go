package agentws

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/require"
)

// gatedConn is a server-side socket whose writes can be held: while the gate
// is shut, Write blocks (as on a peer that stopped draining, or a writer
// descheduled under load) until the gate opens or the socket closes.
type gatedConn struct {
	net.Conn
	gate *writeGate
}

func (c *gatedConn) Write(p []byte) (int, error) {
	if err := c.gate.wait(); err != nil {
		return 0, err
	}

	return c.Conn.Write(p)
}

func (c *gatedConn) Close() error {
	c.gate.closeOnce.Do(func() { close(c.gate.closed) })

	return c.Conn.Close()
}

type writeGate struct {
	mu        sync.Mutex
	open      chan struct{} // closed while writes may proceed
	closed    chan struct{}
	closeOnce sync.Once
}

func newWriteGate() *writeGate {
	open := make(chan struct{})
	close(open)

	return &writeGate{open: open, closed: make(chan struct{})}
}

func (g *writeGate) shut() {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.open = make(chan struct{})
}

func (g *writeGate) release() {
	g.mu.Lock()
	defer g.mu.Unlock()

	close(g.open)
}

func (g *writeGate) wait() error {
	g.mu.Lock()
	open := g.open
	g.mu.Unlock()

	select {
	case <-open:
		return nil
	case <-g.closed:
		return net.ErrClosed
	}
}

type gatedListener struct {
	net.Listener
	gate *writeGate
}

func (l *gatedListener) Accept() (net.Conn, error) {
	conn, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}

	return &gatedConn{Conn: conn, gate: l.gate}, nil
}

// TestSlowPingWriteIsAnUnansweredProbeNotAClosedSocket: a ping frame that
// takes longer than interval/2 to write is one unanswered probe, never a torn
// down socket. runPinger used to give the whole Ping (write included)
// interval/2, and coder/websocket hard-closes the connection when a write's
// context ends mid-write: under load the silent-agent test saw EOF instead
// of the 1001 close frame, and in production a slow write lost the
// connection without a close reason.
func TestSlowPingWriteIsAnUnansweredProbeNotAClosedSocket(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	const interval = 100 * time.Millisecond

	gate := newWriteGate()
	probes := make(chan probeResult)
	serverDone := make(chan struct{})

	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		defer close(serverDone)

		conn, err := websocket.Accept(w, req, nil)
		if err != nil {
			return
		}

		// The pinger needs the server's reader running: pongs are read there.
		readCtx := conn.CloseRead(req.Context())
		runPinger(readCtx, conn, newLiveness(), pingerSchedule{interval: interval}, nil, probes)
	}))
	srv.Listener = &gatedListener{Listener: srv.Listener, gate: gate}
	srv.Start()
	t.Cleanup(srv.Close)

	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()

	client, resp, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	r.NoError(err)

	if resp.Body != nil {
		_ = resp.Body.Close()
	}

	defer func() { _ = client.CloseNow() }()

	// The client answers pings from inside Read.
	clientCtx := client.CloseRead(ctx)

	next := func() probeResult {
		select {
		case p := <-probes:
			return p
		case <-serverDone:
			r.FailNow("the server tore the connection down")

			return probeResult{}
		case <-ctx.Done():
			r.FailNow("no probe outcome")

			return probeResult{}
		}
	}

	// awaitAnswered skips unanswered probes (a loaded scheduler can delay a
	// pong past interval/2) until one is answered.
	awaitAnswered := func(why string) {
		for {
			probe := next()
			if probe.err == nil {
				return
			}

			r.ErrorIs(probe.err, errPongTimeout, why)
		}
	}

	awaitAnswered("a healthy connection only ever misses a pong")

	// Hold every server write for several intervals: the pings are stuck in
	// their write far past interval/2.
	gate.shut()

	stallEnds := time.Now().Add(4 * interval)
	sawUnanswered := false

	for time.Now().Before(stallEnds) || !sawUnanswered {
		probe := next()
		if probe.err == nil {
			continue // a ping already written before the gate shut
		}

		r.ErrorIs(probe.err, errPongTimeout, "a stuck probe is unanswered, nothing more")

		sawUnanswered = true
	}

	gate.release()

	// The connection survived: the delayed pings go out, are answered, and
	// probing carries on.
	awaitAnswered("only unanswered probes while the writes were held")

	select {
	case <-clientCtx.Done():
		r.FailNow("the client lost the connection")
	default:
	}

	r.NoError(client.Close(websocket.StatusNormalClosure, ""))

	select {
	case <-serverDone:
	case <-ctx.Done():
		r.FailNow("the pinger did not stop with the connection")
	}
}

// TestAwaitPongReturnsOnContextEnd covers the cancellation branch.
func TestAwaitPongReturnsOnContextEnd(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err := awaitPong(ctx, make(chan error), time.Minute)
	require.ErrorIs(t, err, context.Canceled)
}
