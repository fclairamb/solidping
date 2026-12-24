package models

import (
	"time"

	"github.com/google/uuid"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/utils/timeutils"
)

// CheckJob represents a scheduled job for executing a check.
type CheckJob struct {
	UID             string  `bun:"uid,pk,type:varchar(36)"`
	OrganizationUID string  `bun:"organization_uid,notnull"`
	CheckUID        string  `bun:"check_uid"`
	Region          *string `bun:"region"`
	Type            string  `bun:"type"`
	Config          JSONMap `bun:"config,type:jsonb,nullzero"`
	// ConfigPrivate / ConfigPrivateKeys mirror the columns on Check — the
	// scheduler copies them when materializing a job so workers never see
	// plaintext secrets in the row at rest.
	ConfigPrivate     *string `bun:"config_private,type:text,nullzero"`
	ConfigPrivateKeys *string `bun:"config_private_keys,type:text,nullzero"`
	// ConfigSealed mirrors Check.ConfigSealed: the region-sealed (age X25519)
	// envelope shipped VERBATIM to deported agents — the server never decrypts
	// it on the agent dispatch path (spec 2026-07-16-02).
	ConfigSealed   *string            `bun:"config_sealed,type:text,nullzero"`
	Encrypted      bool               `bun:"encrypted,notnull"`
	Period         timeutils.Duration `bun:"period,notnull"`
	ScheduledAt    *time.Time         `bun:"scheduled_at"`
	LeaseWorkerUID *string            `bun:"lease_worker_uid"`
	LeaseExpiresAt *time.Time         `bun:"lease_expires_at"`
	LeaseStarts    int                `bun:"lease_starts,notnull"`
	// LeaseToken is the random ID of the claim that holds the lease. The
	// runners of a worker share its UID, so only the token tells a run whether
	// the lease is still its own. NULL when unleased.
	LeaseToken *string `bun:"lease_token"`
	// StickyWorkerUID is the worker that holds the kept connection of a
	// broker check (an `mqtt` check with shareConnection, spec 2026-12-13-07).
	// While it is set, only that worker may claim the job until scheduled_at
	// plus the lease margin. NULL for every other job.
	StickyWorkerUID *string   `bun:"sticky_worker_uid"`
	UpdatedAt       time.Time `bun:"updated_at,notnull,default:current_timestamp"`

	// Cost-aware, plan-weighted scheduling (spec 2026-06-30-09).
	//
	// CostEWMAMs is an exponentially-weighted moving average of execution
	// duration in milliseconds, updated in the post-exec write (ReleaseLease).
	// Timeouts pin it to the ceiling. Drives slow-lane classification and the
	// cost-aware execution timeout. 0 until the job's first run.
	CostEWMAMs float64 `bun:"cost_ewma_ms,notnull"`
	// DelayEWMAMs is an EWMA of how late the job actually started relative to
	// its real scheduled_at (probe start − scheduled_at, floored at 0), updated
	// in the post-exec write. Pure telemetry (spec 2026-07-01-02): it feeds the
	// cost-distribution endpoint and the lane-split go/no-go but never the claim
	// order — delay is a victim signal, and folding it into the offset punished
	// starved checks and spiraled unboundedly under overload. 0 until the job's
	// first run. Added by migration 007.
	DelayEWMAMs float64 `bun:"delay_ewma_ms,notnull"`
	// PlanWeight is the denormalized plan tier copied from org_entitlements
	// (0 = free; higher = more protected). Reserved capacity + deadline credit
	// for paid orgs. Refreshed on entitlement change and reconcile.
	PlanWeight int `bun:"plan_weight,notnull"`
	// EffectiveScheduledAt is scheduled_at + cost_ewma×CostOffsetWeight −
	// tier_credit, with the offset clamped to scheduling.MaxDeprioritizeOffset.
	// The claim SELECT gates on scheduled_at but orders by this column, so
	// de-prioritization only bites under contention (D2/Option A). Backfilled to
	// scheduled_at by migration 006; delay-era offsets healed by migration 008.
	//
	// A rate-limited deferral deliberately does NOT re-anchor this column
	// (checkjobsvc.DeferLeaseRateLimited, spec 2026-08-26-02): a job the per-org
	// bucket turned away keeps the tick it missed as its ordering key, so it
	// grows more overdue every window it loses and wins the next contended slot.
	// That is what makes an over-cap org rotate its deficit instead of starving
	// the same UID-hash phases forever.
	EffectiveScheduledAt *time.Time `bun:"effective_scheduled_at"`
	// Lane is the scheduling class (spec 2026-07-01-03): 0 = fast, 1 = slow
	// (scheduling.LaneFast / LaneSlow). Classified from the cost EWMA with
	// hysteresis in the post-exec write; new rows start fast (first run is
	// FIFO; one execution reclassifies). The claim runs two lane-filtered
	// SELECTs so slow jobs can never occupy more than pool_size −
	// fast_lane_reserved slots on a worker. Added by migration 009.
	Lane uint8 `bun:"lane,notnull"`

	// CaptureRequestedAt is a pending on-demand screenshot request ("Capture
	// now", spec 2026-09-25-34). The API sets it on ONE of the check's job rows
	// and pulls scheduled_at to now; the claim that picks the row up clears the
	// column in the same transaction while the claimed struct keeps the value,
	// which is what tells the worker to force the capture. Nil is the norm.
	CaptureRequestedAt *time.Time `bun:"capture_requested_at"`
	// CaptureClaimedAt is the request the CURRENT lease carries: the claim
	// moves capture_requested_at here and the release clears it. The result
	// submission honors a capture's OnDemand marker only when this is set, so
	// an agent cannot get a healthy run stored as "capture-now" by claiming it.
	CaptureClaimedAt *time.Time `bun:"capture_claimed_at"`
	// CaptureFailedRequestAt is the requested-at of the newest "Capture now"
	// request this job ran that came back WITHOUT a screenshot, and
	// CaptureFailureReason says why (spec 2026-09-27-01). Written by the result
	// submission (OnDemandFailure), read by the screenshot listing so the
	// dashboard stops waiting. A success writes nothing. Nil is the norm.
	CaptureFailedRequestAt *time.Time `bun:"capture_failed_request_at"`
	CaptureFailureReason   *string    `bun:"capture_failure_reason"`

	// RunRequestedAt is a run request that arrived while the job was leased
	// (spec 2026-10-12-05): "Run now", or a check edit whose new config or
	// period the in-flight run does not carry. The release cannot keep a due
	// time written under the lease, so it reads this instead: every release
	// makes the job due at it and clears it. A claim that starts a fresh run
	// clears it too, since that run answers the request. Nil is the norm.
	RunRequestedAt *time.Time `bun:"run_requested_at"`

	// Multi-step run pointers (spec 2026-10-03-03). A multi-step check (the
	// website crawl) runs as a series of slices on the bulk lane; these name
	// the run in progress. StepRunUID nil = no run in progress. The state of
	// the run is the `checks/<uid>/step-state` attachment StepStateFileUID
	// names (nil on the first slice). StepFailures counts consecutive failed
	// slices: three end the run.
	StepRunUID       *string    `bun:"step_run_uid"`
	StepRunStartedAt *time.Time `bun:"step_run_started_at"`
	StepCount        int        `bun:"step_count,notnull"`
	StepStateFileUID *string    `bun:"step_state_file_uid"`
	StepFailures     int        `bun:"step_failures,notnull"`

	// ParamOverlay carries the ${param:…} values resolved at the claim /
	// dispatch boundary (checkjobsvc.ParamOverlay). Transient: never persisted
	// (bun:"-"), and deliberately kept OUT of Config until the worker is about
	// to hand the config to the checker — the job's own "Executing check job"
	// log line prints Config, so leaving the reference there is what keeps a
	// referenced password out of the worker's logs.
	ParamOverlay map[string]any `bun:"-"`

	// OverlaySecretValues are the secrets ParamOverlay carries that replace
	// no reference in Config: the password an mqtt check's connectionUid
	// resolved to (issue #1410). The worker masks them in the result like a
	// resolved reference. Transient, never persisted, serialized or logged.
	OverlaySecretValues []string `bun:"-" json:"-"`

	// KeepsConnection and BrokerListeners are set at the claim boundary for
	// the job of a broker check (an `mqtt` check with shareConnection, spec
	// 2026-12-13-07): the run keeps its connection, and serves the listening
	// checks attached to it. Transient, in-process only: a deported agent runs
	// such a check on a connection per run.
	KeepsConnection bool                        `bun:"-" json:"-"`
	BrokerListeners []checkerdef.BrokerListener `bun:"-" json:"-"`

	// DisplayURL is config["url"] rendered for the stored result: `${var:…}`
	// replaced by this run's generated values, `${env:…}` / `${param:…}` left
	// literal. Set by the worker's materializeConfig only when the URL holds a
	// secret reference; empty otherwise. Transient: never persisted.
	DisplayURL string `bun:"-"`

	// StoredConfig is the config as the job was claimed, before a deported
	// agent merged its sealed envelope (which holds the resolved ${param:…}
	// values) over Config. The repair grant is decided on it (spec
	// 2026-10-25-01). Set only by the agent backend; transient, never
	// persisted and never read off the wire, so a config cannot set it.
	StoredConfig JSONMap `bun:"-"`

	// ResolvedRefValues are the values the ${env:…} / ${param:…} references
	// of the config resolved to, set by the worker's materializeConfig (spec
	// 2026-11-15-01) and handed to the checker on its context. Secrets:
	// transient, never persisted, serialized or logged.
	ResolvedRefValues []string `bun:"-" json:"-"`

	// ClaimedAt is when this process took the lease on the row. Set by the
	// claim; transient, never persisted and never read off the wire (an agent
	// result rebuilds the job from the database, so it is nil there). The
	// claim-to-release histogram is measured from it (spec 2026-11-11-06).
	ClaimedAt *time.Time `bun:"-" json:"-"`

	// Check is the check this job executes, populated at claim time by
	// ClaimJobs / ClaimJobsForCheck so the incident hot path can skip a
	// per-result GetCheck round-trip. Transient: never persisted (bun:"-").
	// May be nil if the check was deleted between scheduling and claim.
	Check *Check `bun:"-"`
}

