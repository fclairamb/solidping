package jobtypes_test

import (
	"encoding/json"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
	"github.com/fclairamb/solidping/server/internal/jobs/jobtypes"
	"github.com/fclairamb/solidping/server/internal/signingkeys"
	"github.com/fclairamb/solidping/server/internal/signingring"
)

func TestSigningKeyMaintenanceRotatesAndCleansUp(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()

	store, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(store.Initialize(ctx))
	t.Cleanup(func() { _ = store.Close() })

	now := time.Now()
	ring := signingring.New(store, models.SigningKeyTypeSession, time.Hour)
	ring.SetClock(func() time.Time { return now })
	r.NoError(ring.Bootstrap(ctx, ""))

	linkRing := signingring.New(store, models.SigningKeyTypeLink, 48*time.Hour)
	linkRing.SetClock(func() time.Time { return now })
	r.NoError(linkRing.Bootstrap(ctx, ""))

	first, err := ring.Active(ctx)
	r.NoError(err)

	firstLink, err := linkRing.Active(ctx)
	r.NoError(err)

	cfg := &config.Config{}
	cfg.Auth.Keys = ring
	cfg.Auth.LinkKeys = linkRing
	cfg.Auth.SigningKeyRotationInterval = 24 * time.Hour

	def := &jobtypes.SigningKeyMaintenanceJobDefinition{}
	r.Equal(jobdef.JobTypeSigningKeyMaintenance, def.Type())

	run, err := def.CreateJobRun(json.RawMessage(`{}`))
	r.NoError(err)

	_, err = def.CreateJobRun(json.RawMessage(`{`))
	r.Error(err)

	jctx := &jobdef.JobContext{AppConfig: cfg, Logger: slog.Default()}

	// Young key: nothing happens.
	r.NoError(run.Run(ctx, jctx))

	active, err := ring.Active(ctx)
	r.NoError(err)
	r.Equal(first.KID, active.KID)

	// Past the interval the key rotates; past the retention the old one is deleted.
	now = now.Add(25 * time.Hour)
	r.NoError(run.Run(ctx, jctx))

	active, err = ring.Active(ctx)
	r.NoError(err)
	r.NotEqual(first.KID, active.KID)

	activeLink, err := linkRing.Active(ctx)
	r.NoError(err)
	r.NotEqual(firstLink.KID, activeLink.KID, "the link ring rotates too")

	now = now.Add(2 * time.Hour)
	cfg.Auth.SigningKeyRotationInterval = 0
	r.NoError(run.Run(ctx, jctx))

	_, err = ring.Lookup(ctx, first.KID)
	r.ErrorIs(err, signingkeys.ErrUnknownKey)

	infos, err := ring.List(ctx)
	r.NoError(err)
	r.Len(infos, 1)

	// The retired link key outlives the session one: its retention is longer.
	_, err = linkRing.Lookup(ctx, firstLink.KID)
	r.NoError(err)

	// A process with no ring (static key) or no config just reschedules.
	r.NoError(run.Run(ctx, &jobdef.JobContext{AppConfig: &config.Config{}, Logger: slog.Default()}))
	r.NoError(run.Run(ctx, &jobdef.JobContext{Logger: slog.Default()}))
}

func TestSigningKeyMaintenanceRetriesOnStoreFailure(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()

	store, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(store.Initialize(ctx))

	ring := signingring.New(store, models.SigningKeyTypeSession, time.Hour)
	r.NoError(ring.Bootstrap(ctx, ""))
	r.NoError(store.Close())

	cfg := &config.Config{}
	cfg.Auth.Keys = ring
	cfg.Auth.SigningKeyRotationInterval = time.Hour

	run, err := (&jobtypes.SigningKeyMaintenanceJobDefinition{}).CreateJobRun(nil)
	r.NoError(err)

	err = run.Run(ctx, &jobdef.JobContext{AppConfig: cfg, Logger: slog.Default()})
	r.Error(err)
}
