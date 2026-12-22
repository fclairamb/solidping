package agentws

import (
	"context"
	"errors"
	"net"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/prommetrics"
)

// Connection liveness (spec 2026-09-28-03).
//
// Liveness is a state machine over OBSERVED traffic, not a blocking round
// trip. Every proof of life the read path can make — any client frame, the
// peer's own ping, a pong to our probe — is recorded by the connection's
// liveness sensor; a pinger goroutine probes on a ticker and reports each
// outcome to the event loop, which alone decides to close:
//
//	live ──probe unanswered──▶ stale ──a second silent cycle──▶ dead (ping_timeout)
//	  ▲                          │
//	  └──── any observation ─────┘
//
// A delayed pong can therefore never destroy a connection whose frames keep
// arriving: silence is the only thing that kills it.

// framesBufferSize buffers the reader → event-loop frame handoff.
//
// Invariant: the reader must return to Read even while the loop is busy,
// because Read is where liveness is observed (coder/websocket dispatches
// pongs, and auto-replies to the peer's pings, only from inside Read). An
// unbuffered handoff parked the reader behind the loop, the pong behind the
// parked frame, and killed healthy connections as ping_timeout. 64 is larger
// than one loop iteration can fall behind (an agent has at most its runner
// count of requests in flight, each frame capped at maxFrameBytes); an agent
// that fills it only delays its own request handling, never the sensor.
const framesBufferSize = 64

// Observation kinds, as logged in last_observation.
const (
	observedHandshake = "handshake"
	observedFrame     = "frame"
	observedPong      = "pong"
	observedPeerPing  = "peer_ping"
)

// liveness is one connection's sensor. It is written from inside Read (the
// library's ping/pong callbacks) and by the reader goroutine, and read by the
// event loop — hence the mutex. Nothing here ever blocks.
type liveness struct {
	mu       sync.Mutex
	seq      uint64 // bumped by every observation
	lastKind string
	lastAt   time.Time
	// handoffSince is when the reader started handing a frame to the loop;
	// zero while it is back in (or on its way to) Read.
	handoffSince time.Time
	// observed nudges the loop (capacity 1, non-blocking send) so a stale
	// connection flips back to live as soon as anything is observed.
	observed chan struct{}
}

func newLiveness() *liveness {
	return &liveness{
		lastKind: observedHandshake,
		lastAt:   time.Now(),
		observed: make(chan struct{}, 1),
	}
}

// acceptOptions wires the sensor into the connection: pongs and the peer's
// pings are observed synchronously from inside Read, before Read returns.
func (l *liveness) acceptOptions() *websocket.AcceptOptions {
	return &websocket.AcceptOptions{
		CompressionMode: websocket.CompressionDisabled,
		OnPingReceived: func(context.Context, []byte) bool {
			l.observe(observedPeerPing)

			return true // keep the automatic pong
		},
		OnPongReceived: func(context.Context, []byte) {
			l.observe(observedPong)
		},
	}
}

func (l *liveness) observe(kind string) {
	l.mu.Lock()
	l.seq++
	l.lastKind = kind
	l.lastAt = time.Now()
	l.mu.Unlock()

	select {
	case l.observed <- struct{}{}:
	default:
	}
}

func (l *liveness) handoffStarted() {
	l.mu.Lock()
	l.handoffSince = time.Now()
	l.mu.Unlock()
}

func (l *liveness) handoffDone() {
	l.mu.Lock()
	l.handoffSince = time.Time{}
	l.mu.Unlock()
}

// livenessSnapshot is a consistent read of the sensor.
type livenessSnapshot struct {
	seq           uint64
	lastKind      string
	lastAge       time.Duration
	readerBlocked time.Duration
}

func (l *liveness) snapshot() livenessSnapshot {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := time.Now()
	snap := livenessSnapshot{seq: l.seq, lastKind: l.lastKind, lastAge: now.Sub(l.lastAt)}

	if !l.handoffSince.IsZero() {
		snap.readerBlocked = now.Sub(l.handoffSince)
	}

	return snap
}

// keepalive is the event loop's side of the state machine.
type keepalive struct {
	sensor *liveness
	stale  bool
	// staleSeq is the sensor sequence at the moment the probe that made the
	// connection stale was SENT — not when it failed. Anything observed while
	// that probe was outstanding proves the peer alive during that cycle.
	staleSeq uint64
}

// probeAnswered records an answered probe: the connection is live.
func (k *keepalive) probeAnswered() {
	k.stale = false
}

