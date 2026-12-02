package jobtypes_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/jobs/jobtypes"
)

// TestAgentSealingKeySweep: the hourly sweep clears a previous sealing key no
// blob lists (issue #1177 part B), and keeps one a sealed check still lists.
func TestAgentSealingKeySweep(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	jctx, dbSvc, orgUID := newAgentGCTestContext(t)
	now := time.Now()

	previousOf := func(uid string) *string {
		agent, err := dbSvc.GetAgent(ctx, uid)
		r.NoError(err)

		return agent.PreviousSealingPublicKey
	}

	seed := func(name string) (*models.Agent, string) {
		_, oldKey, err := credentials.GenerateSealingKeypair()
		r.NoError(err)

		agent := models.NewAgent(orgUID, "paris", name, "ed-"+name, "x-"+name, "fp-"+name)
		previous := oldKey
		agent.PreviousSealingPublicKey = &previous
		seedAgent(t, dbSvc, agent, &now, time.Hour)

		return agent, oldKey
	}

	unused, _ := seed("unused")
	listed, listedKey := seed("listed")

	sealed, err := credentials.SealForRecipients([]string{listedKey}, map[string]any{"password": "x"})
	r.NoError(err)

	check := models.NewCheck(orgUID, "sealed", "http")
	check.Config = models.JSONMap{"url": "https://acme.example.com"}
	check.ConfigSealed = &sealed
	r.NoError(dbSvc.CreateCheck(ctx, check))

	run, err := (&jobtypes.AgentSealingKeySweepJobDefinition{}).CreateJobRun(nil)
	r.NoError(err)
	r.NoError(run.Run(context.Background(), jctx))

	r.Nil(previousOf(unused.UID))
	r.NotNil(previousOf(listed.UID), "a blob still lists it")
}
