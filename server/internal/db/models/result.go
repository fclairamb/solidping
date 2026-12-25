package models

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
)

// ResultStatus represents the status of a check result.
type ResultStatus int

const (
	// ResultStatusCreated indicates the check was just created and hasn't been executed yet.
	ResultStatusCreated ResultStatus = 1
	// ResultStatusRunning indicates the check process has started but not yet completed.
	ResultStatusRunning ResultStatus = 2
	// ResultStatusUp indicates the check passed successfully.
	ResultStatusUp ResultStatus = 3
	// ResultStatusDown indicates the check failed.
	ResultStatusDown ResultStatus = 4
	// ResultStatusTimeout indicates the check timed out.
	ResultStatusTimeout ResultStatus = 5
	// ResultStatusError indicates the check encountered an error.
	ResultStatusError ResultStatus = 6
	// ResultStatusDegraded is the aggregated rollup status: a window contained
	// warning(s) but no dominating failure. Stored only on aggregated rows
	// (period_type = hour/day/month) by the aggregation job, never on raw rows.
	ResultStatusDegraded ResultStatus = 7
	// ResultStatusWarning indicates the target is up but there is something to
	// report. Stored on raw rows; counts as up for availability.
	ResultStatusWarning ResultStatus = 8
	// ResultStatusAbandoned marks a raw attempt the abandoned-result reaper
	// finalized from a stale `created` marker (spec 2026-08-18-03): nothing was
	// ever reported for it because OUR side died — a worker crash, a devloop
	// restart, a lost lease — not because the monitored service was down. It is
	// terminal (the timeline keeps honest evidence an attempt happened) but is
	// excluded from availability math everywhere, unlike a genuine
	// ResultStatusError; see ExcludedFromAvailability.
	//
	// Server-minted ONLY, by ReapAbandonedResults. A worker or a deported agent
	// can never report it: handlers/agentws validates inbound statuses to
	// [ResultStatusCreated..ResultStatusError] and so rejects 9 outright.
	ResultStatusAbandoned ResultStatus = 9
)

// PeriodType values for the Result.PeriodType column.
const (
	PeriodTypeRaw   = "raw"
	PeriodTypeHour  = "hour"
	PeriodTypeDay   = "day"
	PeriodTypeMonth = "month"
	// PeriodTypeSeam is an IN-MEMORY-ONLY tier and is NEVER PERSISTED: no
	// migration knows the value, no writer accepts it (BeforeAppendModel below
	// refuses it outright), and nothing reads it back out of `results`.
	//
	// It labels a Result the status page's response-time fetch MATERIALIZES from
	// a database-side aggregate over raw probes — one row per
	// (check, region, bin), carrying the same p95/avg/min/max/count shape a
	// rollup row carries (spec 2026-09-22-06). The reason it is a distinct value
	// rather than reusing `hour` or `raw`: it must fold like a ROLLUP (its
	// counters are already summed, so accumulateAgg, not accumulateRaw) while
	// being BUDGETED like the raw seam it replaces, and the downstream trim keys
	// on period_type for both decisions. Reusing `raw` would fold it as a single
	// probe and throw its counts away; reusing `hour` would put it in the wrong
	// budget bucket and let it be mistaken for a persisted rollup.
	PeriodTypeSeam = "seam"
)

// ErrPeriodTypeNotPersistable is returned by BeforeAppendModel when a write
// carries a period_type that exists only in memory (today: PeriodTypeSeam).
var ErrPeriodTypeNotPersistable = errors.New("result: this period type is in-memory only and cannot be persisted")

// PersistablePeriodType reports whether a period_type may reach the database.
func PersistablePeriodType(periodType string) bool {
	return periodType != PeriodTypeSeam
}

// PeriodTierSide describes which side of the raw/rollup split a requested set of
// period types sits on. It exists because BOTH useful indexes on `results` are
// partial and split on exactly that predicate (`results_raw_idx WHERE
// period_type = 'raw'`, `results_aggregated_idx WHERE period_type != 'raw'`):
// a query can only ride one of them if its WHERE clause implies the index's own
// predicate. See PeriodTypesTierSide.
type PeriodTierSide int

const (
	// PeriodTierMixed names both raw and at least one rollup tier, or no
	// tier at all, so neither partial index is eligible and one SELECT can only
	// be a full scan. Never issue one: read each side on its own, as ListResults
	// does (spec 2026-08-22-04).
	PeriodTierMixed PeriodTierSide = iota
	// PeriodTierRaw names only raw.
	PeriodTierRaw
	// PeriodTierRollup names only aggregated tiers (hour/day/month).
	PeriodTierRollup
)

