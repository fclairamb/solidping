package agentws

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/stretchr/testify/require"

	agentcrypto "github.com/fclairamb/solidping/server/internal/agents"
)

// TestIdleAwarePingerProbesOnlyASilentAgent: with an idle window, an agent
// whose frames keep arriving inside the window is never pinged (every wake is
// a skipped probe), and the same agent gone silent is pinged once per window.
// The legacy schedule (positive control) pings the busy agent anyway.
func TestIdleAwarePingerProbesOnlyASilentAgent(t *testing.T) {
	t.Parallel()

	const window = 1500 * time.Millisecond

	for _, tc := range []struct {
		name     string
		schedule pingerSchedule
		wantBusy func(r *require.Assertions, pings int64)
	}{
		{
			name:     "idle-aware",
			schedule: pingerSchedule{interval: 0}.withMaxIdle(window),
			wantBusy: func(r *require.Assertions, pings int64) {
				r.Zero(pings, "an agent heard from within the window is never pinged")
			},
		},
		{
			name:     "legacy",
			schedule: pingerSchedule{interval: window},
			wantBusy: func(r *require.Assertions, pings int64) {
				r.Positive(pings, "the legacy cadence pings whatever the traffic")
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)

			probes := make(chan probeResult, 64)

			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				live := newLiveness()

				conn, err := websocket.Accept(w, req, live.acceptOptions())
				if err != nil {
					return
				}

				ctx, cancel := context.WithCancel(req.Context())
				defer cancel()

				frames := make(chan agentcrypto.ClientFrame, framesBufferSize)
				readErr := make(chan error, 1)

				go readFrames(ctx, conn, live, frames, readErr)
				go func() {
					for range frames {
						continue // drain
					}
				}()

				go runPinger(ctx, conn, live, tc.schedule, nil, probes)

				if err := <-readErr; err != nil {
					return // the client closed: the test is over
				}
			}))
			t.Cleanup(srv.Close)

			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()

			var pings atomic.Int64

			client, resp, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http"), &websocket.DialOptions{
				OnPingReceived: func(context.Context, []byte) bool {
					pings.Add(1)

					return true
				},
			})
			r.NoError(err)

			if resp != nil && resp.Body != nil {
				_ = resp.Body.Close()
			}

			defer func() { _ = client.CloseNow() }()

			// The client must read for its automatic pongs to go out.
			clientCtx := client.CloseRead(ctx)

			// Busy: a frame every fifth of a window for four windows.
			busyUntil := time.Now().Add(4 * window)
			for time.Now().Before(busyUntil) {
				r.NoError(wsjson.Write(clientCtx, client, agentcrypto.ClientFrame{Type: agentcrypto.MsgTypeClaim}))
				time.Sleep(window / 5)
			}

			tc.wantBusy(r, pings.Load())

			// Silent: pinged, as a probe that was not skipped. (Whether its pong
			// beat the half-window timer is the legacy state machine's business,
			// and timing-dependent under load.)
			before := pings.Load()

			r.Eventually(func() bool { return pings.Load()-before >= 2 }, 20*time.Second, 10*time.Millisecond,
				"a silent agent is pinged")

			sentProbe := false

			for len(probes) > 0 {
				if probe := <-probes; !probe.skipped {
					sentProbe = true
				}
			}

			r.True(sentProbe, "the pings were reported to the loop as probes")
		})
	}
}

// TestPingerScheduleWithMaxIdle: no idle window keeps the legacy schedule.
func TestPingerScheduleWithMaxIdle(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	legacy := pingerSchedule{interval: 25 * time.Second}

	r.Equal(legacy, legacy.withMaxIdle(0))
	r.Equal(pingerSchedule{interval: 4 * time.Minute, idleAware: true}, legacy.withMaxIdle(4*time.Minute))
}
