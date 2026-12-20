package backend_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/checkworker/backend"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// TestClaimReportsPoolAndSlowBudget: an agent's claim carries the slow-lane
// budget of the worker loop, so the server caps its slow jobs, and the first
// claim of a connection carries the pool it registered with, so the server
// can size its region.
func TestClaimReportsPoolAndSlowBudget(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	var (
		mu     sync.Mutex
		claims []agents.ClientFrame
	)

	fake := newFakeAgentServer(t, "@dc1")
	fake.handle(func(_ int, conn *websocket.Conn) {
		for {
			var frame agents.ClientFrame
			if err := wsjson.Read(context.Background(), conn, &frame); err != nil {
				return
			}

			if frame.Type == agents.MsgTypeClaim {
				mu.Lock()
				claims = append(claims, frame)
				mu.Unlock()

				_ = wsjson.Write(context.Background(), conn,
					agents.ServerFrame{Type: agents.MsgTypeJobs, ID: frame.ID})
			}
		}
	})

	keys, err := agents.GenerateAgentKeys()
	r.NoError(err)

	wsBackend := backend.NewWSBackend(fake.server.URL, "spe_token", "agent", &backend.Identity{AgentKeys: *keys}, nil)

	worker, err := wsBackend.Register(t.Context(), &models.Worker{
		PoolSize: new(25), FastLaneReserved: new(5), MaxPoolHint: new(200),
	})
	r.NoError(err)

	_, _, err = wsBackend.ClaimJobs(t.Context(), worker.UID, nil, 7, 2, time.Minute)
	r.NoError(err)

	mu.Lock()
	defer mu.Unlock()

	r.Len(claims, 1)
	r.Equal(7, claims[0].MaxJobs)
	r.Equal(new(2), claims[0].MaxSlowJobs)
	r.Equal(&agents.PoolReport{Size: 25, FastLaneReserved: 5, MaxPoolHint: new(200)}, claims[0].Pool)
}
