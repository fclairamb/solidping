package review_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/checkworker/scheduling"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/scheduling/review"
	"github.com/fclairamb/solidping/server/internal/utils/timeutils"
)

// seedCrowd creates n enabled one-minute checks in region eu whose hash phases
// are replaced by a pinned offset of 0, so they all fire the same second.
func seedCrowd(ctx context.Context, t *testing.T, dbSvc *sqlite.Service, orgUID string, n int, now time.Time) {
	t.Helper()

	r := require.New(t)
	zero := 0
	old := now.Add(-30 * 24 * time.Hour)

	for i := range n {
		check := models.NewCheck(orgUID, fmt.Sprintf("crowd-%03d", i), "http")
		check.Enabled = true
		check.Period = timeutils.Duration(time.Minute)
		check.Regions = []string{"eu"}
		r.NoError(dbSvc.CreateCheck(ctx, check))

		_, err := dbSvc.DB().NewUpdate().Model((*models.Check)(nil)).
			Set("phase_offset_seconds = ?", zero).
			Set("phase_offset_moved_at = ?", old).
			Where("uid = ?", check.UID).Exec(ctx)
		r.NoError(err)

		// CreateCheck made the region's job: make it crowd the same second.
		next := now.Truncate(time.Minute).Add(time.Minute)
		res, err := dbSvc.DB().NewUpdate().Model((*models.CheckJob)(nil)).
			Set("cost_ewma_ms = ?", 80).
			Set("scheduled_at = ?", next).
			Set("effective_scheduled_at = ?", next).
			Where("check_uid = ?", check.UID).Exec(ctx)
		r.NoError(err)
		n, _ := res.RowsAffected()
		r.Equal(int64(1), n)
	}
}

func newReviewDB(t *testing.T) (*sqlite.Service, *models.Organization) {
	t.Helper()

	ctx := t.Context()
	r := require.New(t)

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	org := models.NewOrganization("revorg", "Review Org")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	return dbSvc, org
}

func TestRunAppliesMovesAndReschedulesJobs(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := require.New(t)
	dbSvc, org := newReviewDB(t)
	// On the minute: every target phase then lies before the crowded next
	// minute. With a wall-clock now, a target second already past in the
	// current minute lands a full period later, beyond MaxShift, and the job
	// rightly keeps its scheduled_at (flaky, CI run 48050165209).
	now := time.Now().Truncate(time.Minute)

	seedCrowd(ctx, t, dbSvc, org.UID, 100, now)

	region := "eu-fr"
	_, err := dbSvc.RegisterOrUpdateWorker(ctx, &models.Worker{
		UID: "6b1f4a5e-0000-4000-8000-000000000001", Slug: "wk-1", Name: "wk-1", Region: &region,
		PoolSize: new(25), FastLaneReserved: new(5), MaxPoolHint: new(200),
	})
	r.NoError(err)

	report, err := review.Run(ctx, dbSvc.DB(), now, review.Options{Apply: true})
	r.NoError(err)
	r.Equal(100, report.Checks)
	r.Equal(100, report.MovableChecks)
	r.Len(report.Plan.Moves, 2, "2 %% of 100 movable checks")
	r.Equal(2, report.Applied)
	r.False(report.DryRun)

	for _, move := range report.Plan.Moves {
		var check models.Check
		r.NoError(dbSvc.DB().NewSelect().Model(&check).Where("uid = ?", move.CheckUID).Scan(ctx))
		r.NotNil(check.PhaseOffsetSeconds)
		r.Equal(move.To, *check.PhaseOffsetSeconds)
		r.NotNil(check.PhaseOffsetMovedAt)

		var job models.CheckJob
		r.NoError(dbSvc.DB().NewSelect().Model(&job).Where("check_uid = ?", move.CheckUID).Scan(ctx))
		r.NotNil(job.ScheduledAt)
		r.Equal(int64(move.To), job.ScheduledAt.Unix()%60, "the job's next run sits on the new phase")
		check.Regions = []string{"eu"}
		expected := scheduling.NextAlignedOffset(now, time.Minute, time.Minute, check.UID,
			check.PhaseOffsetDuration(), job.Region, check.Regions, 0)
		r.Equal(expected.Unix(), job.ScheduledAt.Unix(), "the worker's release lands on the same phase")
	}

	r.Len(report.Sizing, 1)
	r.Equal("eu", report.Sizing[0].Region)
	r.Equal(1, report.Sizing[0].Workers)
	r.Equal(25, report.Sizing[0].Capacity)
	r.Equal(review.VerdictAdd, report.Sizing[0].Verdict, report.Sizing[0].Advice)

	// The moved checks are now in their cooldown: the next run moves others.
	again, err := review.Run(ctx, dbSvc.DB(), now.Add(time.Hour), review.Options{Apply: true})
	r.NoError(err)
	r.Equal(98, again.MovableChecks)

	for _, m := range again.Plan.Moves {
		for _, first := range report.Plan.Moves {
			r.NotEqual(first.CheckUID, m.CheckUID)
		}
	}
}

