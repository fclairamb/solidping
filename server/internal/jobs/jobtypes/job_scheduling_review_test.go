package jobtypes

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
	"github.com/fclairamb/solidping/server/internal/opsnotify"
	"github.com/fclairamb/solidping/server/internal/scheduling/review"
	"github.com/fclairamb/solidping/server/internal/utils/timeutils"
)

type reviewSeed struct {
	org      *models.Organization
	checks   []*models.Check
	jobs     []*models.CheckJob
	anchorAt time.Time
}

func ip(v int) *int { return &v }

// seedReviewHerd creates n enabled 1-minute checks that all fire on second 0 (a
// stored "auto" phase_offset of 0), plus a few scattered ones so the herd is the
// peak.
func seedReviewHerd(ctx context.Context, t *testing.T, dbSvc db.Service, n int, region *string) *reviewSeed {
	t.Helper()
	r := require.New(t)

	org := models.NewOrganization("reviewacme", "Review Acme")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	seed := &reviewSeed{org: org, anchorAt: time.Now().Add(30 * time.Second).Truncate(time.Minute).Add(time.Minute)}
	source := "auto"

	for i := range n {
		check := models.NewCheck(org.UID, fmt.Sprintf("herd-%d", i), "http")
		check.Enabled = true
		check.Period = timeutils.Duration(time.Minute)
		off := 0
		check.PhaseOffset = &off
		check.PhaseOffsetSource = &source

		if region != nil {
			check.Regions = []string{*region}
		}

		r.NoError(dbSvc.CreateCheck(ctx, check))

		// CreateCheck of an enabled check materializes its job(s) itself.
		jobs, err := dbSvc.ListCheckJobsByCheckUID(ctx, check.UID)
		r.NoError(err)
		r.Len(jobs, 1)

		job := jobs[0]
		eff := seed.anchorAt
		_, err = dbSvc.DB().NewUpdate().Table("check_jobs").
			Set("cost_ewma_ms = ?", 50).
			Set("scheduled_at = ?", seed.anchorAt).
			Set("effective_scheduled_at = ?", eff).
			Where("uid = ?", job.UID).Exec(ctx)
		r.NoError(err)

		job.ScheduledAt = &seed.anchorAt

		seed.checks = append(seed.checks, check)
		seed.jobs = append(seed.jobs, job)
	}

	return seed
}

func reviewConfigFor(apply bool, mode string) *config.Config {
	cfg := &config.Config{}
	cfg.Deployment.Mode = mode
	cfg.Server.Scheduling.Review = config.SchedulingReviewConfig{
		ApplySpread: apply, TargetFactor: 1.5, MaxMoveShare: 0.2,
	}

	return cfg
}

func runReview(ctx context.Context, t *testing.T, jctx *jobdef.JobContext) {
	t.Helper()

	jctx.Job = models.NewJob(nil, string(jobdef.JobTypeSchedulingReview))

	run, err := (&SchedulingReviewJobDefinition{}).CreateJobRun(nil)
	require.NoError(t, err)
	require.NoError(t, run.Run(ctx, jctx))
}

