package backend

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/baselinecapture"
	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkworker/checkjobsvc"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/configpatch"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/incidents"
	"github.com/fclairamb/solidping/server/internal/listingtask"
	"github.com/fclairamb/solidping/server/internal/notifier"
	"github.com/fclairamb/solidping/server/internal/prommetrics"
	"github.com/fclairamb/solidping/server/internal/resultinvert"
)

// DirectBackend implements WorkerBackend by calling the database and services
// directly. This is the production path when the worker runs in the same
// process as the API server; its SubmitResult mirrors the exact
// save-result → process-incidents → release-lease sequence CheckWorker
// performed inline before the WorkerBackend refactor.
type DirectBackend struct {
	dbService   db.Service
	checkJobSvc checkjobsvc.Service
	incidentSvc *incidents.Service
	events      notifier.EventNotifier
	// creds opens the per-job config_private envelope at claim time so the
	// worker loop only ever sees one merged plaintext config. nil (or a
	// service with no master key) is the documented encryption-disabled
	// deployment, where secrets are plaintext in the public config and no
	// envelope exists to open.
	creds credentials.Service
	// cfg carries the integration policy applied when an mqtt check's
	// connectionUid is resolved. nil allows every integration type.
	cfg *config.Config
}

// NewDirectBackend creates a DirectBackend. creds may be nil (tests, or a
// deployment with no master key); jobs carrying an encrypted envelope then
// fail loudly rather than running without their secrets.
func NewDirectBackend(
	dbService db.Service,
	checkJobSvc checkjobsvc.Service,
	incidentSvc *incidents.Service,
	events notifier.EventNotifier,
	creds credentials.Service,
) *DirectBackend {
	return &DirectBackend{
		dbService:   dbService,
		checkJobSvc: checkJobSvc,
		incidentSvc: incidentSvc,
		events:      events,
		creds:       creds,
	}
}

// SetConfig gives the backend the deployment config whose integration policy
// applies to the integrations checks reference (issue #1410).
func (b *DirectBackend) SetConfig(cfg *config.Config) {
	b.cfg = cfg
}

// Register registers or updates a worker in the database.
func (b *DirectBackend) Register(
	ctx context.Context, worker *models.Worker,
) (*models.Worker, error) {
	return b.dbService.RegisterOrUpdateWorker(ctx, worker)
}

// ReleaseStaleLeases frees the leases a previous process of this worker left
// behind (spec 2026-11-14-03).
func (b *DirectBackend) ReleaseStaleLeases(
	ctx context.Context, workerUID string, claimedBefore time.Time,
) (int, error) {
	return b.checkJobSvc.ReleaseWorkerLeases(ctx, workerUID, claimedBefore)
}

// Heartbeat updates the worker's last_active_at timestamp and the reported
// capability set and build version.
func (b *DirectBackend) Heartbeat(
	ctx context.Context, workerUID string, capabilities []string, version string,
) error {
	return b.dbService.UpdateWorkerHeartbeat(ctx, workerUID, capabilities, version)
}

// ClaimJobs claims up to fastLimit jobs for the given worker with the slow
// lane bounded by slowLimit (spec 2026-07-01-03 D3). Claimed jobs come back
// with their secrets already merged — see mergeClaimedSecrets.
func (b *DirectBackend) ClaimJobs(
	ctx context.Context,
	workerUID string,
	region *string,
	fastLimit int,
	slowLimit int,
	maxAhead time.Duration,
) ([]*models.CheckJob, time.Duration, error) {
	jobs, nextIn, err := b.checkJobSvc.ClaimJobs(
		ctx, workerUID, region, fastLimit, slowLimit, maxAhead,
	)
	if err != nil {
		return nil, 0, err
	}

	return b.mergeClaimedSecrets(ctx, workerUID, jobs), nextIn, nil
}

// ClaimJobsForCheck claims any due job rows for one check (express path).
func (b *DirectBackend) ClaimJobsForCheck(
	ctx context.Context,
	workerUID string,
	region *string,
	checkUID string,
) ([]*models.CheckJob, error) {
	jobs, err := b.checkJobSvc.ClaimJobsForCheck(ctx, workerUID, region, checkUID)
	if err != nil {
		return nil, err
	}

	return b.mergeClaimedSecrets(ctx, workerUID, jobs), nil
}

