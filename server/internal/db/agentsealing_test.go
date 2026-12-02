package db_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
)

// sealingFixture is an SQLite database with one org and one agent whose
// current sealing key is current.
type sealingFixture struct {
	svc     *sqlite.Service
	org     *models.Organization
	agent   *models.Agent
	current string
}

func newSealingFixture(t *testing.T) *sealingFixture {
	t.Helper()
	r := require.New(t)
	ctx := t.Context()

	svc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(svc.Initialize(ctx))
	t.Cleanup(func() { _ = svc.Close() })

	org := models.NewOrganization("acme", "Acme")
	r.NoError(svc.CreateOrganization(ctx, org))

	current := newSealingKey(t)
	agent := models.NewAgent(org.UID, "@dc1", "agent", "ed", current, "fp")
	_, err = svc.DB().NewInsert().Model(agent).Exec(ctx)
	r.NoError(err)

	return &sealingFixture{svc: svc, org: org, agent: agent, current: current}
}

func newSealingKey(t *testing.T) string {
	t.Helper()

	_, recipient, err := credentials.GenerateSealingKeypair()
	require.NoError(t, err)

	return recipient
}

func (f *sealingFixture) reload(t *testing.T) *models.Agent {
	t.Helper()

	var agent models.Agent
	require.NoError(t, f.svc.DB().NewSelect().Model(&agent).Where("uid = ?", f.agent.UID).Scan(t.Context()))

	return &agent
}

// exec runs raw SQL on the fixture's database (triggers, drops).
func (f *sealingFixture) exec(t *testing.T, query string) {
	t.Helper()

	_, err := f.svc.DB().ExecContext(t.Context(), query)
	require.NoError(t, err)
}

// refuseHistoryOf makes every history insert of recipient's fingerprint fail.
func (f *sealingFixture) refuseHistoryOf(t *testing.T, recipient string) {
	t.Helper()

	f.exec(t, `CREATE TRIGGER refuse_history BEFORE INSERT ON agent_sealing_key_history
		WHEN NEW.fingerprint = '`+credentials.RecipientFingerprint(recipient)+`'
		BEGIN SELECT RAISE(ABORT, 'history refused'); END`)
}

func (f *sealingFixture) sealedCheck(t *testing.T, slug, envelope string) {
	t.Helper()

	check := models.NewCheck(f.org.UID, slug, "http")
	check.ConfigSealed = &envelope
	_, err := f.svc.DB().NewInsert().Model(check).Exec(t.Context())
	require.NoError(t, err)
}

func TestAgentSealingKeyLifecycle(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := t.Context()
	f := newSealingFixture(t)
	idb := f.svc.DB()
	now := time.Now().UTC()

	r.NoError(db.RecordAgentSealingKey(ctx, idb, "", f.current, now), "nothing to record")
	r.NoError(db.RecordAgentSealingKey(ctx, idb, f.agent.UID, "", now), "nothing to record")

	// Rotation: only while the old key is current.
	rotated := newSealingKey(t)

	ok, err := db.RotateAgentSealingKey(ctx, idb, f.agent.UID, "not-the-current-key", rotated, now)
	r.NoError(err)
	r.False(ok, "another rotation won")

	ok, err = db.RotateAgentSealingKey(ctx, idb, f.agent.UID, f.current, rotated, now)
	r.NoError(err)
	r.True(ok)

	agent := f.reload(t)
	r.Equal(rotated, agent.SealingPublicKey)
	r.NotNil(agent.PreviousSealingPublicKey)
	r.Equal(f.current, *agent.PreviousSealingPublicKey)

	for _, key := range []string{f.current, rotated} {
		used, usedErr := db.AgentSealingKeyUsed(ctx, idb, f.agent.UID, credentials.RecipientFingerprint(key))
		r.NoError(usedErr)
		r.True(used, "both keys are in the history")
	}

	// Next key: only while the current key matches.
	next := newSealingKey(t)

	ok, err = db.SetAgentNextSealingKey(ctx, idb, f.agent.UID, f.current, next, now)
	r.NoError(err)
	r.False(ok, "the current key moved on")

	ok, err = db.SetAgentNextSealingKey(ctx, idb, f.agent.UID, rotated, next, now)
	r.NoError(err)
	r.True(ok)
	r.Equal(next, f.reload(t).NextSealingKey())

	// Adoption: only an agent without a current key adopts one.
	ok, err = db.AdoptAgentSealingKey(ctx, idb, f.agent.UID, next, now)
	r.NoError(err)
	r.False(ok, "the agent has a current key")

	r.NoError(db.DeferAgentSealingKey(ctx, idb, f.agent.UID, rotated, now))

	agent = f.reload(t)
	r.Empty(agent.SealingPublicKey)
	r.Equal(rotated, agent.NextSealingKey())

	ok, err = db.AdoptAgentSealingKey(ctx, idb, f.agent.UID, next, now)
	r.NoError(err)
	r.True(ok)

	agent = f.reload(t)
	r.Equal(next, agent.SealingPublicKey)
	r.Empty(agent.NextSealingKey())
}

