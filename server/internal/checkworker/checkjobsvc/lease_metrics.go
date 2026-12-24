package checkjobsvc

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/prommetrics"
)

// ObserveRelease records the outcome of the release that ends a check run
// (spec 2026-11-11-06): the claim-to-release time, when the job carries its
// claim time, and a lost lease — the release refused with
// ErrJobClaimedByAnother because the lease expired and another run, of a peer or
// of this same worker, claimed the job. The lost-lease log line carries what is
// needed to size SP_CHECKERS_LEASE_MARGIN from it alone: when the lease expired,
// when the release came, by how much it was missed, the check period and timeout.
//
// region is the region of the result (the job's, falling back to the
// worker's); an empty region is reported as such.
func ObserveRelease(ctx context.Context, logger *slog.Logger, job *models.CheckJob, region string, err error) {
	now := time.Now()

	if job.ClaimedAt != nil && (err == nil || errors.Is(err, ErrJobClaimedByAnother)) {
		prommetrics.RecordCheckLeaseHeld(region, now.Sub(*job.ClaimedAt).Seconds())
	}

	if !errors.Is(err, ErrJobClaimedByAnother) {
		return
	}

	prommetrics.RecordCheckLeaseLost(region)

	if logger == nil {
		logger = slog.Default()
	}

	attrs := append(leaseLostAttrs(job, region, now), "same_worker", errors.Is(err, ErrJobReclaimedBySelf))
	msg := "Check lease lost: the job was claimed again before this run released it"

	// Only this process's claimed copy knows its own lease. A job rebuilt from
	// the database at result time (the agent path) carries the row as it is
	// now, which is the peer's lease, so it would report a wrong expiry.
	if job.ClaimedAt != nil && job.LeaseExpiresAt != nil {
		attrs = append(attrs,
			"lease_expires_at", *job.LeaseExpiresAt,
			"missed_by", now.Sub(*job.LeaseExpiresAt).String(),
			"held", now.Sub(*job.ClaimedAt).String(),
			"lease_window", job.LeaseExpiresAt.Sub(*job.ClaimedAt).String(),
		)

		// A lease lost before it expired was freed by something else (a new
		// process of the same worker): a larger margin would change nothing.
		if now.After(*job.LeaseExpiresAt) {
			msg += " (raise SP_CHECKERS_LEASE_MARGIN for this region)"
		}
	}

	logger.WarnContext(ctx, msg, attrs...)
}

// AgentRelease describes a release made by the server on behalf of a deported
// agent, from the result the agent sent.
type AgentRelease struct {
	// AgentUID is the agent that ran the check.
	AgentUID string
	// ExecStart is the agent's wall-clock probe start; nil on an agent
	// predating the field.
	ExecStart *time.Time
	// Duration is the probe duration the agent reported.
	Duration time.Duration
}

// ObserveAgentRelease is ObserveRelease for a result that came from a deported
// agent. The server took the lease on the agent's behalf and the agent's
// owner cannot change the server's SP_CHECKERS_LEASE_MARGIN, so the lost-lease
// line names the agent and says how old the result was when it arrived: a
// result that took long to arrive points at a slow, sleeping or disconnected
// agent. The job here is rebuilt from the database, which now holds the
// peer's lease, so the agent's own lease expiry is not known and not logged.
func ObserveAgentRelease(
	ctx context.Context, logger *slog.Logger, job *models.CheckJob, region string, rel AgentRelease, err error,
) {
	now := time.Now()

	if job.ClaimedAt != nil && (err == nil || errors.Is(err, ErrJobClaimedByAnother)) {
		prommetrics.RecordCheckLeaseHeld(region, now.Sub(*job.ClaimedAt).Seconds())
	}

	if !errors.Is(err, ErrJobClaimedByAnother) {
		return
	}

	prommetrics.RecordCheckLeaseLost(region)

	if logger == nil {
		logger = slog.Default()
	}

	attrs := leaseLostAttrs(job, region, now)
	attrs = append(attrs, "agent_uid", rel.AgentUID, "duration", rel.Duration.String())

	if rel.ExecStart != nil {
		finished := rel.ExecStart.Add(rel.Duration)
		attrs = append(attrs,
			"exec_start", *rel.ExecStart,
			// From the probe start to the result's arrival: compare it with
			// the check timeout to see how far past its lease the agent was.
			"since_exec_start", now.Sub(*rel.ExecStart).String(),
			// From the probe end to the result's arrival: time the result
			// spent on the agent or on the way.
			"result_delay", now.Sub(finished).String(),
		)
	}

	logger.WarnContext(ctx,
		"Agent result arrived after its lease expired: the job was re-claimed before the result came "+
			"(a slow probe, a sleeping device or a dropped connection on the agent delays its results)",
		attrs...)
}

// leaseLostAttrs returns the attributes every lost-lease line carries.
func leaseLostAttrs(job *models.CheckJob, region string, now time.Time) []any {
	attrs := []any{
		"job_uid", job.UID,
		"check_uid", job.CheckUID,
		"region", region,
		"now", now,
		"period", time.Duration(job.Period).String(),
	}

	if timeout, ok := PerCheckTimeout(job.Config); ok {
		attrs = append(attrs, "timeout", timeout.String())
	} else {
		attrs = append(attrs, "timeout", "default")
	}

	return attrs
}
