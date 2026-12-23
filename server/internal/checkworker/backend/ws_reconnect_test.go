package backend_test

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/checkworker/backend"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
)

// fakeAgentServer is a controllable stand-in for the agentws handler: it speaks
// just enough of the protocol to enroll/reconnect a WSBackend, then hands each
// post-handshake connection to a per-connection hook so a test can orchestrate
// drops, silence (half-open), and hint injection precisely.
type fakeAgentServer struct {
	server *httptest.Server
	region string
	// noWorkerTasks is the identity hello's flag (a system agent).
	noWorkerTasks bool
	// signalsTasks is the identity hellos' signalsTasks flag.
	signalsTasks bool
	// acceptsDescription makes the identity hellos announce the describe frame,
	// and reportsOnce with it, as every server that knows it does.
	acceptsDescription bool
	// legacySealing makes the hellos omit sealingKinds (a server predating
	// hybrid keys, issue #1177 part C).
	legacySealing bool
	// sealingFingerprints are the agent's sealing keys announced on the
	// identity hellos (nil: a server predating rotations, issue #1177 part B).
	sealingFingerprints *agents.SealingFingerprints
	// parameters makes the identity hellos list the maxIdleSeconds
	// parameter (false: a server predating set-parameter).
	parameters bool
	// maxIdleSeconds is the stored idle window the hellos announce, updated
	// by set-parameter frames. Guarded by mu.
	maxIdleSeconds int

	mu sync.Mutex
	// setParameters is the value of each set-parameter frame, in order.
	setParameters []string
	// agentPings counts the pings the agent sent.
	agentPings int
	conns      int
	claims     int
	onConn     func(idx int, conn *websocket.Conn)
	// bootIDs is the boot ID of each handshake, in order: the enroll frame's
	// or the reconnect header's (spec 2026-11-14-03).
	bootIDs []string
	// enrolledKeys is the sealing key of each enroll frame.
	enrolledKeys []string
}

// sealingKinds is what the fake's hellos announce.
func (f *fakeAgentServer) sealingKinds() []string {
	if f.legacySealing {
		return nil
	}

	return []string{"x25519", agents.SealingKindHybrid}
}

func (f *fakeAgentServer) seenEnrolledKeys() []string {
	f.mu.Lock()
	defer f.mu.Unlock()

	return append([]string(nil), f.enrolledKeys...)
}

func (f *fakeAgentServer) recordBootID(bootID string) {
	f.mu.Lock()
	f.bootIDs = append(f.bootIDs, bootID)
	f.mu.Unlock()
}

func (f *fakeAgentServer) seenBootIDs() []string {
	f.mu.Lock()
	defer f.mu.Unlock()

	return append([]string(nil), f.bootIDs...)
}

func newFakeAgentServer(t *testing.T, region string) *fakeAgentServer {
	t.Helper()

	fake := &fakeAgentServer{region: region}
	fake.server = httptest.NewServer(http.HandlerFunc(fake.serve))
	t.Cleanup(fake.server.Close)

	return fake
}

// handle installs the per-connection hook (guarded so the race detector sees a
// clean happens-before with the reads in serve).
func (f *fakeAgentServer) handle(fn func(idx int, conn *websocket.Conn)) {
	f.mu.Lock()
	f.onConn = fn
	f.mu.Unlock()
}

func (f *fakeAgentServer) agentPingCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.agentPings
}

// seenSetParameters is the value of every set-parameter frame received.
func (f *fakeAgentServer) seenSetParameters() []string {
	f.mu.Lock()
	defer f.mu.Unlock()

	return append([]string(nil), f.setParameters...)
}

func (f *fakeAgentServer) claimCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.claims
}

func (f *fakeAgentServer) serve(writer http.ResponseWriter, req *http.Request) {
	conn, err := websocket.Accept(writer, req, &websocket.AcceptOptions{
		CompressionMode: websocket.CompressionDisabled,
		OnPingReceived: func(context.Context, []byte) bool {
			f.mu.Lock()
			f.agentPings++
			f.mu.Unlock()

			return true
		},
	})
	if err != nil {
		return
	}

	conn.SetReadLimit(256 * 1024)

	isEnroll := req.Header.Get("Authorization") != ""
	if !isEnroll {
		f.recordBootID(req.Header.Get(agents.HeaderBootID))
	}
	if !f.handshake(req.Context(), conn, isEnroll) {
		return
	}

	f.mu.Lock()
	idx := f.conns
	f.conns++
	onConn := f.onConn
	f.mu.Unlock()

	if onConn != nil {
		onConn(idx, conn)
	}
}

