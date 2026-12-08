package jobtypes

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/fclairamb/solidping/server/internal/checkworker/scheduling"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
	"github.com/fclairamb/solidping/server/internal/jobs/jobsvc"
	"github.com/fclairamb/solidping/server/internal/opsnotify"
	"github.com/fclairamb/solidping/server/internal/prommetrics"
	"github.com/fclairamb/solidping/server/internal/regions"
	"github.com/fclairamb/solidping/server/internal/scheduling/review"
)

const (
	// schedulingReviewInterval is the self-reschedule delay: a daily job.
	schedulingReviewInterval = 24 * time.Hour
	// workerLiveWindow is how recently a worker must have been active to count
	// toward its region's capacity.
	workerLiveWindow = 10 * time.Minute
	// quietSecondsKept is the number of least loaded seconds stored per region
	// for the placement of new checks.
	quietSecondsKept = 64
	// noRegionLabel is the region key of region-less jobs.
	noRegionLabel = review.NoRegion
)

// SchedulingReviewJobDefinition is the factory for the daily scheduling review.
type SchedulingReviewJobDefinition struct{}

// Type returns the scheduling review job type.
func (d *SchedulingReviewJobDefinition) Type() jobdef.JobType {
	return jobdef.JobTypeSchedulingReview
}

// SchedulingReviewJobConfig is the empty config of the review.
type SchedulingReviewJobConfig struct{}

// CreateJobRun builds an executable instance (the job takes no config).
func (d *SchedulingReviewJobDefinition) CreateJobRun(config json.RawMessage) (jobdef.JobRunner, error) {
	var cfg SchedulingReviewJobConfig
	if len(config) > 0 {
		if err := json.Unmarshal(config, &cfg); err != nil {
			return nil, err
		}
	}

	return &SchedulingReviewJobRun{}, nil
}

// SchedulingReviewJobRun is one execution of the review.
type SchedulingReviewJobRun struct{}

// Run reviews every region: it spreads colliding checks (Part 1), sizes the
// region's workers against the spread profile (Part 2, report only), stores the
// result as the job output, then reschedules itself 24 h out.
func (r *SchedulingReviewJobRun) Run(ctx context.Context, jctx *jobdef.JobContext) error {
	log := jctx.Logger
	now := jctx.ClockNow()

	cfg := reviewConfig(jctx.AppConfig)

	previous := review.Latest(ctx, jctx.DB)

	result, err := runSchedulingReview(ctx, jctx, cfg, now)
	if err != nil {
		log.ErrorContext(ctx, "Scheduling review failed", "error", err)

		return jobdef.NewRetryableError(err)
	}

	for i := range result.Regions {
		reg := &result.Regions[i]
		log.InfoContext(ctx, "Scheduling review",
			"region", reg.Region, "jobs", reg.Jobs, "moves", len(reg.Moves),
			"applied", result.ApplySpread,
			"peakRatioBefore", reg.PeakRatioBefore, "peakRatioAfter", reg.PeakRatioAfter,
			"verdict", reg.Sizing.Verdict, "reason", reg.Sizing.Reason,
			"capacity", reg.Sizing.Capacity, "peakBusy", reg.Sizing.PeakBusy,
			"recommendedPool", reg.Sizing.RecommendedPool, "action", reg.Sizing.Action)
	}

	exportReviewMetrics(result)
	notifySizingChanges(ctx, jctx, previous, result)

	raw, err := json.Marshal(result)
	if err != nil {
		return jobdef.NewRetryableError(fmt.Errorf("encode scheduling review: %w", err))
	}

	out := map[string]any{}
	if err := json.Unmarshal(raw, &out); err != nil {
		return jobdef.NewRetryableError(fmt.Errorf("encode scheduling review: %w", err))
	}

	jctx.Job.Output = out

	r.rescheduleSelf(ctx, jctx)

	return nil
}

func (r *SchedulingReviewJobRun) rescheduleSelf(ctx context.Context, jctx *jobdef.JobContext) {
	if jctx.Services == nil || jctx.Services.Jobs == nil {
		return
	}

	at := time.Now().Add(schedulingReviewInterval)

	if _, err := jctx.Services.Jobs.CreateJob(ctx, "", string(jobdef.JobTypeSchedulingReview), nil,
		&jobsvc.JobOptions{ScheduledAt: &at}); err != nil {
		jctx.Logger.WarnContext(ctx, "Failed to reschedule scheduling review", "error", err)
	}
}

