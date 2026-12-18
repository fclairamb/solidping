package dbcontract

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// sampleChecks are the rows runCheckSamples works on.
type sampleChecks struct {
	ordinary, target, okSample, disabled, deleted *models.Check
}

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

	rows := seedSampleChecks(t, fix, org)

	reloaded, err := svc.GetCheck(ctx, org.UID, rows.ordinary.UID)
	must.NoError(err)
	must.Nil(reloaded.SampleState, "a check that is not a sample reads NULL")

	bogus := "bogus"
	must.Error(svc.UpdateCheck(ctx, rows.ordinary.UID, &models.CheckUpdate{SampleState: &bogus}),
		"the column only takes the three values")

	runSamplePause(t, fix, org, rows)
	runSampleReads(t, fix, org, rows)
	runChecksAvailability(t, fix, org, rows.target, rows.ordinary)
}

func seedSampleChecks(t *testing.T, fix *fixture, org *models.Organization) *sampleChecks {
	t.Helper()

	ctx := t.Context()
	must := require.New(t)

	create := func(slug string, state *string, enabled bool) *models.Check {
		check := models.NewCheck(org.UID, slug, "http")
		check.SampleState = state
		check.Enabled = enabled
		must.NoError(fix.svc.CreateCheck(ctx, check))

		return check
	}

	pending := models.SampleStatePending
	okState := models.SampleStateOK

	rows := &sampleChecks{
		ordinary: create("ordinary", nil, true),
		target:   create("sample-target", &pending, true),
		okSample: create("sample-ok", &okState, true),
		disabled: create("sample-disabled", &pending, false),
		deleted:  create("sample-deleted", &pending, true),
	}
	must.NoError(fix.svc.DeleteCheck(ctx, rows.deleted.UID))

	return rows
}

// runSamplePause: only a pending, enabled, live sample is paused, once.
func runSamplePause(t *testing.T, fix *fixture, org *models.Organization, rows *sampleChecks) {
	t.Helper()

	ctx := t.Context()
	must := require.New(t)
	svc := fix.svc
	target := rows.target

	targetJobs, err := svc.ListCheckJobsByCheckUID(ctx, target.UID)
	must.NoError(err)
	must.NotEmpty(targetJobs, "an enabled check is created with its jobs")

	first := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	must.NoError(svc.UpdateCheckStatusAndClocks(ctx, target.UID, models.CheckStatusValidating, 3, &first,
		models.IncidentClockUpdate{FirstFailureAt: &first}))

	for _, check := range []*models.Check{rows.ordinary, rows.okSample, rows.disabled, rows.deleted} {
		paused, pauseErr := svc.PauseUnavailableSample(ctx, check.UID, time.Now())
		must.NoError(pauseErr)
		must.False(paused, "%s is not pausable", *check.Slug)
	}

	reloaded, err := svc.GetCheck(ctx, org.UID, rows.okSample.UID)
	must.NoError(err)
	must.True(reloaded.Enabled)
	must.Equal(models.SampleStateOK, *reloaded.SampleState)

	// Each call writes its own slot, so the assertions run on the test
	// goroutine once both are done.
	var (
		paused    [2]bool
		pauseErrs [2]error
		group     sync.WaitGroup
	)

	for idx := range paused {
		group.Go(func() {
			paused[idx], pauseErrs[idx] = svc.PauseUnavailableSample(ctx, target.UID, time.Now())
		})
	}

	group.Wait()
	must.NoError(errors.Join(pauseErrs[:]...))
	must.NotEqual(paused[0], paused[1], "two concurrent calls pause once")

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
}

// runSampleReads: the first-success write, the never-worked list, the list
// filter and the stats count.
func runSampleReads(t *testing.T, fix *fixture, org *models.Organization, rows *sampleChecks) {
	t.Helper()

	ctx := t.Context()
	must := require.New(t)
	svc := fix.svc

	pending := models.SampleStatePending
	working := models.NewCheck(org.UID, "sample-working", "http")
	working.SampleState = &pending
	must.NoError(svc.CreateCheck(ctx, working))

	changed, err := svc.MarkSampleOK(ctx, working.UID)
	must.NoError(err)
	must.True(changed)
	changed, err = svc.MarkSampleOK(ctx, working.UID)
	must.NoError(err)
	must.False(changed, "written once")

	// Pending and unavailable, deleted ones included.
	uids, err := svc.ListNeverWorkedSampleUIDs(ctx, org.UID)
	must.NoError(err)
	must.ElementsMatch([]string{rows.target.UID, rows.disabled.UID, rows.deleted.UID}, uids)

	// Live, non-internal rows only.
	yes, no := true, false
	samples, _, err := svc.ListChecks(ctx, org.UID, &models.ListChecksFilter{Sample: &yes})
	must.NoError(err)
	must.Len(samples, 4)

	others, _, err := svc.ListChecks(ctx, org.UID, &models.ListChecksFilter{Sample: &no})
	must.NoError(err)
	must.Len(others, 1)
	must.Equal(rows.ordinary.UID, others[0].UID)

	counts, err := svc.GetCheckStatusCounts(ctx, org.UID, nil)
	must.NoError(err)

	total := 0
	for idx := range counts {
		total += counts[idx].Samples
	}

	must.Equal(4, total)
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
