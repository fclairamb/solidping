package jobtypes

import (
	"context"
	"encoding/json"
	"math"
	"strings"
	"time"

	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
	"github.com/fclairamb/solidping/server/internal/jobs/jobsvc"
	"github.com/fclairamb/solidping/server/internal/prommetrics"
	"github.com/fclairamb/solidping/server/internal/scheduling/review"
)

const (
	// schedulingReviewInterval is the self-reschedule delay: a daily review.
	schedulingReviewInterval = 24 * time.Hour
	// schedulingReviewFirstDelay is how long after a first start the first
	// review waits, for the cost EWMAs to settle.
	schedulingReviewFirstDelay = time.Hour
)

// SchedulingReviewJobDefinition is the factory for the daily scheduling review
// (spec 2026-12-08-01).
type SchedulingReviewJobDefinition struct{}

// Type returns the scheduling review job type.
func (d *SchedulingReviewJobDefinition) Type() jobdef.JobType {
	return jobdef.JobTypeSchedulingReview
}

// SchedulingReviewJobConfig is the config of one review. DryRun forces a dry
// run whatever scheduling.review_apply_spread says.
type SchedulingReviewJobConfig struct {
	DryRun bool `json:"dryRun,omitempty"`
}

// CreateJobRun builds an executable instance.
func (d *SchedulingReviewJobDefinition) CreateJobRun(config json.RawMessage) (jobdef.JobRunner, error) {
	var cfg SchedulingReviewJobConfig
	if len(config) > 0 {
		if err := json.Unmarshal(config, &cfg); err != nil {
			return nil, err
		}
	}

	return &SchedulingReviewJobRun{config: cfg}, nil
}

// SchedulingReviewJobRun is one review.
type SchedulingReviewJobRun struct {
	config SchedulingReviewJobConfig
}

// SchedulingReviewOptions resolves the review options from the configuration.
func SchedulingReviewOptions(jctx *jobdef.JobContext, dryRun bool) review.Options {
	opts := review.Options{Apply: !dryRun}

	if jctx.AppConfig != nil {
		sched := jctx.AppConfig.Server.Scheduling
		opts.Apply = opts.Apply && sched.ReviewApplySpread
		opts.PeakRatio = sched.ReviewPeakRatio
		opts.MaxMovesPercent = sched.ReviewMaxMovesPercent
	}

	return opts
}

// Run spreads the crowded checks, sizes every region, logs the outcome,
// exports the gauges and reschedules itself.
func (r *SchedulingReviewJobRun) Run(ctx context.Context, jctx *jobdef.JobContext) error {
	defer r.rescheduleSelf(ctx, jctx)

	report, err := review.Run(ctx, jctx.DB, jctx.ClockNow(), SchedulingReviewOptions(jctx, r.config.DryRun))
	if err != nil {
		jctx.Logger.ErrorContext(ctx, "Scheduling review failed", "error", err)

		if report == nil {
			return jobdef.NewRetryableError(err)
		}
	}

	LogSchedulingReview(ctx, jctx, report)
	ExportSchedulingReview(report)

	// The dashboard banner reads the verdicts of the last scheduled review. A
	// forced dry run is an operator's test: it does not replace them.
	if !r.config.DryRun && jctx.DBService != nil {
		if saveErr := review.SaveLast(ctx, jctx.DBService, report); saveErr != nil {
			jctx.Logger.WarnContext(ctx, "Failed to store the scheduling review", "error", saveErr)
		}
	}

	return nil
}

// LogSchedulingReview writes one line for the spread and one per region.
func LogSchedulingReview(ctx context.Context, jctx *jobdef.JobContext, report *review.Report) {
	jctx.Logger.InfoContext(ctx, "Scheduling review: spread",
		"checks", report.Checks,
		"movable", report.MovableChecks,
		"planned_moves", len(report.Plan.Moves),
		"applied_moves", report.Applied,
		"rescheduled_jobs", report.Rescheduled,
		"dropped", report.Plan.Dropped,
		"dry_run", report.DryRun)

	for i := range report.Sizing {
		sizing := &report.Sizing[i]
		before := report.Plan.Before[sizing.Region]
		after := report.Plan.After[sizing.Region]
		jctx.Logger.InfoContext(ctx, "Scheduling review: region",
			"region", regionLabel(sizing.Region),
			"peak_ratio_before", round2(before.PeakRatio),
			"peak_ratio_after", round2(after.PeakRatio),
			"workers", sizing.Workers,
			"capacity", sizing.Capacity,
			"avg_busy", sizing.AvgBusy,
			"peak_busy", sizing.PeakBusy,
			"delay_p95_ms", sizing.DelayP95Ms,
			"verdict", string(sizing.Verdict),
			"recommended_capacity", sizing.RecommendedCapacity,
			"advice", sizing.Advice)
	}
}

// ExportSchedulingReview sets the region gauges. Private regions fold into
// region="private" (their slugs are org-relative): the folded series carry the
// sum of capacity and the maximum of the other values.
func ExportSchedulingReview(report *review.Report) {
	type agg struct {
		capacity, peak, ratio, verdict float64
	}

	series := map[string]*agg{}

	for i := range report.Sizing {
		sizing := &report.Sizing[i]
		label := regionLabel(sizing.Region)

		acc, ok := series[label]
		if !ok {
			acc = &agg{verdict: math.Inf(-1)}
			series[label] = acc
		}

		acc.capacity += float64(sizing.Capacity)
		acc.peak = math.Max(acc.peak, sizing.PeakBusy)
		acc.ratio = math.Max(acc.ratio, report.Plan.After[sizing.Region].PeakRatio)
		acc.verdict = math.Max(acc.verdict, verdictValue(sizing.Verdict))
	}

	for label, acc := range series {
		prommetrics.RegionCheckCapacity.WithLabelValues(label).Set(acc.capacity)
		prommetrics.RegionCheckPeakBusy.WithLabelValues(label).Set(acc.peak)
		prommetrics.RegionCheckLoadPeakRatio.WithLabelValues(label).Set(acc.ratio)
		prommetrics.RegionSizingVerdict.WithLabelValues(label).Set(acc.verdict)
	}
}

func verdictValue(v review.Verdict) float64 {
	switch v {
	case review.VerdictAdd:
		return 1
	case review.VerdictRemove:
		return -1
	case review.VerdictOK:
		return 0
	case review.VerdictUnknown:
		return math.NaN()
	default:
		return math.NaN()
	}
}

func regionLabel(region string) string {
	switch {
	case region == "":
		return "any"
	case strings.HasPrefix(region, "@"):
		return "private"
	default:
		return region
	}
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

func (r *SchedulingReviewJobRun) rescheduleSelf(ctx context.Context, jctx *jobdef.JobContext) {
	if r.config.DryRun || jctx.Services == nil || jctx.Services.Jobs == nil {
		return
	}

	scheduledAt := jctx.ClockNow().Add(schedulingReviewInterval)

	_, err := jctx.Services.Jobs.CreateJob(ctx, "", string(jobdef.JobTypeSchedulingReview), nil, &jobsvc.JobOptions{
		ScheduledAt: &scheduledAt,
	})
	if err != nil {
		jctx.Logger.WarnContext(ctx, "Failed to reschedule the scheduling review", "error", err)
	}
}
