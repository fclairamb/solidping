package knowledge

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/httpx"
	"github.com/fclairamb/solidping/server/internal/knowledge"
	"github.com/fclairamb/solidping/server/internal/middleware"
)

// Handler exposes the knowledge endpoints.
type Handler struct {
	base.HandlerBase

	svc *Service
}

// NewHandler builds the handler.
func NewHandler(svc *Service, cfg *config.Config) *Handler {
	return &Handler{HandlerBase: base.NewHandlerBase(cfg), svc: svc}
}

// withEditor marks the request's context with whether the caller writes the
// organization's own knowledge (an admin).
func withEditor(req *http.Request) *http.Request {
	ctx := req.Context()

	admin := middleware.IsServiceAuthorized(ctx)
	if claims, ok := middleware.GetClaimsFromContext(ctx); ok && claims.HasOrgRole(models.MemberRoleAdmin) {
		admin = true
	}

	return req.WithContext(knowledge.WithOrgEditor(ctx, admin))
}

// List handles GET /orgs/:org/knowledge.
func (h *Handler) List(writer http.ResponseWriter, req *http.Request) error {
	req = withEditor(req)
	query := req.URL.Query()

	resp, err := h.svc.List(req.Context(), httpx.Param(req, "org"), &ListRequest{
		ScopeType:   query.Get("scopeType"),
		ScopeUID:    query.Get("scopeUid"),
		Kind:        query.Get("kind"),
		Status:      query.Get("status"),
		Unvalidated: query.Get("unvalidated") == "true",
		IncidentUID: query.Get("incidentUid"),
	})
	if err != nil {
		return h.handleError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, resp)
}

// Create handles POST /orgs/:org/knowledge.
func (h *Handler) Create(writer http.ResponseWriter, req *http.Request) error {
	req = withEditor(req)

	var body CreateRequest
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		return h.invalidJSON(writer)
	}

	entry, err := h.svc.Create(req.Context(), httpx.Param(req, "org"), &body)
	if err != nil {
		return h.handleError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusCreated, entry)
}

// Get handles GET /orgs/:org/knowledge/:uid.
func (h *Handler) Get(writer http.ResponseWriter, req *http.Request) error {
	req = withEditor(req)

	entry, err := h.svc.Get(req.Context(), httpx.Param(req, "org"), httpx.Param(req, "uid"))
	if err != nil {
		return h.handleError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, entry)
}

// Update handles PATCH /orgs/:org/knowledge/:uid.
func (h *Handler) Update(writer http.ResponseWriter, req *http.Request) error {
	req = withEditor(req)

	var body UpdateRequest
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		return h.invalidJSON(writer)
	}

	entry, err := h.svc.Update(req.Context(), httpx.Param(req, "org"), httpx.Param(req, "uid"), &body)
	if err != nil {
		return h.handleError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, entry)
}

// Delete handles DELETE /orgs/:org/knowledge/:uid.
func (h *Handler) Delete(writer http.ResponseWriter, req *http.Request) error {
	req = withEditor(req)

	if err := h.svc.Delete(req.Context(), httpx.Param(req, "org"), httpx.Param(req, "uid")); err != nil {
		return h.handleError(writer, req, err)
	}

	writer.WriteHeader(http.StatusNoContent)

	return nil
}

// Versions handles GET /orgs/:org/knowledge/:uid/versions.
func (h *Handler) Versions(writer http.ResponseWriter, req *http.Request) error {
	versions, err := h.svc.Versions(req.Context(), httpx.Param(req, "org"), httpx.Param(req, "uid"))
	if err != nil {
		return h.handleError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, map[string]any{"data": versions})
}

// Validate handles POST /orgs/:org/knowledge/:uid/validate.
func (h *Handler) Validate(writer http.ResponseWriter, req *http.Request) error {
	req = withEditor(req)

	entry, err := h.svc.Validate(req.Context(), httpx.Param(req, "org"), httpx.Param(req, "uid"))
	if err != nil {
		return h.handleError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, entry)
}

// TriggerMatches handles POST /orgs/:org/knowledge/trigger-matches.
func (h *Handler) TriggerMatches(writer http.ResponseWriter, req *http.Request) error {
	var body TriggerMatchRequest
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		return h.invalidJSON(writer)
	}

	resp, err := h.svc.TriggerMatches(req.Context(), httpx.Param(req, "org"), &body)
	if err != nil {
		return h.handleError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, resp)
}