func TestSchedulingReviewSpreadsCollidingChecks(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := require.New(t)
	jctx, dbSvc := newJobsCleanupTestContext(t)
	jctx.AppConfig = reviewConfigFor(true, config.DeploymentModeSelfHosted)

	seed := seedReviewHerd(ctx, t, dbSvc, 30, nil)

	runReview(ctx, t, jctx)

	var result review.Result

	raw, err := json.Marshal(jctx.Job.Output)
	r.NoError(err)
	r.NoError(json.Unmarshal(raw, &result))
	r.True(result.ApplySpread)
	r.Len(result.Regions, 1)

	rr := result.Regions[0]
	r.Equal("any", rr.Region)
	r.Equal(30, rr.Jobs)
	r.NotEmpty(rr.Moves)
	r.LessOrEqual(len(rr.Moves), 6) // 20 % of 30
	r.Less(rr.PeakRatioAfter, rr.PeakRatioBefore)
	r.Equal(review.VerdictUnknown, rr.Sizing.Verdict) // no worker reported a pool
	r.Len(rr.QuietSeconds, 64)

	moved := map[string]review.MoveRecord{}
	for _, m := range rr.Moves {
		moved[m.CheckUID] = m
	}

	rescheduled := 0

	for i, check := range seed.checks {
		got, err := dbSvc.GetCheck(ctx, seed.org.UID, check.UID)
		r.NoError(err)

		m, ok := moved[check.UID]
		if !ok {
			r.Equal(0, *got.PhaseOffset)

			continue
		}

		r.Equal(m.NewBase, *got.PhaseOffset)
		r.Equal("auto", *got.PhaseOffsetSource)
		r.NotNil(got.PhaseOffsetMovedAt)

		jobs, err := dbSvc.ListCheckJobsByCheckUID(ctx, check.UID)
		r.NoError(err)
		r.Len(jobs, 1)

		diff := jobs[0].ScheduledAt.Sub(*seed.jobs[i].ScheduledAt)
		r.LessOrEqual(diff.Abs(), 6*time.Second)

		if diff != 0 {
			rescheduled++
			r.Equal(jobs[0].ScheduledAt.Unix()%60, int64(m.NewBase))
		}
	}

	r.Positive(rescheduled)

	// The review reschedules itself and its output is served back.
	latest := review.Latest(ctx, jctx.DB)
	r.Nil(latest) // the test job is not persisted as a successful job row
}

func TestSchedulingReviewDryRunWritesNothing(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := require.New(t)
	jctx, dbSvc := newJobsCleanupTestContext(t)
	jctx.AppConfig = reviewConfigFor(false, config.DeploymentModeSelfHosted)

	seed := seedReviewHerd(ctx, t, dbSvc, 30, nil)

	runReview(ctx, t, jctx)

	out, err := json.Marshal(jctx.Job.Output)
	r.NoError(err)
	r.Contains(string(out), `"applySpread":false`)
	r.Contains(string(out), `"deltaSeconds"`)

	for _, check := range seed.checks {
		got, err := dbSvc.GetCheck(ctx, seed.org.UID, check.UID)
		r.NoError(err)
		r.Equal(0, *got.PhaseOffset)
		r.Nil(got.PhaseOffsetMovedAt)
	}
}

func TestSchedulingReviewExclusions(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := require.New(t)
	jctx, dbSvc := newJobsCleanupTestContext(t)
	jctx.AppConfig = reviewConfigFor(true, config.DeploymentModeSelfHosted)

	private := "@acme-lan"
	seed := seedReviewHerd(ctx, t, dbSvc, 20, &private)

	runReview(ctx, t, jctx)
	r.Contains(fmt.Sprint(jctx.Job.Output["regions"]), "@acme-lan")

	for _, check := range seed.checks {
		got, err := dbSvc.GetCheck(ctx, seed.org.UID, check.UID)
		r.NoError(err)
		r.Equal(0, *got.PhaseOffset, "a private region's jobs are counted, never moved")
		r.Nil(got.PhaseOffsetMovedAt)
	}
}

func TestSchedulingReviewManualOffsetPassiveAndDisabled(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := require.New(t)
	jctx, dbSvc := newJobsCleanupTestContext(t)
	jctx.AppConfig = reviewConfigFor(true, config.DeploymentModeSelfHosted)

	seed := seedReviewHerd(ctx, t, dbSvc, 12, nil)

	for i, c := range seed.checks {
		switch i % 3 {
		case 0: // set by hand
			manual := "manual"
			_, err := jctx.DB.NewUpdate().Table("checks").Set("phase_offset_source = ?", manual).
				Where("uid = ?", c.UID).Exec(ctx)
			r.NoError(err)
		case 1: // disabled
			_, err := jctx.DB.NewUpdate().Table("checks").Set("enabled = ?", false).
				Where("uid = ?", c.UID).Exec(ctx)
			r.NoError(err)
		default: // passive
			_, err := jctx.DB.NewUpdate().Table("checks").Set("type = ?", "heartbeat").
				Where("uid = ?", c.UID).Exec(ctx)
			r.NoError(err)
		}
	}

	runReview(ctx, t, jctx)

	for _, c := range seed.checks {
		got, err := dbSvc.GetCheck(ctx, seed.org.UID, c.UID)
		r.NoError(err)
		r.Equal(0, *got.PhaseOffset)
		r.Nil(got.PhaseOffsetMovedAt)
	}
}

