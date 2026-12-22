package backend_test

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/checkworker/backend"
)

// TestWSBackendIdleWindowPingsOnlyASilentServer: with an idle window, the
// agent does not ping a server it keeps hearing from, pings one it has not
// heard from for one and a half windows, and sets the window after the hello.
func TestWSBackendIdleWindowPingsOnlyASilentServer(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	const window = time.Second

	fake := newFakeAgentServer(t, "@acme/dc1")
	fake.parameters = true

	talking := make(chan struct{})

	fake.handle(func(_ int, conn *websocket.Conn) {
		go func() {
			ticker := time.NewTicker(window / 4)
			defer ticker.Stop()

			for {
				select {
				case <-talking:
					return
				case <-ticker.C:
					// Uncorrelated: the agent ignores it, but it is traffic.
					_ = wsjson.Write(context.Background(), conn, agents.ServerFrame{Type: "noop"})
				}
			}
		}()

		fake.serveReads(conn)
	})

	wsBackend := newWSBackend(t, fake, backend.WithMaxIdle(window))

	_, err := wsBackend.Register(t.Context(), nil)
	r.NoError(err)
	r.Eventually(func() bool { return wsBackend.IdleWindow() == window }, 5*time.Second, 10*time.Millisecond)
	r.Equal([]string{"1"}, fake.seenSetParameters())

	time.Sleep(3 * window)
	r.Zero(fake.agentPingCount(), "a server heard from within the window is never pinged")

	close(talking)

	r.Eventually(func() bool { return fake.agentPingCount() > 0 }, 10*time.Second, 20*time.Millisecond,
		"a silent server is pinged")
	r.True(wsBackend.Connected(), "an answered ping keeps the connection")
}

// TestWSBackendIdleWindowStillDetectsAHalfOpenLink: the idle-aware ping still
// catches a server that stopped answering, within two windows.
func TestWSBackendIdleWindowStillDetectsAHalfOpenLink(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	const window = time.Second

	logs := newCapturingHandler()
	fake := newFakeAgentServer(t, "@acme/dc1")
	// Stored already: the first connection, which never reads, gets no
	// set-parameter to answer.
	fake.parameters = true
	fake.maxIdleSeconds = int(window / time.Second)

	silent := make(chan struct{})
	t.Cleanup(func() { close(silent) })

	reconnected := make(chan struct{}, 1)

	fake.handle(func(idx int, conn *websocket.Conn) {
		if idx == 0 {
			<-silent // never read: no pong, TCP still up

			return
		}

		select {
		case reconnected <- struct{}{}:
		default:
		}

		fake.serveReads(conn)
	})

	wsBackend := newWSBackend(t, fake, backend.WithMaxIdle(window), backend.WithLogger(slog.New(logs)))

	_, err := wsBackend.Register(t.Context(), nil)
	r.NoError(err)

	start := time.Now()

	select {
	case <-reconnected:
	case <-time.After(10 * time.Second):
		t.Fatal("agent never detected the half-open link")
	}

	r.Less(time.Since(start), 2*window+time.Second)
	r.True(logs.hasWarn("agent connection lost"))
}

// TestWSBackendWithoutIdleWindowFromServer: an older server lists no
// parameters, so the agent sends no set-parameter (that server would close the
// connection) and keeps the legacy cadence.
func TestWSBackendWithoutIdleWindowFromServer(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	fake := newFakeAgentServer(t, "@acme/dc1")
	fake.handle(func(_ int, conn *websocket.Conn) { fake.serveReads(conn) })

	wsBackend := newWSBackend(t, fake, backend.WithMaxIdle(4*time.Minute))

	_, err := wsBackend.Register(t.Context(), nil)
	r.NoError(err)

	time.Sleep(200 * time.Millisecond)
	r.Empty(fake.seenSetParameters(), "nothing sent to an older server")
	r.True(wsBackend.Connected())
	r.Zero(wsBackend.IdleWindow())
	r.Zero(wsBackend.FallbackPollInterval(), "the fetcher keeps its default poll")
	r.Zero(wsBackend.TaskClient().IdleDelay(), "the task loop keeps its default delay")
}

