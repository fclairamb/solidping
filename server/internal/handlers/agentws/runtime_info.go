package agentws

import (
	"context"

	agentcrypto "github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/agentupdate"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/runtimeenv"
)

// runtimeReport is what an agent said about where it runs and whether it
// updated its own binary (spec 2026-12-01-05).
type runtimeReport struct {
	runtime      string
	selfUpdated  bool
	imageVersion string
}

// runtimeReportOf reads the runtime fields of an enroll or claim frame. An
// unknown runtime reads as not reported, and the image version is kept only
// for a self-updated agent and when it is a release version.
func runtimeReportOf(frame *agentcrypto.ClientFrame) runtimeReport {
	if !runtimeenv.Valid(frame.Runtime) {
		return runtimeReport{}
	}

	report := runtimeReport{runtime: frame.Runtime, selfUpdated: frame.SelfUpdated}

	if frame.SelfUpdated {
		if imageVersion, ok := agentupdate.ReleaseVersion(frame.ImageVersion); ok {
			report.imageVersion = imageVersion
		}
	}

	return report
}

// recordRuntimeInfo stores the agent's runtime report on its workers row,
// once per connection and again whenever it changes. A frame without one (an
// older agent, or a claim that does not repeat it) leaves the row as it is.
// Best effort: a failure is logged.
func (h *Handler) recordRuntimeInfo(ctx context.Context, state *connState, report runtimeReport) {
	if report.runtime == "" || state.workerUID == "" {
		return
	}

	if state.runtimeStored != nil && *state.runtimeStored == report {
		return
	}

	var imageVersion *string
	if report.imageVersion != "" {
		imageVersion = &report.imageVersion
	}

	if _, err := h.dbService.DB().NewUpdate().Model((*models.Worker)(nil)).
		Set("agent_runtime = ?", report.runtime).
		Set("self_updated = ?", report.selfUpdated).
		Set("image_version = ?", imageVersion).
		Where("uid = ?", state.workerUID).
		Exec(ctx); err != nil {
		h.logger.WarnContext(ctx, "could not record the agent's runtime", logKeyAgent, state.agent.UID, "error", err)

		return
	}

	stored := report
	state.runtimeStored = &stored
}
