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
