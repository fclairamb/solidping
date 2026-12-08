package teams

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/httpx"
)

const (
	paramOrg  = "org"
	paramTeam = "team"
)

// Handler serves /api/v1/orgs/:org/teams. Every route is org-admin only,
// enforced structurally by the route group in app/server.go.
type Handler struct {
	base.HandlerBase

	svc *Service
}

// NewHandler constructs a Handler.
func NewHandler(svc *Service, cfg *config.Config) *Handler {
	return &Handler{HandlerBase: base.NewHandlerBase(cfg), svc: svc}
}

// List returns the teams of the organization.
func (h *Handler) List(writer http.ResponseWriter, req *http.Request) error {
	res, err := h.svc.List(req.Context(), httpx.Param(req, paramOrg))
	if err != nil {
		return h.handleError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, res)
}

// Get returns one team.
func (h *Handler) Get(writer http.ResponseWriter, req *http.Request) error {
	res, err := h.svc.Get(req.Context(), httpx.Param(req, paramOrg), httpx.Param(req, paramTeam))
	if err != nil {
		return h.handleError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, res)
}

// Create adds a team.
func (h *Handler) Create(writer http.ResponseWriter, req *http.Request) error {
	var body CreateRequest
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		return h.invalidJSON(writer)
	}

	res, err := h.svc.Create(req.Context(), httpx.Param(req, paramOrg), body)
	if err != nil {
		return h.handleError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusCreated, res)
}

// Update changes a team's name, slug or description.
func (h *Handler) Update(writer http.ResponseWriter, req *http.Request) error {
	var body UpdateRequest
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		return h.invalidJSON(writer)
	}

	res, err := h.svc.Update(req.Context(), httpx.Param(req, paramOrg), httpx.Param(req, paramTeam), body)
	if err != nil {
		return h.handleError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, res)
}

// Delete removes a team.
func (h *Handler) Delete(writer http.ResponseWriter, req *http.Request) error {
	if err := h.svc.Delete(req.Context(), httpx.Param(req, paramOrg), httpx.Param(req, paramTeam)); err != nil {
		return h.handleError(writer, req, err)
	}

	writer.WriteHeader(http.StatusNoContent)

	return nil
}

// AddMember puts a member of the organization in the team.
func (h *Handler) AddMember(writer http.ResponseWriter, req *http.Request) error {
	res, err := h.svc.AddMember(req.Context(),
		httpx.Param(req, paramOrg), httpx.Param(req, paramTeam), httpx.Param(req, "userUid"))
	if err != nil {
		return h.handleError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, res)
}

// RemoveMember takes a user out of the team.
func (h *Handler) RemoveMember(writer http.ResponseWriter, req *http.Request) error {
	err := h.svc.RemoveMember(req.Context(),
		httpx.Param(req, paramOrg), httpx.Param(req, paramTeam), httpx.Param(req, "userUid"))
	if err != nil {
		return h.handleError(writer, req, err)
	}

	writer.WriteHeader(http.StatusNoContent)

	return nil
}

// SetLink gives the team a right on an entity.
func (h *Handler) SetLink(writer http.ResponseWriter, req *http.Request) error {
	var body SetLinkRequest
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		return h.invalidJSON(writer)
	}

	res, err := h.svc.SetLink(req.Context(), httpx.Param(req, paramOrg), httpx.Param(req, paramTeam), body)
	if err != nil {
		return h.handleError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, res)
}

// RemoveLink takes the team's right on an entity away.
func (h *Handler) RemoveLink(writer http.ResponseWriter, req *http.Request) error {
	err := h.svc.RemoveLink(req.Context(), httpx.Param(req, paramOrg), httpx.Param(req, paramTeam),
		httpx.Param(req, "entityType"), httpx.Param(req, "entityUid"))
	if err != nil {
		return h.handleError(writer, req, err)
	}

	writer.WriteHeader(http.StatusNoContent)

	return nil
}

func (h *Handler) invalidJSON(writer http.ResponseWriter) error {
	return h.WriteValidationError(writer, "Invalid JSON", []base.ValidationErrorField{
		{Name: "body", Message: "Body must be a JSON object"},
	})
}

func (h *Handler) handleError(writer http.ResponseWriter, req *http.Request, err error) error {
	field := func(name, message string) error {
		return h.WriteValidationError(writer, message, []base.ValidationErrorField{{Name: name, Message: message}})
	}

	switch {
	case errors.Is(err, ErrOrganizationNotFound):
		return h.WriteErrorErr(writer, req, http.StatusNotFound,
			base.ErrorCodeOrganizationNotFound, "Organization not found", err)
	case errors.Is(err, ErrTeamNotFound):
		return h.WriteErrorErr(writer, req, http.StatusNotFound, base.ErrorCodeNotFound, "Team not found", err)
	case errors.Is(err, ErrMemberNotInTeam):
		return h.WriteErrorErr(writer, req, http.StatusNotFound, base.ErrorCodeNotFound, "User is not in this team", err)
	case errors.Is(err, ErrLinkNotFound):
		return h.WriteErrorErr(writer, req, http.StatusNotFound, base.ErrorCodeNotFound,
			"This team has no right on this entity", err)
	case errors.Is(err, ErrNameRequired):
		return field("name", "Name is required")
	case errors.Is(err, ErrInvalidSlug):
		return field("slug", "Slug must start with a lowercase letter, be 3-100 characters, "+
			"and contain only lowercase letters, digits, or hyphens. UUIDs are not allowed.")
	case errors.Is(err, ErrSlugConflict):
		return field("slug", "A team with this slug already exists in this organization")
	case errors.Is(err, ErrNotAMember):
		return field("userUid", "This user is not a member of the organization")
	case errors.Is(err, ErrInvalidEntityType):
		return field("entityType", "Entity type must be check_group")
	case errors.Is(err, ErrInvalidAccess):
		return field("access", "Access must be view or edit")
	case errors.Is(err, ErrEntityNotFound):
		return field("entityUid", "No such entity in this organization")
	default:
		return h.WriteInternalError(writer, req, err)
	}
}