func TestRunDryRunWritesNothing(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := require.New(t)
	dbSvc, org := newReviewDB(t)
	now := time.Now()

	seedCrowd(ctx, t, dbSvc, org.UID, 50, now)

	report, err := review.Run(ctx, dbSvc.DB(), now, review.Options{})
	r.NoError(err)
	r.True(report.DryRun)
	r.NotEmpty(report.Plan.Moves)
	r.Zero(report.Applied)

	moved, err := dbSvc.DB().NewSelect().Model((*models.Check)(nil)).
		Where("phase_offset_seconds <> 0").Count(ctx)
	r.NoError(err)
	r.Zero(moved)

	r.Equal(review.VerdictUnknown, report.Sizing[0].Verdict, "no live worker")
}

func TestRunSkipsLeasedJobs(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := require.New(t)
	dbSvc, org := newReviewDB(t)
	now := time.Now()

	seedCrowd(ctx, t, dbSvc, org.UID, 50, now)

	_, err := dbSvc.RegisterOrUpdateWorker(ctx, &models.Worker{
		UID: "6b1f4a5e-0000-4000-8000-000000000002", Slug: "wk-2", Name: "wk-2",
	})
	r.NoError(err)

	var workerUID string
	r.NoError(dbSvc.DB().NewSelect().Model((*models.Worker)(nil)).
		Column("uid").Where("slug = 'wk-2'").Scan(ctx, &workerUID))

	_, err = dbSvc.DB().NewUpdate().Model((*models.CheckJob)(nil)).
		Set("lease_worker_uid = ?", workerUID).Where("1 = 1").Exec(ctx)
	r.NoError(err)

	report, err := review.Run(ctx, dbSvc.DB(), now, review.Options{Apply: true})
	r.NoError(err)
	r.NotZero(report.Applied)
	r.Zero(report.Rescheduled, "a leased job picks the new phase up at its release")
}

func TestInputsExcludesWhatMustNotMove(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	now := time.Now()
	recent := now.Add(-time.Hour)
	region := "eu"

	mk := func(uid, typ string, period time.Duration, movedAt *time.Time, lane uint8) (*models.Check, *models.CheckJob) {
		c := &models.Check{
			UID: uid, Type: typ, Period: timeutils.Duration(period), Regions: []string{"eu"},
			PhaseOffsetMovedAt: movedAt,
		}
		j := &models.CheckJob{CheckUID: uid, Region: &region, Lane: lane, Period: timeutils.Duration(period)}

		return c, j
	}

	cases := []struct {
		uid, typ string
		period   time.Duration
		movedAt  *time.Time
		lane     uint8
		movable  bool
	}{
		{"ok", "http", time.Minute, nil, 0, true},
		{"fast", "http", 5 * time.Second, nil, 0, false},
		{"cooldown", "http", time.Minute, &recent, 0, false},
		{"heartbeat", "heartbeat", time.Minute, nil, 0, false},
	}

	checks := make([]*models.Check, 0, len(cases))
	jobs := map[string][]*models.CheckJob{}

	for _, tc := range cases {
		c, j := mk(tc.uid, tc.typ, tc.period, tc.movedAt, tc.lane)
		checks = append(checks, c)
		jobs[c.UID] = []*models.CheckJob{j}
	}

	inputs := review.Inputs(checks, jobs, now, review.DefaultCooldown)
	// A passive check (heartbeat) runs on no runner: it is no load at all.
	r.Len(inputs, len(cases)-1)

	for i, tc := range cases[:len(cases)-1] {
		r.Equal(tc.movable, inputs[i].Movable, tc.uid)
		r.Equal(int(scheduling.JitterFor(tc.uid, tc.period)/time.Second), inputs[i].Jitter, tc.uid)
	}
}

func TestWorkerCapacityIsKeptWhenNotReported(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := require.New(t)
	dbSvc, _ := newReviewDB(t)

	_, err := dbSvc.RegisterOrUpdateWorker(ctx, &models.Worker{
		UID: "6b1f4a5e-0000-4000-8000-000000000003", Slug: "wk-3", Name: "wk-3",
		PoolSize: new(40), FastLaneReserved: new(5), MaxPoolHint: new(120),
	})
	r.NoError(err)

	// A registration that reports nothing (an agent row) keeps the values.
	_, err = dbSvc.RegisterOrUpdateWorker(ctx, &models.Worker{Slug: "wk-3", Name: "wk-3"})
	r.NoError(err)

	var w models.Worker
	r.NoError(dbSvc.DB().NewSelect().Model(&w).Where("slug = 'wk-3'").Scan(ctx))
	r.Equal(40, *w.PoolSize)
	r.Equal(5, *w.FastLaneReserved)
	r.Equal(120, *w.MaxPoolHint)

	_, err = dbSvc.RegisterOrUpdateWorker(ctx, &models.Worker{Slug: "wk-3", Name: "wk-3", PoolSize: new(60)})
	r.NoError(err)
	r.NoError(dbSvc.DB().NewSelect().Model(&w).Where("slug = 'wk-3'").Scan(ctx))
	r.Equal(60, *w.PoolSize)
}