func TestChecksSealedToFingerprint(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := t.Context()
	f := newSealingFixture(t)
	idb := f.svc.DB()

	envelope, err := credentials.SealForRecipients([]string{f.current}, map[string]any{"password": "s3cret"})
	r.NoError(err)

	f.sealedCheck(t, "sealed", envelope)
	f.sealedCheck(t, "garbage", "not an envelope")

	fingerprint := credentials.RecipientFingerprint(f.current)

	checks, err := db.ChecksSealedToFingerprint(ctx, idb, f.org.UID, fingerprint)
	r.NoError(err)
	r.Len(checks, 1, "an unreadable blob is skipped")
	r.Equal("sealed", *checks[0].Slug)

	for _, args := range [][2]string{{"", fingerprint}, {f.org.UID, ""}} {
		none, noneErr := db.ChecksSealedToFingerprint(ctx, idb, args[0], args[1])
		r.NoError(noneErr)
		r.Nil(none)
	}

	inUse, err := db.SealingKeyInUse(ctx, idb, f.org.UID, credentials.RecipientFingerprint(newSealingKey(t)))
	r.NoError(err)
	r.False(inUse)
}

// TestAgentSealingKeyHistoryWriteFails: a key the history refuses fails the
// operation that registers it.
func TestAgentSealingKeyHistoryWriteFails(t *testing.T) {
	t.Parallel()

	now := time.Now().UTC()

	tests := []struct {
		name string
		run  func(t *testing.T, f *sealingFixture) error
	}{
		{
			name: "record",
			run: func(t *testing.T, f *sealingFixture) error {
				t.Helper()
				f.refuseHistoryOf(t, f.current)

				return db.RecordAgentSealingKey(t.Context(), f.svc.DB(), f.agent.UID, f.current, now)
			},
		},
		{
			name: "rotate, old key",
			run: func(t *testing.T, f *sealingFixture) error {
				t.Helper()
				f.refuseHistoryOf(t, f.current)
				_, err := db.RotateAgentSealingKey(t.Context(), f.svc.DB(), f.agent.UID, f.current, newSealingKey(t), now)

				return err
			},
		},
		{
			name: "rotate, new key",
			run: func(t *testing.T, f *sealingFixture) error {
				t.Helper()
				rotated := newSealingKey(t)
				f.refuseHistoryOf(t, rotated)
				_, err := db.RotateAgentSealingKey(t.Context(), f.svc.DB(), f.agent.UID, f.current, rotated, now)

				return err
			},
		},
		{
			name: "next key",
			run: func(t *testing.T, f *sealingFixture) error {
				t.Helper()
				next := newSealingKey(t)
				f.refuseHistoryOf(t, next)
				_, err := db.SetAgentNextSealingKey(t.Context(), f.svc.DB(), f.agent.UID, f.current, next, now)

				return err
			},
		},
		{
			name: "adopt",
			run: func(t *testing.T, f *sealingFixture) error {
				t.Helper()
				require.NoError(t, db.DeferAgentSealingKey(t.Context(), f.svc.DB(), f.agent.UID, f.current, now))
				adopted := newSealingKey(t)
				f.refuseHistoryOf(t, adopted)
				_, err := db.AdoptAgentSealingKey(t.Context(), f.svc.DB(), f.agent.UID, adopted, now)

				return err
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := tt.run(t, newSealingFixture(t))
			require.ErrorContains(t, err, "history refused")
		})
	}
}

