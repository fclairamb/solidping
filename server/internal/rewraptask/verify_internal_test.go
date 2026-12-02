package rewraptask

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/workertasks"
)

// storeFixture is a server on an SQLite database with one agent, a check
// sealed to it and a re-wrap task of that check.
type storeFixture struct {
	srv   *Server
	db    *sqlite.Service
	agent *models.Agent
	check *models.Check
	task  *models.WorkerTask
	// rewrapped is the check's blob re-sealed to the agent's key.
	rewrapped string
}

func newStoreFixture(t *testing.T) *storeFixture {
	t.Helper()
	r := require.New(t)
	ctx := t.Context()

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	org := models.NewOrganization("acme", "Acme")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	_, current, err := credentials.GenerateSealingKeypair()
	r.NoError(err)

	_, previous, err := credentials.GenerateSealingKeypair()
	r.NoError(err)

	agent := models.NewAgent(org.UID, "@dc1", "agent", "ed", current, "fp")
	agent.PreviousSealingPublicKey = &previous
	_, err = dbSvc.DB().NewInsert().Model(agent).Exec(ctx)
	r.NoError(err)

	secrets := map[string]any{"password": "s3cret"}

	old, err := credentials.SealForRecipients([]string{previous}, secrets)
	r.NoError(err)

	rewrapped, err := credentials.SealForRecipients([]string{current}, secrets)
	r.NoError(err)

	check := models.NewCheck(org.UID, "acme-api", "http")
	check.Regions = []string{"@dc1"}
	check.ConfigSealed = &old
	_, err = dbSvc.DB().NewInsert().Model(check).Exec(ctx)
	r.NoError(err)

	task := models.NewWorkerTask(org.UID, Kind, "@dc1")
	task.CheckUID = &check.UID
	task.TargetWorkerUID = &agent.UID
	task.Payload = models.JSONMap{}
	_, err = dbSvc.DB().NewInsert().Model(task).Exec(ctx)
	r.NoError(err)

	srv := Register(Deps{DB: dbSvc, Tasks: workertasks.NewService(dbSvc.DB())})

	return &storeFixture{srv: srv, db: dbSvc, agent: agent, check: check, task: task, rewrapped: rewrapped}
}

func TestSealedOnlyToAgent(t *testing.T) {
	t.Parallel()

	f := newStoreFixture(t)

	_, other, err := credentials.GenerateSealingKeypair()
	require.NoError(t, err)

	both, err := credentials.SealForRecipients(
		[]string{f.agent.SealingPublicKey, *f.agent.PreviousSealingPublicKey}, map[string]any{"a": "b"})
	require.NoError(t, err)

	withOther, err := credentials.SealForRecipients([]string{f.agent.SealingPublicKey, other}, map[string]any{"a": "b"})
	require.NoError(t, err)

	keyless := models.NewAgent(f.agent.OrgUID(), "@dc1", "keyless", "ed2", "", "fp2")
	_, err = f.db.DB().NewInsert().Model(keyless).Exec(t.Context())
	require.NoError(t, err)

	tests := []struct {
		name     string
		agentUID string
		envelope string
		want     bool
	}{
		{name: "current and previous keys", agentUID: f.agent.UID, envelope: both, want: true},
		{name: "current key only", agentUID: f.agent.UID, envelope: f.rewrapped, want: true},
		{name: "another key too", agentUID: f.agent.UID, envelope: withOther},
		{name: "no agent", agentUID: "", envelope: both},
		{name: "unreadable blob", agentUID: f.agent.UID, envelope: "not an envelope"},
		{name: "unknown agent", agentUID: "00000000-0000-0000-0000-000000000000", envelope: both},
		{name: "agent without a key", agentUID: keyless.UID, envelope: both},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			require.Equal(t, tt.want, f.srv.sealedOnlyToAgent(t.Context(), tt.agentUID, tt.envelope))
		})
	}
}

func TestStoreConfirmed(t *testing.T) {
	t.Parallel()

	t.Run("stored", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)
		f := newStoreFixture(t)

		code, err := f.srv.storeConfirmed(t.Context(), f.task, f.check, f.rewrapped)
		r.NoError(err)
		r.Empty(code)

		stored, err := f.db.GetCheck(t.Context(), f.check.OrganizationUID, f.check.UID)
		r.NoError(err)
		r.Equal(f.rewrapped, *stored.ConfigSealed)
	})

	t.Run("blob changed meanwhile", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)
		f := newStoreFixture(t)

		changed := *f.check
		stale := "a blob the check no longer has"
		changed.ConfigSealed = &stale

		code, err := f.srv.storeConfirmed(t.Context(), f.task, &changed, f.rewrapped)
		r.NoError(err)
		r.Equal(CodeCheckChanged, code)
	})

	t.Run("payload not saved", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)
		f := newStoreFixture(t)

		_, err := f.db.DB().ExecContext(t.Context(), `CREATE TRIGGER refuse_payload
			BEFORE UPDATE OF payload ON worker_tasks BEGIN SELECT RAISE(ABORT, 'payload refused'); END`)
		r.NoError(err)

		_, err = f.srv.storeConfirmed(t.Context(), f.task, f.check, f.rewrapped)
		r.ErrorContains(err, "payload refused")
	})

	t.Run("closed database", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)
		f := newStoreFixture(t)

		r.NoError(f.db.Close())

		_, err := f.srv.storeConfirmed(t.Context(), f.task, f.check, f.rewrapped)
		r.Error(err)
	})
}
