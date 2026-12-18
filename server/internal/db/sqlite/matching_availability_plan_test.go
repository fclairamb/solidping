package sqlite

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// availabilitySQLCapture records the statements a call really runs, so the
// plan test explains production SQL.
type availabilitySQLCapture struct {
	mu   sync.Mutex
	sqls []string
}

func (c *availabilitySQLCapture) BeforeQuery(ctx context.Context, _ *bun.QueryEvent) context.Context {
	return ctx
}

func (c *availabilitySQLCapture) AfterQuery(_ context.Context, event *bun.QueryEvent) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.sqls = append(c.sqls, event.Query)
}

// TestGetMatchingChecksAvailabilityUsesPartialIndexes_SQLite is the SQLite
// plan check of spec 2026-12-18-12: the sub-select on the filtered checks
// keeps each tier on a partial index of its own tier.
func TestGetMatchingChecksAvailabilityUsesPartialIndexes_SQLite(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := require.New(t)

	s, org, check := newResultsPlanService(t)

	group := models.NewCheckGroup(org.UID, "Production", "production")
	r.NoError(s.CreateCheckGroup(ctx, group))
	r.NoError(s.UpdateCheck(ctx, check.UID, &models.CheckUpdate{CheckGroupUID: &group.UID}))

	capture := &availabilitySQLCapture{}
	s.DB().AddQueryHook(capture)

	counts, err := s.GetMatchingChecksAvailability(ctx, org.UID,
		&models.ListChecksFilter{CheckGroupUID: &group.UID}, time.Now().UTC(),
		[]time.Duration{24 * time.Hour, 7 * 24 * time.Hour, 30 * 24 * time.Hour})
	r.NoError(err)
	r.Positive(counts[0].Total)

	capture.mu.Lock()
	sqls := append([]string(nil), capture.sqls...)
	capture.mu.Unlock()

	r.Len(sqls, 2, "one aggregate per tier")

	for _, sql := range sqls {
		r.Contains(sql, `check_uid IN (SELECT "uid" FROM checks`)

		plan := explainSQLiteQuery(ctx, t, s, sql)

		if strings.Contains(sql, "period_type = 'raw'") {
			r.Contains(plan, "results_raw_idx", "raw tier on its partial index (plan:\n%s)", plan)
		} else {
			r.Contains(plan, "results_aggregated", "rollup tier on its partial index (plan:\n%s)", plan)
		}

		r.NotRegexp(`SCAN results\b`, plan, "must not scan results (plan:\n%s)", plan)
	}
}
