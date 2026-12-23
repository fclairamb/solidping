package backend_test

import (
	"context"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/checkworker/backend"
	"github.com/fclairamb/solidping/server/internal/checkworker/checkjobsvc"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/version"
)

// TestDescribeIsTheFirstFrame: an agent describes itself before anything else,
// again when its check types change, and its claims then say nothing of it. A
// server that does not announce the frame never gets it.
func TestDescribeIsTheFirstFrame(t *testing.T) {
	t.Parallel()

	frames := func(accepts bool) []agents.ClientFrame {
		r := require.New(t)
		received := make(chan agents.ClientFrame, 10)

		fake := newFakeAgentServer(t, "@dc1")
		fake.acceptsDescription = accepts
		fake.handle(func(_ int, conn *websocket.Conn) {
			for {
				var frame agents.ClientFrame
				if err := wsjson.Read(context.Background(), conn, &frame); err != nil {
					return
				}

				received <- frame

				if frame.Type == agents.MsgTypeClaim {
					_ = wsjson.Write(context.Background(), conn, agents.ServerFrame{Type: agents.MsgTypeJobs, ID: frame.ID})
				}
			}
		})

		keys, err := agents.GenerateAgentKeys()
		r.NoError(err)

		wsBackend := backend.NewWSBackend(fake.server.URL, "spe_token", "agent", &backend.Identity{AgentKeys: *keys}, nil)
		ctx := checkjobsvc.WithBuiltinTypes(t.Context(), []string{"http", "freebox_line"})

		worker, err := wsBackend.Register(ctx, &models.Worker{PoolSize: new(25)})
		r.NoError(err)

		more := checkjobsvc.WithPluginTypes(ctx, []string{"x-acme"})
		for _, claimCtx := range []context.Context{ctx, more, more} {
			_, _, err = wsBackend.ClaimJobs(claimCtx, worker.UID, nil, 7, 2, time.Minute)
			r.NoError(err)
		}

		close(received)

		var out []agents.ClientFrame
		for frame := range received {
			out = append(out, frame)
		}

		return out
	}

	r := require.New(t)
	got := frames(true)
	r.Len(got, 5)

	first := got[0]
	r.Equal(agents.MsgTypeDescribe, first.Type)
	r.Equal(models.SoftwareSolidPing, first.Software)
	r.Equal(version.Get().Version, first.Version)
	r.Empty(first.Device)
	r.Equal([]string{"http", "freebox_line"}, first.CheckTypes)
	r.Contains(first.Capabilities, models.CapabilityStoredCredentials)
	r.NotContains(first.Capabilities, "check-type-http")
	r.Equal(25, first.Pool.Size)

	r.Equal(agents.MsgTypeDescribe, got[2].Type)
	r.Equal([]string{"http", "freebox_line", "x-acme"}, got[2].CheckTypes)
	r.NotContains(got[2].Capabilities, "x-acme")

	for _, i := range []int{1, 3, 4} {
		r.Equal(agents.MsgTypeClaim, got[i].Type)
		r.Nil(got[i].Capabilities)
		r.Empty(got[i].Version)
	}

	got = frames(false)
	r.Len(got, 3)
	r.Equal(agents.MsgTypeClaim, got[0].Type)
	r.Contains(got[0].Capabilities, "check-type-http")
	r.NotContains(got[0].Capabilities, models.CapabilityStoredCredentials)
	r.Equal(version.Get().Version, got[0].Version)
}
