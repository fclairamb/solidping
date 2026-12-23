package agentws_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/stretchr/testify/require"

	agentcrypto "github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// claimJobs makes a claim and returns the answer. It is also the
// barrier after a describe frame, which has no answer.
func claimJobs(t *testing.T, conn *websocket.Conn, frame agentcrypto.ClientFrame) agentcrypto.ServerFrame {
	t.Helper()

	frame.Type, frame.ID, frame.MaxJobs = agentcrypto.MsgTypeClaim, "c1", 5

	return roundTrip(t, conn, frame)
}

// The usual agent describes itself on its connection, and an older build of it
// that comes back afterwards is read the old way.
func TestDescribe(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	e := newEnv(t)
	ctx := t.Context()
	conn, keys, enrolled := e.enroll(e.mintToken(), "dc1-agent")
	check := e.createCheck("web", []string{testRegion})

	describe := agentcrypto.ClientFrame{
		Type: agentcrypto.MsgTypeDescribe, Software: models.SoftwareSolidPing, Version: "0.78.0",
		CheckTypes:   []string{"tcp", "freebox_line"},
		Capabilities: []string{models.CapabilityIPv4, models.CapabilityStoredCredentials},
	}
	r.NoError(wsjson.Write(ctx, conn, describe))
	r.Empty(claimJobs(t, conn, agentcrypto.ClientFrame{}).Jobs, "it does not run http")

	agent, err := e.dbSvc.GetAgent(ctx, enrolled.AgentUID)
	r.NoError(err)
	r.Equal(&models.AgentDescription{
		Software: models.SoftwareSolidPing, CheckTypes: describe.CheckTypes, Capabilities: describe.Capabilities,
	}, agent.Description)
	r.True(agent.Can(models.CapabilityStoredCredentials))
	r.True(agent.FollowsServerVersion())

	worker, err := e.dbSvc.GetWorker(ctx, enrolled.WorkerUID)
	r.NoError(err)
	r.Equal("0.78.0", *worker.Version)
	r.ElementsMatch([]string{
		models.CapabilityIPv4, models.CapabilityStoredCredentials, "check-type-tcp", "check-type-freebox-line",
	}, worker.Capabilities)

	// Refused, and the previous description holds.
	bad := describe
	bad.ID, bad.Software = "d1", ""
	r.Equal(agentcrypto.MsgTypeError, roundTrip(t, conn, bad).Type)
	r.Empty(claimJobs(t, conn, agentcrypto.ClientFrame{}).Jobs)

	// It gained a check type.
	describe.CheckTypes = append(describe.CheckTypes, "http")
	r.NoError(wsjson.Write(t.Context(), conn, describe))

	jobs := claimJobs(t, conn, agentcrypto.ClientFrame{}).Jobs
	r.Len(jobs, 1)
	r.Equal(check.UID, jobs[0].CheckUID)
	r.NoError(conn.Close(websocket.StatusNormalClosure, ""))

	older := (&device{e: e, keys: keys}).connect(enrolled.AgentUID)
	claimJobs(t, older, agentcrypto.ClientFrame{Version: "0.77.0", Capabilities: []string{"check-type-http"}})

	agent, err = e.dbSvc.GetAgent(ctx, enrolled.AgentUID)
	r.NoError(err)
	r.Nil(agent.Description)
}

// What a board says on its connection replaces what it said at its enrollment.
func TestDescribeFromDevice(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	e := newEnv(t)
	board := e.newDevice()
	board.approve(time.Now().Add(time.Hour))

	status, resp := board.enroll()
	r.Equal(http.StatusOK, status)

	check := e.createCheck("web", []string{testRegion})
	conn := board.connect(resp.AgentUID)
	r.NoError(wsjson.Write(t.Context(), conn, agentcrypto.ClientFrame{
		Type: agentcrypto.MsgTypeDescribe, Device: "Acme Board", Software: "esp32-agent", Version: "0.2.0",
		CheckTypes: []string{"http"}, Capabilities: []string{models.CapabilityIPv4},
	}))

	jobs := claimJobs(t, conn, agentcrypto.ClientFrame{Version: "0.2.0"}).Jobs
	r.Len(jobs, 1)
	r.Equal(check.UID, jobs[0].CheckUID)

	agent, err := e.dbSvc.GetAgent(t.Context(), resp.AgentUID)
	r.NoError(err)
	r.Equal("Acme Board", agent.Description.Device)
	r.Equal([]string{"http"}, agent.Description.CheckTypes)
	r.False(agent.FollowsServerVersion())
	r.False(agent.Can(models.CapabilityStoredCredentials))
}
