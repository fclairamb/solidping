package postgres

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/testsupport"
)

// TestSetAgentParameters_Postgres proves the jsonb parameters column round-trips
// on the agent and its worker row, that the live-worker read carries it, and
// that clearing the last parameter stores NULL.
func TestSetAgentParameters_Postgres(t *testing.T) {
	t.Parallel()

	if testing.Short() {
		t.Skip("skipping embedded-postgres test in -short mode")
	}

	ctx := t.Context()
	r := require.New(t)

	s, err := New(ctx, &Config{
		Embedded: true,
		Port:     testsupport.FreePort(t),
		RunMode:  runModeTest,
	})
	if err != nil {
		testsupport.PostgresUnavailable(t, err)
	}
	t.Cleanup(func() { _ = s.Close() })

	if initErr := s.Initialize(ctx); initErr != nil {
		testsupport.PostgresInitFailed(t, initErr)
	}

	org := models.NewOrganization("agent-params-pg", "Acme")
	r.NoError(s.CreateOrganization(ctx, org))

	agent := models.NewAgent(org.UID, "@acme/dc1", "dc1", "ed", "x", "fp-params")
	_, err = s.db.NewInsert().Model(agent).Exec(ctx)
	r.NoError(err)

	now := time.Now()
	worker, err := s.RegisterOrUpdateWorker(ctx, &models.Worker{
		UID: uuid.New().String(), Slug: "agent-params", Name: "agent-params",
	})
	r.NoError(err)

	seconds := 180
	r.NoError(s.SetAgentParameters(ctx, agent.UID, worker.UID, &models.AgentParameters{MaxIdleSeconds: &seconds}))

	got, err := s.GetAgent(ctx, agent.UID)
	r.NoError(err)
	r.NotNil(got.MaxIdleSeconds())
	r.Equal(180, *got.MaxIdleSeconds())

	live, err := s.ListLiveWorkers(ctx, now.Add(-time.Hour))
	r.NoError(err)

	var found *models.Worker

	for _, w := range live {
		if w.UID == worker.UID {
			found = w
		}
	}

	r.NotNil(found, "the worker is live")
	r.NotNil(found.MaxIdleSeconds())
	r.Equal(180, *found.MaxIdleSeconds())

	r.NoError(s.SetAgentParameters(ctx, agent.UID, worker.UID, &models.AgentParameters{}))

	got, err = s.GetAgent(ctx, agent.UID)
	r.NoError(err)
	r.Nil(got.Parameters, "no parameter left is stored as NULL")
}

// TestSetAgentDescription_Postgres proves that the jsonb column keeps "never
// described" (NULL) apart from "described, with nothing in its lists".
func TestSetAgentDescription_Postgres(t *testing.T) {
	t.Parallel()

	if testing.Short() {
		t.Skip("skipping embedded-postgres test in -short mode")
	}

	ctx := t.Context()
	r := require.New(t)

	s, err := New(ctx, &Config{
		Embedded: true,
		Port:     testsupport.FreePort(t),
		RunMode:  runModeTest,
	})
	if err != nil {
		testsupport.PostgresUnavailable(t, err)
	}
	t.Cleanup(func() { _ = s.Close() })

	if initErr := s.Initialize(ctx); initErr != nil {
		testsupport.PostgresInitFailed(t, initErr)
	}

	org := models.NewOrganization("agent-caps-pg", "Acme")
	r.NoError(s.CreateOrganization(ctx, org))

	agent := models.NewAgent(org.UID, "@dc1", "board", "ed", "", "fp-caps")
	_, err = s.db.NewInsert().Model(agent).Exec(ctx)
	r.NoError(err)

	stored, err := s.GetAgent(ctx, agent.UID)
	r.NoError(err)
	r.Nil(stored.Description)

	for _, description := range []*models.AgentDescription{
		{Software: "esp32-agent", CheckTypes: []string{}, Capabilities: []string{}},
		{
			Device: "Acme Board", Software: "esp32-agent",
			CheckTypes: []string{"http"}, Capabilities: []string{models.CapabilityIPv4},
		},
		nil,
	} {
		r.NoError(db.SetAgentDescription(ctx, s.db, agent, description))

		stored, err = s.GetAgent(ctx, agent.UID)
		r.NoError(err)
		r.Equal(description, stored.Description)
	}
}
