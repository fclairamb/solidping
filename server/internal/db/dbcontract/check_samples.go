package dbcontract

import (
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// runCheckSamples checks the first-boot sample storage (spec 2026-12-16-21)
// on both engines: the column and its constraint, the guarded pause, the
// first-success write, the never-worked list, the list filter, the stats
// count and the availability restricted to a set of checks.
func runCheckSamples(t *testing.T, fix *fixture) {
	t.Helper()

	ctx := t.Context()
	must := require.New(t)
	svc := fix.svc

	org := models.NewOrganization("contract-samples", "Contract Samples")
	must.NoError(svc.CreateOrganization(ctx, org))

	mk := func(slug string, state *string, enabled bool) *models.Check {
		check := models.NewCheck(org.UID, slug, "http")
		check.SampleState = state
		check.Enabled = enabled
		must.NoError(svc.CreateCheck(ctx, check))

		return check
	}

	pending := models.SampleStatePending
	okState := models.SampleStateOK

	ordinary := mk("ordinary", nil, true)
	reloaded, err := svc.GetCheck(ctx, org.UID, ordinary.UID)
	must.NoError(err)
	must.Nil(reloaded.SampleState, "a check that is not a sample reads NULL")

	bogus := "bogus"
	must.Error(svc.UpdateCheck(ctx, ordinary.UID, &models.CheckUpdate{SampleState: &bogus}),
		"the column only takes the three values")

	// The pause: a pending, enabled, live sample only.
	target := mk("sample-target", &pending, true)
	targetJobs, err := svc.ListCheckJobsByCheckUID(ctx, target.UID)
	must.NoError(err)
	must.NotEmpty(targetJobs, "an enabled check is created with its jobs")

	first := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	must.NoError(svc.UpdateCheckStatusAndClocks(ctx, target.UID, models.CheckStatusValidating, 3, &first,
		models.IncidentClockUpdate{FirstFailureAt: &first}))

	okSample := mk("sample-ok", &okState, true)
	disabled := mk("sample-disabled", &pending, false)
	deleted := mk("sample-deleted", &pending, true)
	must.NoError(svc.DeleteCheck(ctx, deleted.UID))

	for _, check := range []*models.Check{ordinary, okSample, disabled, deleted} {
		paused, pauseErr := svc.PauseUnavailableSample(ctx, check.UID, time.Now())
		must.NoError(pauseErr)
		must.False(paused, "%s is not pausable", *check.Slug)
	}

	reloaded, err = svc.GetCheck(ctx, org.UID, okSample.UID)
	must.NoError(err)
	must.True(reloaded.Enabled)
	must.Equal(models.SampleStateOK, *reloaded.SampleState)

	var (
		wg     sync.WaitGroup
		mu     sync.Mutex
		pauses int
	)

	for range 2 {
		wg.Go(func() {
			paused, pauseErr := svc.PauseUnavailableSample(ctx, target.UID, time.Now())
			if pauseErr != nil {
				t.Errorf("pause: %v", pauseErr)
			}

			if paused {
				mu.Lock()
				pauses++
				mu.Unlock()
			}
		})
	}

	wg.Wait()
	must.Equal(1, pauses, "two concurrent calls pause once")

	reloaded, err = svc.GetCheck(ctx, org.UID, target.UID)
	must.NoError(err)
	must.False(reloaded.Enabled)
	must.Equal(models.SampleStateUnavailable, *reloaded.SampleState)
	must.Nil(reloaded.FirstFailureAt)
	must.Nil(reloaded.FirstSuccessSinceFailureAt)
	must.Equal(models.CheckStatusValidating, reloaded.Status, "the status is left as it is")

	jobs, err := svc.ListCheckJobsByCheckUID(ctx, target.UID)
	must.NoError(err)
	must.Empty(jobs)

	// The first success.
	working := mk("sample-working", &pending, true)
	changed, err := svc.MarkSampleOK(ctx, working.UID)
	must.NoError(err)
	must.True(changed)
	changed, err = svc.MarkSampleOK(ctx, working.UID)
	must.NoError(err)
	must.False(changed, "written once")

	// The never-worked list: pending and unavailable, deleted ones included.
	uids, err := svc.ListNeverWorkedSampleUIDs(ctx, org.UID)
	must.NoError(err)
	must.ElementsMatch([]string{target.UID, disabled.UID, deleted.UID}, uids)

	// The list filter and the stats count (live, non-internal rows).
	yes, no := true, false
	samples, _, err := svc.ListChecks(ctx, org.UID, &models.ListChecksFilter{Sample: &yes})
	must.NoError(err)
	must.Len(samples, 4)

	others, _, err := svc.ListChecks(ctx, org.UID, &models.ListChecksFilter{Sample: &no})
	must.NoError(err)
	must.Len(others, 1)
	must.Equal(ordinary.UID, others[0].UID)

	counts, err := svc.GetCheckStatusCounts(ctx, org.UID)
	must.NoError(err)

	total := 0
	for _, row := range counts {
		total += row.Samples
	}

	must.Equal(4, total)

	runChecksAvailability(t, fix, org, target, ordinary)
}

// runChecksAvailability checks GetChecksAvailability reads only the listed
// checks, on both tiers.
func runChecksAvailability(t *testing.T, fix *fixture, org *models.Organization, sample, other *models.Check) {
	t.Helper()

	ctx := t.Context()
	must := require.New(t)
	svc := fix.svc
	now := time.Now().UTC()
	windows := []time.Duration{24 * time.Hour, 7 * 24 * time.Hour}

	for _, check := range []*models.Check{sample, other} {
		status := models.ResultStatusUp
		if check == sample {
			status = models.ResultStatusDown
		}

		result := models.NewResult(org.UID, check.UID, status, 10)
		result.PeriodStart = now.Add(-time.Hour)
		must.NoError(svc.CreateResult(ctx, result))
	}

	hourStart := now.Add(-3 * time.Hour).Truncate(time.Hour)
	must.NoError(svc.CreateResult(ctx, &models.Result{
		UID: models.NewResult(org.UID, sample.UID, models.ResultStatusUp, 0).UID, OrganizationUID: org.UID,
		CheckUID: sample.UID, PeriodType: models.PeriodTypeHour, PeriodStart: hourStart,
		TotalChecks: new(4), SuccessfulChecks: new(1),
	}))

	counts, err := svc.GetChecksAvailability(ctx, org.UID, []string{sample.UID}, now, windows)
	must.NoError(err)
	must.Len(counts, 2)
	must.Equal(int64(1), counts[0].Success)
	must.Equal(int64(5), counts[0].Total)

	all, err := svc.GetOrgAvailability(ctx, org.UID, now, windows)
	must.NoError(err)
	must.Equal(int64(2), all[0].Success)
	must.Equal(int64(6), all[0].Total)

	empty, err := svc.GetChecksAvailability(ctx, org.UID, nil, now, windows)
	must.NoError(err)
	must.Equal([]models.AvailabilityCounts{{}, {}}, empty)
}
