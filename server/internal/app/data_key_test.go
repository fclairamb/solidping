package app

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/crypto/datakey"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
)

func TestDirectWorkerCapabilityGate(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	r := require.New(t)

	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	live := now.Add(-time.Minute)
	stale := now.Add(-time.Hour)

	workers := []*models.Worker{
		{Slug: "new", Name: "new", LastActiveAt: &live, Capabilities: []string{credentials.DKIDCapability}},
		{Slug: "old-build", Name: "old-build", LastActiveAt: &live},
		{Slug: "gone", Name: "gone", LastActiveAt: &stale},
		{Slug: models.AgentWorkerSlugPrefix + "acme", Name: "agent:acme", LastActiveAt: &live},
		nil,
	}

	blockers, err := directWorkerCapabilityGate(fakeWorkerLister{workers: workers}, func() time.Time { return now })(
		ctx, credentials.DKIDCapability)
	r.NoError(err)
	r.Equal([]string{"old-build"}, blockers)

	_, err = directWorkerCapabilityGate(fakeWorkerLister{err: errListWorkers}, time.Now)(ctx, "dkid")
	r.ErrorIs(err, errListWorkers)
}

func TestRotateDataKeys(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	r := require.New(t)

	fix := newRotationFixture(ctx, t)

	cfg := &config.Config{}
	cfg.Encryption.MasterKey = b64Key(fix.oldKey)

	// One scope, and only one.
	_, err := RotateDataKeys(ctx, cfg, fix.raw, DataKeyScopes{}, false, 0)
	r.ErrorIs(err, ErrDataKeyScope)
	_, err = RotateDataKeys(ctx, cfg, fix.raw, DataKeyScopes{System: true, All: true}, false, 0)
	r.ErrorIs(err, ErrDataKeyScope)

	// No master key, or an unreadable one.
	_, err = RotateDataKeys(ctx, &config.Config{}, fix.raw, DataKeyScopes{All: true}, false, 0)
	r.ErrorIs(err, credentials.ErrDisabled)

	bad := &config.Config{}
	bad.Encryption.MasterKey = "!!!"
	_, err = RotateDataKeys(ctx, bad, fix.raw, DataKeyScopes{All: true}, false, 0)
	r.Error(err)

	_, err = RotateDataKeys(ctx, cfg, fix.raw, DataKeyScopes{Org: "nobody"}, false, 0)
	r.Error(err)

	// The fleet gate: a live worker that does not report dkid holds it back.
	workerUID := "0b7c1f7e-0000-4000-8000-000000000004"
	_, err = fix.raw.RegisterOrUpdateWorker(ctx, &models.Worker{UID: workerUID, Slug: "w-old", Name: "w-old"})
	r.NoError(err)
	r.NoError(fix.raw.UpdateWorkerHeartbeat(ctx, workerUID, nil, ""))

	_, err = RotateDataKeys(ctx, cfg, fix.raw, DataKeyScopes{All: true}, false, 0)
	r.ErrorIs(err, ErrDataKeyFleetGate)

	// --force skips it.
	results, err := RotateDataKeys(ctx, cfg, fix.raw, DataKeyScopes{Org: "acme"}, true, 0)
	r.NoError(err)
	r.Len(results, 1)
	r.Equal("acme", results[0].Scope)
	r.True(results[0].PreviousDeleted)

	// The org moved to a new data key: the envelope of the old dump no longer opens.
	svc, err := credentials.NewService(fix.oldKey, credentials.NewParamStore(fix.raw))
	r.NoError(err)

	_, err = svc.DecryptForOrg(ctx, fix.org.UID, fix.envelope)
	r.Error(err)

	// Without a gate blocker: --system, then --all (system + every org).
	_, err = fix.raw.DB().ExecContext(ctx, "DELETE FROM workers")
	r.NoError(err)

	results, err = RotateDataKeys(ctx, cfg, fix.raw, DataKeyScopes{System: true}, false, 0)
	r.NoError(err)
	r.Len(results, 1)
	r.Equal("system", results[0].Scope)

	results, err = RotateDataKeys(ctx, cfg, fix.raw, DataKeyScopes{All: true}, false, 0)
	r.NoError(err)
	r.Len(results, 2)

	sealer, err := credentials.NewSystemSealer(fix.oldKey, fix.raw)
	r.NoError(err)

	_, err = sealer.Open(ctx, fix.sealed)
	r.Error(err)
}

func TestRotateDataKeysNothingSealed(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	r := require.New(t)

	raw, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(raw.Initialize(ctx))
	t.Cleanup(func() { _ = raw.Close() })

	cfg := &config.Config{}
	cfg.Encryption.MasterKey = b64Key(randKey(t))

	// --all skips what has no data key; naming a scope that has none is an error.
	results, err := RotateDataKeys(ctx, cfg, raw, DataKeyScopes{All: true}, false, 0)
	r.NoError(err)
	r.Empty(results)

	_, err = RotateDataKeys(ctx, cfg, raw, DataKeyScopes{System: true}, false, 0)
	r.ErrorIs(err, datakey.ErrNoDataKey)

	// A scope that fails stops the run with its name.
	_, err = raw.DB().ExecContext(ctx, "DROP TABLE tls_storage")
	r.NoError(err)

	sealer, err := credentials.NewSystemSealer(mustDecode(t, cfg.Encryption.MasterKey), raw)
	r.NoError(err)
	_, err = sealer.Seal(ctx, map[string]any{"a": "b"})
	r.NoError(err)

	_, err = RotateDataKeys(ctx, cfg, raw, DataKeyScopes{System: true}, false, 0)
	r.ErrorContains(err, "rotate the data key of system")
}

func mustDecode(t *testing.T, encoded string) []byte {
	t.Helper()

	key, err := credentials.DecodeMasterKey(encoded)
	require.NoError(t, err)

	return key
}