// PeriodTypesTierSide reports which side of the raw/rollup index split the given
// period types sit on. An empty list is mixed: it constrains nothing, so neither
// partial predicate is implied.
func PeriodTypesTierSide(periodTypes []string) PeriodTierSide {
	if len(periodTypes) == 0 {
		return PeriodTierMixed
	}

	sawRaw, sawRollup := false, false

	for _, periodType := range periodTypes {
		if periodType == PeriodTypeRaw {
			sawRaw = true
		} else {
			sawRollup = true
		}
	}

	switch {
	case sawRaw && !sawRollup:
		return PeriodTierRaw
	case sawRollup && !sawRaw:
		return PeriodTierRollup
	default:
		return PeriodTierMixed
	}
}

// RollupPeriodTypes returns the given period types without raw. An empty list
// stays empty: it names no tier, so the caller must restate the side itself.
func RollupPeriodTypes(periodTypes []string) []string {
	rollups := make([]string, 0, len(periodTypes))

	for _, periodType := range periodTypes {
		if periodType != PeriodTypeRaw {
			rollups = append(rollups, periodType)
		}
	}

	return rollups
}

// StatusToString converts a ResultStatus integer to its string representation.
func StatusToString(status int) string {
	switch status {
	case int(ResultStatusCreated):
		return "CREATED"
	case int(ResultStatusRunning):
		return "RUNNING"
	case int(ResultStatusUp):
		return "UP"
	case int(ResultStatusDown):
		return "DOWN"
	case int(ResultStatusTimeout):
		return "TIMEOUT"
	case int(ResultStatusError):
		return "ERROR"
	case int(ResultStatusDegraded):
		return "DEGRADED"
	case int(ResultStatusWarning):
		return "WARNING"
	case int(ResultStatusAbandoned):
		return "ABANDONED"
	default:
		return "UNKNOWN"
	}
}

// IsLifecycleMarker reports whether the status is a non-measurement lifecycle state
// (created/running) that must be excluded from availability denominators.
func (s ResultStatus) IsLifecycleMarker() bool {
	return s == ResultStatusCreated || s == ResultStatusRunning
}

// CountsAsUp reports whether a raw result counts toward availability success.
// Warning is "up with something to report" (the target is reachable), so it counts.
func (s ResultStatus) CountsAsUp() bool {
	return s == ResultStatusUp || s == ResultStatusWarning
}

// ExcludedFromAvailability reports whether a raw status must be dropped from
// both availability's numerator and denominator: a lifecycle marker (still in
// flight — created/running) OR ResultStatusAbandoned (terminal, but evidence
// of OUR infrastructure failing, not the monitored service — spec
// 2026-08-18-03). This is the one place the rule lives; (*Result) delegates to
// it so a caller holding only a status and a caller holding a whole row can
// never disagree.
func (s ResultStatus) ExcludedFromAvailability() bool {
	return s == ResultStatusAbandoned || s.IsLifecycleMarker()
}

// RawAvailability computes (successCount, countableTotal) over raw results, skipping
// lifecycle markers and reaped/abandoned attempts. Callers derive
// pct = 100*success/total when total > 0.
func RawAvailability(results []*Result) (int, int) {
	var success, total int
	for _, r := range results {
		if r.Status == nil || r.ExcludedFromAvailability() {
			continue
		}
		s := ResultStatus(*r.Status)
		total++
		if s.CountsAsUp() {
			success++
		}
	}
	return success, total
}

// AvailabilityCounts is a (success, countable-total) tally over some window,
// potentially folded together from more than one period_type tier (e.g. an
// org's trailing-24h availability combines `hour` rollups and `raw` rows —
// see checks.Service.GetCheckStats / spec 2026-08-26-09). Callers derive the
// percentage via Pct rather than dividing directly, so "no measurable data"
// (Total == 0) can never be silently rendered as a manufactured 100%.
type AvailabilityCounts struct {
	Success int64
	Total   int64
	// MaintSuccess / MaintTotal are the subsets of Success / Total recorded
	// during an active maintenance window. They are counted, never subtracted
	// here: whether they count is the caller's availability policy
	// (uptimebar.Policy, spec 2026-12-10-01).
	MaintSuccess int64
	MaintTotal   int64
}

// Pct returns 100*Success/Total and ok=true when Total > 0. ok=false means
// the window had no countable data at all — the caller must render that as
// "no data", never as a fabricated percentage.
func (c AvailabilityCounts) Pct() (float64, bool) {
	if c.Total == 0 {
		return 0, false
	}

	return 100 * float64(c.Success) / float64(c.Total), true
}

