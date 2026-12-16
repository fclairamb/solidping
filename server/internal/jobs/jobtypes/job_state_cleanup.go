package jobtypes

import (
	"context"
	"encoding/json"
	"time"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/attachments"
	"github.com/fclairamb/solidping/server/internal/handlers/files"
	"github.com/fclairamb/solidping/server/internal/handlers/filestorage"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
	"github.com/fclairamb/solidping/server/internal/jobs/jobsvc"
)

// StateCleanupJobDefinition is the factory for state cleanup jobs.
type StateCleanupJobDefinition struct{}

// Type returns the job type for state cleanup jobs.
func (d *StateCleanupJobDefinition) Type() jobdef.JobType {
	return jobdef.JobTypeStateCleanup
}

// StateCleanupJobConfig is the configuration for a state cleanup job.
// Empty - no configuration needed.
type StateCleanupJobConfig struct{}

// CreateJobRun creates a new state cleanup job run from the given configuration.
func (d *StateCleanupJobDefinition) CreateJobRun(config json.RawMessage) (jobdef.JobRunner, error) {
	var cfg StateCleanupJobConfig
	if len(config) > 0 {
		if err := json.Unmarshal(config, &cfg); err != nil {
			return nil, err
		}
	}

	return &StateCleanupJobRun{config: cfg}, nil
}

// StateCleanupJobRun is an executable state cleanup job instance.
type StateCleanupJobRun struct {
	config StateCleanupJobConfig
}

// Run executes the state cleanup job.
func (r *StateCleanupJobRun) Run(ctx context.Context, jctx *jobdef.JobContext) error {
	log := jctx.Logger

	log.DebugContext(ctx, "Starting state cleanup job")

	// Delete expired state entries
	count, err := jctx.DBService.DeleteExpiredStateEntries(ctx)
	if err != nil {
		log.ErrorContext(ctx, "Failed to delete expired state entries", "error", err)
		return jobdef.NewRetryableError(err)
	}

	// Expired OAuth/rate-limit state is routine churn, not an event: DEBUG
	// either way, so an idle instance stays silent at INFO.
	if count > 0 {
		log.DebugContext(ctx, "Deleted expired state entries", "count", count)
	} else {
		log.DebugContext(ctx, "No expired state entries to delete")
	}

	sweepExpiredAuthHandoffCodes(ctx, jctx)
	sweepExpiredUnconfirmedSubscribers(ctx, jctx)
	sweepOrphanIncidentAttachments(ctx, jctx)
	sweepOrphanCheckAttachments(ctx, jctx)
	sweepExpiredReportFiles(ctx, jctx)
	sweepOrphanedPublications(ctx, jctx)
	sweepMissingAggregationJobs(ctx, jctx)
	sweepDeletedOrganizations(ctx, jctx)

	// Schedule next run in 2 hours
	// Skip if services are not available (e.g., in tests without full service setup)
	if jctx.Services != nil && jctx.Services.Jobs != nil {
		delay := 2 * time.Hour
		scheduledAt := time.Now().Add(delay)
		_, err = jctx.Services.Jobs.CreateJob(ctx, "", string(jobdef.JobTypeStateCleanup), nil, &jobsvc.JobOptions{
			ScheduledAt: &scheduledAt,
		})
		if err != nil {
			log.ErrorContext(ctx, "Failed to schedule next state cleanup job", "error", err)
		}
	}

	return nil
}

// sweepExpiredAuthHandoffCodes deletes federated-login handoff codes past
// their 60-second lifetime (spec 2026-09-25-12). A redeemed code is already
// gone; this reaps the ones nobody came back for. Best-effort like the
// attachment sweep: a failure here must not stop the rest of the job.
func sweepExpiredAuthHandoffCodes(ctx context.Context, jctx *jobdef.JobContext) {
	count, err := jctx.DBService.DeleteExpiredAuthHandoffCodes(ctx, time.Now())
	if err != nil {
		jctx.Logger.WarnContext(ctx, "Failed to delete expired auth handoff codes", "error", err)

		return
	}

	if count > 0 {
		jctx.Logger.InfoContext(ctx, "Deleted expired auth handoff codes", "count", count)
	}
}