// probeFailed records an unanswered probe, sent when the sensor stood at
// sentSeq; it stands at nowSeq now. It reports whether the peer is dead: the
// connection was already stale and nothing at all was observed since the
// PREVIOUS unanswered probe was sent — two consecutive probe cycles of
// silence. Otherwise the connection is (again) stale, as of this probe.
//
// Judging silence from the previous probe's send (not its failure) matters:
// a frame that lands while a probe is outstanding belongs to that cycle, and
// discarding it would kill a peer whose frames are merely a little over one
// interval apart.
func (k *keepalive) probeFailed(sentSeq, nowSeq uint64) bool {
	if k.stale && nowSeq == k.staleSeq {
		return true
	}

	k.stale = true
	k.staleSeq = sentSeq

	return false
}

// probeResult is one keepalive probe outcome handed from the pinger to the
// loop.
type probeResult struct {
	// err is nil when the probe was answered, or when none was needed
	// (skipped).
	err error
	// sentSeq is the sensor sequence when the probe was sent.
	sentSeq uint64
	// skipped reports that no ping went out: the connection is idle-aware and
	// the agent was heard from within the window. The loop treats it as an
	// answered probe (re-checks revocation), except that it leaves
	// last_seen_at alone: the agent may have been silent for almost a whole
	// window, and the claim or result it sent already recorded when.
	skipped bool
}

// pingerSchedule is when the pinger probes.
type pingerSchedule struct {
	// interval is the probe cadence (legacy), or the idle window.
	interval time.Duration
	// idleAware probes only after interval of silence from the agent, instead
	// of every interval whatever the traffic. Set when the agent set an idle
	// window (agentcrypto.ParamMaxIdleSeconds): its own frames then keep the
	// link observed, and an idle agent sends one claim per window and gets no
	// ping at all.
	idleAware bool
}

// withMaxIdle switches the schedule to the agent's idle window. 0 (none set)
// keeps the legacy fixed cadence.
func (s pingerSchedule) withMaxIdle(maxIdle time.Duration) pingerSchedule {
	if maxIdle <= 0 {
		return s
	}

	return pingerSchedule{interval: maxIdle, idleAware: true}
}

// pingWriteBudget bounds how long one probe may take as a whole: writing the
// ping frame, then waiting for its pong. It is deliberately NOT the pong
// deadline (interval/2): coder/websocket hard-closes the socket — no close
// frame, no reason — when the context of a write ends while the frame is
// still being written. Giving the write only interval/2 made a ping that was
// merely slow to write (a goroutine descheduled under load, a peer slow to
// drain its socket) destroy the connection instead of counting as one
// unanswered probe. 5 s is the library's own budget for a control frame.
const pingWriteBudget = 5 * time.Second

// errPongTimeout reports a probe whose pong did not arrive within interval/2.
var errPongTimeout = errors.New("keepalive probe unanswered within half an interval")

// runPinger probes the peer, OUTSIDE the event loop: Ping must never occupy
// the goroutine that drains frames, and a silent-but-healthy agent (nothing
// to claim, nothing to submit) still needs a probe to be observable at all.
// Each outcome is handed to the loop with the sensor sequence at send time.
//
// On the legacy schedule it probes every interval. On an idle-aware one it
// wakes when the agent has been silent for interval and probes only then: a
// wake that finds the agent heard from within the window reports a skipped
// probe and sleeps until that observation is interval old. A schedule received
// on schedules replaces the current one at once (the agent changed its idle
// window); nil keeps the first one for the whole connection.
//
// A probe is unanswered when no pong arrives within interval/2, but its ping
// keeps running on its own goroutine with pingWriteBudget (see there): the
// outcome is decided by a timer, never by canceling the write. A pong that
// arrives later is still observed by the sensor. In-flight pings are bounded
// by pingWriteBudget/interval + 1.
func runPinger(
	ctx context.Context, conn *websocket.Conn, sensor *liveness, schedule pingerSchedule,
	schedules <-chan pingerSchedule, probes chan<- probeResult,
) {
	interval := schedule.interval

	timer := time.NewTimer(interval)
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case next := <-schedules:
			// Restart the wait on the new schedule: the next wake re-checks
			// the silence against the new window.
			schedule, interval = next, next.interval

			timer.Stop()
			timer.Reset(interval)

			continue
		case <-timer.C:
		}

		snap := sensor.snapshot()

		if schedule.idleAware && snap.lastAge < interval {
			// Heard from within the window: nothing to probe yet. Wake when
			// that observation turns interval old.
			timer.Reset(interval - snap.lastAge)

			if !sendProbe(ctx, probes, probeResult{sentSeq: snap.seq, skipped: true}) {
				return
			}

			continue
		}

		// The next probe is one interval after this one is sent, as with a
		// ticker; an idle-aware wake then re-checks for silence first.
		timer.Reset(interval)

		answered := make(chan error, 1)

		go func() {
			pingCtx, cancel := context.WithTimeout(ctx, max(interval, pingWriteBudget))
			defer cancel()

			answered <- conn.Ping(pingCtx)
		}()

		err := awaitPong(ctx, answered, interval/2)
		if ctx.Err() != nil {
			return
		}

		if !sendProbe(ctx, probes, probeResult{err: err, sentSeq: snap.seq}) {
			return
		}
	}
}