// handshake replays the server side of enrollment (hello → enrolled → identity
// hello) or a signed reconnect (a single hello). Signatures are not checked;
// the client-side behavior under test is the connection lifecycle, not auth.
func (f *fakeAgentServer) handshake(ctx context.Context, conn *websocket.Conn, isEnroll bool) bool {
	now := time.Now().UTC().Format(time.RFC3339)

	if !isEnroll {
		return wsjson.Write(ctx, conn, agents.ServerFrame{
			Type:         agents.MsgTypeHello,
			SealingKinds: f.sealingKinds(),
			AgentUID:     "agent-1", WorkerUID: "worker-1", Region: f.region,
			NoWorkerTasks: f.noWorkerTasks, SealingFingerprints: f.sealingFingerprints,
			Parameters: f.helloParameters(), SignalsTasks: f.signalsTasks,
			AcceptsDescription: f.acceptsDescription, ReportsOnce: f.acceptsDescription,
		}) == nil
	}

	if err := wsjson.Write(ctx, conn, agents.ServerFrame{
		Type:         agents.MsgTypeHello,
		SealingKinds: f.sealingKinds(),
		Protocol:     agents.ProtocolVersion, ServerTime: now,
	}); err != nil {
		return false
	}

	var enroll agents.ClientFrame
	if err := wsjson.Read(ctx, conn, &enroll); err != nil {
		return false
	}

	f.recordBootID(enroll.BootID)
	f.mu.Lock()
	f.enrolledKeys = append(f.enrolledKeys, enroll.X25519PublicKey)
	f.mu.Unlock()

	if err := wsjson.Write(ctx, conn, agents.ServerFrame{
		Type: agents.MsgTypeEnrolled, ID: enroll.ID,
		AgentUID: "agent-1", WorkerUID: "worker-1", Region: f.region, Fingerprint: "fp-1",
	}); err != nil {
		return false
	}

	return wsjson.Write(ctx, conn, agents.ServerFrame{
		Type:         agents.MsgTypeHello,
		SealingKinds: f.sealingKinds(),
		AgentUID:     "agent-1", WorkerUID: "worker-1", Region: f.region,
		NoWorkerTasks: f.noWorkerTasks, SealingFingerprints: f.sealingFingerprints,
		Parameters: f.helloParameters(), SignalsTasks: f.signalsTasks,
		AcceptsDescription: f.acceptsDescription, ReportsOnce: f.acceptsDescription,
	}) == nil
}

// serveReads is the healthy-connection behavior: read frames until the conn
// closes, counting claims and acking whatever arrives. Actively reading also
// lets the websocket library answer the agent's keepalive pings with pongs.
func (f *fakeAgentServer) serveReads(conn *websocket.Conn) {
	for {
		var frame agents.ClientFrame
		if err := wsjson.Read(context.Background(), conn, &frame); err != nil {
			return
		}

		switch frame.Type {
		case agents.MsgTypeClaim:
			f.mu.Lock()
			f.claims++
			f.mu.Unlock()

			_ = wsjson.Write(context.Background(), conn, agents.ServerFrame{Type: agents.MsgTypeJobs, ID: frame.ID})
		case agents.MsgTypeResult:
			_ = wsjson.Write(context.Background(), conn, agents.ServerFrame{Type: agents.MsgTypeAck, ID: frame.ID})
		case agents.MsgTypeSetParameter:
			f.answerSetParameter(conn, &frame)
		default:
		}
	}
}

// newWSBackend builds a WSBackend pointed at the fake server with a fresh agent
// identity.
func newWSBackend(t *testing.T, fake *fakeAgentServer, opts ...backend.Option) *backend.WSBackend {
	t.Helper()

	keys, err := agents.GenerateAgentKeys()
	require.NoError(t, err)

	return backend.NewWSBackend(
		fake.server.URL, "spe_token", "agent",
		&backend.Identity{AgentKeys: *keys}, nil, opts...,
	)
}

// logSink captures slog records for assertions.
type logSink struct {
	mu      sync.Mutex
	entries []logEntry
}

type logEntry struct {
	level slog.Level
	msg   string
	attrs map[string]string
}

type capturingHandler struct {
	sink *logSink
}

func newCapturingHandler() *capturingHandler {
	return &capturingHandler{sink: &logSink{}}
}

func (h *capturingHandler) Enabled(_ context.Context, _ slog.Level) bool { return true }

func (h *capturingHandler) Handle(_ context.Context, record slog.Record) error {
	attrs := map[string]string{}
	record.Attrs(func(attr slog.Attr) bool {
		attrs[attr.Key] = attr.Value.String()

		return true
	})

	h.sink.mu.Lock()
	h.sink.entries = append(h.sink.entries, logEntry{level: record.Level, msg: record.Message, attrs: attrs})
	h.sink.mu.Unlock()

	return nil
}