// NewCheckJob creates a new check job with generated UID.
func NewCheckJob(orgUID string, checkUID string, period timeutils.Duration) *CheckJob {
	now := time.Now()

	return &CheckJob{
		UID:             uuid.New().String(),
		OrganizationUID: orgUID,
		CheckUID:        checkUID,
		Period:          period,
		Config:          make(JSONMap),
		ScheduledAt:     &now,
		// Anchor the WFQ ordering key to scheduled_at on creation; the
		// post-exec write refines it once a cost signal exists.
		EffectiveScheduledAt: &now,
		// New jobs start in the fast lane (Lane zero value = 0): the first run
		// is FIFO and the post-exec write reclassifies from the measured cost.
		// A multi-step type is moved to the bulk lane (InitialLaneForType).
		Lane:      0,
		UpdatedAt: now,
	}
}

// LaneBulk mirrors scheduling.LaneBulk (models cannot import scheduling; a
// test pins the two together). Multi-step check types run on it.
const LaneBulk uint8 = 2

// InitialLaneForType is the lane a new job of checkType starts in: bulk for a
// multi-step type (spec 2026-10-03-03), fast for everything else.
func InitialLaneForType(checkType string) uint8 {
	if checkerdef.CheckType(checkType).IsMultiStep() {
		return LaneBulk
	}

	return 0
}