// TestWSBackendIdleWindowFollowsTheConfiguration: the agent sets nothing when
// the server already stores its window, and clears a stored window it is no
// longer configured with.
func TestWSBackendIdleWindowFollowsTheConfiguration(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		stored int
		opts   []backend.Option
		want   []string
		window time.Duration
	}{
		{name: "nothing stored, nothing set"},
		{
			name: "already stored", stored: 240, opts: []backend.Option{backend.WithMaxIdle(4 * time.Minute)},
			window: 4 * time.Minute,
		},
		{name: "stored but not configured", stored: 240, want: []string{"0"}},
		{
			name: "stored another one", stored: 60, opts: []backend.Option{backend.WithMaxIdle(4 * time.Minute)},
			want: []string{"240"}, window: 4 * time.Minute,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)

			fake := newFakeAgentServer(t, "@acme/dc1")
			fake.parameters = true
			fake.maxIdleSeconds = tc.stored
			fake.handle(func(_ int, conn *websocket.Conn) { fake.serveReads(conn) })

			wsBackend := newWSBackend(t, fake, tc.opts...)

			_, err := wsBackend.Register(t.Context(), nil)
			r.NoError(err)

			r.Eventually(func() bool {
				return len(fake.seenSetParameters()) == len(tc.want) && wsBackend.IdleWindow() == tc.window
			}, 5*time.Second, 10*time.Millisecond)

			time.Sleep(100 * time.Millisecond)
			r.Len(fake.seenSetParameters(), len(tc.want))

			if len(tc.want) > 0 {
				r.Equal(tc.want, fake.seenSetParameters())
			}
		})
	}
}

// TestWSBackendUnansweredRequestProbesTheLink: with an idle window far longer
// than the test, a request left unanswered on a half-open link makes the agent
// ping at once and reconnect; the same unanswered request on a link that still
// answers pings (a slow server) keeps the connection.
func TestWSBackendUnansweredRequestProbesTheLink(t *testing.T) {
	t.Parallel()

	const timeout = 1500 * time.Millisecond

	for _, tc := range []struct {
		name          string
		halfOpen      bool
		wantReconnect bool
	}{
		{name: "half-open link", halfOpen: true, wantReconnect: true},
		{name: "slow server"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)

			fake := newFakeAgentServer(t, "@acme/dc1")
			fake.parameters = true
			fake.maxIdleSeconds = 600

			done := make(chan struct{})
			t.Cleanup(func() { close(done) })

			reconnected := make(chan struct{}, 1)

			fake.handle(func(idx int, conn *websocket.Conn) {
				if idx > 0 {
					reconnected <- struct{}{}

					fake.serveReads(conn)

					return
				}

				if !tc.halfOpen {
					// Reads (so it answers pings) but never answers a frame.
					for {
						if _, _, err := conn.Read(context.Background()); err != nil {
							return
						}
					}
				}

				<-done // never reads: no answer, no pong, TCP still up
			})

			wsBackend := newWSBackend(t, fake,
				backend.WithMaxIdle(10*time.Minute), backend.WithRequestTimeout(timeout))

			_, err := wsBackend.Register(t.Context(), nil)
			r.NoError(err)

			_, _, err = wsBackend.ClaimJobs(t.Context(), "", nil, 1, 1, 0)
			r.ErrorIs(err, backend.ErrRequestTimeout)

			if tc.wantReconnect {
				select {
				case <-reconnected:
				case <-time.After(10 * time.Second):
					t.Fatal("the agent kept the half-open link")
				}

				return
			}

			r.Eventually(func() bool { return fake.agentPingCount() > 0 }, 10*time.Second, 10*time.Millisecond,
				"the silent link is probed")
			time.Sleep(timeout)
			r.True(wsBackend.Connected(), "an answered ping keeps the connection")
			r.Empty(reconnected)
		})
	}
}