// mergeClaimedSecrets is the in-process half of the "decrypt once at the
// claim/dispatch boundary" invariant: every job leaving a claim carries one
// merged plaintext config and no envelope, so CheckWorker — and every checker
// under it — stays oblivious to encryption entirely. WSBackend does the same
// for the deported path (unsealing its region-sealed envelope), which is why
// the worker loop itself needs no encryption awareness.
//
// A job whose envelope cannot be opened is dropped from the batch and reported
// as an explicit error result, matching WSBackend.submitSealError: running the
// check without its credentials is the failure this guards against (it would
// silently "pass" against endpoints that don't enforce the credential), and a
// silent skip would wedge the job until lease expiry and retry forever with
// nothing in the check's history to explain it. The error result also releases
// the lease and drives incident processing, so the check goes visibly red.
func (b *DirectBackend) mergeClaimedSecrets(
	ctx context.Context, workerUID string, jobs []*models.CheckJob,
) []*models.CheckJob {
	if len(jobs) == 0 {
		return jobs
	}

	out := make([]*models.CheckJob, 0, len(jobs))

	for _, job := range jobs {
		outcome, err := checkjobsvc.MergeJobSecrets(ctx, b.creds, job)
		if outcome == checkjobsvc.SecretMergeNoop || outcome == checkjobsvc.SecretMergeMerged {
			// The secrets are merged; now materialize the ${param:…} half of
			// the effective config (spec 2026-09-11-03). The stored config
			// holds the REFERENCE — this is the only place the value appears,
			// in memory, on its way to the checker. An unresolvable one is an
			// explicit error result for the same reason an unopenable envelope
			// is: a check must never send "${param:x}" to the target.
			if refErr := b.resolveParamRefs(ctx, job); refErr != nil {
				b.submitSecretsError(ctx, job, workerUID, refErr)

				continue
			}

			b.attachBrokerListeners(ctx, job)

			out = append(out, job)

			continue
		}

		// Log the cause (which may carry crypto detail) but report only the
		// static, actionable reason in the result — never a config value.
		slog.ErrorContext(ctx, "Cannot decrypt claimed job credentials",
			"error", err, "check_uid", job.CheckUID, "job_uid", job.UID,
			"organization_uid", job.OrganizationUID)

		b.submitSecretsError(ctx, job, workerUID, checkjobsvc.ResultReason(outcome, err))
	}

	return out
}

// resolveParamRefs resolves the ${param:…} references in a claimed job's config
// and parks the result on the job as a transient overlay. It is NOT merged into
// job.Config here: the worker's per-job log line prints Config, and a password
// pulled out of a parameter has no business being in the worker's logs. The
// overlay is folded in at the last moment, by CheckWorker.materializeConfig.
//
// An mqtt check's connectionUid is resolved here too, into the broker settings
// of its integration (issue #1410), and joins the same overlay.
func (b *DirectBackend) resolveParamRefs(ctx context.Context, job *models.CheckJob) error {
	overlay, err := checkjobsvc.ParamOverlay(ctx, b.dbService, job.OrganizationUID, job.Config)
	if err != nil {
		return err
	}

	connOverlay, err := checkjobsvc.ConnectionOverlay(ctx, checkjobsvc.ConnectionSource{
		Store: b.dbService, Creds: b.creds, Config: b.cfg,
	}, job.OrganizationUID, job.Type, job.Config)
	if err != nil {
		return err
	}

	for key, value := range connOverlay {
		overlay[key] = value
	}

	job.ParamOverlay = overlay
	job.OverlaySecretValues = checkjobsvc.ConnectionSecretValues(connOverlay)

	return nil
}

// submitSecretsError reports an unopenable envelope as an error result so the
// check's history shows the actionable message instead of the check silently
// never running.
func (b *DirectBackend) submitSecretsError(
	ctx context.Context, job *models.CheckJob, workerUID string, reason error,
) {
	if err := b.SubmitResult(ctx, job, workerUID, &SubmitResultRequest{
		Status:          int(models.ResultStatusError),
		Duration:        0,
		Metrics:         map[string]any{},
		Output:          map[string]any{checkerdef.OutputKeyError: reason.Error()},
		Region:          job.Region,
		NextScheduledAt: nextScheduledAt(job),
	}); err != nil {
		slog.ErrorContext(ctx, "Failed to submit credentials error result",
			"error", err, "check_uid", job.CheckUID, "job_uid", job.UID)
	}
}

// nextScheduledAt mirrors CheckWorker's rescheduling for jobs the backend
// terminates before they ever reach a runner.
func nextScheduledAt(job *models.CheckJob) time.Time {
	interval := time.Duration(job.Period)
	now := time.Now()

	if job.ScheduledAt == nil {
		return now.Add(interval)
	}

	if next := job.ScheduledAt.Add(interval); next.After(now) {
		return next
	}

	return now.Add(interval)
}

