package regions

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/httpx"
	"github.com/fclairamb/solidping/server/internal/regions"
)

// Handler provides HTTP handlers for region endpoints.
type Handler struct {
	base.HandlerBase
	svc *Service
}

// NewHandler creates a new regions handler.
func NewHandler(service *Service, cfg *config.Config) *Handler {
	return &Handler{
		HandlerBase: base.NewHandlerBase(cfg),
		svc:         service,
	}
}

// ListGlobalRegions handles GET /api/v1/regions (public, no auth required).
func (h *Handler) ListGlobalRegions(writer http.ResponseWriter, req *http.Request) error {
	response, err := h.svc.ListGlobalRegions(req.Context())
	if err != nil {
		return h.WriteInternalError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, response)
}

// ListOrgRegions handles GET /api/v1/orgs/:org/regions (auth required).
func (h *Handler) ListOrgRegions(writer http.ResponseWriter, req *http.Request) error {
	orgSlug := httpx.Param(req, "org")

	response, err := h.svc.ListOrgRegions(req.Context(), orgSlug)
	if err != nil {
		return h.WriteErrorErr(
			writer, req, http.StatusNotFound, base.ErrorCodeOrganizationNotFound, "Organization not found", err)
	}

	return h.WriteJSON(writer, http.StatusOK, response)
}

// GetOrgDefaultRegions handles GET /api/v1/orgs/:org/regions/defaults (org admin).
func (h *Handler) GetOrgDefaultRegions(writer http.ResponseWriter, req *http.Request) error {
	response, err := h.svc.GetOrgDefaultRegions(req.Context(), httpx.Param(req, "org"))
	if err != nil {
		return h.WriteInternalError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, response)
}

// SetOrgDefaultRegions handles PUT /api/v1/orgs/:org/regions/defaults (org
// admin). An empty list puts the org back on the inherited default.
func (h *Handler) SetOrgDefaultRegions(writer http.ResponseWriter, req *http.Request) error {
	var body SetOrgDefaultRegionsRequest
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		return h.WriteValidationError(writer, "Invalid JSON", []base.ValidationErrorField{
			{Name: "body", Message: "Invalid JSON format"},
		})
	}

	response, err := h.svc.SetOrgDefaultRegions(req.Context(), httpx.Param(req, "org"), &body)
	if err != nil {
		if errors.Is(err, regions.ErrUnknownRegion) || errors.Is(err, regions.ErrForeignPrivateRegion) {
			return h.WriteValidationError(writer, err.Error(), []base.ValidationErrorField{
				{Name: "regions", Message: err.Error()},
			})
		}

		return h.WriteInternalError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, response)
}
