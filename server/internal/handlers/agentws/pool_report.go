package agentws

import (
	"context"

	agentcrypto "github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// maxReportedPool bounds a reported pool size: the frame is untrusted input,
// and an absurd value would only make the agent's region look oversized.
const maxReportedPool = 100_000

// sanePoolReport checks an agent's pool report (untrusted input) and clamps
// its reserve into [0, size−1], as the worker itself does. ok is false for a
// report that cannot be a real pool: it is then ignored.
func sanePoolReport(report *agentcrypto.PoolReport) (agentcrypto.PoolReport, bool) {
	if report == nil || report.Size <= 0 || report.Size > maxReportedPool {
		return agentcrypto.PoolReport{}, false
	}

	sane := agentcrypto.PoolReport{
		Size:             report.Size,
		FastLaneReserved: min(max(report.FastLaneReserved, 0), report.Size-1),
	}

	if report.MaxPoolHint != nil && *report.MaxPoolHint >= 0 {
		hint := min(*report.MaxPoolHint, maxReportedPool)
		sane.MaxPoolHint = &hint
	}

	return sane, true
}

// recordAgentPool stores the runner pool an agent reported on its workers
// row (spec 2026-12-08-01), where the daily scheduling review reads the
// capacity of every worker. Written once per connection and again when it
// changes; a frame without one (an older agent, or a claim that does not
// repeat it) leaves the row as it is. Best effort: a failure is logged.
func (h *Handler) recordAgentPool(ctx context.Context, state *connState, frame *agentcrypto.ClientFrame) {
	report, ok := sanePoolReport(frame.Pool)
	if !ok || state.workerUID == "" {
		return
	}

	if state.poolStored != nil && samePool(state.poolStored, &report) {
		return
	}

	_, err := h.dbService.DB().NewUpdate().
		Model((*models.Worker)(nil)).
		Set("pool_size = ?", report.Size).
		Set("fast_lane_reserved = ?", report.FastLaneReserved).
		Set("max_pool_hint = ?", report.MaxPoolHint).
		Where("uid = ?", state.workerUID).
		Exec(ctx)
	if err != nil {
		h.logger.WarnContext(ctx, "could not record the agent's pool", logKeyAgent, state.agent.UID, "error", err)

		return
	}

	state.poolStored = &report
}

func samePool(stored, report *agentcrypto.PoolReport) bool {
	if stored.Size != report.Size || stored.FastLaneReserved != report.FastLaneReserved {
		return false
	}

	if stored.MaxPoolHint == nil || report.MaxPoolHint == nil {
		return stored.MaxPoolHint == report.MaxPoolHint
	}

	return *stored.MaxPoolHint == *report.MaxPoolHint
}
