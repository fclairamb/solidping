package sqlite

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// TestListRecentFailuresUsesFailedIndex_SQLite is the SQLite plan check of
// spec 2026-12-24-01: ranking the checks and picking their newest failed runs
// ride results_raw_failed_idx, and nothing scans results.
func TestListRecentFailuresUsesFailedIndex_SQLite(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := require.New(t)

	s, org, check := newResultsPlanService(t)

	failed := models.NewResult(org.UID, check.UID, models.ResultStatusDown, 42)
	r.NoError(s.CreateResult(ctx, failed))

	capture := &availabilitySQLCapture{}
	s.DB().AddQueryHook(capture)

	rows, total, err := s.ListRecentFailures(ctx, org.UID, nil, &models.RecentFailuresOptions{
		Since: time.Now().UTC().Add(-24 * time.Hour), Limit: 10, PerCheck: 5, ExcludeMaintenance: true,
	})
	r.NoError(err)
	r.Equal(1, total)
	r.Len(rows, 1)

	capture.mu.Lock()
	sqls := append([]string(nil), capture.sqls...)
	capture.mu.Unlock()

	r.Len(sqls, 3, "rank, pick, load")

	for idx, sql := range sqls {
		plan := explainSQLiteQuery(ctx, t, s, sql)

		r.NotRegexp(`SCAN results\b`, plan, "must not scan results (plan:\n%s)", plan)

		// The last statement loads the picked rows by primary key.
		if idx < 2 {
			r.True(strings.Contains(sql, "status IN (4, 5, 6)"), sql)
			r.Contains(plan, "results_raw_failed_idx", "plan:\n%s", plan)
		}
	}
}

// cancelAfter cancels the context of every statement after the first allowed
// ones, to reach the error path of each query.
type cancelAfter struct {
	allowed atomic.Int32
}

func (c *cancelAfter) BeforeQuery(ctx context.Context, _ *bun.QueryEvent) context.Context {
	if c.allowed.Add(-1) >= 0 {
		return ctx
	}

	canceled, cancel := context.WithCancel(ctx)
	cancel()

	return canceled
}

func (c *cancelAfter) AfterQuery(context.Context, *bun.QueryEvent) {}

func TestListRecentFailuresQueryErrors(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := require.New(t)

	s, org, check := newResultsPlanService(t)
	r.NoError(s.CreateResult(ctx, models.NewResult(org.UID, check.UID, models.ResultStatusDown, 42)))

	hook := &cancelAfter{}
	s.DB().AddQueryHook(hook)

	for allowed, want := range []string{"rank recent failures", "pick recent failed runs", "load recent failed runs"} {
		hook.allowed.Store(int32(allowed))

		_, _, err := s.ListRecentFailures(ctx, org.UID, nil, &models.RecentFailuresOptions{
			Since: time.Now().UTC().Add(-24 * time.Hour), Limit: 10, PerCheck: 5,
		})
		r.ErrorContains(err, want)
	}
}