// Result represents a check execution result.
type Result struct {
	UID             string     `bun:"uid,pk,type:varchar(36)"`
	OrganizationUID string     `bun:"organization_uid,notnull"`
	CheckUID        string     `bun:"check_uid,notnull"`
	PeriodType      string     `bun:"period_type,notnull"`
	PeriodStart     time.Time  `bun:"period_start,notnull"`
	PeriodEnd       *time.Time `bun:"period_end"`
	Region          *string    `bun:"region"`

	// Raw result fields (period_type = 'raw')
	WorkerUID *string  `bun:"worker_uid"`
	Status    *int     `bun:"status"`
	Duration  *float32 `bun:"duration"`
	Metrics   JSONMap  `bun:"metrics,type:jsonb,nullzero"`
	Output    JSONMap  `bun:"output,type:jsonb,nullzero"`

	// Maintenance records that an active maintenance window covered this
	// check at the moment the probe was recorded (spec 2026-08-20-01). It is
	// set at ingest and never backfilled: rollup buckets cannot be sliced
	// after the fact, so the tag has to exist before aggregation runs. Raw
	// rows only.
	//
	// It changes NO existing availability number. Status pages, badges and the
	// availability API keep counting maintenance probes exactly as before;
	// only an SLO with ExcludeMaintenance set subtracts them.
	Maintenance bool `bun:"maintenance,notnull"`

	// Diagnostics is the opt-in capture of what the probe saw (spec
	// 2026-08-20-01). It is TRANSIENT by construction: `bun:"-"` keeps it out
	// of every INSERT/UPDATE/SELECT so it can never reach the `output` JSONB
	// column or any other column, and `json:"-"` keeps it off every API
	// response built from this struct. It exists on the model only so the
	// result-submission path can hand it to the incident pipeline, which is
	// the ONLY thing allowed to persist it (onto incidents.details, and only
	// on an incident open/reopen).
	Diagnostics *checkerdef.Diagnostics `bun:"-" json:"-"`

	// Aggregated fields (period_type = 'hour', 'day', 'month', 'year').
	// availability_pct is intentionally absent: it is derived at read time from
	// successful_checks / total_checks rather than stored (spec 2026-07-24-02).
	TotalChecks      *int `bun:"total_checks"`
	SuccessfulChecks *int `bun:"successful_checks"`
	// MaintenanceChecks / MaintenanceSuccessfulChecks are SUBSETS of the two
	// counters above: how many of the probes folded into this bucket were
	// recorded while an active maintenance window covered the check
	// (spec 2026-08-20-01).
	//
	// They are additive across tiers exactly like their parents, and the tiers
	// are disjoint by construction (the aggregation job compacts and deletes in
	// one transaction), so a month row's counters are the exact count of raw
	// probes it descends from — no double counting.
	//
	// Being subsets rather than replacements is what keeps this change inert
	// for every existing consumer: availability stays successful/total.
	MaintenanceChecks           *int     `bun:"maintenance_checks"`
	MaintenanceSuccessfulChecks *int     `bun:"maintenance_successful_checks"`
	DurationMin                 *float32 `bun:"duration_min"`
	DurationMax                 *float32 `bun:"duration_max"`
	DurationP95                 *float32 `bun:"duration_p95"`
	// DurationP50 is the median duration. Nil on rows that predate the column
	// (never backfilled: the raw rows they came from are gone), which must stay
	// distinguishable from a real 0.
	DurationP50 *float32 `bun:"duration_p50"`
	DurationAvg *float32 `bun:"duration_avg"`

	// Archived is set on rollup rows only (spec 2026-11-28-02). true: detail was
	// archived under this bucket; false: compacted with archiving off; nil:
	// compacted before the column existed, or a raw row. A hint: it means
	// "there is archived detail under this bucket", not "this row has a file".
	Archived *bool `bun:"archived"`

	CreatedAt time.Time `bun:"created_at,notnull,default:current_timestamp"`

	// CheckSlug and CheckName are populated only when the query joined
	// `checks` (ListResultsFilter.IncludeCheckInfo, set when the results
	// endpoint's caller requests with=checkSlug,checkName). Scan-only and
	// transient — never selected, inserted, or updated outside that query;
	// bun scans the joined `check_slug`/`check_name` aliases straight into
	// these tags without a real relation. A LEFT JOIN leaves both nil for a
	// result whose check has since been hard-deleted (results can outlive a
	// hard-deleted check, see ListResultsFilter.RequireCheckExists) rather
	// than dropping the row from the page.
	CheckSlug *string `bun:"check_slug,scanonly"`
	CheckName *string `bun:"check_name,scanonly"`
}

