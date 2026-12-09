package agentws

import (
	"context"

	agentcrypto "github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/agentupdate"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/runtimeenv"
	"github.com/fclairamb/solidping/server/internal/sysinfo"
)

// runtimeReport is what an agent said about where it runs and whether it
// updated its own binary (spec 2026-12-01-05).
type runtimeReport struct {
	runtime      string
	selfUpdated  bool
	imageVersion string
	// system is the host report (spec 2026-12-09-01); zero when absent.
	system sysinfo.Info
}

// runtimeReportOf reads the runtime fields of an enroll or claim frame. An
// unknown runtime reads as not reported, and the image version is kept only
// for a self-updated agent and when it is a release version.
func runtimeReportOf(frame *agentcrypto.ClientFrame) runtimeReport {
	var system sysinfo.Info
	if frame.System != nil {
		system = *frame.System
		sysinfo.Sanitize(&system)
	}

	if !runtimeenv.Valid(frame.Runtime) {
		return runtimeReport{system: system}
	}

	report := runtimeReport{runtime: frame.Runtime, selfUpdated: frame.SelfUpdated, system: system}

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
func (h *Handler) recordRuntimeInfo(ctx context.Context, state *connState, report *runtimeReport) {
	if (report.runtime == "" && report.system.IsZero()) || state.workerUID == "" {
		return
	}

	if state.runtimeStored != nil && *state.runtimeStored == *report {
		return
	}

	query := h.dbService.DB().NewUpdate().Model((*models.Worker)(nil)).Where("uid = ?", state.workerUID)

	if report.runtime != "" {
		var imageVersion *string
		if report.imageVersion != "" {
			imageVersion = &report.imageVersion
		}

		query = query.Set("agent_runtime = ?", report.runtime).
			Set("self_updated = ?", report.selfUpdated).
			Set("image_version = ?", imageVersion)
	}

	if !report.system.IsZero() {
		query = query.Set("agent_os = ?", nullable(report.system.OS)).
			Set("agent_arch = ?", nullable(report.system.Arch)).
			Set("agent_kernel = ?", nullable(report.system.Kernel)).
			Set("agent_os_name = ?", nullable(report.system.OSName)).
			Set("agent_cpus = ?", nullableInt(report.system.CPUs)).
			Set("agent_go_version = ?", nullable(report.system.GoVersion))
	}

	if _, err := query.Exec(ctx); err != nil {
		h.logger.WarnContext(ctx, "could not record the agent's runtime", logKeyAgent, state.agent.UID, "error", err)

		return
	}

	stored := *report
	state.runtimeStored = &stored
}

// nullable maps an empty string to NULL.
func nullable(value string) *string {
	if value == "" {
		return nil
	}

	return &value
}

// nullableInt maps zero to NULL.
func nullableInt(value int) *int {
	if value == 0 {
		return nil
	}

	return &value
}
