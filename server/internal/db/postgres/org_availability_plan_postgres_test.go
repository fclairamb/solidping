package postgres

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/testsupport"
)

// sqlCapture is a bun query hook that records the statements GetOrgAvailability
// really runs, so the plan test explains production SQL and cannot drift from it.
type sqlCapture struct {
	mu   sync.Mutex
	sqls []string
}

func (c *sqlCapture) BeforeQuery(ctx context.Context, _ *bun.QueryEvent) context.Context {
	return ctx
}

func (c *sqlCapture) AfterQuery(_ context.Context, event *bun.QueryEvent) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.sqls = append(c.sqls, event.Query)
}

// TestGetOrgAvailabilityUsesOrgPeriodIndexes_Postgres is the plan regression for
// spec 2026-12-02-09: both tier queries behind the dashboard availability KPI
// are org-wide time ranges, which the (org, check, time) partial indexes cannot
// serve, so they used to seq-scan the whole `results` table (2.7 s + 4.4 s,
// fclairamb/solidping-business#140). Migration 048 adds org+time indexes.
func TestGetOrgAvailabilityUsesOrgPeriodIndexes_Postgres(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := require.New(t)

	s := newTier1ServicePG(t, testsupport.FreePort(t))

	// Several orgs, so the target is a small slice of the table and an index is
	// the planner's genuine choice.
	var target *models.Organization

	for i := range 5 {
		org := models.NewOrganization(fmt.Sprintf("avail-plan-org-%d", i), fmt.Sprintf("Avail Plan Org %d", i))
		r.NoError(s.CreateOrganization(ctx, org))

		if i == 0 {
			target = org
		}

		for j := range 4 {
			check := models.NewCheck(org.UID, fmt.Sprintf("avail-plan-check-%d-%d", i, j), "http")
			r.NoError(s.CreateCheck(ctx, check))
			seedPlanRaw(ctx, t, s, org.UID, check.UID, 8_640)
			seedPlanRollups(ctx, t, s, org.UID, check.UID, 30)
		}
	}

	_, err := s.db.ExecContext(ctx, "VACUUM (ANALYZE) results")
	r.NoError(err)

	capture := &sqlCapture{}
	s.db.AddQueryHook(capture)

	counts, err := s.GetOrgAvailability(ctx, target.UID, time.Now().UTC(),
		[]time.Duration{24 * time.Hour, 7 * 24 * time.Hour, 30 * 24 * time.Hour}, false)
	r.NoError(err)
	r.Len(counts, 3)
	r.Positive(counts[0].Total)

	capture.mu.Lock()
	sqls := append([]string(nil), capture.sqls...)
	capture.mu.Unlock()

	r.Len(sqls, 2, "GetOrgAvailability issues one aggregate per tier")

	wantIndex := map[string]string{
		"period_type = 'raw'":  "results_raw_org_period_idx",
		"period_type != 'raw'": "results_aggregated_org_period_idx",
	}

	for _, sql := range sqls {
		plan := explainSQL(ctx, t, s, sql)

		r.NotContains(plan, "Seq Scan on results", "must not seq-scan results (plan:\n%s)", plan)

		matched := false

		for predicate, index := range wantIndex {
			// "!=" contains no "=", so the raw predicate needs the bare form.
			if predicate == "period_type = 'raw'" && strings.Contains(sql, "period_type != 'raw'") {
				continue
			}

			if strings.Contains(sql, predicate) {
				matched = true

				r.Contains(plan, index, "must ride %s (plan:\n%s)", index, plan)
				r.Contains(plan, "Index Only Scan", "must be index-only (plan:\n%s)", plan)
			}
		}

		r.True(matched, "unrecognized statement: %s", sql)
	}
}