// BeforeAppendModel is the guard that makes PeriodTypeSeam's "never persisted"
// contract structural instead of a comment. bun calls it for every INSERT and
// UPDATE that carries a *Result (per element for a slice model), so ONE
// implementation here covers CreateResult, CreateResults,
// SaveResultWithStatusTracking, UpsertAggregatedResult, CompactResults and any
// writer added later, in both dialects. A per-method check would have to be
// repeated ten times and would be silently incomplete the first time someone
// adds an eleventh.
//
// It refuses rather than sanitizing: a seam row reaching a writer means a
// caller confused an in-memory chart point for a stored result, and quietly
// rewriting its period_type would persist a row no reader expects.
func (r *Result) BeforeAppendModel(_ context.Context, query bun.Query) error {
	switch query.(type) {
	case *bun.InsertQuery, *bun.UpdateQuery:
		if !PersistablePeriodType(r.PeriodType) {
			return fmt.Errorf("%w: %q", ErrPeriodTypeNotPersistable, r.PeriodType)
		}
	}

	return nil
}

// ExcludedFromAvailability reports whether a raw result must be dropped from
// both availability's numerator and denominator: a lifecycle marker (still in
// flight — created/running) OR a row the abandoned-result reaper finalized
// (ResultStatusAbandoned — terminal, but evidence of OUR infrastructure
// failing, not the monitored service — spec 2026-08-18-03). RawAvailability,
// the hour rollup's processRawResult (job_aggregation.go), and uptimebar's
// accumulateRaw (uptimebar/bucketing.go) all route through this one predicate
// so the three surfaces can never drift apart on what counts.
//
// A row with no status at all is NOT excluded: that is an aggregated rollup
// row, which never reaches this predicate's raw-only callers, and treating a
// missing status as "skip" would silently swallow a malformed raw row instead
// of counting it.
func (r *Result) ExcludedFromAvailability() bool {
	if r.Status == nil {
		return false
	}

	return ResultStatus(*r.Status).ExcludedFromAvailability()
}

// Constants behind AbandonedResultThreshold — see its doc comment.
const (
	// AbandonedResultLeaseGrace mirrors the check_jobs lease formula
	// (scheduled_at + period + 30s, see checkjobsvc.Service.ClaimJobs): the
	// worst-case slack a legitimately in-flight attempt could still need on
	// top of the check's own period.
	AbandonedResultLeaseGrace = 30 * time.Second

	// AbandonedResultMultiplier pads (period + lease grace) generously so a
	// single routine worker restart mid-cycle is never mistaken for
	// abandonment. Only a check that has had no chance to produce ANY result
	// across several of its own periods is reaped.
	AbandonedResultMultiplier = 5
)

// AbandonedResultThreshold returns how old a lifecycle-marker raw row must be,
// relative to its check's period, before the abandoned-result reaper may
// finalize it: AbandonedResultMultiplier * (period + AbandonedResultLeaseGrace).
// This is "the check's period plus the worker lease timeout, with a generous
// multiplier" from spec 2026-08-18-03's Proposal.
func AbandonedResultThreshold(checkPeriod time.Duration) time.Duration {
	return AbandonedResultMultiplier * (checkPeriod + AbandonedResultLeaseGrace)
}

// NewResult creates a new raw result with generated UID.
func NewResult(orgUID, checkUID string, status ResultStatus, duration float32) *Result {
	now := time.Now()
	statusInt := int(status)

	return &Result{
		UID:             uuid.Must(uuid.NewV7()).String(),
		OrganizationUID: orgUID,
		CheckUID:        checkUID,
		PeriodType:      "raw",
		PeriodStart:     now,
		Status:          &statusInt,
		Duration:        &duration,
		Metrics:         make(JSONMap),
		Output:          make(JSONMap),
		CreatedAt:       now,
	}
}

