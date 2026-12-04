package system

import (
	"net/http"
	"time"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
	"github.com/fclairamb/solidping/server/internal/usage"
)

// UsageResponse is GET /api/v1/system/usage.
type UsageResponse struct {
	Enabled        bool          `json:"enabled"`
	DisabledReason string        `json:"disabledReason"`
	Endpoint       string        `json:"endpoint"`
	OptOutEnvVar   string        `json:"optOutEnvVar"`
	NextPingAt     *time.Time    `json:"nextPingAt,omitempty"`
	LastSentAt     *time.Time    `json:"lastSentAt,omitempty"`
	LastStatus     string        `json:"lastStatus"`
	Payload        *usage.Report `json:"payload"`
}

// GetUsage handles GET /api/v1/system/usage (super admin): the exact payload
// the daily usage ping sends, and its schedule. It never creates the identity.
func (h *Handler) GetUsage(writer http.ResponseWriter, req *http.Request) error {
	ctx := req.Context()
	enabled, reason := usage.Enabled(h.cfg)

	report, err := usage.Build(ctx, usage.Deps{DB: h.svc.db, Config: h.cfg})
	if err != nil {
		return h.handleError(writer, req, err)
	}

	settings, err := h.svc.db.GetAppSettings(ctx, []string{usage.KeyLastSentAt, usage.KeyLastStatus})
	if err != nil {
		return h.handleError(writer, req, err)
	}

	resp := UsageResponse{
		Enabled:        enabled,
		DisabledReason: reason,
		Endpoint:       h.cfg.Usage.URL,
		OptOutEnvVar:   config.EnvUsageOptOut,
		LastStatus:     settings[usage.KeyLastStatus],
		Payload:        report,
	}

	if sentAt, parseErr := time.Parse(time.RFC3339, settings[usage.KeyLastSentAt]); parseErr == nil {
		resp.LastSentAt = &sentAt
	}

	if enabled {
		resp.NextPingAt, err = h.svc.db.NextPendingGlobalJobAt(ctx, string(jobdef.JobTypeUsage))
		if err != nil {
			return h.handleError(writer, req, err)
		}
	}

	return h.WriteJSON(writer, http.StatusOK, resp)
}