// reviewConfig resolves the scheduling.review settings, defaulting a nil or
// zero config to the documented defaults.
func reviewConfig(cfg *config.Config) config.SchedulingReviewConfig {
	out := config.SchedulingReviewConfig{
		ApplySpread: true, TargetFactor: review.DefaultTargetFactor, MaxMoveShare: review.DefaultBudgetShare,
	}

	if cfg == nil {
		return out
	}

	got := cfg.Server.Scheduling.Review
	out.ApplySpread = got.ApplySpread

	if got.TargetFactor > 0 {
		out.TargetFactor = got.TargetFactor
	}

	if got.MaxMoveShare > 0 {
		out.MaxMoveShare = got.MaxMoveShare
	}

	return out
}

// reviewState is everything loaded for one run.
type reviewState struct {
	jobs   []*models.CheckJob
	checks map[string]*models.Check
	// entries by region key ("" for region-less jobs).
	byRegion map[string][]*review.Entry
	// jobOf maps an entry back to its job.
	jobOf map[*review.Entry]*models.CheckJob
}

func runSchedulingReview(
	ctx context.Context, jctx *jobdef.JobContext, cfg config.SchedulingReviewConfig, now time.Time,
) (*review.Result, error) {
	state, err := loadReviewState(ctx, jctx)
	if err != nil {
		return nil, err
	}

	workers, err := jctx.DBService.ListLiveWorkers(ctx, now.Add(-workerLiveWindow))
	if err != nil {
		return nil, fmt.Errorf("list live workers: %w", err)
	}

	result := &review.Result{RanAt: now, ApplySpread: cfg.ApplySpread}
	moved := map[string]bool{}
	mcfg := review.MoverConfig{TargetFactor: cfg.TargetFactor, BudgetShare: cfg.MaxMoveShare, Now: now}

	keys := make([]string, 0, len(state.byRegion))
	for k := range state.byRegion {
		keys = append(keys, k)
	}

	sort.Strings(keys)

	var allMoves []review.Move

	for _, key := range keys {
		entries := state.byRegion[key]
		others := otherEntries(state.byRegion, key)

		before := review.BuildProfile(entries)
		moves := review.SpreadRegion(mcfg, entries, others, moved)
		after := review.BuildProfile(entries)
		allMoves = append(allMoves, moves...)

		_, peak := after.Peak()
		reg := review.RegionResult{
			Region: regionLabel(key), Jobs: len(entries),
			PeakRatioBefore: before.PeakRatio(), PeakRatioAfter: after.PeakRatio(),
			SecondsAbove: after.SecondsAbove(after.Mean() * mcfg.TargetFactor),
			Moves:        recordMoves(moves),
			QuietSeconds: review.QuietSeconds(after, quietSecondsKept),
		}

		reg.Sizing = review.Size(&review.SizingInput{
			Region: reg.Region, Workers: regionWorkers(workers, key),
			AvgBusy: review.AvgBusy(entries), PeakBusy: peak,
			DelayP95Ms: review.Percentile(delays(entries), 0.95), PeakRatio: after.PeakRatio(),
		})

		result.Regions = append(result.Regions, reg)
	}

	if cfg.ApplySpread {
		if err := applyMoves(ctx, jctx, state, allMoves, now); err != nil {
			return nil, err
		}
	}

	return result, nil
}

func loadReviewState(ctx context.Context, jctx *jobdef.JobContext) (*reviewState, error) {
	state := &reviewState{
		checks: map[string]*models.Check{}, byRegion: map[string][]*review.Entry{},
		jobOf: map[*review.Entry]*models.CheckJob{},
	}

	if err := jctx.DB.NewSelect().Model(&state.jobs).
		Column("uid", "check_uid", "region", "period", "scheduled_at", "effective_scheduled_at",
			"cost_ewma_ms", "delay_ewma_ms", "lease_worker_uid").
		Scan(ctx); err != nil {
		return nil, fmt.Errorf("load check jobs: %w", err)
	}

	var checks []*models.Check

	if err := jctx.DB.NewSelect().Model(&checks).
		Column("uid", "type", "enabled", "period", "regions", "region_spread",
			"phase_offset", "phase_offset_source", "phase_offset_moved_at").
		Where("deleted_at IS NULL").
		Scan(ctx); err != nil {
		return nil, fmt.Errorf("load checks: %w", err)
	}

	for _, c := range checks {
		state.checks[c.UID] = c
	}

	for _, job := range state.jobs {
		check := state.checks[job.CheckUID]
		if check == nil || time.Duration(check.Period) <= 0 {
			continue
		}

		entry := entryFor(job, check)
		key := ""

		if job.Region != nil {
			key = *job.Region
		}

		state.byRegion[key] = append(state.byRegion[key], entry)
		state.jobOf[entry] = job
	}

	return state, nil
}