// IsInternal reports whether this job belongs to an internal, server-created
// check (worker self-stats plumbing).
//
// ONE HELPER SO THE TWO RATE GATES CANNOT DISAGREE — the in-process worker gate
// (checkworker.applyRateLimitGate) and the agent dispatch gate
// (agentws.handleClaim) both call it, the same way both delegate "what is a
// passive check" to checkerdef. An internal check is exempt from the MaxChecks
// quota and invisible to the checks-per-minute demand figure, so it must not
// draw MaxChecksPerMinute tokens either (spec 2026-08-27-01): counting nowhere
// has to mean counting nowhere, or the predicted demand and the factual skip
// counter describe different fleets.
//
// Reads the check attached at claim time (checkjobsvc.attachChecks, inside the
// claim transaction) — no column on check_jobs, no migration. A nil Check means
// the row was deleted between scheduling and claim; that job is treated as a
// normal metered one, which is the safe direction.
func (j *CheckJob) IsInternal() bool {
	return j.Check != nil && j.Check.Internal
}

// RateLimitDeferred reports whether the per-org rate limiter turned this job
// away at its previous tick. A deferral advances scheduled_at by a period but
// keeps effective_scheduled_at (spec 2026-08-26-02), so the two end up about a
// period apart. A normal job has them within the scheduling offsets (seconds).
func (j *CheckJob) RateLimitDeferred() bool {
	if j.ScheduledAt == nil || j.EffectiveScheduledAt == nil || j.Period <= 0 {
		return false
	}

	return j.ScheduledAt.Sub(*j.EffectiveScheduledAt) >= time.Duration(j.Period)/2
}

