package db_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/postgres"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/testsupport"
)

// portIncidentTargetsPG is distinct from every other embedded-Postgres port.
const portIncidentTargetsPG = 15996

func TestIncidentTargetsBackfill_SQLite(t *testing.T) {
	t.Parallel()

	svc, err := sqlite.New(t.Context(), sqlite.Config{DataDir: t.TempDir()})
	require.NoError(t, err)
	t.Cleanup(func() { _ = svc.Close() })
	require.NoError(t, svc.Initialize(t.Context()))

	testIncidentTargetsBackfill(t, svc, svc.DB(), filepath.Join("sqlite", "migrations"))
}

func TestIncidentTargetsBackfill_Postgres(t *testing.T) {
	t.Parallel()

	if testing.Short() {
		t.Skip("skipping embedded-postgres test in -short mode")
	}

	ctx := t.Context()

	svc, err := postgres.New(ctx, &postgres.Config{Embedded: true, Port: portIncidentTargetsPG, RunMode: "test"})
	if err != nil {
		testsupport.PostgresUnavailable(t, err)
	}

	t.Cleanup(func() { _ = svc.Close() })

	if initErr := svc.Initialize(ctx); initErr != nil {
		testsupport.PostgresInitFailed(t, initErr)
	}

	testIncidentTargetsBackfill(t, svc, svc.DB(), filepath.Join("postgres", "migrations"))
}

// testIncidentTargetsBackfill pins the 051 backfill (spec 2026-12-07-01): a
// declared incident written before the table existed, naming one check and
// one group on the incident row, gets one target row for each, and running
// the migration a second time adds nothing.
func testIncidentTargetsBackfill(t *testing.T, svc db.Service, bunDB *bun.DB, migrationsDir string) {
	t.Helper()

	r := require.New(t)
	ctx := t.Context()

	org := models.NewOrganization("backfill-org", "Backfill Org")
	r.NoError(svc.CreateOrganization(ctx, org))

	check := models.NewCheck(org.UID, "backfill-check", "http")
	r.NoError(svc.CreateCheck(ctx, check))

	group := models.NewCheckGroup(org.UID, "Backfill", "backfill-group")
	r.NoError(svc.CreateCheckGroup(ctx, group))

	// As the previous release wrote it: the targets on the incident row only.
	declared := models.NewIncident(org.UID, check.UID, time.Now(), "legacy declared")
	declared.Source = models.IncidentSourceDeclared
	declared.CheckGroupUID = &group.UID
	r.NoError(svc.CreateIncident(ctx, declared))

	// A check incident is not a declared one: never backfilled.
	auto := models.NewIncident(org.UID, check.UID, time.Now(), "automatic")
	r.NoError(svc.CreateIncident(ctx, auto))

	up, err := os.ReadFile(filepath.Join(migrationsDir, "052_v0_66_0.tx.up.sql"))
	r.NoError(err)

	// Replay the incident-targets section only: the later sections of this
	// migration add columns, which SQLite cannot re-run.
	section, _, _ := strings.Cut(string(up), "-- SECTION: scheduling-review (spec")

	for range 2 {
		_, err = bunDB.ExecContext(ctx, section)
		r.NoError(err)

		targets, listErr := svc.ListIncidentTargets(ctx, declared.UID)
		r.NoError(listErr)
		r.Len(targets, 2)

		autoTargets, listErr := svc.ListIncidentTargets(ctx, auto.UID)
		r.NoError(listErr)
		r.Empty(autoTargets)
	}
}
