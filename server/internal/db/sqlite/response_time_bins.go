package sqlite

import (
	"context"
	"fmt"
	"time"

	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// responseTimeBinRow is the seam aggregate's wire shape. `bin_start` arrives as
// epoch seconds: `period_start` is ISO TEXT in SQLite, so the bin expression
// reduces through unixepoch() rather than relying on lexicographic ordering of
// timestamp strings (see resultBucketExpr).
type responseTimeBinRow struct {
	CheckUID     string   `bun:"check_uid"`
	Region       *string  `bun:"region"`
	BinStart     int64    `bun:"bin_start"`
	Total        int      `bun:"total"`
	Up           int      `bun:"up"`
	MaintTotal   int      `bun:"maint_total"`
	MaintUp      int      `bun:"maint_up"`
	DurationP95  *float32 `bun:"dur_p95"`
	DurationP50  *float32 `bun:"dur_p50"`
	DurationAvg  *float32 `bun:"dur_avg"`
	DurationMin  *float32 `bun:"dur_min"`
	DurationMax  *float32 `bun:"dur_max"`
	StatusCounts *string  `bun:"status_counts"`
}

// responseTimeBinsSQL builds the statement AggregateResponseTimeBins runs, as SQL
// text plus its arguments, so the plan test can EXPLAIN QUERY PLAN the EXACT
// production statement.
//
// It mirrors the Postgres form CTE for CTE (sync-pg-to-sqlite convention). Four
// dialect differences, all mechanical:
//
//   - the bin expression (resultBucketExpr, epoch seconds, two bound widths);
//   - SUM(CASE WHEN … THEN 1 ELSE 0 END) in place of COUNT(*) FILTER (…);
//   - json_group_object in place of jsonb_object_agg, with the status CAST to
//     TEXT because json_group_object's first argument is an object key;
//   - `IS` in place of `IS NOT DISTINCT FROM` — SQLite's NULL-safe equality, which
//     the NULL/legacy region group needs since region is a GROUP BY key here.
//
// The restated `period_type = 'raw'` is not optional. Postgres derives a partial
// index's predicate from an IN list on its own; SQLite does NOT, so even
// `period_type IN ('raw')` scans the whole table without the explicit equality
// beside it (spec 2026-08-22-04).
//
// The p95 is nearest-rank by ROW_NUMBER, for the reason spelled out in the
// Postgres twin: it must equal the index the aggregation job's calculateRawMetrics
// picks, `models.ResponseTimeBinP95Index`, or a seam point and the hour rollup that
// replaces it would disagree on the same probes.
//
// One deliberate departure from the Postgres twin: the percentiles are folded
// into `agg` by a single GROUP BY over `ranked`, instead of separate p95/p50
// CTEs LEFT JOINed back. SQLite planned one of those joins as a full SCAN of
// the materialized `ranked` per `agg` row: 1 754 bins x 58 k probes took 3 s
// cold and held the only connection for 7 s under load, stalling every other
// query. `ranked` covers every probe (NULL durations sort last and are not
// counted in `cnt`), so the non-NULL samples keep ranks 1..cnt and the picked
// sample is the same one the twin picks.
func responseTimeBinsSQL(filter *models.ResponseTimeBinFilter) (string, []any) {
	const rawPredicate = "result.period_type = '" + models.PeriodTypeRaw + "'"

	// (cnt * 19) / 20 + 1 is models.ResponseTimeBinP95Index's 0-based index as a
	// 1-based ROW_NUMBER. Both operands are integers, so `/` is SQLite's integer
	// division; never float.
	const p95Rank = "ranked.rn = (ranked.cnt * 19) / 20 + 1"

	const partition = "PARTITION BY check_uid, region, bin"

	binSeconds := int64(filter.BinDuration / time.Second)

	query := `
		WITH probes AS (
			SELECT result.check_uid AS check_uid,
			       result.region AS region,
			       ` + resultBucketExpr() + ` AS bin,
			       result.status AS status,
			       result.duration AS duration,
			       result.maintenance AS maintenance
			FROM results AS result
			WHERE result.organization_uid = ?
			  AND result.check_uid IN (?)
			  AND ` + rawPredicate + `
			  AND result.period_start >= ?
			  AND result.status IS NOT NULL
			  AND result.status NOT IN (?)
		),
		ranked AS (
			SELECT check_uid, region, bin, status, duration, maintenance,
			       ROW_NUMBER() OVER (` + partition + ` ORDER BY duration NULLS LAST) AS rn,
			       COUNT(duration) OVER (` + partition + `) AS cnt
			FROM probes
		),
		agg AS (
			SELECT check_uid, region, bin,
			       COUNT(*) AS total,
			       SUM(CASE WHEN status IN (?) THEN 1 ELSE 0 END) AS up,
			       SUM(CASE WHEN maintenance THEN 1 ELSE 0 END) AS maint_total,
			       SUM(CASE WHEN maintenance AND status IN (?) THEN 1 ELSE 0 END) AS maint_up,
			       CAST(AVG(duration) AS REAL) AS dur_avg,
			       MIN(duration) AS dur_min,
			       MAX(duration) AS dur_max,
			       ` + percentileExpr(p95Rank) + ` AS dur_p95,
			       ` + percentileExpr(p50Rank) + ` AS dur_p50
			FROM ranked
			GROUP BY 1, 2, 3
		),
		mix AS (
			SELECT check_uid, region, bin, json_group_object(CAST(status AS TEXT), n) AS status_counts
			FROM (
				SELECT check_uid, region, bin, status, COUNT(*) AS n
				FROM probes
				GROUP BY 1, 2, 3, 4
			) AS per_status
			GROUP BY 1, 2, 3
		)
		SELECT agg.check_uid, agg.region, agg.bin AS bin_start, agg.total, agg.up,
		       agg.maint_total, agg.maint_up,
		       agg.dur_p95, agg.dur_p50, agg.dur_avg, agg.dur_min, agg.dur_max, mix.status_counts
		FROM agg
		LEFT JOIN mix ON mix.check_uid = agg.check_uid
		             AND mix.bin = agg.bin
		             AND mix.region IS agg.region`

	args := []any{
		binSeconds, binSeconds,
		filter.OrganizationUID,
		bun.List(filter.CheckUIDs),
		filter.Since,
		bun.List(models.ExcludedFromAvailabilityStatuses()),
		bun.List(models.CountsAsUpStatuses()),
		bun.List(models.CountsAsUpStatuses()),
	}

	return query, args
}

// AggregateResponseTimeBins bins raw probes per (check, region, bin) for the
// status page's response-time seam. See the db.Service interface for the contract
// and responseTimeBinsSQL for why the statement is shaped the way it is.
func (s *Service) AggregateResponseTimeBins(
	ctx context.Context, filter *models.ResponseTimeBinFilter,
) ([]models.ResponseTimeBin, error) {
	if len(filter.CheckUIDs) == 0 {
		return nil, nil
	}

	if err := filter.Validate(); err != nil {
		return nil, err
	}

	var rows []responseTimeBinRow

	query, args := responseTimeBinsSQL(filter)

	if err := s.db.NewRaw(query, args...).Scan(ctx, &rows); err != nil {
		return nil, fmt.Errorf("aggregate response time bins: %w", err)
	}

	bins := make([]models.ResponseTimeBin, 0, len(rows))

	for i := range rows {
		row := &rows[i]

		counts, err := models.DecodeStatusCounts(row.StatusCounts)
		if err != nil {
			return nil, fmt.Errorf("aggregate response time bins: %w", err)
		}

		bins = append(bins, models.ResponseTimeBin{
			CheckUID:     row.CheckUID,
			Region:       row.Region,
			BinStart:     time.Unix(row.BinStart, 0).UTC(),
			Total:        row.Total,
			Up:           row.Up,
			MaintTotal:   row.MaintTotal,
			MaintUp:      row.MaintUp,
			DurationP95:  row.DurationP95,
			DurationP50:  row.DurationP50,
			DurationAvg:  row.DurationAvg,
			DurationMin:  row.DurationMin,
			DurationMax:  row.DurationMax,
			StatusCounts: counts,
		})
	}

	return bins, nil
}

// p50Rank is models.ResponseTimeBinP50Index's 0-based index (n / 2) as a 1-based
// ROW_NUMBER, integer division in both engines.
const p50Rank = "ranked.rn = ranked.cnt / 2 + 1"

// percentileExpr is the aggregate that picks the one `ranked` sample at the
// given nearest-rank condition within its (check, region, bin) group. NULL
// durations rank after every sample, so the guard keeps an all-NULL bin at NULL.
func percentileExpr(rank string) string {
	return "MAX(CASE WHEN ranked.duration IS NOT NULL AND " + rank + " THEN ranked.duration END)"
}