// tagResultMaintenance tags a result row as maintenance BEFORE the insert
// (spec 2026-08-20-01). Rollup buckets cannot be sliced after the fact, so a
// planned-work tag that arrives after aggregation is worthless. Best-effort: a
// maintenance lookup failure must never cost us the result itself, so the row
// is simply recorded as production traffic and the error logged.
func (b *DirectBackend) tagResultMaintenance(ctx context.Context, result *models.Result) {
	inMaintenance, mwErr := b.incidentSvc.IsCheckInActiveMaintenance(ctx, result.CheckUID)
	if mwErr != nil {
		slog.WarnContext(ctx, "Failed to resolve maintenance window for result tagging",
			"error", mwErr, "check_uid", result.CheckUID)

		return
	}

	result.Maintenance = inMaintenance
}

// applyJobCheckInversion flips the result when the job's check carries the
// inverted flag (issue #1732), once, before anything downstream sees it.
// job.Check is attached at claim time; when it is missing (check deleted
// mid-flight) the raw verdict is saved — fail direction `down`.
func applyJobCheckInversion(ctx context.Context, job *models.CheckJob, result *models.Result) {
	if job.Check == nil {
		slog.DebugContext(ctx, "Check missing from claimed job; result not inverted",
			"check_uid", job.CheckUID)

		return
	}

	resultinvert.ApplyInverted(job.Check, result)
}

// SubmitResult saves the result row (with status tracking), processes
// incidents, and releases the lease — with scheduling state when provided,
// plain otherwise. Incident processing only runs after a successful save (a
// result that never landed must not drive the incident state machine); the
// lease is released regardless so the job never wedges behind a failed write.
func (b *DirectBackend) SubmitResult(
	ctx context.Context,
	job *models.CheckJob,
	workerUID string,
	req *SubmitResultRequest,
) error {
	resultUID, err := uuid.NewV7()
	if err != nil {
		return fmt.Errorf("failed to generate result UID: %w", err)
	}

	// Same rule as the agent path: an OnDemand capture is honored only when
	// the claimed job carried a "Capture now" request (spec 2026-09-25-34).
	job.HonorOnDemand(req.Diagnostics)

	b.recordCaptureFailure(ctx, job, req)

	status := req.Status
	duration := req.Duration
	result := &models.Result{
		UID:             resultUID.String(),
		OrganizationUID: job.OrganizationUID,
		CheckUID:        job.CheckUID,
		PeriodType:      models.PeriodTypeRaw,
		PeriodStart:     time.Now(),
		WorkerUID:       &workerUID,
		Region:          req.Region,
		Status:          &status,
		Duration:        &duration,
		Metrics:         models.JSONMap(req.Metrics),
		Output:          models.JSONMap(req.Output),
		CreatedAt:       time.Now(),
		// Transient: models.Result.Diagnostics is `bun:"-"`, so this never
		// reaches the results table. It exists purely so the incident pipeline
		// below can decide whether this failure is worth keeping the capture for.
		Diagnostics: req.Diagnostics,
	}

	applyJobCheckInversion(ctx, job, result)

	b.tagResultMaintenance(ctx, result)

	if b.submitHealthy(ctx, job, workerUID, req, result) {
		return nil
	}

	saveStart := time.Now()
	saveErr := b.dbService.SaveResultWithStatusTracking(ctx, result)
	prommetrics.RecordCheckStage("save_result", time.Since(saveStart).Seconds())

	if saveErr == nil {
		// A dns run asking for its region's first baseline (spec 2026-10-03-04).
		baselinecapture.Capture(ctx, b.dbService, job, job.Check, result.Region, req.Output)
		configpatch.Apply(ctx, b.dbService, job, req.ConfigPatch)
		// A listing of what the target holds, when one is due (spec
		// 2026-12-19-02). Best-effort, never fails the result.
		listingtask.AfterResult(ctx, job, workerUID, req.Status)

		incStart := time.Now()
		b.processIncidents(ctx, job, result)
		prommetrics.RecordCheckStage("process_incident", time.Since(incStart).Seconds())
	} else {
		slog.ErrorContext(ctx, "Failed to save result", "error", saveErr, "check_uid", job.CheckUID)
	}

	releaseStart := time.Now()

	// A broker check's job stays with the worker that keeps its connection
	// (spec 2026-12-13-07). A no-op for every other job.
	b.updateStickyWorker(ctx, job, workerUID, req)

	releaseErr := b.releaseAfterResult(ctx, job, workerUID, req)
	prommetrics.RecordCheckStage("release_lease", time.Since(releaseStart).Seconds())

	// What the listening checks heard is recorded only by the worker that
	// still held the job: a worker that lost it has lost the connection's
	// turn with it. A newer run of this same worker shares the connection, and
	// what this run drained from it is nowhere else.
	keepsTurn := releaseErr == nil || errors.Is(releaseErr, checkjobsvc.ErrJobReclaimedBySelf)
	if keepsTurn && len(req.Signals) > 0 {
		b.recordBrokerSignals(ctx, job, req)
	}

	if saveErr != nil {
		return fmt.Errorf("failed to save result: %w", saveErr)
	}

	if releaseErr != nil {
		return fmt.Errorf("failed to release lease: %w", releaseErr)
	}

	return nil
}

