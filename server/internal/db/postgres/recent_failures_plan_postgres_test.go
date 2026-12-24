package postgres

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/testsupport"
)

// TestListRecentFailuresUsesFailedIndex_Postgres is the plan check of spec
// 2026-12-24-01: ranking the checks and picking their newest failed runs ride
// results_raw_failed_idx, and nothing scans results.
func TestListRecentFailuresUsesFailedIndex_Postgres(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := require.New(t)

	s := newTier1ServicePG(t, testsupport.FreePort(t))

	var target *models.Organization

	for i := range 5 {
		org := models.NewOrganization(fmt.Sprintf("fail-plan-org-%d", i), fmt.Sprintf("Fail Plan Org %d", i))
		r.NoError(s.CreateOrganization(ctx, org))

		if i == 0 {
			target = org
		}

		for j := range 4 {
			check := models.NewCheck(org.UID, fmt.Sprintf("fail-plan-check-%d-%d", i, j), "http")
			r.NoError(s.CreateCheck(ctx, check))
			seedPlanRaw(ctx, t, s, org.UID, check.UID, 8_640)
		}
	}

	// One run in a hundred failed.
	_, err := s.db.ExecContext(ctx,
		`UPDATE results SET status = 4 WHERE uid IN (
			SELECT uid FROM (SELECT uid, row_number() OVER (ORDER BY uid) AS n FROM results) numbered
			WHERE n % 100 = 0)`)
	r.NoError(err)

	_, err = s.db.ExecContext(ctx, "VACUUM (ANALYZE) results")
	r.NoError(err)

	_, err = s.db.ExecContext(ctx, "ANALYZE checks")
	r.NoError(err)

	capture := &sqlCapture{}
	s.db.AddQueryHook(capture)

	rows, total, err := s.ListRecentFailures(ctx, target.UID, nil, &models.RecentFailuresOptions{
		Since: time.Now().UTC().Add(-24 * time.Hour), Limit: 10, PerCheck: 5, ExcludeMaintenance: true,
	})
	r.NoError(err)
	r.Equal(4, total)
	r.Len(rows, 4)

	capture.mu.Lock()
	sqls := append([]string(nil), capture.sqls...)
	capture.mu.Unlock()

	r.Len(sqls, 3, "rank, pick, load")

	for idx, sql := range sqls {
		plan := explainSQL(ctx, t, s, sql)
		t.Logf("%s\n%s", sql, plan)

		r.NotContains(plan, "Seq Scan on results", "must not seq-scan results (plan:\n%s)", plan)

		// The last statement loads the picked rows by primary key.
		if idx < 2 {
			r.Contains(plan, "results_raw_failed_idx", "plan:\n%s", plan)
		}
	}
}