// sweepExpiredUnconfirmedSubscribers hard-deletes status-page subscriptions
// whose confirm link expired unclicked (models.SubscriberConfirmTTL). Anyone
// can create such a row through the public subscribe endpoint, so without this
// the table grows without bound from anonymous traffic (spec 2026-10-28-02).
// Confirmed rows are never touched. Best-effort, like the other sweeps.
func sweepExpiredUnconfirmedSubscribers(ctx context.Context, jctx *jobdef.JobContext) {
	before := time.Now().UTC().Add(-models.SubscriberConfirmTTL)

	count, err := jctx.DBService.DeleteExpiredUnconfirmedSubscribers(ctx, before)
	if err != nil {
		jctx.Logger.WarnContext(ctx, "Failed to delete expired unconfirmed status subscribers", "error", err)

		return
	}

	if count > 0 {
		jctx.Logger.InfoContext(ctx, "Deleted expired unconfirmed status subscribers", "count", count)
	}
}

// sweepOrphanedPublications resolves the status-page entries of deleted checks
// that nothing else will ever close (spec 2026-11-05-05): the boot already runs
// it once, this catches the ones a crash between a check's soft delete and its
// notification leaves behind. Best-effort, like the other sweeps.
func sweepOrphanedPublications(ctx context.Context, jctx *jobdef.JobContext) {
	if _, err := newJobPublicationService(jctx).CloseOrphanedPublications(ctx); err != nil {
		jctx.Logger.WarnContext(ctx, "Failed to close status-page entries of deleted checks", "error", err)
	}
}

// attachmentOrphanGrace is how long an attachment must have existed before the
// sweep will consider it. It is a RACE GUARD, not a retention policy: an
// attachment row is written moments after its incident, and on the agent path
// the upload can even arrive before the caller has finished with the incident,
// so sweeping a fresh row risks deleting evidence for an entity that exists
// perfectly well.
const attachmentOrphanGrace = 6 * time.Hour

// attachmentSweepBatch bounds one pass. The sweep runs every two hours off the
// back of the state-cleanup job; there is no value in doing the whole backlog
// in one transaction-hostile burst.
const attachmentSweepBatch = 500

// sweepOrphanIncidentAttachments soft-deletes attachment rows whose
// `incidents/<uid>/…` topic points at an incident that no longer exists.
//
// WHY THIS IS NOT OPTIONAL: an attachment is a blob on somebody's storage
// bill. Without a reaper, every deleted incident leaves its screenshot behind
// forever, and the cost of the feature grows monotonically with churn rather
// than with the number of incidents an operator can actually look at. The
// topic IS the link, so a topic pointing at nothing is the exact definition of
// an orphan — no extra bookkeeping table is needed to find one.
//
// Best-effort and never fatal: this is housekeeping riding on a cleanup job,
// and a failure here must not stop expired state entries from being reaped or
// the next run from being scheduled.
func sweepOrphanIncidentAttachments(ctx context.Context, jctx *jobdef.JobContext) {
	sweepOrphanAttachments(ctx, jctx, attachments.EntityIncidents)
}

// sweepOrphanAttachments soft-deletes one batch of attachments whose entity
// (`<entity>/<uid>/…`) no longer exists.
//
// The orphan test is an anti-join IN SQL (db.Service.ListOrphanAttachments),
// never a page of candidates checked one by one afterwards. The per-row check
// used to run over "the oldest 500 attachments past the grace", and the
// attachments of live, quiet entities never age out of that page: once there
// were 500 of them every real orphan behind them was unreachable, forever
// (spec 2026-09-25-34). With the filter in the query each batch is orphans
// only, so the sweep always makes progress.
func sweepOrphanAttachments(ctx context.Context, jctx *jobdef.JobContext, entity string) {
	log := jctx.Logger

	rows, err := jctx.DBService.ListOrphanAttachments(
		ctx, entity, time.Now().Add(-attachmentOrphanGrace), attachmentSweepBatch,
	)
	if err != nil {
		log.WarnContext(ctx, "Failed to list orphan attachments for GC", "entity", entity, "error", err)

		return
	}

	swept := 0

	for _, row := range rows {
		if delErr := jctx.DBService.DeleteFile(ctx, row.OrganizationUID, row.UID); delErr != nil {
			log.WarnContext(ctx, "Failed to reap orphan attachment",
				"fileUid", row.UID, "error", delErr)

			continue
		}

		swept++
	}

	if swept > 0 {
		log.InfoContext(ctx, "Reaped orphan attachments", "entity", entity, "count", swept)
	}
}