// CheckJobUpdate represents fields that can be updated.
type CheckJobUpdate struct {
	Region            *string
	Config            *JSONMap
	ConfigPrivate     *string
	ConfigPrivateKeys *string
	Encrypted         *bool
	Period            *timeutils.Duration
	ScheduledAt       *time.Time
	LeaseWorkerUID    *string
	LeaseExpiresAt    *time.Time
	LeaseStarts       *int
}

// HonorOnDemand drops an OnDemand marker this job's lease did not ask for
// (spec 2026-09-25-34). The marker rides the agent's result frame, so it is the
// agent's word; the job row's capture_claimed_at is the server's. Called by
// both result-submission paths before the incident pipeline sees the result.
func (j *CheckJob) HonorOnDemand(diagnostics *checkerdef.Diagnostics) {
	if diagnostics == nil || diagnostics.Screenshot == nil || j.CaptureClaimedAt != nil {
		return
	}

	diagnostics.Screenshot.OnDemand = false
}

// MaxCaptureFailureReasonLen caps the stored reason of a failed "Capture now".
// The reason can come from a deported agent, so it is bounded before it is
// written; a readable reason is a sentence, not a stack dump.
const MaxCaptureFailureReasonLen = 500

// captureNoImageReason is the reason recorded when a run carrying a "Capture
// now" request produced neither a screenshot nor an explanation of its own
// (a js check whose script never called page.screenshot(), an agent that
// predates ScreenshotError).
const captureNoImageReason = "the run finished without taking a screenshot"

// OnDemandFailure reports whether this job's lease carried a "Capture now"
// request that the submitted result failed to answer (spec 2026-09-27-01):
// the lease carried one (capture_claimed_at, the same guard as HonorOnDemand)
// and the result has no screenshot. It returns the request's requested-at and
// why it failed: the checker's own ScreenshotError when it attempted a
// capture, else the result's error output (a run with no browser at all),
// else a generic reason. Called by both result-submission paths.
func (j *CheckJob) OnDemandFailure(
	diagnostics *checkerdef.Diagnostics, output map[string]any,
) (time.Time, string, bool) {
	if j.CaptureClaimedAt == nil {
		return time.Time{}, "", false
	}

	if diagnostics != nil && diagnostics.Screenshot != nil {
		return time.Time{}, "", false
	}

	reason := ""
	if diagnostics != nil {
		reason = diagnostics.ScreenshotError
	}

	if reason == "" {
		if msg, ok := output[checkerdef.OutputKeyError].(string); ok {
			reason = msg
		}
	}

	if reason == "" {
		reason = captureNoImageReason
	}

	if runes := []rune(reason); len(runes) > MaxCaptureFailureReasonLen {
		reason = string(runes[:MaxCaptureFailureReasonLen])
	}

	return *j.CaptureClaimedAt, reason, true
}
