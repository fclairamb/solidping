package regions

import (
	"context"
	"fmt"
	"time"

	"github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// LivenessIdleFactor is how many idle windows an agent may stay silent before
// it counts as offline (spec 2026-12-10-02): an agent that set maxIdleSeconds
// is live for max(WorkerLivenessWindow, LivenessIdleFactor × its window).
const LivenessIdleFactor = 5

// MaxLivenessWindow is the longest liveness window any worker or agent can
// have: LivenessIdleFactor × the longest idle window.
const MaxLivenessWindow = LivenessIdleFactor * agents.MaxMaxIdle

// LivenessWindow is how long a worker or agent with this idle window (nil:
// none) may stay silent and still count as live.
func LivenessWindow(maxIdleSeconds *int) time.Duration {
	if maxIdleSeconds == nil || *maxIdleSeconds <= 0 {
		return WorkerLivenessWindow
	}

	return max(WorkerLivenessWindow, LivenessIdleFactor*time.Duration(*maxIdleSeconds)*time.Second)
}

// LivenessCutoff is the oldest last-seen instant that still counts as live at
// now for a worker or agent with this idle window (nil: none).
func LivenessCutoff(now time.Time, maxIdleSeconds *int) time.Time {
	return now.Add(-LivenessWindow(maxIdleSeconds))
}

// IsAgentLive is THE per-agent liveness rule for a private location (spec
// 2026-09-25-01): the agent is active (a revoked agent can no longer
// authenticate, let alone claim) and was seen within its liveness window,
// inclusive. The window follows the agent's idle window (spec 2026-12-10-02).
//
// Region health, the private-location liveness monitor and the Private
// Locations page all read it (spec 2026-09-25-05), so an agent can never be
// "online" on one surface and "offline" on another.
func IsAgentLive(status string, lastSeenAt *time.Time, maxIdleSeconds *int, now time.Time) bool {
	return status == models.AgentStatusActive && lastSeenAt != nil &&
		!lastSeenAt.Before(LivenessCutoff(now, maxIdleSeconds))
}

// IsWorkerLive reports whether a worker row checked in within its liveness
// window (an agent's worker row carries the agent's idle window).
func IsWorkerLive(worker *models.Worker, now time.Time) bool {
	return worker.DeletedAt == nil && worker.LastActiveAt != nil &&
		!worker.LastActiveAt.Before(LivenessCutoff(now, worker.MaxIdleSeconds()))
}

// LiveWorkerLister is the read LiveWorkers needs (db.Service has it).
type LiveWorkerLister interface {
	ListLiveWorkers(ctx context.Context, since time.Time) ([]*models.Worker, error)
}

// LiveWorkers lists the workers live at now, each judged by its own liveness
// window: it reads every worker seen within the longest possible window, then
// keeps those within their own.
func LiveWorkers(ctx context.Context, lister LiveWorkerLister, now time.Time) ([]*models.Worker, error) {
	workers, err := lister.ListLiveWorkers(ctx, now.Add(-MaxLivenessWindow))
	if err != nil {
		return nil, fmt.Errorf("failed to list live workers: %w", err)
	}

	live := workers[:0]

	for _, worker := range workers {
		if IsWorkerLive(worker, now) {
			live = append(live, worker)
		}
	}

	return live, nil
}
