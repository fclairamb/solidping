package evidencepack

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/httpx"
	"github.com/fclairamb/solidping/server/internal/middleware"
)

// Handler provides the evidence pack endpoint.
type Handler struct {
	base.HandlerBase
	svc *Service
}

// NewHandler creates the evidence pack handler.
func NewHandler(service *Service, cfg *config.Config) *Handler {
	return &Handler{HandlerBase: base.NewHandlerBase(cfg), svc: service}
}

// Get streams the pack of a period as a zip.
//
// Route: GET /api/v1/orgs/:org/evidence-pack (admin).
func (h *Handler) Get(writer http.ResponseWriter, req *http.Request) error {
	orgSlug := httpx.Param(req, "org")
	query := req.URL.Query()

	params, err := ParseParams(query.Get("from"), query.Get("to"), query.Get("timezone"), h.svc.Now())
	if err != nil {
		return h.WriteErrorErr(writer, req, http.StatusBadRequest, base.ErrorCodeValidationError, err.Error(), err)
	}

	user, ok := middleware.GetUserFromContext(req.Context())
	if !ok || user == nil {
		return h.WriteError(writer, http.StatusUnauthorized, base.ErrorCodeUnauthorized, "Authentication required")
	}

	pack, err := h.svc.Prepare(req.Context(), orgSlug, params, user)
	if err != nil {
		if errors.Is(err, ErrOrganizationNotFound) {
			return h.WriteError(writer, http.StatusNotFound, base.ErrorCodeOrganizationNotFound, "Organization not found")
		}

		return h.WriteInternalError(writer, req, err)
	}

	writer.Header().Set("Content-Type", "application/zip")
	writer.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="solidping-evidence-%s-%s-%s.zip"`,
		orgSlug, params.From.In(params.Location).Format(time.DateOnly), params.To.In(params.Location).Format(time.DateOnly)))
	writer.WriteHeader(http.StatusOK)

	if err = h.svc.Write(req.Context(), writer, pack); err != nil {
		// The headers and part of the zip are on the wire: a JSON error would
		// corrupt the file. The manifest is missing, which makes the pack
		// visibly incomplete; cut the connection so the client sees it too.
		slog.ErrorContext(req.Context(), "Evidence pack aborted", "org", orgSlug, "error", err)

		panic(http.ErrAbortHandler)
	}

	return nil
}