// TestAgentSealingKeyHelpersOnAClosedDatabase: every helper reports a
// database failure.
func TestAgentSealingKeyHelpersOnAClosedDatabase(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := t.Context()
	f := newSealingFixture(t)
	idb := f.svc.DB()
	now := time.Now().UTC()
	key := newSealingKey(t)
	fingerprint := credentials.RecipientFingerprint(key)

	r.NoError(f.svc.Close())

	r.Error(db.RecordAgentSealingKey(ctx, idb, f.agent.UID, key, now))

	_, err := db.AgentSealingKeyUsed(ctx, idb, f.agent.UID, fingerprint)
	r.Error(err)

	_, err = db.RotateAgentSealingKey(ctx, idb, f.agent.UID, f.current, key, now)
	r.Error(err)

	_, err = db.SealingKeyInUse(ctx, idb, f.org.UID, fingerprint)
	r.Error(err)

	_, err = db.ClearUnusedPreviousSealingKeys(ctx, idb, f.org.UID)
	r.Error(err)

	_, err = db.SetAgentNextSealingKey(ctx, idb, f.agent.UID, f.current, key, now)
	r.Error(err)

	_, err = db.AdoptAgentSealingKey(ctx, idb, f.agent.UID, key, now)
	r.Error(err)

	r.Error(db.DeferAgentSealingKey(ctx, idb, f.agent.UID, f.current, now))
}

// TestClearUnusedPreviousSealingKeysFailures: a failure to list the checks
// or to clear the key stops the sweep with an error.
func TestClearUnusedPreviousSealingKeysFailures(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		breakage string
		want     string
	}{
		{name: "checks unreadable", breakage: `DROP TABLE checks`, want: "list sealed checks"},
		{
			name: "clear refused",
			breakage: `CREATE TRIGGER refuse_clear BEFORE UPDATE ON agents
				BEGIN SELECT RAISE(ABORT, 'clear refused'); END`,
			want: "clear previous sealing key",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)
			ctx := t.Context()
			f := newSealingFixture(t)

			ok, err := db.RotateAgentSealingKey(ctx, f.svc.DB(), f.agent.UID, f.current, newSealingKey(t),
				time.Now().UTC())
			r.NoError(err)
			r.True(ok)

			f.exec(t, tt.breakage)

			cleared, err := db.ClearUnusedPreviousSealingKeys(ctx, f.svc.DB(), f.org.UID)
			r.ErrorContains(err, tt.want)
			r.Empty(cleared)
			r.NotNil(f.reload(t).PreviousSealingPublicKey)
		})
	}
}

// TestEnrollAgentHistoryWriteFails: an enrollment whose key the history
// refuses fails whole, leaving no agent behind.
func TestEnrollAgentHistoryWriteFails(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := t.Context()
	f := newSealingFixture(t)

	key := newSealingKey(t)
	f.refuseHistoryOf(t, key)

	hash := mintSystemToken(ctx, t, f.svc, "sealing-eu-west-1")

	_, err := f.svc.EnrollAgent(ctx, hash, "refused", "ed-refused", key, "fp-refused")
	r.ErrorContains(err, "history refused")

	count, err := f.svc.DB().NewSelect().Model((*models.Agent)(nil)).Where("name = ?", "refused").Count(ctx)
	r.NoError(err)
	r.Zero(count)
}