// recordCaptureFailure records a "Capture now" run that came back without a
// screenshot, so the dashboard can say so instead of waiting (spec
// 2026-09-27-01). Best-effort: it must never cost the result.
func (b *DirectBackend) recordCaptureFailure(ctx context.Context, job *models.CheckJob, req *SubmitResultRequest) {
	requestedAt, reason, failed := job.OnDemandFailure(req.Diagnostics, req.Output)
	if !failed {
		return
	}

	if err := b.dbService.RecordCheckCaptureFailure(ctx, job.UID, requestedAt, reason); err != nil {
		slog.WarnContext(ctx, "Failed to record the capture-now failure",
			"error", err, "check_uid", job.CheckUID, "job_uid", job.UID)
	}
}

// submitHealthy saves the result, updates the check and releases the lease in
// one transaction, when the check was up, is still up, and the run asks for
// nothing else. That is nearly every run of a deployment, and it costs one
// commit instead of four.
//
// It returns false, with nothing written, in every other case and on any
// error: SubmitResult then takes its steps one by one, so a result is never
// lost to this shortcut and the lease is always released.
func (b *DirectBackend) submitHealthy(
	ctx context.Context, job *models.CheckJob, workerUID string, req *SubmitResultRequest, result *models.Result,
) bool {
	if job.Check == nil || len(req.ConfigPatch) > 0 || len(req.Signals) > 0 ||
		req.KeepsConnection || job.StickyWorkerUID != nil || baselinecapture.Requested(req.Output) {
		return false
	}

	start := time.Now()

	saved, err := b.incidentSvc.SaveHealthyResult(ctx, job.Check, result,
		func(ctx context.Context, tx bun.IDB) error {
			return releaseLease(ctx, b.checkJobSvc.WithTx(tx), job, workerUID, req)
		})
	if err != nil {
		// A lost lease or a deleted job is reported by the step-by-step path.
		if !errors.Is(err, checkjobsvc.ErrJobClaimedByAnother) && !errors.Is(err, checkjobsvc.ErrJobGone) {
			slog.WarnContext(ctx, "Failed to save a healthy result in one transaction, saving it step by step",
				"error", err, "check_uid", job.CheckUID)
		}

		return false
	}

	if !saved {
		return false
	}

	prommetrics.RecordCheckStage("save_healthy_result", time.Since(start).Seconds())
	observeRelease(ctx, job, req, nil)
	listingtask.AfterResult(ctx, job, workerUID, req.Status)

	return true
}

// observeRelease reports the outcome of a release for the result's region.
func observeRelease(ctx context.Context, job *models.CheckJob, req *SubmitResultRequest, err error) {
	region := ""
	if req.Region != nil {
		region = *req.Region
	}

	checkjobsvc.ObserveRelease(ctx, slog.Default(), job, region, err)
}

// releaseAfterResult is the lease release of SubmitResult: a release folding
// the scheduling state, or a plain release.
func (b *DirectBackend) releaseAfterResult(
	ctx context.Context, job *models.CheckJob, workerUID string, req *SubmitResultRequest,
) error {
	err := releaseLease(ctx, b.checkJobSvc, job, workerUID, req)
	observeRelease(ctx, job, req, err)

	// The check was deleted (or the region removed) while this run was in
	// flight: the result is stored and there is nothing left to reschedule.
	if errors.Is(err, checkjobsvc.ErrJobGone) {
		slog.DebugContext(ctx, "Released a job that no longer exists",
			"check_uid", job.CheckUID, "job_uid", job.UID)

		return nil
	}

	return err
}

