// Package usagecounts implements db.Service.GetUsageCounts for the bun-based
// backends: the query is identical on SQLite and PostgreSQL.
package usagecounts

import (
	"context"
	"fmt"
	"time"

	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

type typeRow struct {
	Type  string `bun:"type"`
	Count int    `bun:"n"`
}

// overdueJobDelay is how late a pending job must be to count as overdue.
const overdueJobDelay = 5 * time.Minute

// Query counts the live rows. Soft-deleted rows are excluded everywhere.
func Query(ctx context.Context, db *bun.DB) (*models.UsageCounts, error) {
	return QueryAt(ctx, db, time.Now())
}

// QueryAt is Query with the windows (7 days, 30 days, 24 hours) ending at now.
func QueryAt(ctx context.Context, db *bun.DB, now time.Time) (*models.UsageCounts, error) {
	counts := &models.UsageCounts{}
	now = now.UTC()

	for _, item := range []*struct {
		model any
		dest  *int
		name  string
	}{
		{(*models.User)(nil), &counts.Users, "users"},
		{(*models.Organization)(nil), &counts.Orgs, "organizations"},
		{(*models.StatusPage)(nil), &counts.StatusPages, "status pages"},
	} {
		n, err := db.NewSelect().Model(item.model).Where("deleted_at IS NULL").Count(ctx)
		if err != nil {
			return nil, fmt.Errorf("count %s: %w", item.name, err)
		}

		*item.dest = n
	}

	var err error

	// Each worker process creates internal checks for its own stats: they are
	// not checks anyone set up, so they are counted apart.
	counts.ChecksByType, counts.Checks, err = groupByType(ctx, db, (*models.Check)(nil), "internal = ?", false)
	if err != nil {
		return nil, fmt.Errorf("count checks: %w", err)
	}

	counts.InternalChecksByType, _, err = groupByType(ctx, db, (*models.Check)(nil), "internal = ?", true)
	if err != nil {
		return nil, fmt.Errorf("count internal checks: %w", err)
	}

	counts.IntegrationsByType, counts.Integrations, err = groupByType(ctx, db, (*models.Integration)(nil), "")
	if err != nil {
		return nil, fmt.Errorf("count integrations: %w", err)
	}

	var oldest []*models.Organization

	if err = db.NewSelect().Model(&oldest).
		Where("deleted_at IS NULL").
		Order("created_at ASC").
		Limit(1).
		Scan(ctx); err != nil {
		return nil, fmt.Errorf("oldest organization: %w", err)
	}

	if len(oldest) == 1 {
		created := oldest[0].CreatedAt
		counts.OldestOrgCreatedAt = &created
	}

	for _, step := range []struct {
		name string
		fn   func(context.Context, *bun.DB, time.Time, *models.UsageCounts) error
	}{
		{"users", queryUsers},
		{"workers", queryWorkers},
		{"agents", queryAgents},
		{"check activity", queryCheckActivity},
		{"notification coverage", queryNotificationCoverage},
		{"incidents", queryIncidents},
		{"features", queryFeatures},
		{"overdue jobs", queryOverdueJobs},
	} {
		if err = step.fn(ctx, db, now, counts); err != nil {
			return nil, fmt.Errorf("count %s: %w", step.name, err)
		}
	}

	return counts, nil
}

// groupByType counts the live rows of model by type; where, when not empty, is
// one more condition with its arguments.
func groupByType(ctx context.Context, db *bun.DB, model any, where string, args ...any) (map[string]int, int, error) {
	var rows []typeRow

	query := db.NewSelect().Model(model).
		ColumnExpr("type").
		ColumnExpr("COUNT(*) AS n").
		Where("deleted_at IS NULL")
	if where != "" {
		query = query.Where(where, args...)
	}

	if err := query.GroupExpr("type").Scan(ctx, &rows); err != nil {
		return nil, 0, fmt.Errorf("group by type: %w", err)
	}

	byType := make(map[string]int, len(rows))
	total := 0

	for _, row := range rows {
		byType[row.Type] = row.Count
		total += row.Count
	}

	return byType, total, nil
}

// NextPendingGlobalJobAt returns the scheduled_at of the pending, non-deleted
// job of the type that belongs to no organization, or nil when there is none.
func NextPendingGlobalJobAt(ctx context.Context, db *bun.DB, jobType string) (*time.Time, error) {
	var jobs []*models.Job

	if err := db.NewSelect().Model(&jobs).
		Where("type = ?", jobType).
		Where("status = ?", models.JobStatusPending).
		Where("organization_uid IS NULL").
		Where("deleted_at IS NULL").
		Order("scheduled_at ASC").
		Limit(1).
		Scan(ctx); err != nil {
		return nil, fmt.Errorf("next pending %s job: %w", jobType, err)
	}

	if len(jobs) == 0 {
		return nil, nil //nolint:nilnil // nil means "none pending"
	}

	at := jobs[0].ScheduledAt

	return &at, nil
}
