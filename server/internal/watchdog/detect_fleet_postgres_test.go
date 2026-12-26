package watchdog

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/postgres"
	"github.com/fclairamb/solidping/server/internal/testsupport"
)

// TestFleetWindowQueryReadsOnlyItsHours_Postgres is the plan regression for a
// watchdog run that timed out: filtering `results` on period_start alone made
// Postgres walk every raw row of the instance (no index leads with
// period_start) to count two hours of them, so the detector went blind exactly
// when the database was slow.
//
// The old query runs next to the new one, as the control that both count the
// same rows. Its cost is not compared: PostgreSQL 18 can skip-scan the index for
// it, older versions cannot.
func TestFleetWindowQueryReadsOnlyItsHours_Postgres(t *testing.T) {
	t.Parallel()

	if testing.Short() {
		t.Skip("skipping embedded-postgres test in -short mode")
	}

	ctx := t.Context()
	r := require.New(t)

	svc, err := postgres.New(ctx, &postgres.Config{Embedded: true, Port: testsupport.FreePort(t)})
	if err != nil {
		testsupport.PostgresUnavailable(t, err)
	}

	t.Cleanup(func() { _ = svc.Close() })

	if initErr := svc.Initialize(ctx); initErr != nil {
		testsupport.PostgresInitFailed(t, initErr)
	}

	org := models.NewOrganization("fleet-plan-org", "Fleet Plan Org")
	r.NoError(svc.CreateOrganization(ctx, org))

	// 40 checks, one raw row every 30 s over 26 h: about 125,000 rows, of which
	// the two compared hours hold 9,600.
	for i := range 40 {
		check := models.NewCheck(org.UID, "fleet-plan-"+strconv.Itoa(i), "http")
		r.NoError(svc.CreateCheck(ctx, check))

		_, err = svc.DB().ExecContext(ctx,
			`INSERT INTO results (organization_uid, check_uid, period_type, period_start, region, status, duration)
			 SELECT ?, ?, 'raw', now() - (i * interval '30 seconds'), 'eu', 3, 42
			 FROM generate_series(1, 3120) AS i`, org.UID, check.UID)
		r.NoError(err)
	}

	_, err = svc.DB().ExecContext(ctx, "VACUUM ANALYZE results")
	r.NoError(err)

	windows := fleetWindowsAt(time.Now().UTC())
	query := fleetWindowQuery(svc.DB(), windows)
	previous := svc.DB().NewSelect().
		TableExpr("results").
		ColumnExpr("SUM(CASE WHEN period_start >= ? THEN 1 ELSE 0 END) AS current", windows.currentStart).
		ColumnExpr("SUM(CASE WHEN period_start < ? THEN 1 ELSE 0 END) AS baseline", windows.baselineEnd).
		Where("period_type = ?", models.PeriodTypeRaw).
		Where("((period_start >= ? AND period_start < ?) OR (period_start >= ? AND period_start < ?))",
			windows.currentStart, windows.currentEnd, windows.baselineStart, windows.baselineEnd)

	var got, want fleetWindowRow

	r.NoError(query.Scan(ctx, &got))
	r.NoError(previous.Scan(ctx, &want))
	r.Equal(want, got)
	r.Equal(fleetWindowRow{Current: 4800, Baseline: 4800}, got)

	plan := explainFleetQuery(ctx, t, svc.DB(), query)
	r.NotContains(plan, "Seq Scan on results", plan)
	r.NotContains(plan, "Rows Removed by Filter", "every row read must be a row counted:\n%s", plan)
	r.Len(seekedByCheck.FindAllString(plan, -1), 2,
		"each window must seek results_raw_idx check by check, not by time alone:\n%s", plan)

	previousPlan := explainFleetQuery(ctx, t, svc.DB(), previous)
	r.NotRegexp(seekedByCheck, previousPlan, "control: time alone gives the index nothing to seek a check with")
}

// seekedByCheck matches an index condition bounded by the check, which is the
// column results_raw_idx has before period_start.
var seekedByCheck = regexp.MustCompile(`Index Cond: .*check_uid = c\.uid.*period_start >=`)

func explainFleetQuery(ctx context.Context, t *testing.T, idb bun.IDB, query *bun.SelectQuery) string {
	t.Helper()

	var lines []string

	require.NoError(t, idb.NewRaw("EXPLAIN (ANALYZE, BUFFERS) "+query.String()).Scan(ctx, &lines))

	return strings.Join(lines, "\n")
}
