package backend

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/agents"
)

func TestElapsedBetween(t *testing.T) {
	t.Parallel()

	start := currentMoment()

	for _, tc := range []struct {
		name                   string
		wall, mono             time.Duration
		wantTotal, wantSuspend time.Duration
	}{
		{"awake", time.Hour, time.Hour, time.Hour, 0},
		{"suspended", 5 * time.Hour, 3 * time.Hour, 5 * time.Hour, 2 * time.Hour},
		{"small clock adjustment", time.Hour + time.Second, time.Hour, time.Hour, 0},
		{"clock stepped back", -time.Hour, time.Minute, time.Minute, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			total, suspended := elapsedBetween(start,
				moment{wall: start.wall.Add(tc.wall), mono: start.mono.Add(tc.mono)})
			require.Equal(t, tc.wantTotal, total)
			require.Equal(t, tc.wantSuspend, suspended)
		})
	}
}

// syncBuffer is a bytes.Buffer safe for the backend's goroutines.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(data []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.Write(data)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.String()
}

// TestOutageLogsTellTheHostSlept: when the host was suspended during a
// connection, then during the outage that follows, the logs say so, and the
// uptime counts the sleep.
func TestOutageLogsTellTheHostSlept(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	drop := make(chan struct{})

	var (
		conns   atomic.Int64
		refused atomic.Bool
	)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		idx := conns.Add(1)
		if idx == 2 {
			refused.Store(true)
			w.WriteHeader(http.StatusServiceUnavailable)

			return
		}

		conn, err := websocket.Accept(w, req, nil)
		if err != nil {
			return
		}

		_ = wsjson.Write(req.Context(), conn, agents.ServerFrame{
			Type: agents.MsgTypeHello, AgentUID: "agent-1", WorkerUID: "worker-1", Region: "@acme/dc1",
		})

		if idx == 1 {
			<-drop
			_ = conn.CloseNow()

			return
		}

		_, _, _ = conn.Read(req.Context())
	}))
	t.Cleanup(server.Close)

	keys, err := agents.GenerateAgentKeys()
	r.NoError(err)

	// slept is how long the simulated host has been suspended so far: the wall
	// clock moves on, the monotonic clock does not.
	var slept atomic.Int64

	logs := &syncBuffer{}
	ws := NewWSBackend(server.URL, "", "agent", &Identity{AgentKeys: *keys, AgentUID: "agent-1"}, nil,
		WithLogger(slog.New(slog.NewTextHandler(logs, nil))))
	ws.now = func() moment {
		now := currentMoment()
		now.wall = now.wall.Add(time.Duration(slept.Load()))

		return now
	}

	_, err = ws.Register(t.Context(), nil)
	r.NoError(err)

	slept.Add(int64(2 * time.Hour))
	close(drop)

	r.Eventually(refused.Load, 10*time.Second, 10*time.Millisecond)
	slept.Add(int64(30 * time.Minute))

	// The supervisor retries after its 5 s backoff (±20%).
	r.Eventually(func() bool { return ws.disconnectedSince().isZero() }, 15*time.Second, 20*time.Millisecond)
	r.Eventually(func() bool {
		return strings.Count(logs.String(), `msg="agent reconnected"`) == 2
	}, 5*time.Second, 20*time.Millisecond)

	out := logs.String()
	r.Regexp(`msg="agent connection lost".* uptime=2h0m\S+ suspended=2h0m0s`, out)
	r.Regexp(`msg="agent reconnect attempt failed".* offline_for=\S+`, out)
	r.Regexp(`msg="agent reconnected".* offline_for=30m\S+ suspended=30m0s`, out)
}
