package accessreview

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/httpx"
	"github.com/fclairamb/solidping/server/internal/middleware"
)

// Handler provides the access review HTTP endpoints.
type Handler struct {
	base.HandlerBase
	svc *Service
}

// NewHandler creates the access review handler.
func NewHandler(service *Service, cfg *config.Config) *Handler {
	return &Handler{HandlerBase: base.NewHandlerBase(cfg), svc: service}
}

// Get returns the report, as JSON or (?format=csv) as a CSV download. Reading
// the report records nothing: only Complete does.
//
// Route: GET /api/v1/orgs/:org/access-review (admin).
func (h *Handler) Get(writer http.ResponseWriter, req *http.Request) error {
	orgSlug := httpx.Param(req, "org")

	format := req.URL.Query().Get("format")
	if format != "" && format != "json" && format != "csv" {
		return h.WriteError(writer, http.StatusBadRequest, base.ErrorCodeValidationError,
			"format must be json or csv")
	}

	report, err := h.svc.Report(req.Context(), orgSlug)
	if err != nil {
		return h.handleError(writer, req, err)
	}

	if format != "csv" {
		return h.WriteJSON(writer, http.StatusOK, report)
	}

	writer.Header().Set("Content-Type", "text/csv; charset=utf-8")
	writer.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="access-review-%s-%s.csv"`,
		orgSlug, report.GeneratedAt.Format(time.DateOnly)))
	writer.WriteHeader(http.StatusOK)

	return WriteCSV(writer, report.Data)
}

// CompleteRequest is the body of the completion call.
type CompleteRequest struct {
	Note string `json:"note"`
}

// Complete records that the review was done.
//
// Route: POST /api/v1/orgs/:org/access-review/complete (admin).
func (h *Handler) Complete(writer http.ResponseWriter, req *http.Request) error {
	var body CompleteRequest
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
		return h.WriteError(writer, http.StatusBadRequest, base.ErrorCodeValidationError, "Invalid JSON format")
	}

	reviewer, ok := middleware.GetUserFromContext(req.Context())
	if !ok {
		return h.WriteError(writer, http.StatusUnauthorized, base.ErrorCodeUnauthorized, "Authentication required")
	}

	review, err := h.svc.Complete(req.Context(), httpx.Param(req, "org"), reviewer, body.Note)
	if err != nil {
		return h.handleError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusCreated, map[string]any{"lastReview": review})
}

func (h *Handler) handleError(writer http.ResponseWriter, req *http.Request, err error) error {
	switch {
	case errors.Is(err, ErrOrganizationNotFound):
		return h.WriteError(writer, http.StatusNotFound, base.ErrorCodeOrganizationNotFound, "Organization not found")
	case errors.Is(err, ErrNoteTooLong):
		return h.WriteError(writer, http.StatusBadRequest, base.ErrorCodeValidationError,
			fmt.Sprintf("note must be at most %d characters", MaxNoteLength))
	default:
		return h.WriteInternalError(writer, req, err)
	}
}
