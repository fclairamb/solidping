package agentws_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	agentcrypto "github.com/fclairamb/solidping/server/internal/agents"
)

// TestAgentPoolIsStored: the pool an agent reports on its claim lands on its
// workers row, where the scheduling review sizes the agent's region from it
// (spec 2026-12-08-01). A claim without it leaves the row as it is, and an
// impossible report is ignored.
func TestAgentPoolIsStored(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	e := newEnv(t)
	drainOnCleanup(t, e)

	conn, _, enrolled := e.enroll(e.mintToken(), "dc1-pool")

	r.Nil(workerRow(t, e, enrolled.AgentUID).PoolSize, "nothing reported yet")

	claim := func(id string, pool *agentcrypto.PoolReport) {
		resp := roundTrip(t, conn, agentcrypto.ClientFrame{
			Type: agentcrypto.MsgTypeClaim, ID: id, MaxJobs: 1, Version: "1.3.0", Pool: pool,
		})
		r.Equal(agentcrypto.MsgTypeJobs, resp.Type)
	}

	claim("claim-1", &agentcrypto.PoolReport{Size: 25, FastLaneReserved: 5, MaxPoolHint: new(200)})

	worker := workerRow(t, e, enrolled.AgentUID)
	r.Equal(new(25), worker.PoolSize)
	r.Equal(new(5), worker.FastLaneReserved)
	r.Equal(new(200), worker.MaxPoolHint)

	claim("claim-2", nil)
	r.Equal(new(25), workerRow(t, e, enrolled.AgentUID).PoolSize, "a claim without it keeps the row")

	claim("claim-3", &agentcrypto.PoolReport{Size: 0, FastLaneReserved: 5})
	r.Equal(new(25), workerRow(t, e, enrolled.AgentUID).PoolSize, "an empty pool is ignored")

	claim("claim-4", &agentcrypto.PoolReport{Size: 10, FastLaneReserved: 40})

	worker = workerRow(t, e, enrolled.AgentUID)
	r.Equal(new(10), worker.PoolSize)
	r.Equal(new(9), worker.FastLaneReserved, "the reserve is clamped below the pool")
	r.Nil(worker.MaxPoolHint)
}
