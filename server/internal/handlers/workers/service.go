// Package workers provides the claim/submit business logic shared by every
// remote check executor.
//
// The HTTP edge-worker API this package once served was removed with spec
// 2026-07-16-02 (no production client; auth was a plaintext spw_ bearer token
// matched verbatim). What remains is the transport-agnostic service logic —
// SubmitResult (lease-ownership guard, result write, server-side incident
// processing) — which the WebSocket deported-agent handler reuses.
// Authentication is the transport's concern: the agent WS handshake verifies
// an Ed25519 signature before the upgrade, so no bearer credential exists in
// the database at all.
package workers

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/fclairamb/solidping/server/internal/activation"
	"github.com/fclairamb/solidping/server/internal/baselinecapture"
	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkworker/checkjobsvc"
	"github.com/fclairamb/solidping/server/internal/checkworker/scheduling"
	"github.com/fclairamb/solidping/server/internal/configpatch"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/incidents"
	"github.com/fclairamb/solidping/server/internal/listingtask"
	"github.com/fclairamb/solidping/server/internal/resultinvert"
)

// Service errors.
var (
	ErrWorkerNotFound = errors.New("worker not found")
	ErrJobNotFound    = errors.New("check job not found")
)

// Service provides the transport-agnostic claim/submit business logic.
type Service struct {
	db          db.Service
	checkJobSvc checkjobsvc.Service
	incidentSvc *incidents.Service
	// schedParams drives the post-exec accounting this path performs on behalf
	// of remote executors (see SubmitResult). The zero value is "every
	// scheduling feature off", which reproduces flat FIFO behavior.
	schedParams scheduling.Params
}

// NewService creates a new workers service. schedParams should come from
// scheduling.ParamsFromConfig(cfg.Server.Scheduling) so remote results are
// scored with exactly the knobs the in-process worker uses.
func NewService(
	dbService db.Service,
	checkJobSvc checkjobsvc.Service,
	incidentSvc *incidents.Service,
	schedParams scheduling.Params,
) *Service {
	return &Service{
		db:          dbService,
		checkJobSvc: checkJobSvc,
		incidentSvc: incidentSvc,
		schedParams: schedParams,
	}
}

// Heartbeat updates the worker's last_active_at and, when the executor
// reported one, its capability set (specs 2026-08-15-11, 2026-08-16-02) and
// build version (spec 2026-08-19-07). A nil capability set, or an empty
// version string, leaves the corresponding stored value untouched.
func (s *Service) Heartbeat(
	ctx context.Context, workerUID string, capabilities []string, version string,
) error {
	return s.db.UpdateWorkerHeartbeat(ctx, workerUID, capabilities, version)
}

// SubmitResultRequest is the input for SubmitResult.
type SubmitResultRequest struct {
	JobUID    string `json:"jobUid"`
	WorkerUID string `json:"workerUid"`
	// LeaseToken is the claimed job's LeaseToken. Empty when the executor does
	// not send it back: the lease is then matched on the worker alone.
	LeaseToken string         `json:"leaseToken,omitempty"`
	Status     int            `json:"status"`
	Duration   float32        `json:"duration"`
	Metrics    map[string]any `json:"metrics,omitempty"`
	Output     map[string]any `json:"output,omitempty"`
	// Diagnostics carries the opt-in failure capture reported by the executor
	// (spec 2026-08-20-01). Never written to the result row — it is handed to
	// the incident pipeline, which persists it only on an open/reopen.
	Diagnostics *checkerdef.Diagnostics `json:"diagnostics,omitempty"`
	// ExecStart is the executor's wall-clock probe start, used for the delay
	// sample. nil contributes no delay sample (an agent predating the field).
	ExecStart *time.Time `json:"execStart,omitempty"`
	// FromProbe marks a result produced by an actual check execution, whose
	// duration is therefore a real cost sample. Dispatch-time error results
	// (undecryptable credentials, a tunnel that could not be assembled) leave it
	// false: they never ran the probe, so folding their zero duration into the
	// cost EWMA would make an expensive check look cheap and flip its lane.
	FromProbe bool `json:"fromProbe,omitempty"`
	// ConfigPatch is the result's config patch (checkerdef.Result.ConfigPatch).
	ConfigPatch map[string]any `json:"configPatch,omitempty"`
	// AgentUID is the deported agent that sent the result, named in the
	// lost-lease log line.
	AgentUID string `json:"-"`
}

// SubmitResultResponse is the output for SubmitResult.
type SubmitResultResponse struct {
	NextScheduledAt time.Time `json:"nextScheduledAt"`
}