func releaseLease(
	ctx context.Context, jobs checkjobsvc.Service, job *models.CheckJob, workerUID string, req *SubmitResultRequest,
) error {
	switch {
	case req.Sched != nil:
		return jobs.ReleaseLeaseWithSchedulingState(
			ctx, checkjobsvc.LeaseOf(job, workerUID), req.NextScheduledAt,
			req.Sched.CostEWMAMs, req.Sched.DelayEWMAMs,
			req.Sched.EffectiveScheduledAt, req.Sched.Lane,
		)
	default:
		return jobs.ReleaseLease(ctx, checkjobsvc.LeaseOf(job, workerUID), req.NextScheduledAt)
	}
}

// processIncidents mirrors CheckWorker's incident hot path: use the check
// attached at claim time, falling back to a fetch when missing.
func (b *DirectBackend) processIncidents(ctx context.Context, job *models.CheckJob, result *models.Result) {
	check := job.Check
	if check == nil {
		var err error

		check, err = b.dbService.GetCheck(ctx, job.OrganizationUID, job.CheckUID)
		if err != nil {
			slog.WarnContext(ctx, "Failed to fetch check for incident processing", "error", err)

			return
		}
	}

	if err := b.incidentSvc.ProcessCheckResult(ctx, check, result); err != nil {
		slog.WarnContext(ctx, "Failed to process check result for incidents", "error", err)
	}
}

// DeferRateLimited releases the lease and reschedules without writing a result,
// preserving effective_scheduled_at so the deferred job sorts ahead of its
// on-time org siblings next window (spec 2026-08-26-02).
func (b *DirectBackend) DeferRateLimited(
	ctx context.Context,
	job *models.CheckJob,
	workerUID string,
	nextScheduledAt time.Time,
) error {
	return b.checkJobSvc.DeferLeaseRateLimited(ctx, checkjobsvc.LeaseOf(job, workerUID), nextScheduledAt)
}

// LastSignals returns the newest INBOUND SIGNAL row per check (passive
// checks). Deliberately GetLastSignalForChecks and not
// GetLastResultForChecks: SubmitResult above stamps worker_uid on every row
// this worker writes, so "the newest raw row" would be the evaluator reading
// its own previous output (spec 2026-09-02-03).
func (b *DirectBackend) LastSignals(
	ctx context.Context, orgUID string, checkUIDs []string,
) (map[string]*models.Result, error) {
	return b.dbService.GetLastSignalForChecks(ctx, orgUID, checkUIDs)
}

// LastEvaluation implements DeliveryTimeoutReader.
func (b *DirectBackend) LastEvaluation(ctx context.Context, orgUID, checkUID string) (*models.Result, error) {
	rows, err := b.dbService.GetLastResultForChecks(ctx, orgUID, []string{checkUID})
	if err != nil {
		return nil, err
	}

	return rows[checkUID], nil
}

// PrivateLocationAgents implements PrivateLocationReader: the org's agents
// bound to exactly this private region. Exact equality within the org, the
// same predicate ClaimJobsForAgent claims with.
func (b *DirectBackend) PrivateLocationAgents(
	ctx context.Context, orgUID, region string,
) ([]*models.Agent, error) {
	all, err := b.dbService.ListAgents(ctx, orgUID)
	if err != nil {
		return nil, err
	}

	out := make([]*models.Agent, 0, len(all))

	for _, agent := range all {
		if agent.Region == region {
			out = append(out, agent)
		}
	}

	return out, nil
}

// lastDisconnectScan bounds how many of the org's newest disconnect events
// LastAgentDisconnect looks through for one of this region's agents.
const lastDisconnectScan = 200

// LastAgentDisconnect implements PrivateLocationReader: the newest
// agent.disconnected event recorded for this private region.
func (b *DirectBackend) LastAgentDisconnect(
	ctx context.Context, orgUID, region string,
) (*models.Event, error) {
	events, err := b.dbService.ListEvents(ctx, &models.ListEventsFilter{
		OrganizationUID: orgUID,
		EventTypes:      []models.EventType{models.EventTypeAgentDisconnected},
		Limit:           lastDisconnectScan,
	})
	if err != nil {
		return nil, err
	}

	for _, event := range events {
		if eventRegion, _ := event.Payload[models.AgentEventPayloadRegion].(string); eventRegion == region {
			return event, nil
		}
	}

	return nil, nil //nolint:nilnil // no disconnect on record is a normal answer
}

// Hints subscribes to check.created events (the in-process express hint).
func (b *DirectBackend) Hints() <-chan string {
	return b.events.Listen("check.created")
}