// sweepOrphanCheckAttachments is sweepOrphanIncidentAttachments for the
// check-scoped topic `checks/<uid>/…` (spec 2026-09-25-34): it reaps the
// captures of a check that no longer exists (soft-deleted or gone).
//
// checks.Service.DeleteCheck already reaps them on the normal delete paths;
// this catches the ones that bypass it (organization deletion, direct database
// deletes). Same grace, same batch, same anti-join as the incident sweep.
func sweepOrphanCheckAttachments(ctx context.Context, jctx *jobdef.JobContext) {
	sweepOrphanAttachments(ctx, jctx, attachments.EntityChecks)
}

// reportSweepBatch bounds one pass of the report-retention sweep.
const reportSweepBatch = 500

// sweepExpiredReportFiles purges bug-report screenshots
// (filestorage.GroupTypeReports) older than app.feedback_retention_days, row
// and blob (spec 2026-10-29-01). Anyone can upload one through the anonymous
// report endpoint, and the GitHub issue only links it for a while, so without
// this the store only grows. It covers screenshots only: topic-bearing files in
// the same group (website crawl reports) are never listed. A retention of 0 or less keeps them forever.
// Best-effort, like the other sweeps.
func sweepExpiredReportFiles(ctx context.Context, jctx *jobdef.JobContext) {
	if jctx.AppConfig == nil || jctx.AppConfig.App.FeedbackRetentionDays <= 0 {
		return
	}

	log := jctx.Logger
	retention := time.Duration(jctx.AppConfig.App.FeedbackRetentionDays) * 24 * time.Hour

	rows, err := jctx.DBService.ListFilesByGroup(
		ctx, string(filestorage.GroupTypeReports), time.Now().Add(-retention), reportSweepBatch,
	)
	if err != nil {
		log.WarnContext(ctx, "Failed to list expired report files", "error", err)

		return
	}

	filesSvc := files.NewService(jctx.DBService, jctx.AppConfig)
	purged := 0

	for _, row := range rows {
		if purgeErr := filesSvc.PurgeFile(ctx, row); purgeErr != nil {
			log.WarnContext(ctx, "Failed to purge expired report file", "fileUid", row.UID, "error", purgeErr)

			continue
		}

		purged++
	}

	if purged > 0 {
		log.InfoContext(ctx, "Purged expired report files", "count", purged)
	}
}

// deletedOrgGrace is how long a deleted organization's data is kept before
// sweepDeletedOrganizations purges it for good: the 30 days the privacy
// policy announces, which also leaves room to undo a mistaken deletion by hand.
const deletedOrgGrace = 30 * 24 * time.Hour

// deletedOrgPurgeBatch bounds how many organizations one run purges.
const deletedOrgPurgeBatch = 10

// sweepDeletedOrganizations hard-deletes organizations soft-deleted more than
// deletedOrgGrace ago, with their checks, results, incidents, status pages,
// subscribers and integrations. Their stored files (screenshots, reports,
// logos, attachments, archives) are reaped first (spec 2026-12-16-35), and the
// rows are purged only once that succeeded: the rows are what locates the
// blobs. Best-effort, like the other sweeps: an organization that fails is
// logged and retried on the next run.
func sweepDeletedOrganizations(ctx context.Context, jctx *jobdef.JobContext) {
	orgs, err := jctx.DBService.ListOrganizationsDeletedBefore(
		ctx, time.Now().Add(-deletedOrgGrace), deletedOrgPurgeBatch)
	if err != nil {
		jctx.Logger.WarnContext(ctx, "Failed to list deleted organizations to purge", "error", err)

		return
	}

	for _, org := range orgs {
		reaped, reapErr := files.ReapOrganization(ctx, jctx.DBService, jctx.AppConfig, org.UID)
		if reapErr != nil {
			jctx.Logger.WarnContext(ctx, "Failed to reap the stored files of a deleted organization",
				"orgUID", org.UID, "reapedFiles", reaped, "error", reapErr)

			continue
		}

		if purgeErr := jctx.DBService.PurgeOrganization(ctx, org.UID); purgeErr != nil {
			jctx.Logger.WarnContext(ctx, "Failed to purge deleted organization",
				"orgUID", org.UID, "error", purgeErr)

			continue
		}

		jctx.Logger.InfoContext(ctx, "Purged deleted organization", "orgUID", org.UID, "reapedFiles", reaped)
	}
}
