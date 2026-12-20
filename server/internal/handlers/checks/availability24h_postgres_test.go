package checks_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/postgres"
	entcore "github.com/fclairamb/solidping/server/internal/entitlements"
	"github.com/fclairamb/solidping/server/internal/handlers/checks"
	"github.com/fclairamb/solidping/server/internal/notifier"
	"github.com/fclairamb/solidping/server/internal/testsupport"
)

// Port for the availability24h embedded-Postgres suite. Distinct from every
// other _postgres_test.go port claimed in the repo (see the port-numbering
// comment in postgres_headroom_postgres_test.go, and portCheckStatsPG in
// stats_postgres_test.go), so the parallel suites never collide.
const portAvailability24hPG = 15502

// newAvailability24hPostgresDB boots a REAL embedded Postgres so the two
// tier-aligned SQL aggregates behind GetOrgAvailability are exercised on
// the production dialect — the CASE/SUM raw-tier query in particular is
// exactly the kind of thing SQLite tolerates more loosely than Postgres.
// Self-skips under -short (the default `make test` / CI mode) and on any
// embedded-startup error, mirroring the other _postgres_test.go files.
//
// Returns only the db.Service, not a checks.Service: each subtest below
// builds its own checks.Service over this shared connection so it can pin
// its own `now` via SetRegionHealthNowForTest without racing every other
// parallel subtest over one shared Service's clock field.
func newAvailability24hPostgresDB(t *testing.T) db.Service {
	t.Helper()

	if testing.Short() {
		t.Skip("skipping embedded-postgres test in -short mode")
	}

	ctx := t.Context()

	dbSvc, err := postgres.New(ctx, &postgres.Config{
		Embedded: true, Port: portAvailability24hPG, RunMode: "test",
	})
	if err != nil {
		testsupport.PostgresUnavailable(t, err)
	}

	t.Cleanup(func() { _ = dbSvc.Close() })

	if initErr := dbSvc.Initialize(ctx); initErr != nil {
		testsupport.PostgresInitFailed(t, initErr)
	}

	return dbSvc
}

// TestGetCheckStatsAvailability24h_Postgres is the Postgres twin of the
// SQLite suite: the very same table of cases (availability24hCases), run
// against the production dialect.
func TestGetCheckStatsAvailability24h_Postgres(t *testing.T) {
	t.Parallel()

	dbSvc := newAvailability24hPostgresDB(t)
	entSvc := entcore.NewService(dbSvc, entcore.DefaultsFor(config.DeploymentModeSelfHosted), 0)

	for i, tc := range availability24hCases() {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)
			ctx := t.Context()

			org := models.NewOrganization(fmt.Sprintf("pgavail24h-%d", i), "PG Availability Org")
			r.NoError(dbSvc.CreateOrganization(ctx, org))

			// Own Service instance per subtest: SetRegionHealthNowForTest
			// mutates a shared field, and subtests run in parallel.
			svc := checks.NewService(dbSvc, notifier.NewLocalEventNotifier(), disabledCreds(t), entSvc)
			now := time.Now().UTC()
			checks.SetRegionHealthNowForTest(svc, func() time.Time { return now })

			check := models.NewCheck(org.UID, fmt.Sprintf("pgavail24h-check-%d", i), "http")
			r.NoError(dbSvc.CreateCheck(ctx, check))

			tc.setup(ctx, t, dbSvc, org.UID, check.UID, now)

			stats, err := svc.GetCheckStats(ctx, org.Slug)
			r.NoError(err)

			requireAvailabilityCase(t, tc, stats)
		})
	}
}

// TestGetCheckStatsAvailability_ExcludeMaintenance_Postgres is the Postgres
// twin of the maintenance-exclusion test (spec 2026-12-09-01): same seeded
// raw + rollup rows, both modes of availability.exclude_maintenance.
func TestGetCheckStatsAvailability_ExcludeMaintenance_Postgres(t *testing.T) {
	t.Parallel()

	dbSvc := newAvailability24hPostgresDB(t)
	entSvc := entcore.NewService(dbSvc, entcore.DefaultsFor(config.DeploymentModeSelfHosted), 0)
	r := require.New(t)
	ctx := t.Context()

	org := models.NewOrganization("pgavail-maint", "PG Availability Maintenance")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	svc := checks.NewService(dbSvc, notifier.NewLocalEventNotifier(), disabledCreds(t), entSvc)
	now := time.Now().UTC()
	checks.SetRegionHealthNowForTest(svc, func() time.Time { return now })

	check := models.NewCheck(org.UID, "pgavail-maint-check", "http")
	r.NoError(dbSvc.CreateCheck(ctx, check))
	seedMaintenanceMix(ctx, t, dbSvc, org.UID, check.UID, now)

	stats, err := svc.GetCheckStats(ctx, org.Slug)
	r.NoError(err)
	r.NotNil(stats.Availability24h)
	r.InDelta(100.0, *stats.Availability24h, 0.001)

	r.NoError(dbSvc.SetOrgParameter(ctx, org.UID, models.ParamKeyAvailabilityExcludeMaintenance, false, false))

	stats, err = svc.GetCheckStats(ctx, org.Slug)
	r.NoError(err)
	r.NotNil(stats.Availability24h)
	r.InDelta(75.0, *stats.Availability24h, 0.001)
}

// TestSampleAvailability_Postgres is the Postgres twin of
// TestSampleAvailability_SQLite (spec 2026-12-16-21).
func TestSampleAvailability_Postgres(t *testing.T) {
	t.Parallel()

	runSampleAvailabilityScenario(t, newAvailability24hPostgresDB(t), "pg-samples-avail")
}
