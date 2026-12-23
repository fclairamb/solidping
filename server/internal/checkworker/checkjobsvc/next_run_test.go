package checkjobsvc_test

import (
	"fmt"
	"sort"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkworker/checkjobsvc"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/entitlements"
	"github.com/fclairamb/solidping/server/internal/utils/timeutils"
)

const (
	herdChecks     = 70 // at herdPeriod: 7 runs/min, 70 % of herdCap
	herdCap        = 10
	herdPeriod     = 10 * time.Minute
	herdPeriods    = 8
	herdWarmUp     = 2 // periods the herd is given to spread out
	herdClaimAhead = 30 * time.Second
)

// nextRunFunc is the reschedule rule under test.
type nextRunFunc func(job *models.CheckJob, check *models.Check, now time.Time) time.Time

// legacyNextRun is the rule the agent path used before: the control.
func legacyNextRun(job *models.CheckJob, _ *models.Check, now time.Time) time.Time {
	if next := job.ScheduledAt.Add(time.Duration(job.Period)); next.After(now) {
		return next
	}

	return now.Add(time.Duration(job.Period))
}

// simulateHerd plays herdPeriods on a virtual clock for an org under its cap
// whose checks are all late at once, through the real per-org token bucket. It
// returns, after the warm-up, the skipped runs and the runs of each check.
func simulateHerd(t *testing.T, next nextRunFunc) (int, map[string]int) {
	t.Helper()

	r := require.New(t)
	dbSvc, ctx := setupTestDB(t)
	t.Cleanup(func() { _ = dbSvc.Close() })

	org := createTestOrg(t, ctx, dbSvc)
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	now := start

	entSvc := entitlements.NewService(dbSvc, entitlements.DefaultsFor(config.DeploymentModeSelfHosted), 0,
		entitlements.WithClock(func() time.Time { return now }))
	r.NoError(entSvc.Set(ctx, org.UID, entitlements.Entitlements{
		Limits: entitlements.Limits{MaxChecksPerMinute: entitlements.Int(herdCap)},
		Source: models.EntitlementSourceAdmin,
	}, "user:tester", ""))

	region := "agent-region"
	jobs := make([]*models.CheckJob, 0, herdChecks)

	for i := range herdChecks {
		uid := fmt.Sprintf("check-%02d", i)
		late := start.Add(-time.Hour)
		jobs = append(jobs, &models.CheckJob{
			UID: uid, CheckUID: uid, OrganizationUID: org.UID, Region: &region,
			Period: timeutils.Duration(herdPeriod), ScheduledAt: &late, EffectiveScheduledAt: &late,
			Check: &models.Check{UID: uid, Period: timeutils.Duration(herdPeriod), Regions: []string{region}},
		})
	}

	skipped := 0
	runs := make(map[string]int, herdChecks)
	measureFrom := start.Add(herdWarmUp * herdPeriod)

	for ; now.Before(start.Add(herdPeriods * herdPeriod)); now = now.Add(time.Second) {
		sort.SliceStable(jobs, func(i, j int) bool {
			return jobs[i].EffectiveScheduledAt.Before(*jobs[j].EffectiveScheduledAt)
		})

		for _, job := range jobs {
			if job.ScheduledAt.After(now.Add(herdClaimAhead)) {
				continue
			}

			if entSvc.ReserveJobExecution(ctx, job) != nil {
				// Deferred at claim time: the ordering key stays.
				at := next(job, job.Check, now)
				job.ScheduledAt = &at

				if !now.Before(measureFrom) {
					skipped++
				}

				continue
			}

			// The agent waits for the tick, runs, and submits.
			ranAt := now
			if job.ScheduledAt.After(ranAt) {
				ranAt = *job.ScheduledAt
			}

			if !ranAt.Before(measureFrom) && ranAt.Before(start.Add(herdPeriods*herdPeriod)) {
				runs[job.UID]++
			}

			at := next(job, job.Check, ranAt)
			job.ScheduledAt, job.EffectiveScheduledAt = &at, &at
		}
	}

	return skipped, runs
}

// An org under its cap whose agent-served checks were all late at once loses no
// run once they went back to their phases. The control plays the former rule
// (now + period) in the same harness: the checks stay bunched and keep losing
// runs to the bucket.
func TestNextAgentScheduledAtSpreadsAHerd(t *testing.T) {
	t.Parallel()

	const wantRuns = herdPeriods - herdWarmUp

	t.Run("aligned", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)

		skipped, runs := simulateHerd(t, checkjobsvc.NextAgentScheduledAt)

		r.Zero(skipped, "an org under its cap must not be rate limited in steady state")
		r.Len(runs, herdChecks)

		for uid, count := range runs {
			r.Equal(wantRuns, count, "%s must run every period", uid)
		}
	})

	t.Run("control: now + period", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)

		skipped, runs := simulateHerd(t, legacyNextRun)

		total := 0
		for _, count := range runs {
			total += count
		}

		r.Positive(skipped)
		r.Less(total, herdChecks*wantRuns*3/4, "the harness must show the loss it guards against")
	})
}

func TestNextAgentScheduledAt(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	offset := 125
	regionA, regionB := "a", "b"
	period := timeutils.Duration(10 * time.Minute)
	check := &models.Check{
		UID: "check", Period: period, Regions: []string{regionA, regionB}, PhaseOffsetSeconds: &offset,
	}
	at := func(d time.Duration) time.Time { return now.Add(d) }

	tests := []struct {
		name        string
		check       *models.Check
		region      *string
		scheduledAt time.Time
		want        time.Time
	}{
		{"late: back on the pinned phase", check, &regionA, at(-time.Hour), at(125 * time.Second)},
		{"late: second region keeps its spread", check, &regionB, at(-time.Hour), at(425 * time.Second)},
		{
			"released before its tick: the tick after", check, &regionA,
			at(125 * time.Second), at(725 * time.Second),
		},
		{"no check, on time", nil, &regionA, at(-time.Minute), at(9 * time.Minute)},
		{"no check, late", nil, &regionA, at(-time.Hour), at(10 * time.Minute)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			job := &models.CheckJob{
				CheckUID: "check", Period: period, Region: tt.region, ScheduledAt: &tt.scheduledAt,
			}
			require.Equal(t, tt.want, checkjobsvc.NextAgentScheduledAt(job, tt.check, now))
		})
	}
}