// TestRunSizesAgentRegion: an org agent's workers row has no region (the
// column refuses the private `@` prefix), so the review takes the region of
// its agent, and the pool the agent reported sizes its private region.
func TestRunSizesAgentRegion(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := require.New(t)
	dbSvc, org := newReviewDB(t)
	now := time.Now().Truncate(time.Minute)

	seedCrowd(ctx, t, dbSvc, org.UID, 10, now)

	_, err := dbSvc.DB().NewUpdate().Model((*models.CheckJob)(nil)).
		Set("region = ?", "@site").Where("1 = 1").Exec(ctx)
	r.NoError(err)

	agent := models.NewAgent(org.UID, "@site", "site-1", "ed", "x", "fp")
	_, err = dbSvc.DB().NewInsert().Model(agent).Exec(ctx)
	r.NoError(err)

	_, err = dbSvc.RegisterOrUpdateWorker(ctx, &models.Worker{
		UID: agent.UID, Slug: agents.WorkerSlug(agent.UID), Name: "agent:site-1",
		PoolSize: new(25), FastLaneReserved: new(5),
	})
	r.NoError(err)

	report, err := review.Run(ctx, dbSvc.DB(), now, review.Options{})
	r.NoError(err)
	r.Len(report.Sizing, 1)
	r.Equal("@site", report.Sizing[0].Region)
	r.Equal(1, report.Sizing[0].Workers, "the agent serves its private region")
	r.Equal(25, report.Sizing[0].Capacity)
	r.NotEqual(review.VerdictUnknown, report.Sizing[0].Verdict, report.Sizing[0].Advice)
}

// TestRunKeepsPrivateRegionsOfTwoOrgsApart: a private region slug is
// org-relative, so two orgs with an "@site" each get their own sizing row,
// sized by their own agent only.
func TestRunKeepsPrivateRegionsOfTwoOrgsApart(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := require.New(t)
	dbSvc, org := newReviewDB(t)
	other := models.NewOrganization("revother", "Other Org")
	r.NoError(dbSvc.CreateOrganization(ctx, other))

	now := time.Now().Truncate(time.Minute)

	seedCrowd(ctx, t, dbSvc, org.UID, 6, now)
	seedCrowd(ctx, t, dbSvc, other.UID, 6, now)

	_, err := dbSvc.DB().NewUpdate().Model((*models.CheckJob)(nil)).
		Set("region = ?", "@site").Where("1 = 1").Exec(ctx)
	r.NoError(err)

	for i, owner := range []*models.Organization{org, other} {
		agent := models.NewAgent(owner.UID, "@site", fmt.Sprintf("site-%d", i),
			fmt.Sprintf("ed%d", i), "x", fmt.Sprintf("fp%d", i))
		_, err = dbSvc.DB().NewInsert().Model(agent).Exec(ctx)
		r.NoError(err)

		_, err = dbSvc.RegisterOrUpdateWorker(ctx, &models.Worker{
			UID: agent.UID, Slug: agents.WorkerSlug(agent.UID), Name: agent.Name,
			PoolSize: new(10 * (i + 1)), FastLaneReserved: new(2),
		})
		r.NoError(err)
	}

	report, err := review.Run(ctx, dbSvc.DB(), now, review.Options{})
	r.NoError(err)
	r.Len(report.Sizing, 2, "one row per organization")

	capacity := map[string]int{}

	for _, sizing := range report.Sizing {
		r.Equal("@site", sizing.Region)
		r.Equal(review.RegionKey(sizing.OrganizationUID, "@site"), sizing.Key)
		r.Equal(1, sizing.Workers, "only the org's own agent serves its region")
		capacity[sizing.Organization] = sizing.Capacity
	}

	r.Equal(map[string]int{"revorg": 10, "revother": 20}, capacity)
}

// TestRunIgnoresThePassiveEvaluator: a jobs node's passive evaluator has a
// workers row but no runner pool. It must not make a region "unknown".
func TestRunIgnoresThePassiveEvaluator(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := require.New(t)
	dbSvc, org := newReviewDB(t)
	now := time.Now().Truncate(time.Minute)

	seedCrowd(ctx, t, dbSvc, org.UID, 5, now)

	_, err := dbSvc.DB().NewUpdate().Model((*models.CheckJob)(nil)).
		Set("region = NULL").Where("1 = 1").Exec(ctx)
	r.NoError(err)

	region := "eu"
	_, err = dbSvc.RegisterOrUpdateWorker(ctx, &models.Worker{
		Slug: "wk-1", Name: "wk-1", Region: &region, PoolSize: new(25), FastLaneReserved: new(5),
	})
	r.NoError(err)

	_, err = dbSvc.RegisterOrUpdateWorker(ctx, &models.Worker{
		Slug: models.PassiveWorkerSlugPrefix + "wk-1", Name: "jobs:wk-1",
	})
	r.NoError(err)

	report, err := review.Run(ctx, dbSvc.DB(), now, review.Options{})
	r.NoError(err)
	r.Len(report.Sizing, 1)
	r.Equal(1, report.Sizing[0].Workers, "the passive evaluator is no check worker")
	r.NotEqual(review.VerdictUnknown, report.Sizing[0].Verdict, report.Sizing[0].Advice)
}
