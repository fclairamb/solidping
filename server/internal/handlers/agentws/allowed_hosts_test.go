package agentws_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	agentcrypto "github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// createJSCheck creates a js check in the agent's region.
func (e *env) createJSCheck(slug string, config models.JSONMap) *models.Check {
	e.t.Helper()

	check := models.NewCheck(e.org.UID, slug, "js")
	check.Config = config
	check.Regions = []string{testRegion}
	require.NoError(e.t, e.dbSvc.CreateCheck(e.t.Context(), check))

	return check
}

// A js check with allowedHosts is never dispatched to an agent that does not
// report the capability (spec 2026-12-17-33): the check gets an error result
// saying so. A js check without the list still goes to it.
func TestAllowedHostsJobNotDispatchedToAnOlderAgent(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	e := newEnv(t)

	held := e.createJSCheck("held", models.JSONMap{
		"script": "return {status: 'up'}", "allowedHosts": []any{"acme.com"},
	})
	plain := e.createJSCheck("plain", models.JSONMap{"script": "return {status: 'up'}"})

	conn, _, _ := e.enroll(e.mintToken(), "old-agent")

	jobs := roundTrip(t, conn, agentcrypto.ClientFrame{
		Type: agentcrypto.MsgTypeClaim, ID: "c1", MaxJobs: 10,
		Capabilities: []string{"ipv4", "check-type-js"},
	})
	r.Equal(agentcrypto.MsgTypeJobs, jobs.Type)
	r.Len(jobs.Jobs, 1)
	r.Equal(plain.UID, jobs.Jobs[0].CheckUID)

	results, err := e.dbSvc.GetLastResultForChecks(t.Context(), e.org.UID, []string{held.UID})
	r.NoError(err)

	got, ok := results[held.UID]
	r.True(ok, "the refusal is reported on the check")
	r.Equal(int(models.ResultStatusError), *got.Status)
	r.Contains(got.Output["error"], "does not support allowedHosts")
}

// An agent reporting the capability gets the job.
func TestAllowedHostsJobDispatchedToACapableAgent(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	e := newEnv(t)

	held := e.createJSCheck("held", models.JSONMap{
		"script": "return {status: 'up'}", "allowedHosts": []any{"acme.com"},
	})

	conn, _, _ := e.enroll(e.mintToken(), "new-agent")

	jobs := roundTrip(t, conn, agentcrypto.ClientFrame{
		Type: agentcrypto.MsgTypeClaim, ID: "c1", MaxJobs: 10,
		Capabilities: []string{"ipv4", "check-type-js", models.CapabilityJSAllowedHosts},
	})
	r.Len(jobs.Jobs, 1)
	r.Equal(held.UID, jobs.Jobs[0].CheckUID)
}