// recordCaptureFailure records a "Capture now" run that came back without a
// screenshot, so the dashboard can say so instead of waiting (spec
// 2026-09-27-01). Best-effort: it must never cost the result.
func (s *Service) recordCaptureFailure(ctx context.Context, job *models.CheckJob, req *SubmitResultRequest) {
	requestedAt, reason, failed := job.OnDemandFailure(req.Diagnostics, req.Output)
	if !failed {
		return
	}

	if err := s.db.RecordCheckCaptureFailure(ctx, job.UID, requestedAt, reason); err != nil {
		slog.WarnContext(ctx, "Failed to record the capture-now failure",
			"error", err, "check_uid", job.CheckUID, "job_uid", job.UID)
	}
}

// SubmitResult saves a check result, processes incidents, and releases
// the job lease.
func (s *Service) SubmitResult(
	ctx context.Context, req *SubmitResultRequest,
) (*SubmitResultResponse, error) {
	// 1. Look up the check job.
	var job models.CheckJob

	err := s.db.DB().NewSelect().
		Model(&job).
		Where("uid = ?", req.JobUID).
		Scan(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrJobNotFound, err)
	}

	// The row now carries the lease of a newer run: the "Capture now" request on
	// it is that run's, not this result's to answer.
	if req.LeaseToken != "" && (job.LeaseToken == nil || *job.LeaseToken != req.LeaseToken) {
		job.CaptureClaimedAt = nil
	}

	// The check carries the phase the next run is aligned on. Attached here, it
	// also serves RecordResult, which retries the read and logs its failure.
	if check, checkErr := s.db.GetCheck(ctx, job.OrganizationUID, job.CheckUID); checkErr == nil {
		job.Check = check
	}

	if recErr := s.RecordResult(ctx, &job, req); recErr != nil {
		return nil, recErr
	}

	// 5. Release lease, folding in the post-exec scheduling state.
	//
	// This is the accounting parity point (spec 2026-07-27-01 item 4): results
	// arriving over the agent transport used to release the lease and nothing
	// else, so cost/delay EWMAs and lane classification only ever advanced for
	// in-process workers. A shared cloud region served by platform agents would
	// therefore have degraded to unweighted FIFO with every job pinned in the
	// lane it was created in. The computation is the same scheduling.PostExec
	// the in-process worker runs.
	nextScheduledAt := checkjobsvc.NextAgentScheduledAt(&job, job.Check, time.Now())

	err = s.releaseLease(ctx, &job, req, nextScheduledAt)
	// Count the held time and any lost lease, as the in-process worker does.
	region := ""
	if job.Region != nil {
		region = *job.Region
	}

	checkjobsvc.ObserveAgentRelease(ctx, slog.Default(), &job, region, checkjobsvc.AgentRelease{
		AgentUID:  req.AgentUID,
		ExecStart: req.ExecStart,
		Duration:  time.Duration(float64(req.Duration) * float64(time.Millisecond)),
	}, err)

	if err != nil {
		return nil, fmt.Errorf(
			"failed to release lease: %w", err,
		)
	}

	return &SubmitResultResponse{
		NextScheduledAt: nextScheduledAt,
	}, nil
}