func (h *capturingHandler) WithAttrs(_ []slog.Attr) slog.Handler { return h }

func (h *capturingHandler) WithGroup(_ string) slog.Handler { return h }

func (h *capturingHandler) hasWarn(msg string) bool {
	h.sink.mu.Lock()
	defer h.sink.mu.Unlock()

	for _, entry := range h.sink.entries {
		if entry.level == slog.LevelWarn && entry.msg == msg {
			return true
		}
	}

	return false
}

// warnAttrs returns the attributes of the first Warn record with msg, nil if none.
func (h *capturingHandler) warnAttrs(msg string) map[string]string {
	h.sink.mu.Lock()
	defer h.sink.mu.Unlock()

	for _, entry := range h.sink.entries {
		if entry.level == slog.LevelWarn && entry.msg == msg {
			return entry.attrs
		}
	}

	return nil
}

// TestWSBackendConnectionLostLogsLastActivity: the connection-loss warning
// says when a frame was last received from and last sent to the server, so an
// operator can tell how long the link was silent before it dropped.
func TestWSBackendConnectionLostLogsLastActivity(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := t.Context()

	logs := newCapturingHandler()
	fake := newFakeAgentServer(t, "@acme/dc1")

	closeFirst := make(chan struct{})
	reconnected := make(chan struct{})

	var once sync.Once

	fake.handle(func(idx int, conn *websocket.Conn) {
		if idx == 0 {
			<-closeFirst
			_ = conn.Close(websocket.StatusNormalClosure, "server closing")

			return
		}

		once.Do(func() { close(reconnected) })
		fake.serveReads(conn)
	})

	wsBackend := newWSBackend(t, fake, backend.WithLogger(slog.New(logs)))

	_, err := wsBackend.Register(ctx, nil)
	r.NoError(err)

	close(closeFirst)

	select {
	case <-reconnected:
	case <-time.After(10 * time.Second):
		t.Fatal("agent did not reconnect")
	}

	attrs := logs.warnAttrs("agent connection lost")
	r.NotNil(attrs, "the connection loss must be logged at Warn")
	r.Contains(attrs, "last_received")
	r.Contains(attrs, "last_sent")
	r.NotEqual("never", attrs["last_received"], "the hello was received before the drop")
	r.NotEqual("never", attrs["last_sent"], "the enroll frame was sent before the drop")
	r.Contains(attrs["last_received"], " ago)")
}

// TestWSBackendReconnectsAfterServerClose: when the server closes the
// connection, the agent logs the loss at Warn and re-establishes on its own,
// without issuing any claim, and a jobs-available hint sent on the reconnected
// connection still reaches Hints() subscribers (the express path survives).
func TestWSBackendReconnectsAfterServerClose(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := t.Context()

	logs := newCapturingHandler()
	fake := newFakeAgentServer(t, "@acme/dc1")

	closeFirst := make(chan struct{})

	fake.handle(func(idx int, conn *websocket.Conn) {
		if idx == 0 {
			<-closeFirst
			_ = conn.Close(websocket.StatusNormalClosure, "server closing")

			return
		}

		// Reconnected: prove the express path survived the drop by pushing a hint.
		_ = wsjson.Write(context.Background(), conn, agents.ServerFrame{Type: agents.MsgTypeJobsAvailable})
		fake.serveReads(conn)
	})

	wsBackend := newWSBackend(t, fake, backend.WithLogger(slog.New(logs)))
	hints := wsBackend.Hints()

	worker, err := wsBackend.Register(ctx, nil)
	r.NoError(err)
	r.NotEmpty(worker.UID)

	// Drop the first connection from the server side.
	close(closeFirst)

	// The agent must reconnect proactively and then deliver the post-recovery hint.
	select {
	case got := <-hints:
		r.Equal("{}", got)
	case <-time.After(10 * time.Second):
		t.Fatal("hint from the reconnected connection never arrived — agent did not recover")
	}

	r.True(logs.hasWarn("agent connection lost"), "the connection loss must be logged at Warn")
	r.Zero(fake.claimCount(), "reconnection must not issue any claim")
}

