package checkgroups

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/httpx"
	"github.com/fclairamb/solidping/server/internal/teamaccess"
)

const (
	fieldSlug   = "slug"
	fieldParent = "parentUid"
)

// Handler provides HTTP handlers for check group management endpoints.
type Handler struct {
	base.HandlerBase
	svc *Service
}

// NewHandler creates a new check groups handler.
func NewHandler(service *Service, cfg *config.Config) *Handler {
	return &Handler{
		HandlerBase: base.NewHandlerBase(cfg),
		svc:         service,
	}
}

// ListCheckGroups handles listing all check groups for an organization.
func (h *Handler) ListCheckGroups(writer http.ResponseWriter, req *http.Request) error {
	orgSlug := httpx.Param(req, "org")

	groups, err := h.svc.ListCheckGroups(req.Context(), orgSlug)
	if err != nil {
		return h.handleOrgError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, map[string]interface{}{
		"data": groups,
	})
}

// msgInvalidJSON is the field message of a body that does not decode.
const msgInvalidJSON = "Invalid JSON format"

// fieldBody names the request body in a validation error.
const fieldBody = "body"

// CreateCheckGroup handles creating a new check group.
func (h *Handler) CreateCheckGroup(writer http.ResponseWriter, req *http.Request) error {
	orgSlug := httpx.Param(req, "org")

	var createReq CreateCheckGroupRequest
	if err := json.NewDecoder(req.Body).Decode(&createReq); err != nil {
		return h.WriteValidationError(writer, "Invalid JSON", []base.ValidationErrorField{
			{Name: fieldBody, Message: msgInvalidJSON},
		})
	}

	if createReq.Name == "" {
		return h.WriteValidationError(writer, "Validation error", []base.ValidationErrorField{
			{Name: "name", Message: "Name is required"},
		})
	}

	group, err := h.svc.CreateCheckGroup(req.Context(), orgSlug, createReq)
	if err != nil {
		return h.handleCreateError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusCreated, group)
}

// SuggestSlugRequest is the body of POST .../check-groups/slug-suggestion.
type SuggestSlugRequest struct {
	Name string `json:"name"`
}

// SuggestSlug answers the slug a group created with this name and no slug
// would get right now, including the -2, -3, ... suffix when the derived slug
// is taken. The dashboard shows it before the user clicks Create. It is a
// POST so that it never shadows GET .../check-groups/:uid for a group whose
// slug happens to be "slug-suggestion".
func (h *Handler) SuggestSlug(writer http.ResponseWriter, req *http.Request) error {
	orgSlug := httpx.Param(req, "org")

	var suggestReq SuggestSlugRequest
	if err := json.NewDecoder(req.Body).Decode(&suggestReq); err != nil {
		return h.WriteValidationError(writer, "Invalid JSON", []base.ValidationErrorField{
			{Name: fieldBody, Message: msgInvalidJSON},
		})
	}

	suggestion, err := h.svc.SuggestSlug(req.Context(), orgSlug, suggestReq.Name)
	if err != nil {
		return h.handleCreateError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, suggestion)
}

// GetCheckGroup handles retrieving a single check group by UID or slug.
func (h *Handler) GetCheckGroup(writer http.ResponseWriter, req *http.Request) error {
	orgSlug := httpx.Param(req, "org")
	identifier := httpx.Param(req, "uid")

	group, err := h.svc.GetCheckGroup(req.Context(), orgSlug, identifier)
	if err != nil {
		return h.handleGroupError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, group)
}

// ListCheckGroupTeams lists the teams with a right on a check group.
func (h *Handler) ListCheckGroupTeams(writer http.ResponseWriter, req *http.Request) error {
	res, err := h.svc.ListCheckGroupTeams(req.Context(), httpx.Param(req, "org"), httpx.Param(req, "uid"))
	if err != nil {
		return h.handleGroupError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, res)
}

// UpdateCheckGroup handles updating an existing check group.
func (h *Handler) UpdateCheckGroup(writer http.ResponseWriter, req *http.Request) error {
	orgSlug := httpx.Param(req, "org")
	identifier := httpx.Param(req, "uid")

	var updateReq UpdateCheckGroupRequest
	if err := json.NewDecoder(req.Body).Decode(&updateReq); err != nil {
		return h.WriteValidationError(writer, "Invalid JSON", []base.ValidationErrorField{
			{Name: fieldBody, Message: msgInvalidJSON},
		})
	}

	group, err := h.svc.UpdateCheckGroup(req.Context(), orgSlug, identifier, updateReq)
	if err != nil {
		return h.handleUpdateError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, group)
}

// DeleteCheckGroup handles deleting a check group by UID or slug.
func (h *Handler) DeleteCheckGroup(writer http.ResponseWriter, req *http.Request) error {
	orgSlug := httpx.Param(req, "org")
	identifier := httpx.Param(req, "uid")

	if err := h.svc.DeleteCheckGroup(req.Context(), orgSlug, identifier); err != nil {
		return h.handleGroupError(writer, req, err)
	}

	writer.WriteHeader(http.StatusNoContent)

	return nil
}

