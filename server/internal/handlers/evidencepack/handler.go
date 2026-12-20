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

// Evidence API (spec 2026-12-16-33). Admin-only, like the pack; readable with
// a session, an admin PAT or an evidence token. Reading records no event.

const (
	defaultIncidentPage = 100
	maxIncidentPage     = 1000
)

// Index lists the evidence resources of the organization.
//
// Route: GET /api/v1/orgs/:org/evidence (admin).
func (h *Handler) Index(writer http.ResponseWriter, req *http.Request) error {
	resp, err := h.svc.Index(req.Context(), httpx.Param(req, "org"))

	return h.respond(writer, req, resp, err)
}

// Inventory lists the checks as they are now.
//
// Route: GET /api/v1/orgs/:org/evidence/inventory (admin).
func (h *Handler) Inventory(writer http.ResponseWriter, req *http.Request) error {
	resp, err := h.svc.Inventory(req.Context(), httpx.Param(req, "org"))

	return h.respond(writer, req, resp, err)
}

// Incidents lists the incidents of a period, paginated.
//
// Route: GET /api/v1/orgs/:org/evidence/incidents (admin).
func (h *Handler) Incidents(writer http.ResponseWriter, req *http.Request) error {
	params, ok, err := h.params(writer, req)
	if !ok {
		return err
	}

	limit, err := base.ParsePageLimit(req.URL.Query(), defaultIncidentPage, maxIncidentPage)
	if err != nil {
		return h.WriteErrorErr(writer, req, http.StatusBadRequest, base.ErrorCodeValidationError,
			"Invalid limit parameter", err)
	}

	resp, err := h.svc.Incidents(req.Context(), httpx.Param(req, "org"), params, req.URL.Query().Get("cursor"), limit)

	return h.respond(writer, req, resp, err)
}

// Changes lists the changes of a period.
//
// Route: GET /api/v1/orgs/:org/evidence/changes (admin).
func (h *Handler) Changes(writer http.ResponseWriter, req *http.Request) error {
	params, ok, err := h.params(writer, req)
	if !ok {
		return err
	}

	resp, err := h.svc.Changes(req.Context(), httpx.Param(req, "org"), params)

	return h.respond(writer, req, resp, err)
}

// Availability returns the availability and SLO tables of a period.
//
// Route: GET /api/v1/orgs/:org/evidence/availability (admin).
func (h *Handler) Availability(writer http.ResponseWriter, req *http.Request) error {
	params, ok, err := h.params(writer, req)
	if !ok {
		return err
	}

	resp, err := h.svc.Availability(req.Context(), httpx.Param(req, "org"), params)

	return h.respond(writer, req, resp, err)
}

// Tokens lists the organization's evidence tokens. Not on the evidence
// token's own allowlist.
//
// Route: GET /api/v1/orgs/:org/evidence/tokens (admin).
func (h *Handler) Tokens(writer http.ResponseWriter, req *http.Request) error {
	resp, err := h.svc.Tokens(req.Context(), httpx.Param(req, "org"))

	return h.respond(writer, req, resp, err)
}

// params parses from, to and timezone; ok is false once the 400 is written.
func (h *Handler) params(writer http.ResponseWriter, req *http.Request) (*Params, bool, error) {
	query := req.URL.Query()

	params, err := ParseParams(query.Get("from"), query.Get("to"), query.Get("timezone"), h.svc.Now())
	if err != nil {
		return nil, false, h.WriteErrorErr(writer, req, http.StatusBadRequest, base.ErrorCodeValidationError,
			err.Error(), err)
	}

	return params, true, nil
}

func (h *Handler) respond(writer http.ResponseWriter, req *http.Request, resp any, err error) error {
	switch {
	case err == nil:
		return h.WriteJSON(writer, http.StatusOK, resp)
	case errors.Is(err, ErrOrganizationNotFound):
		return h.WriteError(writer, http.StatusNotFound, base.ErrorCodeOrganizationNotFound, "Organization not found")
	case errors.Is(err, ErrInvalidCursor):
		return h.WriteErrorErr(writer, req, http.StatusBadRequest, base.ErrorCodeValidationError, "Invalid cursor", err)
	default:
		return h.WriteInternalError(writer, req, err)
	}
}