// entryFor turns a job and its check into a review entry. Movable excludes
// passive checks, disabled ones, periods under 10 s, hand-set offsets and the
// jobs of private regions (a deported agent's host is the operator's).
func entryFor(job *models.CheckJob, check *models.Check) *review.Entry {
	base := time.Duration(check.Period)
	spread := scheduling.RegionSpread(base, len(check.Regions), check.RegionSpreadDuration())
	idx := scheduling.RegionIndex(job.Region, check.Regions)
	phase := scheduling.BasePhase(check.UID, base, check.PhaseOffsetDuration())

	manual := check.PhaseOffset != nil &&
		(check.PhaseOffsetSource == nil || *check.PhaseOffsetSource != phaseSourceAuto)
	private := job.Region != nil && regions.IsPrivateRegion(*job.Region)

	return &review.Entry{
		CheckUID: job.CheckUID, Region: derefString(job.Region), Period: time.Duration(job.Period),
		CostMs: job.CostEWMAMs, DelayMs: job.DelayEWMAMs,
		Base: int(phase / time.Second), Shift: int(time.Duration(idx) * spread / time.Second),
		Movable: !check.IsPassive() && check.Enabled && base >= review.MinMovablePeriod &&
			time.Duration(job.Period) == base && !manual && !private,
		MovedAt: check.PhaseOffsetMovedAt,
	}
}

// phaseSourceAuto marks an offset written by the scheduling review.
const phaseSourceAuto = "auto"

func derefString(s *string) string {
	if s == nil {
		return ""
	}

	return *s
}

func regionLabel(key string) string {
	if key == "" {
		return noRegionLabel
	}

	return key
}

func otherEntries(byRegion map[string][]*review.Entry, except string) []*review.Entry {
	var out []*review.Entry

	for k, v := range byRegion {
		if k != except {
			out = append(out, v...)
		}
	}

	return out
}

func recordMoves(moves []review.Move) []review.MoveRecord {
	out := make([]review.MoveRecord, 0, len(moves))
	for i := range moves {
		out = append(out, review.MoveRecord{
			CheckUID: moves[i].CheckUID, Delta: moves[i].Delta, NewBase: moves[i].NewBase,
		})
	}

	return out
}

func delays(entries []*review.Entry) []float64 {
	out := make([]float64, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.DelayMs)
	}

	return out
}

// regionWorkers is the reported capacity of the live workers of a region. A
// region-less job is served by every worker, so its capacity is theirs all.
func regionWorkers(workers []*models.Worker, key string) []review.WorkerCapacity {
	var out []review.WorkerCapacity

	for _, worker := range workers {
		if key != "" && (worker.Region == nil || *worker.Region != key) {
			continue
		}

		out = append(out, review.WorkerCapacity{
			PoolSize: worker.PoolSize, FastLaneReserved: worker.FastLaneReserved, MaxPoolHint: worker.MaxPoolHint,
		})
	}

	return out
}

// applyMoves writes each move (phase_offset, source, moved_at) and shifts the
// pending scheduled_at of the check's idle jobs, without ever skipping a run.
func applyMoves(
	ctx context.Context, jctx *jobdef.JobContext, state *reviewState, moves []review.Move, now time.Time,
) error {
	for i := range moves {
		move := &moves[i]
		check := state.checks[move.CheckUID]
		if check == nil {
			continue
		}

		offset := move.NewBase

		candidate := *check
		candidate.PhaseOffset = &offset

		if err := candidate.ValidatePhaseOffset(); err != nil {
			return fmt.Errorf("move %s: %w", move.CheckUID, err)
		}

		if _, err := jctx.DB.NewUpdate().Table("checks").
			Set("phase_offset = ?", offset).
			Set("phase_offset_source = ?", phaseSourceAuto).
			Set("phase_offset_moved_at = ?", now).
			Where("uid = ?", move.CheckUID).Exec(ctx); err != nil {
			return fmt.Errorf("write phase offset: %w", err)
		}

		check.PhaseOffset = &offset

		if err := rescheduleMovedJobs(ctx, jctx, state, check, move, now); err != nil {
			return err
		}
	}

	return nil
}