func TestSchedulingReviewSizesRegionAndNotifiesInSaaS(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := require.New(t)
	jctx, dbSvc := newJobsCleanupTestContext(t)
	jctx.AppConfig = reviewConfigFor(true, config.DeploymentModeSaaS)

	region := "eu"
	seedReviewHerd(ctx, t, dbSvc, 10, &region)

	// One live worker with a tiny pool: the herd's peak overloads it.
	worker := &models.Worker{
		UID: "w-1", Slug: "w-1", Name: "w-1", Region: &region,
		PoolSize: ip(5), FastLaneReserved: ip(1), MaxPoolHint: ip(500),
	}
	_, err := dbSvc.RegisterOrUpdateWorker(ctx, worker)
	r.NoError(err)

	var notices []*opsnotify.Notice

	opsnotify.SetDispatcher(func(_ context.Context, n *opsnotify.Notice) error {
		notices = append(notices, n)

		return nil
	})
	t.Cleanup(func() { opsnotify.SetDispatcher(nil) })

	runReview(ctx, t, jctx)

	raw, err := json.Marshal(jctx.Job.Output)
	r.NoError(err)

	var result review.Result
	r.NoError(json.Unmarshal(raw, &result))
	r.Len(result.Regions, 1)
	r.Equal(review.VerdictAdd, result.Regions[0].Sizing.Verdict)
	r.Equal("raise_pool", result.Regions[0].Sizing.Action)
	r.Len(notices, 1)
	r.Equal(opsnotify.EventSchedulingSizing, notices[0].Event)
}

//nolint:paralleltest // installs the process-wide operator-notice dispatcher
func TestNotifySizingChanges(t *testing.T) {
	var got []*opsnotify.Notice

	opsnotify.SetDispatcher(func(_ context.Context, n *opsnotify.Notice) error {
		got = append(got, n)

		return nil
	})
	t.Cleanup(func() { opsnotify.SetDispatcher(nil) })

	mk := func(v review.Verdict, region string) *review.Result {
		return &review.Result{Regions: []review.RegionResult{
			{Region: region, Sizing: review.Sizing{Region: region, Verdict: v}},
		}}
	}

	saas := &jobdef.JobContext{AppConfig: reviewConfigFor(true, config.DeploymentModeSaaS)}
	self := &jobdef.JobContext{AppConfig: reviewConfigFor(true, config.DeploymentModeSelfHosted)}

	notifySizingChanges(t.Context(), self, nil, mk(review.VerdictAdd, "eu"))
	notifySizingChanges(t.Context(), &jobdef.JobContext{}, nil, mk(review.VerdictAdd, "eu"))
	require.Empty(t, got, "self-hosted and config-less runs never notify")

	notifySizingChanges(t.Context(), saas, nil, mk(review.VerdictOK, "eu"))
	notifySizingChanges(t.Context(), saas, mk(review.VerdictAdd, "eu"), mk(review.VerdictAdd, "eu"))
	notifySizingChanges(t.Context(), saas, nil, mk(review.VerdictUnknown, "eu"))
	notifySizingChanges(t.Context(), saas, nil, mk(review.VerdictAdd, "@acme"))
	require.Empty(t, got, "a first ok, an unchanged, an unknown and a private verdict are silent")

	notifySizingChanges(t.Context(), saas, mk(review.VerdictAdd, "eu"), mk(review.VerdictOK, "eu"))
	notifySizingChanges(t.Context(), saas, nil, mk(review.VerdictRemove, "us"))
	require.Len(t, got, 2)
}