// RevertRequest is the body of POST /knowledge/:uid/revert.
type RevertRequest struct {
	Version int `json:"version"`
}

// Revert handles POST /orgs/:org/knowledge/:uid/revert.
func (h *Handler) Revert(writer http.ResponseWriter, req *http.Request) error {
	req = withEditor(req)

	var body RevertRequest
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		return h.invalidJSON(writer)
	}

	entry, err := h.svc.Revert(req.Context(), httpx.Param(req, "org"), httpx.Param(req, "uid"), body.Version)
	if err != nil {
		return h.handleError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, entry)
}

// CheckContext handles GET /orgs/:org/checks/:check/context.
func (h *Handler) CheckContext(writer http.ResponseWriter, req *http.Request) error {
	assembled, err := h.svc.CheckContext(req.Context(), httpx.Param(req, "org"), httpx.Param(req, "check"))
	if err != nil {
		return h.handleError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, assembled)
}

// IncidentContext handles GET /orgs/:org/incidents/:uid/context.
func (h *Handler) IncidentContext(writer http.ResponseWriter, req *http.Request) error {
	assembled, err := h.svc.IncidentContext(req.Context(), httpx.Param(req, "org"), httpx.Param(req, "uid"))
	if err != nil {
		return h.handleError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, assembled)
}

func (h *Handler) invalidJSON(writer http.ResponseWriter) error {
	return h.WriteValidationError(writer, "Invalid JSON", []base.ValidationErrorField{
		{Name: "body", Message: "Invalid JSON format"},
	})
}

// teamForbiddenMessage answers a member who may not write a group or check
// scope (spec 2026-12-08-03).
const teamForbiddenMessage = "Your teams do not give you the edit right on this. " +
	"A team writes the knowledge of the groups it is linked to, their sub-groups and their checks; " +
	"anything else needs the user role."

func (h *Handler) handleError(writer http.ResponseWriter, req *http.Request, err error) error {
	var validation *knowledge.ValidationError

	switch {
	case errors.As(err, &validation):
		return h.WriteValidationError(writer, validation.Error(), []base.ValidationErrorField{
			{Name: validation.Field, Message: validation.Message},
		})
	case errors.Is(err, ErrOrganizationNotFound):
		return h.WriteErrorErr(writer, req, http.StatusNotFound, base.ErrorCodeOrganizationNotFound,
			"Organization not found", err)
	case errors.Is(err, ErrScopeNotFound), errors.Is(err, ErrEntryNotFound),
		errors.Is(err, ErrIncidentNotFound), errors.Is(err, ErrVersionNotFound):
		return h.WriteErrorErr(writer, req, http.StatusNotFound, base.ErrorCodeNotFound, err.Error(), err)
	case errors.Is(err, ErrForbidden):
		return h.WriteErrorErr(writer, req, http.StatusForbidden, base.ErrorCodeForbidden, teamForbiddenMessage, err)
	case errors.Is(err, ErrAgentForbidden), errors.Is(err, ErrNotAgentNote):
		return h.WriteErrorErr(writer, req, http.StatusForbidden, base.ErrorCodeForbidden, err.Error(), err)
	case errors.Is(err, ErrAgentRateLimited):
		return h.WriteErrorErr(writer, req, http.StatusTooManyRequests, base.ErrorCodeRateLimited, err.Error(), err)
	case errors.Is(err, ErrTooManyUnvalidated):
		return h.WriteErrorErr(writer, req, http.StatusConflict, base.ErrorCodeConflict, err.Error(), err)
	case errors.Is(err, ErrOrgAdminRequired):
		return h.WriteErrorErr(writer, req, http.StatusForbidden, base.ErrorCodeForbidden, err.Error(), err)
	case errors.Is(err, ErrContextExists), errors.Is(err, ErrTooManyNotes), errors.Is(err, ErrConflict):
		return h.WriteErrorErr(writer, req, http.StatusConflict, base.ErrorCodeConflict, err.Error(), err)
	default:
		return h.WriteInternalError(writer, req, err)
	}
}