// TestWSBackendReconnectsOnHalfOpenPingFailure: on a half-open link (the server
// stops responding without closing) the agent detects the dead peer via its own
// keepalive ping and reconnects, instead of blocking on the OS TCP timeout.
func TestWSBackendReconnectsOnHalfOpenPingFailure(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := t.Context()

	logs := newCapturingHandler()
	fake := newFakeAgentServer(t, "@acme/dc1")

	silent := make(chan struct{})
	t.Cleanup(func() { close(silent) })

	reconnected := make(chan struct{})

	var once sync.Once

	fake.handle(func(idx int, conn *websocket.Conn) {
		if idx == 0 {
			// Go silent: never read, so the agent's pings get no pong while the
			// TCP connection stays up — a half-open link.
			<-silent

			return
		}

		once.Do(func() { close(reconnected) })
		fake.serveReads(conn)
	})

	const pingInterval = 200 * time.Millisecond

	wsBackend := newWSBackend(t, fake,
		backend.WithLogger(slog.New(logs)),
		backend.WithPingInterval(pingInterval),
	)

	worker, err := wsBackend.Register(ctx, nil)
	r.NoError(err)
	r.NotEmpty(worker.UID)

	start := time.Now()

	select {
	case <-reconnected:
	case <-time.After(10 * time.Second):
		t.Fatal("agent never detected the half-open link via ping and reconnected")
	}

	elapsed := time.Since(start)

	r.True(logs.hasWarn("agent connection lost"), "a ping-detected loss must be logged at Warn")
	// Detection fires within roughly one ping interval + its half-interval
	// timeout; reconnection must follow immediately after. This bound is tight
	// enough to catch a regression where retire() blocks on the close
	// handshake (~5s on a silent half-open peer) before waking the reconnect
	// supervisor — a generous bound (e.g. 10s) would mask exactly that defect.
	r.Less(elapsed, 2*time.Second,
		"reconnect must follow a ping-detected loss immediately, not be gated behind the close handshake")
}

// TestWSBackendRequestFailsFastOnDrop: a request in flight when the connection
// drops fails promptly (waking the waiter), not after the full 30s
// requestTimeout.
func TestWSBackendRequestFailsFastOnDrop(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := t.Context()

	fake := newFakeAgentServer(t, "@acme/dc1")

	fake.handle(func(idx int, conn *websocket.Conn) {
		if idx == 0 {
			// Read the claim, then drop WITHOUT answering it.
			var frame agents.ClientFrame
			_ = wsjson.Read(context.Background(), conn, &frame)
			_ = conn.Close(websocket.StatusNormalClosure, "drop mid-request")

			return
		}

		fake.serveReads(conn)
	})

	wsBackend := newWSBackend(t, fake)

	worker, err := wsBackend.Register(ctx, nil)
	r.NoError(err)

	start := time.Now()
	_, _, claimErr := wsBackend.ClaimJobs(ctx, worker.UID, nil, 5, 5, time.Minute)
	elapsed := time.Since(start)

	r.Error(claimErr, "a claim whose connection drops mid-flight must fail")
	r.Less(elapsed, 5*time.Second, "the in-flight request must fail fast, not wait out the 30s requestTimeout")
}

// TestWSBackendEnrollsWithTheKeyKindTheServerSeals: a new agent enrolls with
// a hybrid key when the hello lists mlkem768x25519, and with a classic key
// against a server that predates hybrid keys (issue #1177 part C).
func TestWSBackendEnrollsWithTheKeyKindTheServerSeals(t *testing.T) {
	t.Parallel()

	for _, legacy := range []bool{false, true} {
		fake := newFakeAgentServer(t, "@acme/dc1")
		fake.legacySealing = legacy
		fake.handle(func(_ int, conn *websocket.Conn) { fake.serveReads(conn) })

		wsBackend := newWSBackend(t, fake)
		_, err := wsBackend.Register(t.Context(), nil)
		require.NoError(t, err)
		wsBackend.Close()

		keys := fake.seenEnrolledKeys()
		require.Len(t, keys, 1)

		kind, err := credentials.KeyKind(keys[0])
		require.NoError(t, err)

		want := credentials.KindHybrid
		if legacy {
			want = credentials.KindClassic
		}

		require.Equal(t, want, kind, "legacy server: %v", legacy)

		identity := wsBackend.Identity()
		require.Len(t, identity.SealingIdentities, 1)
		require.Equal(t, keys[0], identity.X25519Recipient)
	}
}

// helloParameters is the parameters list of the fake's identity hellos.
func (f *fakeAgentServer) helloParameters() map[string]int {
	if !f.parameters {
		return nil
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	return map[string]int{agents.ParamMaxIdleSeconds: f.maxIdleSeconds}
}

// answerSetParameter stores a maxIdleSeconds set-parameter as is (no clamp)
// and answers it.
func (f *fakeAgentServer) answerSetParameter(conn *websocket.Conn, frame *agents.ClientFrame) {
	value, err := strconv.Atoi(string(frame.Value))
	if err != nil {
		return
	}

	f.mu.Lock()
	f.setParameters = append(f.setParameters, string(frame.Value))
	f.maxIdleSeconds = value
	f.mu.Unlock()

	_ = wsjson.Write(context.Background(), conn, agents.ServerFrame{
		Type: agents.MsgTypeParameter, ID: frame.ID, ParameterName: frame.Name, ParameterValue: &value,
	})
}