func TestSchedulingReviewRegistryAndConfig(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	r.Equal(review.JobType, string(jobdef.JobTypeSchedulingReview))

	def := (&SchedulingReviewJobDefinition{})
	r.Equal(jobdef.JobTypeSchedulingReview, def.Type())

	defaults := reviewConfig(nil)
	r.True(defaults.ApplySpread)
	r.InDelta(1.5, defaults.TargetFactor, 1e-9)

	custom := reviewConfig(&config.Config{})
	r.False(custom.ApplySpread)
	r.InDelta(review.DefaultBudgetShare, custom.MaxMoveShare, 1e-9)
}

func TestExportReviewMetrics(t *testing.T) {
	t.Parallel()

	exportReviewMetrics(&review.Result{Regions: []review.RegionResult{
		{Region: "eu", PeakRatioAfter: 1.4, Sizing: review.Sizing{Verdict: review.VerdictAdd, Capacity: 10, PeakBusy: 8}},
		{Region: "unk", Sizing: review.Sizing{Verdict: review.VerdictUnknown}},
		{Region: "@acme", Sizing: review.Sizing{Verdict: review.VerdictOK}},
	}})
}

func TestSchedulingReviewSeededAtStartup(t *testing.T) {
	t.Parallel()

	jctx, _ := newJobsCleanupTestContext(t)
	run := &StartupJobRun{}
	require.NoError(t, run.ensureSchedulingReviewJob(t.Context(), jctx))
	require.NoError(t, (&StartupJobRun{}).ensureSchedulingReviewJob(t.Context(), &jobdef.JobContext{Logger: jctx.Logger}))
}

// A moved check's pending job is never dropped: it is rescheduled forward within
// the window, or keeps its slot when the new tick is past or out of window.
func TestSchedulingReviewNeverSkipsARun(t *testing.T) {
	t.Parallel()

	for name, shift := range map[string]time.Duration{
		"future-slot": 0,                 // new ticks are in the future: followed
		"past-slot":   -10 * time.Minute, // new ticks are past: pending run kept
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			ctx := t.Context()
			r := require.New(t)
			jctx, dbSvc := newJobsCleanupTestContext(t)
			jctx.AppConfig = reviewConfigFor(true, config.DeploymentModeSelfHosted)

			seed := seedReviewHerd(ctx, t, dbSvc, 30, nil)

			slot := seed.anchorAt.Add(shift)
			_, err := jctx.DB.NewUpdate().Table("check_jobs").
				Set("scheduled_at = ?", slot).Set("effective_scheduled_at = ?", slot).
				Where("check_uid IN (?)", bun.List(checkUIDs(seed.checks))).Exec(ctx)
			r.NoError(err)

			runReview(ctx, t, jctx)

			movedChecks := 0

			for _, check := range seed.checks {
				got, err := dbSvc.GetCheck(ctx, seed.org.UID, check.UID)
				r.NoError(err)

				jobs, err := dbSvc.ListCheckJobsByCheckUID(ctx, check.UID)
				r.NoError(err)
				r.Len(jobs, 1, "a job is never dropped")
				r.NotNil(jobs[0].ScheduledAt)

				if got.PhaseOffsetMovedAt == nil {
					r.True(jobs[0].ScheduledAt.Equal(slot))

					continue
				}

				movedChecks++

				if shift < 0 {
					r.True(jobs[0].ScheduledAt.Equal(slot), "past tick keeps the pending run")
				} else {
					r.LessOrEqual(jobs[0].ScheduledAt.Sub(slot).Abs(), 6*time.Second)
					r.True(jobs[0].ScheduledAt.After(time.Now()))
				}
			}

			r.Positive(movedChecks)
		})
	}
}

func checkUIDs(checks []*models.Check) []string {
	out := make([]string, 0, len(checks))
	for _, c := range checks {
		out = append(out, c.UID)
	}

	return out
}
