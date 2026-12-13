package agentws

import (
	"context"

	agentcrypto "github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkworker/checkjobsvc"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/secretref"
	"github.com/fclairamb/solidping/server/internal/secretref/mask"
)

// maskAgentResult masks, in what an agent reports, the values the job's
// `${param:…}` references resolve to (spec 2026-11-27-04). The masking runs in
// the process executing the check, and an agent predating v0.56.0 has none: it
// would store a resolved value wherever its checker echoed it (a `url.Parse`
// error, a final URL, a metric key). The server resolved those values itself
// for the claim, so it masks them again here. A current agent sent them masked
// already, and masking twice changes nothing.
//
// A job whose public config holds no reference costs one scan and is returned
// as sent. `${env:…}` values are resolved on the agent, unknown here, and stay
// the agent's responsibility. When the values cannot be recomputed (a
// parameter deleted since the claim) the result is stored as sent: dropping
// it would lose a probe outcome over a value that is no longer current.
//
// The password an mqtt check's connectionUid resolved to (issue #1410) is
// masked the same way: it replaces no reference, so no agent masks it.
func (h *Handler) maskAgentResult(
	ctx context.Context, job *models.CheckJob, frame *agentcrypto.ClientFrame,
) (map[string]any, map[string]any, *checkerdef.Diagnostics) {
	values := h.paramRefValues(ctx, job)
	values = append(values, h.connectionSecretValues(ctx, job)...)
	if len(values) == 0 {
		return frame.Output, frame.Metrics, frame.Diagnostics
	}

	secrets := mask.Values(values)

	if len(secrets) == 0 {
		return frame.Output, frame.Metrics, frame.Diagnostics
	}

	output := frame.Output
	if text, ok := output[checkerdef.OutputKeyError].(string); ok {
		// The error text may quote a value Go-escaped (`%q`), as the agent's
		// own maskErrorText would have handled.
		if masked := mask.ErrorText(values, text); masked != text {
			output = make(map[string]any, len(frame.Output))
			for key, value := range frame.Output {
				output[key] = value
			}

			output[checkerdef.OutputKeyError] = masked
		}
	}

	return mask.Output(values, output, job.CheckUID),
		mask.MetricKeys(frame.Metrics, secrets),
		mask.Diagnostics(frame.Diagnostics, secrets)
}

// paramRefValues returns the values the `${param:…}` references of a job's
// public config resolve to, or nothing when it holds none or they no longer
// resolve.
func (h *Handler) paramRefValues(ctx context.Context, job *models.CheckJob) []string {
	config := map[string]any(job.Config)
	if !secretref.ContainsInConfig(config) {
		return nil
	}

	overlay, err := checkjobsvc.ParamOverlay(ctx, h.dbService, job.OrganizationUID, config)
	if err != nil {
		h.logger.WarnContext(ctx, "agent result stored unmasked: its parameter references no longer resolve",
			"error", err, "job_uid", job.UID, "check_uid", job.CheckUID)

		return nil
	}

	if len(overlay) == 0 {
		return nil
	}

	resolved := make(map[string]any, len(config))
	for key, value := range config {
		resolved[key] = value
	}

	for key, value := range overlay {
		resolved[key] = value
	}

	return secretref.ReferenceValues(config, resolved)
}

// connectionSecretValues returns the password an mqtt check's connectionUid
// resolves to (issue #1410), recomputed as at the claim: it replaces no
// reference, so the agent cannot know to mask it.
func (h *Handler) connectionSecretValues(ctx context.Context, job *models.CheckJob) []string {
	overlay, err := h.connectionOverlay(ctx, job)
	if err != nil {
		h.logger.WarnContext(ctx, "agent result stored unmasked: its MQTT integration no longer resolves",
			"error", err, "job_uid", job.UID, "check_uid", job.CheckUID)

		return nil
	}

	return checkjobsvc.ConnectionSecretValues(overlay)
}
