package watchdog

import (
	"context"
	"fmt"
	"time"

	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// SubjectFleet is the stable subject of the instance-wide execution-rate
// anomaly. Instance-wide detectors need a constant subject: a fingerprint
// that churned between runs would re-notify forever and never resolve.
const SubjectFleet = "instance"

// fleetWindowRow is the single-row projection of the window query:
// one count per window.
type fleetWindowRow struct {
	Current  int `bun:"current"`
	Baseline int `bun:"baseline"`
}

// detectFleetCollapse compares the results produced in the last COMPLETED
// hour against the same hour one day earlier.
//
// This is the catch-all detector — it fires for stranding causes this spec did
// not imagine, including ones no region-level view would show. On 2026-08-24
// the rate fell from ~5,700/10min to ~1,300/10min the instant the rename
// landed, which is exactly the shape this catches.
//
// Same hour YESTERDAY, not the previous hour, because the previous hour is not
// a baseline: check traffic has a daily shape, and a legitimate quiet stretch
// (overnight, weekend) would page every single night.
func (s *Service) detectFleetCollapse(ctx context.Context, cfg *Config) ([]Anomaly, error) {
	windows := fleetWindowsAt(s.now().UTC())
	row := &fleetWindowRow{}

	if err := fleetWindowQuery(s.db.DB(), windows).Scan(ctx, row); err != nil {
		return nil, fmt.Errorf("count fleet results: %w", err)
	}

	anomaly, ok := fleetCollapseAnomaly(row, cfg, windows.currentStart, windows.currentEnd)
	if !ok {
		return nil, nil
	}

	return []Anomaly{anomaly}, nil
}

// fleetWindows are the two hours a run compares, each [start, end).
type fleetWindows struct {
	currentStart, currentEnd   time.Time
	baselineStart, baselineEnd time.Time
}

// fleetWindowsAt returns the last completed hour before now and the same hour
// one day earlier.
func fleetWindowsAt(now time.Time) *fleetWindows {
	// The CURRENT hour is deliberately excluded: it is still filling, so it
	// would read as a collapse for the first 59 minutes of every hour.
	currentEnd := now.Truncate(time.Hour)
	currentStart := currentEnd.Add(-time.Hour)

	return &fleetWindows{
		currentStart:  currentStart,
		currentEnd:    currentEnd,
		baselineStart: currentStart.AddDate(0, 0, -1),
		baselineEnd:   currentEnd.AddDate(0, 0, -1),
	}
}

// fleetWindowQuery counts the raw results of both windows, check by check.
//
// It is driven by `checks` on purpose. No index on raw rows leads with
// period_start, so filtering `results` on time alone reads every raw row of the
// instance. With the organization and the check given, each count is one short
// range of results_raw_idx, and only the rows that are counted are read.
//
// Soft-deleted checks are included: what they produced yesterday is still part
// of the baseline.
func fleetWindowQuery(idb bun.IDB, windows *fleetWindows) *bun.SelectQuery {
	countBetween := func(start, end time.Time) *bun.SelectQuery {
		return idb.NewSelect().
			TableExpr("results AS r").
			ColumnExpr("COUNT(*)").
			Where("r.organization_uid = c.organization_uid").
			Where("r.check_uid = c.uid").
			Where("r.period_type = ?", models.PeriodTypeRaw).
			Where("r.period_start >= ?", start).
			Where("r.period_start < ?", end)
	}

	return idb.NewSelect().
		TableExpr("checks AS c").
		ColumnExpr("COALESCE(SUM((?)), 0) AS current",
			countBetween(windows.currentStart, windows.currentEnd)).
		ColumnExpr("COALESCE(SUM((?)), 0) AS baseline",
			countBetween(windows.baselineStart, windows.baselineEnd))
}

// fleetCollapseAnomaly applies the drop bar to one window comparison.
func fleetCollapseAnomaly(
	row *fleetWindowRow, cfg *Config, windowStart, windowEnd time.Time,
) (Anomaly, bool) {
	// The floor is what keeps a quiet or brand-new instance silent: without
	// it, 4 results against 10 is a "60% collapse".
	if row.Baseline < cfg.FleetMinBaseline {
		return Anomaly{}, false
	}

	dropPct := (float64(row.Baseline-row.Current) / float64(row.Baseline)) * 100
	if dropPct <= cfg.FleetDropPercent {
		return Anomaly{}, false
	}

	severity := SeverityWarning
	if dropPct >= cfg.FleetCriticalDropPercent {
		severity = SeverityCritical
	}

	return Anomaly{
		Detector: DetectorFleetCollapse,
		Subject:  SubjectFleet,
		Severity: severity,
		Headline: fmt.Sprintf(
			"fleet execution collapsed %.1f%%: %d results in %s–%s vs %d in the same hour a day earlier",
			dropPct,
			row.Current,
			windowStart.Format("15:04"),
			windowEnd.Format("15:04 MST"),
			row.Baseline,
		),
		Detail: fmt.Sprintf("window=%s baseline=%s lost=%d",
			windowStart.Format(time.RFC3339),
			windowStart.AddDate(0, 0, -1).Format(time.RFC3339),
			row.Baseline-row.Current),
		Remediation: "GET /api/v1/system/regions/health — a dark region is the usual cause; " +
			"otherwise check worker liveness and the job queue backlog",
		Count: row.Baseline - row.Current,
	}, true
}
