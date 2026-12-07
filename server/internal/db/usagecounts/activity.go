package usagecounts

import (
	"context"
	"fmt"
	"time"

	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

const day = 24 * time.Hour

type keyRow struct {
	Key   string `bun:"k"`
	Count int    `bun:"n"`
}

// groupCount runs "SELECT <keyExpr>, COUNT(*) FROM <table> WHERE ... GROUP BY
// <keyExpr>" and returns the counts by key.
func groupCount(ctx context.Context, q *bun.SelectQuery, keyExpr string) (map[string]int, error) {
	var rows []keyRow

	if err := q.ColumnExpr(keyExpr+" AS k").
		ColumnExpr("COUNT(*) AS n").
		GroupExpr(keyExpr).
		Scan(ctx, &rows); err != nil {
		return nil, err //nolint:wrapcheck // wrapped by the caller
	}

	out := make(map[string]int, len(rows))
	for _, row := range rows {
		out[row.Key] += row.Count
	}

	return out, nil
}

func queryUsers(ctx context.Context, db *bun.DB, now time.Time, counts *models.UsageCounts) error {
	var users []*models.User

	if err := db.NewSelect().Model(&users).
		Column("preferences", "last_active_at", "password_hash").
		Where("deleted_at IS NULL").
		Scan(ctx); err != nil {
		return fmt.Errorf("read users: %w", err)
	}

	counts.UsersByLocale = map[string]int{}

	for _, user := range users {
		locale := ""
		if user.Preferences != nil {
			locale = user.Preferences.Locale
		}

		counts.UsersByLocale[locale]++

		if user.PasswordHash != nil && *user.PasswordHash != "" {
			counts.UsersWithPassword++
		}

		if user.LastActiveAt == nil {
			continue
		}

		if age := now.Sub(*user.LastActiveAt); age <= 30*day {
			counts.ActiveUsers30d++

			if age <= 7*day {
				counts.ActiveUsers7d++
			}
		}
	}

	byProvider, err := groupCount(ctx, db.NewSelect().
		TableExpr("user_providers AS up").
		Join("JOIN users AS u ON u.uid = up.user_uid").
		Where("u.deleted_at IS NULL"), "up.provider_type")
	if err != nil {
		return fmt.Errorf("group identities: %w", err)
	}

	counts.IdentitiesByProvider = byProvider

	return nil
}

func queryWorkers(ctx context.Context, db *bun.DB, now time.Time, counts *models.UsageCounts) error {
	var workers []*models.Worker

	if err := db.NewSelect().Model(&workers).
		Column("region", "last_active_at").
		Where("deleted_at IS NULL").
		Scan(ctx); err != nil {
		return fmt.Errorf("read workers: %w", err)
	}

	regions := map[string]struct{}{}

	for _, worker := range workers {
		counts.Workers++

		if worker.LastActiveAt != nil && now.Sub(*worker.LastActiveAt) <= day {
			counts.WorkersActive24h++
		}

		if worker.Region != nil && *worker.Region != "" {
			regions[*worker.Region] = struct{}{}
		}
	}

	counts.WorkerRegions = len(regions)

	return nil
}

func queryAgents(ctx context.Context, db *bun.DB, now time.Time, counts *models.UsageCounts) error {
	var agents []*models.Agent

	if err := db.NewSelect().Model(&agents).
		Column("kind", "status", "last_seen_at").
		Where("deleted_at IS NULL").
		Scan(ctx); err != nil {
		return fmt.Errorf("read agents: %w", err)
	}

	counts.AgentsByKind = map[string]int{}
	counts.AgentsByStatus = map[string]int{}

	for _, agent := range agents {
		counts.AgentsByKind[agent.Kind]++
		counts.AgentsByStatus[agent.Status]++

		if agent.LastSeenAt != nil && now.Sub(*agent.LastSeenAt) <= day {
			counts.AgentsSeen24h++
		}
	}

	return nil
}

func queryCheckActivity(ctx context.Context, db *bun.DB, _ time.Time, counts *models.UsageCounts) error {
	var checks []*models.Check

	if err := db.NewSelect().Model(&checks).
		Column("enabled", "period", "regions", "region_count").
		Where("deleted_at IS NULL").
		Scan(ctx); err != nil {
		return fmt.Errorf("read checks: %w", err)
	}

	counts.ChecksByPeriod = map[string]int{}

	for _, check := range checks {
		period := time.Duration(check.Period)
		counts.ChecksByPeriod[periodBucket(period)]++

		regions := len(check.Regions)
		if check.RegionCount != nil && *check.RegionCount > regions {
			regions = *check.RegionCount
		}

		if regions > 1 {
			counts.MultiRegionChecks++
		}

		if !check.Enabled {
			continue
		}

		counts.ChecksEnabled++

		if period > 0 {
			counts.CheckRunsPerDay += int(day/period) * max(regions, 1)
		}
	}

	return nil
}

func periodBucket(period time.Duration) string {
	switch {
	case period <= 30*time.Second:
		return models.CheckPeriodBucket30s
	case period <= time.Minute:
		return models.CheckPeriodBucket1m
	case period <= 5*time.Minute:
		return models.CheckPeriodBucket5m
	default:
		return models.CheckPeriodBucketLonger
	}
}

func queryIncidents(ctx context.Context, db *bun.DB, now time.Time, counts *models.UsageCounts) error {
	since := now.Add(-7 * day)

	n, err := db.NewSelect().TableExpr("incidents").
		Where("deleted_at IS NULL").
		Where("started_at >= ?", since).
		Count(ctx)
	if err != nil {
		return fmt.Errorf("count incidents: %w", err)
	}

	counts.Incidents7d = n

	sent, err := groupCount(ctx, db.NewSelect().TableExpr("incident_notifications").
		Where("status = ?", models.IncidentNotificationStatusSent).
		Where("sent_at >= ?", since), "channel_type")
	if err != nil {
		return fmt.Errorf("group notifications: %w", err)
	}

	counts.NotificationsSent7dByType = sent

	return nil
}

func queryFeatures(ctx context.Context, db *bun.DB, _ time.Time, counts *models.UsageCounts) error {
	counts.Features = map[string]int{}

	for _, feature := range []*struct {
		key   string
		table string
		where []string
	}{
		{models.UsageFeatureCheckGroups, "check_groups", nil},
		{models.UsageFeatureLabels, "labels", nil},
		{models.UsageFeatureMaintenanceWindows, "maintenance_windows", nil},
		{models.UsageFeatureEscalationPolicies, "escalation_policies", nil},
		{models.UsageFeatureOnCallSchedules, "on_call_schedules", nil},
		{models.UsageFeatureSLOs, "slos", nil},
		{models.UsageFeatureCheckDependencies, "check_dependencies", nil},
		{models.UsageFeatureStatusPageSubscribers, "status_page_subscriber", nil},
		{models.UsageFeatureCustomDomains, "status_pages", []string{"custom_domain_verified_at IS NOT NULL"}},
		{models.UsageFeatureAPITokens, "user_tokens", []string{"type = 'pat'"}},
	} {
		q := db.NewSelect().TableExpr(feature.table).Where("deleted_at IS NULL")
		for _, cond := range feature.where {
			q = q.Where(cond)
		}

		n, err := q.Count(ctx)
		if err != nil {
			return fmt.Errorf("count %s: %w", feature.table, err)
		}

		counts.Features[feature.key] = n
	}

	return nil
}

func queryOverdueJobs(ctx context.Context, db *bun.DB, now time.Time, counts *models.UsageCounts) error {
	n, err := db.NewSelect().TableExpr("jobs").
		Where("deleted_at IS NULL").
		Where("status = ?", models.JobStatusPending).
		Where("scheduled_at < ?", now.Add(-overdueJobDelay)).
		Count(ctx)
	if err != nil {
		return fmt.Errorf("count overdue jobs: %w", err)
	}

	counts.OverdueJobs = n

	return nil
}
