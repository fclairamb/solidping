package agentws_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	agentcrypto "github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// workerRow reads the agent's workers row.
func workerRow(t *testing.T, e *env, agentUID string) *models.Worker {
	t.Helper()

	worker := new(models.Worker)
	require.NoError(t, e.dbSvc.DB().NewSelect().Model(worker).
		Where("slug = ?", agentcrypto.WorkerSlug(agentUID)).Scan(t.Context()))

	return worker
}

// TestAgentRuntimeIsStored: the runtime, self-update flag and image version
// an agent reports with its version land on its workers row for the
// dashboard (spec 2026-12-01-05); a claim without them leaves it as it is.
func TestAgentRuntimeIsStored(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	e := newEnv(t)
	drainOnCleanup(t, e)

	conn, _, enrolled := e.enroll(e.mintToken(), "dc1-runtime")

	before := workerRow(t, e, enrolled.AgentUID)
	r.Nil(before.AgentRuntime, "nothing reported yet")
	r.False(before.SelfUpdated)

	resp := roundTrip(t, conn, agentcrypto.ClientFrame{
		Type: agentcrypto.MsgTypeClaim, ID: "claim-1", MaxJobs: 1, Version: "1.3.0",
		Runtime: "docker", SelfUpdated: true, ImageVersion: "1.2.0",
	})
	r.Equal(agentcrypto.MsgTypeJobs, resp.Type)

	worker := workerRow(t, e, enrolled.AgentUID)
	r.NotNil(worker.AgentRuntime)
	r.Equal("docker", *worker.AgentRuntime)
	r.True(worker.SelfUpdated)
	r.NotNil(worker.ImageVersion)
	r.Equal("1.2.0", *worker.ImageVersion)

	resp = roundTrip(t, conn, agentcrypto.ClientFrame{
		Type: agentcrypto.MsgTypeClaim, ID: "claim-2", MaxJobs: 1, Version: "1.3.0",
	})
	r.Equal(agentcrypto.MsgTypeJobs, resp.Type)

	worker = workerRow(t, e, enrolled.AgentUID)
	r.True(worker.SelfUpdated, "a claim without the report leaves the row as it is")

	resp = roundTrip(t, conn, agentcrypto.ClientFrame{
		Type: agentcrypto.MsgTypeClaim, ID: "claim-3", MaxJobs: 1, Version: "1.3.0",
		Runtime: "kubernetes", ImageVersion: "1.2.0",
	})
	r.Equal(agentcrypto.MsgTypeJobs, resp.Type)

	worker = workerRow(t, e, enrolled.AgentUID)
	r.Equal("kubernetes", *worker.AgentRuntime)
	r.False(worker.SelfUpdated)
	r.Nil(worker.ImageVersion, "the image version is kept only for a self-updated agent")
}