func (h *Handler) handleOrgError(writer http.ResponseWriter, request *http.Request, err error) error {
	if errors.Is(err, ErrOrganizationNotFound) {
		return h.WriteErrorErr(
			writer, request, http.StatusNotFound, base.ErrorCodeOrganizationNotFound, "Organization not found", err)
	}

	return h.WriteInternalError(writer, request, err)
}

func (h *Handler) handleGroupError(writer http.ResponseWriter, request *http.Request, err error) error {
	switch {
	case errors.Is(err, teamaccess.ErrForbidden):
		return h.WriteErrorErr(
			writer, request, http.StatusForbidden, base.ErrorCodeForbidden, teamForbiddenMessage, err)
	case errors.Is(err, ErrOrganizationNotFound):
		return h.WriteErrorErr(
			writer, request, http.StatusNotFound, base.ErrorCodeOrganizationNotFound, "Organization not found", err)
	case errors.Is(err, ErrCheckGroupNotFound):
		return h.WriteErrorErr(
			writer, request, http.StatusNotFound, base.ErrorCodeCheckGroupNotFound, "Check group not found", err)
	default:
		return h.WriteInternalError(writer, request, err)
	}
}

func (h *Handler) handleCreateError(writer http.ResponseWriter, request *http.Request, err error) error {
	if field, ok := parentErrorField(err); ok {
		return h.WriteValidationError(writer, field.Message, []base.ValidationErrorField{field})
	}

	switch {
	case errors.Is(err, teamaccess.ErrForbidden):
		return h.WriteErrorErr(
			writer, request, http.StatusForbidden, base.ErrorCodeForbidden, teamForbiddenMessage, err)
	case errors.Is(err, ErrOrganizationNotFound):
		return h.WriteErrorErr(
			writer, request, http.StatusNotFound, base.ErrorCodeOrganizationNotFound, "Organization not found", err)
	case errors.Is(err, ErrSlugConflict):
		return h.WriteValidationError(writer, "Slug already exists", []base.ValidationErrorField{
			{Name: fieldSlug, Message: "A check group with this slug already exists in this organization"},
		})
	case errors.Is(err, ErrInvalidSlugFormat):
		return h.WriteValidationError(writer, "Invalid slug format", []base.ValidationErrorField{
			{
				Name: "slug",
				Message: "Slug must start with a lowercase letter, be 3-100 characters, " +
					"and contain only lowercase letters, digits, or hyphens. UUIDs are not allowed.",
			},
		})
	default:
		return h.WriteInternalError(writer, request, err)
	}
}

func (h *Handler) handleUpdateError(writer http.ResponseWriter, request *http.Request, err error) error {
	if field, ok := parentErrorField(err); ok {
		return h.WriteValidationError(writer, field.Message, []base.ValidationErrorField{field})
	}

	switch {
	case errors.Is(err, teamaccess.ErrForbidden):
		return h.WriteErrorErr(
			writer, request, http.StatusForbidden, base.ErrorCodeForbidden, teamForbiddenMessage, err)
	case errors.Is(err, ErrOrganizationNotFound):
		return h.WriteErrorErr(
			writer, request, http.StatusNotFound, base.ErrorCodeOrganizationNotFound, "Organization not found", err)
	case errors.Is(err, ErrCheckGroupNotFound):
		return h.WriteErrorErr(
			writer, request, http.StatusNotFound, base.ErrorCodeCheckGroupNotFound, "Check group not found", err)
	case errors.Is(err, ErrSlugConflict):
		return h.WriteValidationError(writer, "Slug already exists", []base.ValidationErrorField{
			{Name: fieldSlug, Message: "A check group with this slug already exists in this organization"},
		})
	case errors.Is(err, ErrInvalidSlugFormat):
		return h.WriteValidationError(writer, "Invalid slug format", []base.ValidationErrorField{
			{
				Name: "slug",
				Message: "Slug must start with a lowercase letter, be 3-100 characters, " +
					"and contain only lowercase letters, digits, or hyphens. UUIDs are not allowed.",
			},
		})
	default:
		return h.WriteInternalError(writer, request, err)
	}
}

// teamForbiddenMessage answers a member whose teams give them edit rights, but
// not on this group (spec 2026-12-08-03).
const teamForbiddenMessage = "Your teams do not give you the edit right on this check group. " +
	"A team edits the groups it is linked to, their sub-groups and their checks; " +
	"a top-level group needs the user role."

// parentErrorField maps a refused parentUid to its validation error.
func parentErrorField(err error) (base.ValidationErrorField, bool) {
	switch {
	case errors.Is(err, ErrParentNotFound):
		return base.ValidationErrorField{Name: fieldParent, Message: "Parent group not found in this organization"}, true
	case errors.Is(err, ErrParentCycle):
		return base.ValidationErrorField{
			Name: fieldParent, Message: "A group cannot be moved under itself or one of its sub-groups",
		}, true
	case errors.Is(err, ErrTooDeep):
		return base.ValidationErrorField{
			Name: fieldParent, Message: "Check groups are limited to 3 levels, sub-groups included",
		}, true
	default:
		return base.ValidationErrorField{}, false
	}
}
