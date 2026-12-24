package db

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// Recent failures (spec 2026-12-24-01). Both engines delegate here: they only
// differ in how they build checkScope, the sub-select of the matching check
// uids.

// failedRuns restricts a results query to the org's failed runs of the window.
// The period_type and status predicates are literals on purpose: they must
// read like the partial index results_raw_failed_idx for the planner (SQLite
// above all) to use it.
func failedRuns(
	query *bun.SelectQuery, orgUID string, opts *models.RecentFailuresOptions,
) *bun.SelectQuery {
	query = query.
		Where("organization_uid = ?", orgUID).
		Where("period_type = 'raw'").
		// down, timeout, error
		Where("status IN (4, 5, 6)").
		Where("period_start >= ?", opts.Since)

	if opts.ExcludeMaintenance {
		query = query.Where("maintenance = ?", false)
	}

	return query
}

// ListRecentFailures returns the checks of checkScope with a failed run in the
// window, those without an active incident first, each part by latest failure,
// and the number of such checks before opts.Limit. It reads no result blob for
// a row it does not return: one query ranks the checks, one picks the newest
// runs of those kept, one loads them.
func ListRecentFailures(
	ctx context.Context, conn bun.IDB, orgUID string, checkScope *bun.SelectQuery,
	opts *models.RecentFailuresOptions,
) ([]models.CheckRecentFailures, int, error) {
	var ranked []struct {
		CheckUID     string `bun:"check_uid"`
		FailureCount int    `bun:"failure_count"`
		Total        int    `bun:"total"`
	}

	query := conn.NewSelect().
		TableExpr("results").
		ColumnExpr("check_uid").
		ColumnExpr("COUNT(*) AS failure_count").
		ColumnExpr("COUNT(*) OVER () AS total")

	err := failedRuns(query, orgUID, opts).
		Where("check_uid IN (?)", checkScope).
		GroupExpr("check_uid").
		// false sorts first: the checks without an active incident.
		OrderExpr(`EXISTS (
			SELECT 1 FROM incidents
			WHERE incidents.organization_uid = ? AND incidents.check_uid = results.check_uid
			  AND incidents.state = 1 AND incidents.kind = ? AND incidents.deleted_at IS NULL
		)`, orgUID, models.IncidentKindCheck).
		OrderExpr("MAX(period_start) DESC").
		OrderExpr("check_uid").
		Limit(opts.Limit).
		Scan(ctx, &ranked)
	if err != nil {
		return nil, 0, fmt.Errorf("rank recent failures: %w", err)
	}

	if len(ranked) == 0 {
		return []models.CheckRecentFailures{}, 0, nil
	}

	checkUIDs := make([]string, len(ranked))
	for i := range ranked {
		checkUIDs[i] = ranked[i].CheckUID
	}

	byCheck, err := newestFailedRuns(ctx, conn, orgUID, checkUIDs, opts)
	if err != nil {
		return nil, 0, err
	}

	out := make([]models.CheckRecentFailures, len(ranked))
	for i := range ranked {
		out[i] = models.CheckRecentFailures{
			CheckUID:     ranked[i].CheckUID,
			FailureCount: ranked[i].FailureCount,
			Failures:     byCheck[ranked[i].CheckUID],
		}
	}

	return out, ranked[0].Total, nil
}

// newestFailedRuns loads the opts.PerCheck newest failed runs of each check,
// newest first.
func newestFailedRuns(
	ctx context.Context, conn bun.IDB, orgUID string, checkUIDs []string,
	opts *models.RecentFailuresOptions,
) (map[string][]*models.Result, error) {
	numbered := failedRuns(conn.NewSelect().
		TableExpr("results").
		ColumnExpr("uid").
		ColumnExpr("ROW_NUMBER() OVER (PARTITION BY check_uid ORDER BY period_start DESC, uid DESC) AS run_rank"),
		orgUID, opts).
		Where("check_uid IN (?)", bun.List(checkUIDs))

	var uids []string

	err := conn.NewSelect().
		TableExpr("(?) AS numbered", numbered).
		ColumnExpr("uid").
		Where("run_rank <= ?", opts.PerCheck).
		Scan(ctx, &uids)
	if err != nil {
		return nil, fmt.Errorf("pick recent failed runs: %w", err)
	}

	var results []*models.Result

	if err := conn.NewSelect().Model(&results).Where("uid IN (?)", bun.List(uids)).Scan(ctx); err != nil {
		return nil, fmt.Errorf("load recent failed runs: %w", err)
	}

	slices.SortFunc(results, func(a, b *models.Result) int {
		return cmp.Or(b.PeriodStart.Compare(a.PeriodStart), cmp.Compare(b.UID, a.UID))
	})

	byCheck := make(map[string][]*models.Result, len(checkUIDs))
	for _, result := range results {
		byCheck[result.CheckUID] = append(byCheck[result.CheckUID], result)
	}

	return byCheck, nil
}
