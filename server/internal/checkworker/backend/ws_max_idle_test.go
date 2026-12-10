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
// heard from for one and a half windows, and asks for the window on its dial.
func TestWSBackendIdleWindowPingsOnlyASilentServer(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	const window = time.Second

	fake := newFakeAgentServer(t, "@acme/dc1")
	fake.maxIdleSeconds = int(window / time.Second)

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
	r.Equal(window, wsBackend.IdleWindow())
	r.Equal([]string{"1"}, fake.seenMaxIdleHeaders())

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

// TestWSBackendWithoutIdleWindowFromServer: an older server echoes no window,
// so the agent keeps the legacy cadence even though it asked for one.
func TestWSBackendWithoutIdleWindowFromServer(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	fake := newFakeAgentServer(t, "@acme/dc1")
	fake.handle(func(_ int, conn *websocket.Conn) { fake.serveReads(conn) })

	wsBackend := newWSBackend(t, fake, backend.WithMaxIdle(4*time.Minute))

	_, err := wsBackend.Register(t.Context(), nil)
	r.NoError(err)

	r.Equal([]string{"240"}, fake.seenMaxIdleHeaders(), "the agent asks")
	r.Zero(wsBackend.IdleWindow())
	r.Zero(wsBackend.FallbackPollInterval(), "the fetcher keeps its default poll")
	r.Zero(wsBackend.TaskClient().IdleDelay(), "the task loop keeps its default delay")
}

// TestWSBackendSendsNoIdleHeaderByDefault: an agent without WithMaxIdle asks
// for nothing.
func TestWSBackendSendsNoIdleHeaderByDefault(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	fake := newFakeAgentServer(t, "@acme/dc1")
	fake.handle(func(_ int, conn *websocket.Conn) { fake.serveReads(conn) })

	_, err := newWSBackend(t, fake).Register(t.Context(), nil)
	r.NoError(err)
	r.Equal([]string{""}, fake.seenMaxIdleHeaders())
}
