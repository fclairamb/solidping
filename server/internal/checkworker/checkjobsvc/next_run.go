package checkjobsvc

import (
	"time"

	"github.com/fclairamb/solidping/server/internal/checkworker/scheduling"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// NextScheduledAt is the next run of job after anchor: the next tick on the
// job's own phase (spec 2026-07-05-08 D1), computed from the same inputs as
// reconcile (check period, pinned phase offset, regions, region spread) so
// every path agrees on it. Late jobs therefore go back to their own phase
// instead of herding on the instant they were handled, which would drain the
// per-org token bucket in one burst.
//
// Without a check (the row is gone, or could not be read) or with a
// non-positive period, it keeps the scheduled_at + period cadence, or
// anchor + period when that is already past.
func NextScheduledAt(job *models.CheckJob, check *models.Check, anchor time.Time) time.Time {
	jobPeriod := time.Duration(job.Period)

	if check != nil && check.Period > 0 && jobPeriod > 0 {
		basePeriod := time.Duration(check.Period)
		spread := scheduling.RegionSpread(basePeriod, len(check.Regions), check.RegionSpreadDuration())

		return scheduling.NextAlignedOffset(
			anchor, basePeriod, jobPeriod, job.CheckUID, check.PhaseOffsetDuration(),
			job.Region, check.Regions, spread,
		)
	}

	if job.ScheduledAt != nil {
		if next := job.ScheduledAt.Add(jobPeriod); next.After(anchor) {
			return next
		}
	}

	return anchor.Add(jobPeriod)
}

// NextAgentScheduledAt is NextScheduledAt for a job released on behalf of a
// deported agent. Unlike the in-process worker, which waits for the tick before
// it gates or runs a job, the server can release an agent's job before its
// tick: the claim is up to maxClaimAheadFloor early, and the rate gate and the
// dispatch errors apply right there. The next run is then counted from the tick
// the claim consumed, otherwise that same tick would be handed out again.
func NextAgentScheduledAt(job *models.CheckJob, check *models.Check, now time.Time) time.Time {
	anchor := now
	if job.ScheduledAt != nil && job.ScheduledAt.After(now) {
		anchor = *job.ScheduledAt
	}

	return NextScheduledAt(job, check, anchor)
}