// ListResultsFilter provides filtering options for listing results.
type ListResultsFilter struct {
	OrganizationUID string   // Required: organization scope
	CheckUIDs       []string // Optional: filter by multiple check UIDs
	CheckTypes      []string // Optional: filter by check types (requires join with checks table)
	Regions         []string // Optional: filter by multiple regions
	PeriodTypes     []string // Optional: filter by multiple period_types ('raw', 'hour', 'day', 'month')
	Statuses        []int    // Optional: filter by multiple status integers (inclusion)
	// ExcludeStatuses drops rows whose status is in this set (NULL status is
	// never excluded). Used by aggregation work-discovery to skip buckets whose
	// only rows are lifecycle markers (created/running), which would otherwise
	// re-aggregate into degenerate rollups forever (poison-pill loop, spec
	// 2026-07-11-16). Applied independently of Statuses.
	ExcludeStatuses []int
	// RequireCheckExists, when true, drops rows whose check_uid no longer has a
	// row in `checks` (`check_uid IN (SELECT uid FROM checks)`). Soft-deleted
	// checks still have a row and keep their history — only rows orphaned by a
	// hard delete are excluded. Used by aggregation work-discovery so a single
	// FK-orphan raw row can't become a deterministic poison pill that fails the
	// rollup INSERT and permanently halts the org's aggregation (spec
	// 2026-07-12-01 §2). A no-op on Postgres by FK construction; implemented on
	// both backends for parity and defense in depth.
	RequireCheckExists bool
	PeriodStartAfter   *time.Time // Optional: filter period_start >= this value
	// Optional: filter period_start < this value (filters by period_start, not period_end)
	PeriodEndBefore *time.Time

	// Cursor-based pagination
	CursorTimestamp *time.Time // Optional: results with period_start < this timestamp
	CursorUID       *string    // Optional: for same timestamp, results with UID < this

	// Limit
	Limit int // Optional: pagination limit

	// Include check info (for joining with checks table to get slug/name)
	IncludeCheckInfo bool // Optional: whether to join with checks table

	// SkipBlobs, when true, drops the two JSON blob columns (`metrics`,
	// `output`) from the SELECT projection: the scanned rows come back with
	// Metrics and Output nil regardless of what is stored. Only for consumers
	// that need status/counts/duration and never render a blob (uptime bars,
	// badges, status-page recent results) — it trims per-request I/O on the
	// largest table in the system (spec 2026-07-24-02 §5). Default (false)
	// keeps the full row, so every other reader is unaffected.
	SkipBlobs bool
}

// ListResultsResponse wraps a page of results. There is deliberately no total
// count, next-cursor, or has-more field here: `results` is the largest table
// in the system, so this endpoint is cursor-paginated and the DB layer never
// computes any of the three (spec 2026-08-18-04). The service layer derives
// its own cursor/has-more by over-fetching one extra row
// (internal/handlers/results/service.go), which is why those fields would be
// dead weight on this struct even if the DB layer did populate them.
type ListResultsResponse struct {
	Results []*Result // The result records
}

// AggregateResultsFunc computes the single rollup row for one bucket from its
// source rows and returns the UIDs of the source rows to delete. It runs inside
// CompactResults' transaction and must be pure (no DB access). Returning a nil
// rollup or an empty sourceUIDs signals "nothing measurable to compact" — the
// sources are left in place and the transaction commits without writing.
type AggregateResultsFunc func(sources []*Result) (rollup *Result, sourceUIDs []string, err error)

// CompactResultsOutcome reports what CompactResults did inside its transaction.
type CompactResultsOutcome struct {
	// Fetched is the number of source rows read for the bucket.
	Fetched int
	// SourceCount is the number of measurable source rows the aggregate function
	// selected for deletion (its returned sourceUIDs). Zero for a marker-only
	// bucket.
	SourceCount int
	// Compacted is true when the rollup row was upserted and the source rows
	// deleted (the whole transaction committed). False when there was nothing to
	// compact (no fetched rows, or a marker-only bucket).
	Compacted bool
	// DeletedCount is the number of source rows actually deleted.
	DeletedCount int64
}

// ReapAbandonedResultsOutcome reports what one abandoned-result reaper sweep
// did (see db.Service.ReapAbandonedResults).
type ReapAbandonedResultsOutcome struct {
	// Candidates is the number of worker-written raw rows found sitting in
	// ResultStatusCreated (see abandonedResultLifecycleStatuses), before
	// threshold filtering.
	Candidates int
	// Reaped is the number of those candidates that were past
	// AbandonedResultThreshold for their check and got finalized this sweep.
	Reaped int
	// ReapedByRegion splits Reaped by the region of each reaped row, so a burst
	// can be traced to the checker that stopped reporting.
	// ReapedRegionNone counts the rows that carry no region.
	ReapedByRegion map[string]int
}

// ReapedRegionNone is the ReapedByRegion key of the reaped rows without a region.
const ReapedRegionNone = "none"

// CountReaped records one reaped row of the given region.
func (o *ReapAbandonedResultsOutcome) CountReaped(region *string) {
	key := ReapedRegionNone
	if region != nil && *region != "" {
		key = *region
	}

	if o.ReapedByRegion == nil {
		o.ReapedByRegion = make(map[string]int)
	}

	o.Reaped++
	o.ReapedByRegion[key]++
}
