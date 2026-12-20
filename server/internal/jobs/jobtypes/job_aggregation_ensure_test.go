package jobtypes

import (
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/app/services"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
	"github.com/fclairamb/solidping/server/internal/jobs/jobsvc"
	"github.com/fclairamb/solidping/server/internal/notifier"
)

// TestStateCleanupCreatesMissingAggregationJobs pins the fix for organizations
// created after the server started: the startup job is the only one that seeds
// the per-org aggregation chain, so such an org was never aggregated until the
// next restart. The periodic state_cleanup sweep now seeds it, and leaves an
// org whose chain is alive untouched (its pending run is not pulled forward).
func TestStateCleanupCreatesMissingAggregationJobs(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, dbSvc, newOrg := attachmentGCSetup(t)

	jobs := jobsvc.NewService(dbSvc.DB(), dbSvc, notifier.NewLocalEventNotifier(), nil)

	// An org whose chain is alive: its next run is an hour away.
	liveOrg := models.NewOrganization("acme-live", "Acme live")
	r.NoError(dbSvc.CreateOrganization(ctx, liveOrg))

	nextRun := time.Now().Add(time.Hour)
	_, err := jobs.CreateJob(ctx, liveOrg.UID, string(jobdef.JobTypeAggregation), nil,
		&jobsvc.JobOptions{ScheduledAt: &nextRun})
	r.NoError(err)

	listPending := func(orgUID string) []*models.Job {
		found, listErr := jobs.ListJobs(ctx, orgUID, jobsvc.ListJobsOptions{
			Type:   string(jobdef.JobTypeAggregation),
			Status: string(models.JobStatusPending),
		})
		r.NoError(listErr)

		return found
	}

	r.Empty(listPending(newOrg.UID), "precondition: the org created after startup has no aggregation job")

	run := &StateCleanupJobRun{}
	r.NoError(run.Run(ctx, &jobdef.JobContext{
		DBService: dbSvc,
		Logger:    slog.Default(),
		Services:  &services.Registry{Jobs: jobs},
	}))

	r.Len(listPending(newOrg.UID), 1, "the sweep seeds the missing aggregation job")

	live := listPending(liveOrg.UID)
	r.Len(live, 1, "the live chain is not duplicated")
	r.WithinDuration(nextRun, live[0].ScheduledAt, time.Second, "the live chain's next run is not pulled forward")
}

// TestStartupLeavesLiveAggregationJobsAlone pins the fix for the aggregation
// that ran twice during a rolling update: a node that starts while another one
// is running an org's aggregation must not create a second job for that org.
// CreateJob only dedupes against a pending job, so the startup job has to look
// for a running one itself. It does not pull a pending run forward either, and
// it still seeds an org that has no job (positive control).
func TestStartupLeavesLiveAggregationJobsAlone(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	dbSvc, jctx := startupWorld(t)

	jobs := jobsvc.NewService(dbSvc.DB(), dbSvc, notifier.NewLocalEventNotifier(), nil)
	jctx.Services = &services.Registry{
		Jobs: jobs, EventNotifier: notifier.NewLocalEventNotifier(), PrivateLocationMonitors: &backfiller{},
	}

	list := func(orgUID string, status models.JobStatus) []*models.Job {
		found, listErr := jobs.ListJobs(ctx, orgUID, jobsvc.ListJobsOptions{
			Type:   string(jobdef.JobTypeAggregation),
			Status: string(status),
		})
		r.NoError(listErr)

		return found
	}

	// First start: the default organization gets its aggregation job, due now.
	r.NoError((&StartupJobRun{}).Run(ctx, jctx))

	orgs, err := dbSvc.ListOrganizations(ctx)
	r.NoError(err)
	r.Len(orgs, 1)

	runningOrg := orgs[0]
	r.Len(list(runningOrg.UID, models.JobStatusPending), 1, "positive control: the first start seeds the job")

	// A node claims it: the org's aggregation is now in progress.
	claimed, err := jobs.GetJobWait(ctx, string(jobdef.JobTypeAggregation))
	r.NoError(err)
	r.Equal(runningOrg.UID, *claimed.OrganizationUID)
	r.Empty(list(runningOrg.UID, models.JobStatusPending))

	// An org whose next run is an hour away, and an org without any job.
	pendingOrg := models.NewOrganization("acme-pending", "Acme pending")
	r.NoError(dbSvc.CreateOrganization(ctx, pendingOrg))

	nextRun := time.Now().Add(time.Hour)
	_, err = jobs.CreateJob(ctx, pendingOrg.UID, string(jobdef.JobTypeAggregation), nil,
		&jobsvc.JobOptions{ScheduledAt: &nextRun})
	r.NoError(err)

	missingOrg := models.NewOrganization("acme-missing", "Acme missing")
	r.NoError(dbSvc.CreateOrganization(ctx, missingOrg))

	// Another node starts while the first one is still aggregating.
	r.NoError((&StartupJobRun{}).Run(ctx, jctx))

	r.Empty(list(runningOrg.UID, models.JobStatusPending), "no second job next to the run in progress")
	r.Len(list(runningOrg.UID, models.JobStatusRunning), 1)

	pending := list(pendingOrg.UID, models.JobStatusPending)
	r.Len(pending, 1, "the pending run is not duplicated")
	r.WithinDuration(nextRun, pending[0].ScheduledAt, time.Second, "the pending run is not pulled forward")

	r.Len(list(missingOrg.UID, models.JobStatusPending), 1, "an org without a job still gets one")
}