func rescheduleMovedJobs(
	ctx context.Context, jctx *jobdef.JobContext, state *reviewState, check *models.Check,
	move *review.Move, now time.Time,
) error {
	period := time.Duration(check.Period)
	window := time.Duration(review.Window(period)) * time.Second
	spread := scheduling.RegionSpread(period, len(check.Regions), check.RegionSpreadDuration())

	for _, job := range state.jobs {
		if job.CheckUID != move.CheckUID || job.LeaseWorkerUID != nil || job.ScheduledAt == nil {
			continue
		}

		anchor := job.ScheduledAt.Add(-window - time.Second)
		tick := scheduling.NextAlignedOffset(
			anchor, period, time.Duration(job.Period), job.CheckUID, job.Region, check.Regions, spread,
			check.PhaseOffsetDuration(),
		)

		if !review.ShouldReschedule(job.ScheduledAt, tick, now, window) {
			continue
		}

		upd := jctx.DB.NewUpdate().Table("check_jobs").
			Set("scheduled_at = ?", tick).
			Set("updated_at = ?", now).
			Where("uid = ?", job.UID).
			Where("lease_worker_uid IS NULL")

		if job.EffectiveScheduledAt != nil {
			upd = upd.Set("effective_scheduled_at = ?", job.EffectiveScheduledAt.Add(tick.Sub(*job.ScheduledAt)))
		}

		if _, err := upd.Exec(ctx); err != nil {
			return fmt.Errorf("reschedule moved job: %w", err)
		}
	}

	return nil
}

// exportReviewMetrics refreshes the per-region gauges. Private regions are
// never exported; an unknown capacity has no verdict series.
func exportReviewMetrics(result *review.Result) {
	prommetrics.RegionSizingVerdict.Reset()

	for i := range result.Regions {
		reg := &result.Regions[i]
		if strings.Contains(reg.Region, "@") {
			continue
		}

		prommetrics.RegionCheckCapacity.WithLabelValues(reg.Region).Set(float64(reg.Sizing.Capacity))
		prommetrics.RegionCheckPeakBusy.WithLabelValues(reg.Region).Set(reg.Sizing.PeakBusy)
		prommetrics.RegionCheckLoadPeakRatio.WithLabelValues(reg.Region).Set(reg.PeakRatioAfter)

		if v, ok := reg.Sizing.Verdict.Gauge(); ok {
			prommetrics.RegionSizingVerdict.WithLabelValues(reg.Region).Set(v)
		}
	}
}

// notifySizingChanges raises an ops notice, in SaaS mode, for each region whose
// verdict changed since the previous review (unknown never raises one).
func notifySizingChanges(ctx context.Context, jctx *jobdef.JobContext, previous, result *review.Result) {
	if jctx.AppConfig == nil || jctx.AppConfig.Deployment.Mode != config.DeploymentModeSaaS {
		return
	}

	was := map[string]review.Verdict{}

	if previous != nil {
		for i := range previous.Regions {
			was[previous.Regions[i].Region] = previous.Regions[i].Sizing.Verdict
		}
	}

	for i := range result.Regions {
		sizing := &result.Regions[i].Sizing
		if sizing.Verdict == review.VerdictUnknown || strings.Contains(sizing.Region, "@") {
			continue
		}

		prev, seen := was[sizing.Region]
		if prev == sizing.Verdict || (!seen && sizing.Verdict == review.VerdictOK) {
			continue
		}

		opsnotify.Notify(ctx, &opsnotify.Notice{
			Event:   opsnotify.EventSchedulingSizing,
			Subject: fmt.Sprintf("Check workers of region %s: %s", sizing.Region, sizing.Verdict),
			Body: fmt.Sprintf("Region %s: verdict %s (was %q). %s. Capacity %d, peak busy %.1f, "+
				"scheduling delay p95 %.0f ms, recommended pool %d (action: %s).",
				sizing.Region, sizing.Verdict, prev, sizing.Reason, sizing.Capacity, sizing.PeakBusy, sizing.DelayP95Ms,
				sizing.RecommendedPool, sizing.Action),
		})
	}
}