// sendProbe hands one outcome to the loop; false once ctx is done.
func sendProbe(ctx context.Context, probes chan<- probeResult, probe probeResult) bool {
	select {
	case probes <- probe:
		return true
	case <-ctx.Done():
		return false
	}
}

// awaitPong waits up to wait for the ping to return, and reports
// errPongTimeout if it has not.
func awaitPong(ctx context.Context, answered <-chan error, wait time.Duration) error {
	timer := time.NewTimer(wait)
	defer timer.Stop()

	select {
	case err := <-answered:
		return err
	case <-timer.C:
		return errPongTimeout
	case <-ctx.Done():
		return ctx.Err()
	}
}

// handleObserved flips a stale connection back to live: something was
// observed since it went stale.
func (h *Handler) handleObserved(ctx context.Context, state *connState) {
	if state.keepalive.stale && state.keepalive.sensor.snapshot().seq != state.keepalive.staleSeq {
		state.keepalive.stale = false

		h.logger.DebugContext(ctx, "agent connection live again", "agent", state.agent.UID)
	}
}

// handleProbe feeds one probe outcome into the state machine, refreshes
// last_seen_at on an answered probe, and enforces revocation. Returns false to
// end the connection.
func (h *Handler) handleProbe(ctx context.Context, conn *websocket.Conn, state *connState, probe probeResult) bool {
	keep := &state.keepalive
	probeErr := probe.err

	switch {
	case probeErr == nil:
		keep.probeAnswered()

		if !probe.skipped {
			_ = h.dbService.UpdateAgentLastSeen(ctx, state.agent.UID, time.Now())
		}
	case errors.Is(probeErr, net.ErrClosed):
		// The socket is gone; the reader reports it with the real reason.
		return true
	default:
		snap := keep.sensor.snapshot()

		if keep.probeFailed(probe.sentSeq, snap.seq) {
			// Second consecutive probe cycle with no observation at all.
			h.logger.WarnContext(ctx, "closing silent agent connection",
				"agent", state.agent.UID, "region", state.agent.Region,
				"last_observation", snap.lastKind, "last_observation_age", snap.lastAge,
				"reader_blocked_for", snap.readerBlocked)

			state.closeReason = models.AgentDisconnectReasonPingTimeout
			_ = conn.Close(websocket.StatusGoingAway, "ping timeout")

			return false
		}

		// live → stale (or stale → live → stale when something was observed
		// since the previous miss was sent).
		prommetrics.RecordAgentWSStale()
		h.logger.WarnContext(ctx, "agent connection stale: keepalive probe unanswered",
			"agent", state.agent.UID, "region", state.agent.Region,
			"last_observation", snap.lastKind, "last_observation_age", snap.lastAge,
			"reader_blocked_for", snap.readerBlocked, "error", probeErr)
	}

	// A revoked agent's live connection is closed on the next probe.
	return h.agentStillActive(ctx, conn, state)
}

// Close begins the agent-connection shutdown: every live connection's loop is
// canceled and ends with reason server_shutdown, and new connections are
// refused. Idempotent. Hijacked WebSocket connections are invisible to
// http.Server.Shutdown, so without this nothing would ever end them before
// the process exits — and their disconnect would never be recorded.
func (h *Handler) Close() {
	h.lifecycleMu.Lock()
	defer h.lifecycleMu.Unlock()

	h.closed = true
	h.stopConns()
}

// WaitForEvents waits until every agent connection has finished its teardown
// and every pending agent.connected / agent.disconnected write has landed, or
// ctx ends. Call it after Close (a live connection only finishes once it
// closes), before the database goes away.
func (h *Handler) WaitForEvents(ctx context.Context) error {
	done := make(chan struct{})

	go func() {
		h.connsWG.Wait()
		h.eventsWG.Wait()
		close(done)
	}()

	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// cancelOnClose arranges for cancel to run when Close is called, and returns
// the function that disarms it.
func (h *Handler) cancelOnClose(cancel context.CancelFunc) func() bool {
	if h.shutdownCtx == nil { // a Handler not built by NewHandler (unit tests)
		return func() bool { return false }
	}

	return context.AfterFunc(h.shutdownCtx, cancel)
}

// beginConnection registers a connection with the shutdown machinery. It
// returns false once Close was called; otherwise the caller must call
// h.connsWG.Done when the connection's teardown (including its synchronous
// shutdown event) is over.
func (h *Handler) beginConnection() bool {
	h.lifecycleMu.Lock()
	defer h.lifecycleMu.Unlock()

	if h.closed {
		return false
	}

	h.connsWG.Add(1)

	return true
}