// RecordResult saves the result of job and runs what follows a saved result
// (activation, baseline capture, incidents). It never touches the lease: the
// worker-task kinds (spec 2026-10-22-03) release the job their own way. An
// empty req.WorkerUID stores no worker.
func (s *Service) RecordResult(ctx context.Context, job *models.CheckJob, req *SubmitResultRequest) error {
	// An agent's OnDemand marker is honored only when this job's lease really
	// carried a "Capture now" request (spec 2026-09-25-34).
	job.HonorOnDemand(req.Diagnostics)

	s.recordCaptureFailure(ctx, job, req)

	// A result written for a worker task may have no worker row behind it.
	var workerUID *string
	if req.WorkerUID != "" {
		workerUID = &req.WorkerUID
	}

	// 2. Build the result.
	resultUID, err := uuid.NewV7()
	if err != nil {
		return fmt.Errorf("failed to generate result UID: %w", err)
	}

	// Copy the status: ApplyInverted flips *result.Status in place, and the
	// raw verdict (req.Status) is still what releaseLease's TimedOut flag and
	// listingtask.AfterResult must read (issue #1732).
	status := req.Status
	result := &models.Result{
		UID:             resultUID.String(),
		OrganizationUID: job.OrganizationUID,
		CheckUID:        job.CheckUID,
		PeriodType:      "raw",
		PeriodStart:     time.Now(),
		WorkerUID:       workerUID,
		Region:          job.Region,
		Status:          &status,
		Duration:        &req.Duration,
		Metrics:         models.JSONMap(req.Metrics),
		Output:          models.JSONMap(req.Output),
		CreatedAt:       time.Now(),
		// Transient (`bun:"-"`) — for the incident pipeline only, never a column.
		Diagnostics: req.Diagnostics,
	}

	// 3. Invert the result when the check asks for it (issue #1732). Agents
	// keep reporting the raw verdict and stay version-agnostic: the flip is
	// server-side, just before the save. job.Check is attached at claim time;
	// when it is missing (check deleted mid-flight) the check is fetched once
	// here and reused by afterSave instead of a second fetch.
	check := job.Check
	if check == nil {
		check, err = s.db.GetCheck(ctx, job.OrganizationUID, job.CheckUID)
		if err != nil {
			slog.WarnContext(ctx, "Failed to fetch check for result inversion",
				"error", err, "check_uid", job.CheckUID)
			check = nil
		}
	}
	resultinvert.ApplyInverted(check, result)

	// 4. Tag the row as maintenance BEFORE the insert (spec 2026-08-20-01),
	// then save with status tracking. Best-effort: a failed maintenance lookup
	// records the probe as production traffic rather than dropping it.
	if inMaintenance, mwErr := s.incidentSvc.IsCheckInActiveMaintenance(ctx, job.CheckUID); mwErr != nil {
		slog.WarnContext(ctx, "Failed to resolve maintenance window for result tagging",
			"error", mwErr, "check_uid", job.CheckUID)
	} else {
		result.Maintenance = inMaintenance
	}

	if saveErr := s.db.SaveResultWithStatusTracking(ctx, result); saveErr != nil {
		return fmt.Errorf("failed to save result: %w", saveErr)
	}

	activation.Emit(ctx, s.db, job.OrganizationUID,
		models.EventTypeOrgActivationFirstResultReceived,
		activation.SourceSystem, "")

	// 5. Baseline capture and incidents (best-effort).
	s.afterSave(ctx, job, result, req, check)
	configpatch.Apply(ctx, s.db, job, req.ConfigPatch)
	// A listing of what the target holds, when one is due (spec
	// 2026-12-19-02). Best-effort, never fails the result.
	listingtask.AfterResult(ctx, job, req.WorkerUID, req.Status)

	return nil
}

// afterSave runs the best-effort steps that follow a saved result: the dns
// baseline capture, as on the in-process path (spec 2026-10-03-04), then
// incident processing.
func (s *Service) afterSave(
	ctx context.Context, job *models.CheckJob, result *models.Result, req *SubmitResultRequest,
	check *models.Check,
) {
	// RecordResult fetches the check pre-save for the inversion; a nil check
	// here means that fetch failed (or the check is gone), so try once more —
	// incidents still want it when the row is back.
	if check == nil {
		var checkErr error
		check, checkErr = s.db.GetCheck(ctx, job.OrganizationUID, job.CheckUID)
		if checkErr != nil {
			slog.WarnContext(ctx, "Failed to fetch check for incidents", "error", checkErr)
			return
		}
	}

	baselinecapture.Capture(ctx, s.db, job, check, result.Region, req.Output)

	if incErr := s.incidentSvc.ProcessCheckResult(ctx, check, result); incErr != nil {
		slog.WarnContext(ctx, "Failed to process incidents", "error", incErr)
	}
}

// releaseLease releases the job's lease: with the recomputed scheduling state
// for a real probe result, plain otherwise (a dispatch-time error never ran the
// check, so it carries no cost or delay sample to fold in — the same rule
// CheckWorker applies when it submits an error result without a Sched block).
func (s *Service) releaseLease(
	ctx context.Context, job *models.CheckJob, req *SubmitResultRequest, nextScheduledAt time.Time,
) error {
	lease := checkjobsvc.Lease{JobUID: job.UID, WorkerUID: req.WorkerUID, Token: req.LeaseToken}

	if !req.FromProbe {
		return s.checkJobSvc.ReleaseLease(ctx, lease, nextScheduledAt)
	}

	state := s.schedParams.PostExec(&scheduling.PostExecInput{
		PrevCostEWMAMs:       job.CostEWMAMs,
		PrevDelayEWMAMs:      job.DelayEWMAMs,
		PrevLane:             job.Lane,
		PlanWeight:           job.PlanWeight,
		ScheduledAt:          job.ScheduledAt,
		EffectiveScheduledAt: job.EffectiveScheduledAt,
		DurationMs:           float64(req.Duration),
		TimedOut:             req.Status == int(models.ResultStatusTimeout),
		ExecStart:            req.ExecStart,
		NextScheduledAt:      nextScheduledAt,
	})

	return s.checkJobSvc.ReleaseLeaseWithSchedulingState(
		ctx, lease, nextScheduledAt,
		state.CostEWMAMs, state.DelayEWMAMs, state.EffectiveScheduledAt, state.Lane,
	)
}
