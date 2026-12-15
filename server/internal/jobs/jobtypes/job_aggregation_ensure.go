package jobtypes

import (
	"context"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
	"github.com/fclairamb/solidping/server/internal/jobs/jobsvc"
)

// sweepMissingAggregationJobs gives every organization that has no pending or
// running aggregation job a fresh one. The per-org aggregation chain is seeded
// by the startup job and then reschedules itself, but nothing seeds it when an
// organization is created (signup, OAuth, demo, ...): such an org went without
// aggregation until the next server restart, its raw results piling up past the
// raw retention. Running this from a periodic sweep closes that gap whatever
// path created the org, and restarts a chain that died (a permanently failed
// run that never rescheduled).
//
// Best-effort: a failure is logged and the sweep goes on.
func sweepMissingAggregationJobs(ctx context.Context, jctx *jobdef.JobContext) {
	if jctx.Services == nil || jctx.Services.Jobs == nil {
		return
	}

	orgs, err := jctx.DBService.ListOrganizations(ctx)
	if err != nil {
		jctx.Logger.WarnContext(ctx, "Failed to list organizations for the aggregation sweep", "error", err)

		return
	}

	createMissingAggregationJobs(ctx, jctx, orgs)
}

// createMissingAggregationJobs gives each of orgs that has no pending or
// running aggregation job a fresh one, due now. It is the only way the startup
// job and the periodic sweep create one.
//
// An org whose chain is alive is left alone, for two reasons. A plain CreateJob
// would move its pending run to now, aggregating every org on every sweep and
// on every server start. And CreateJob only dedupes against a pending job: for
// an org whose run is in progress on another node (a rolling update), it
// inserts a second job, and two runs then compact the same buckets and write
// the same archive files at once.
//
// Best-effort: a failure on one org is logged and the others go on.
func createMissingAggregationJobs(ctx context.Context, jctx *jobdef.JobContext, orgs []*models.Organization) {
	log := jctx.Logger
	jobs := jctx.Services.Jobs
	created := 0

	for _, org := range orgs {
		alive, aliveErr := hasLiveAggregationJob(ctx, jobs, org.UID)
		if aliveErr != nil {
			log.WarnContext(ctx, "Failed to look up aggregation jobs", "org_uid", org.UID, "error", aliveErr)

			continue
		}

		if alive {
			continue
		}

		if _, createErr := jobs.CreateJob(ctx, org.UID, string(jobdef.JobTypeAggregation), nil, nil); createErr != nil {
			log.WarnContext(ctx, "Failed to create missing aggregation job", "org_uid", org.UID, "error", createErr)

			continue
		}

		created++
	}

	if created > 0 {
		log.InfoContext(ctx, "Created missing aggregation jobs", "count", created)
	}
}

// hasLiveAggregationJob reports whether the org has an aggregation job that is
// pending (a retry clone is pending too) or running.
func hasLiveAggregationJob(ctx context.Context, jobs jobsvc.Service, orgUID string) (bool, error) {
	for _, status := range []models.JobStatus{models.JobStatusPending, models.JobStatusRunning} {
		found, err := jobs.ListJobs(ctx, orgUID, jobsvc.ListJobsOptions{
			Type:   string(jobdef.JobTypeAggregation),
			Status: string(status),
			Limit:  1,
		})
		if err != nil {
			return false, err
		}

		if len(found) > 0 {
			return true, nil
		}
	}

	return false, nil
}
