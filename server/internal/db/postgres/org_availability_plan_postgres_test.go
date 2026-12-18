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

	// A few maintenance-tagged rows in the target org, so the maintenance
	// queries read real rows from their own indexes (migration 057).
	_, err := s.db.ExecContext(ctx,
		`UPDATE results SET maintenance = true
		 WHERE organization_uid = ? AND period_type = 'raw' AND period_start > now() - interval '1 hour'`,
		target.UID)
	r.NoError(err)

	_, err = s.db.ExecContext(ctx,
		`UPDATE results SET maintenance_checks = 60, maintenance_successful_checks = 30
		 WHERE organization_uid = ? AND period_type = 'hour' AND period_start > now() - interval '3 hours'`,
		target.UID)
	r.NoError(err)

	_, err = s.db.ExecContext(ctx, "VACUUM (ANALYZE) results")
	r.NoError(err)

	capture := &sqlCapture{}
	s.db.AddQueryHook(capture)

	counts, err := s.GetOrgAvailability(ctx, target.UID, time.Now().UTC(),
		[]time.Duration{24 * time.Hour, 7 * 24 * time.Hour, 30 * 24 * time.Hour})
	r.NoError(err)
	r.Len(counts, 3)
	r.Positive(counts[0].Total)
	r.Positive(counts[0].MaintTotal)
	r.Positive(counts[0].MaintSuccess)

	capture.mu.Lock()
	sqls := append([]string(nil), capture.sqls...)
	capture.mu.Unlock()

	r.Len(sqls, 4, "GetOrgAvailability issues one aggregate per tier, totals and maintenance")

	seen := map[string]bool{}

	for _, sql := range sqls {
		index := orgAvailabilityIndexFor(sql)
		r.NotEmpty(index, "unrecognized statement: %s", sql)

		seen[index] = true
		plan := explainSQL(ctx, t, s, sql)

		r.NotContains(plan, "Seq Scan on results", "must not seq-scan results (plan:\n%s)", plan)
		r.Contains(plan, index, "must ride %s (plan:\n%s)", index, plan)
		r.Contains(plan, "Index Only Scan", "must be index-only (plan:\n%s)", plan)
	}

	r.Len(seen, 4, "each aggregate rides its own index")
}

// orgAvailabilityIndexFor names the index a GetOrgAvailability statement must
// ride, from the predicates only that statement states.
func orgAvailabilityIndexFor(sql string) string {
	switch {
	case strings.Contains(sql, "maintenance_checks > 0"):
		return "results_aggregated_org_maint_idx"
	case strings.Contains(sql, "total_checks > 0"):
		return "results_aggregated_org_period_idx"
	case strings.Contains(sql, "period_type = 'raw'") && strings.Contains(sql, "maintenance = "):
		return "results_raw_org_maint_idx"
	case strings.Contains(sql, "period_type = 'raw'"):
		return "results_raw_org_period_idx"
	default:
		return ""
	}
}

// TestGetMatchingChecksAvailabilityUsesPartialIndexes_Postgres is the plan
// check of spec 2026-12-18-12: restricting each tier to the checks of a filter
// through a sub-select on checks must keep every tier on a partial index of
// its own tier, never a sequential scan of results.
func TestGetMatchingChecksAvailabilityUsesPartialIndexes_Postgres(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := require.New(t)

	s := newTier1ServicePG(t, testsupport.FreePort(t))

	var (
		target *models.Organization
		group  *models.CheckGroup
	)

	for i := range 5 {
		org := models.NewOrganization(fmt.Sprintf("match-plan-org-%d", i), fmt.Sprintf("Match Plan Org %d", i))
		r.NoError(s.CreateOrganization(ctx, org))

		orgGroup := models.NewCheckGroup(org.UID, "Production", "production")
		r.NoError(s.CreateCheckGroup(ctx, orgGroup))

		if i == 0 {
			target, group = org, orgGroup
		}

		for j := range 4 {
			check := models.NewCheck(org.UID, fmt.Sprintf("match-plan-check-%d-%d", i, j), "http")
			if j%2 == 0 {
				check.CheckGroupUID = &orgGroup.UID
			}

			r.NoError(s.CreateCheck(ctx, check))
			seedPlanRaw(ctx, t, s, org.UID, check.UID, 8_640)
			seedPlanRollups(ctx, t, s, org.UID, check.UID, 30)
		}
	}

	_, err := s.db.ExecContext(ctx, "VACUUM (ANALYZE) results")
	r.NoError(err)

	_, err = s.db.ExecContext(ctx, "ANALYZE checks")
	r.NoError(err)

	capture := &sqlCapture{}
	s.db.AddQueryHook(capture)

	counts, err := s.GetMatchingChecksAvailability(ctx, target.UID,
		&models.ListChecksFilter{CheckGroupUID: &group.UID}, time.Now().UTC(),
		[]time.Duration{24 * time.Hour, 7 * 24 * time.Hour, 30 * 24 * time.Hour})
	r.NoError(err)
	r.Len(counts, 3)
	r.Positive(counts[0].Total)

	capture.mu.Lock()
	sqls := append([]string(nil), capture.sqls...)
	capture.mu.Unlock()

	r.Len(sqls, 4, "one aggregate per tier, as unfiltered")

	for _, sql := range sqls {
		r.Contains(sql, `check_uid IN (SELECT "uid" FROM checks`, "restricted by a sub-select")

		plan := explainSQL(ctx, t, s, sql)
		t.Logf("%s\n%s", sql, plan)

		r.NotContains(plan, "Seq Scan on results", "must not seq-scan results (plan:\n%s)", plan)

		if strings.Contains(sql, "period_type = 'raw'") {
			r.Regexp(`results_raw_(org_period_|org_maint_)?idx`, plan, "raw tier on a raw partial index")
		} else {
			r.Regexp(`results_aggregated_(org_period_|org_maint_)?idx`, plan, "rollup tier on a rollup partial index")
		}
	}
}
