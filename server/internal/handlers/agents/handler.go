package agents

import (
	"encoding/json"
	"errors"
	"net/http"

	agentcrypto "github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/config"
	entcore "github.com/fclairamb/solidping/server/internal/entitlements"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	entitlementshandler "github.com/fclairamb/solidping/server/internal/handlers/entitlements"
	"github.com/fclairamb/solidping/server/internal/httpx"
	"github.com/fclairamb/solidping/server/internal/middleware"
	"github.com/fclairamb/solidping/server/internal/regions"
)

// Handler provides HTTP handlers for the private-locations admin API.
type Handler struct {
	base.HandlerBase
	svc *Service
}

// statusBody builds the `{"status": "..."}` acknowledgement body returned by
// this API's delete and revoke endpoints.
func statusBody(status string) map[string]string {
	return map[string]string{"status": status}
}

// NewHandler creates a new agents admin handler.
func NewHandler(service *Service, cfg *config.Config) *Handler {
	return &Handler{
		HandlerBase: base.NewHandlerBase(cfg),
		svc:         service,
	}
}

// ListPrivateRegions handles GET /api/v1/orgs/:org/private-regions.
func (h *Handler) ListPrivateRegions(writer http.ResponseWriter, req *http.Request) error {
	resp, err := h.svc.ListPrivateRegions(req.Context(), httpx.Param(req, "org"))
	if err != nil {
		return h.writeServiceError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, resp)
}

// CreatePrivateRegion handles POST /api/v1/orgs/:org/private-regions.
func (h *Handler) CreatePrivateRegion(writer http.ResponseWriter, req *http.Request) error {
	var body CreatePrivateRegionRequest
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		return h.WriteError(writer, http.StatusBadRequest, base.ErrorCodeValidationError, "Invalid request body")
	}

	resp, err := h.svc.CreatePrivateRegion(req.Context(), httpx.Param(req, "org"), &body)
	if err != nil {
		return h.writeServiceError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusCreated, resp)
}

// UpdatePrivateRegion handles PATCH /api/v1/orgs/:org/private-regions/:slug.
func (h *Handler) UpdatePrivateRegion(writer http.ResponseWriter, req *http.Request) error {
	var body UpdatePrivateRegionRequest
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		return h.WriteError(writer, http.StatusBadRequest, base.ErrorCodeValidationError, "Invalid request body")
	}

	resp, err := h.svc.UpdatePrivateRegion(req.Context(), httpx.Param(req, "org"), httpx.Param(req, "slug"), &body)
	if err != nil {
		return h.writeServiceError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, resp)
}

// DeletePrivateRegion handles DELETE /api/v1/orgs/:org/private-regions/:slug.
func (h *Handler) DeletePrivateRegion(writer http.ResponseWriter, req *http.Request) error {
	if err := h.svc.DeletePrivateRegion(req.Context(), httpx.Param(req, "org"), httpx.Param(req, "slug")); err != nil {
		return h.writeServiceError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, statusBody("deleted"))
}

// EnableLivenessMonitor handles POST
// /api/v1/orgs/:org/private-regions/:slug/liveness-monitor: the one-click
// re-enable of a location's liveness monitor (spec 2026-09-25-05).
func (h *Handler) EnableLivenessMonitor(writer http.ResponseWriter, req *http.Request) error {
	resp, err := h.svc.EnableLivenessMonitor(req.Context(), httpx.Param(req, "org"), httpx.Param(req, "slug"))
	if err != nil {
		return h.writeServiceError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, resp)
}

// MintEnrollmentToken handles POST /api/v1/orgs/:org/agent-enrollment-tokens.
// The response is the only time the token secret is readable.
func (h *Handler) MintEnrollmentToken(writer http.ResponseWriter, req *http.Request) error {
	var body MintEnrollmentTokenRequest
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		return h.WriteError(writer, http.StatusBadRequest, base.ErrorCodeValidationError, "Invalid request body")
	}

	var createdBy *string
	if user, ok := middleware.GetUserFromContext(req.Context()); ok && user != nil {
		createdBy = &user.UID
	}

	resp, err := h.svc.MintEnrollmentToken(req.Context(), httpx.Param(req, "org"), &body, createdBy)
	if err != nil {
		return h.writeServiceError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusCreated, resp)
}

// ListEnrollmentTokens handles GET /api/v1/orgs/:org/agent-enrollment-tokens.
func (h *Handler) ListEnrollmentTokens(writer http.ResponseWriter, req *http.Request) error {
	resp, err := h.svc.ListEnrollmentTokens(req.Context(), httpx.Param(req, "org"))
	if err != nil {
		return h.writeServiceError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, resp)
}

// DeleteEnrollmentToken handles DELETE /api/v1/orgs/:org/agent-enrollment-tokens/:uid.
func (h *Handler) DeleteEnrollmentToken(writer http.ResponseWriter, req *http.Request) error {
	if err := h.svc.DeleteEnrollmentToken(req.Context(), httpx.Param(req, "org"), httpx.Param(req, "uid")); err != nil {
		return h.writeServiceError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, statusBody("deleted"))
}

// ListAgents handles GET /api/v1/orgs/:org/agents.
func (h *Handler) ListAgents(writer http.ResponseWriter, req *http.Request) error {
	resp, err := h.svc.ListAgents(req.Context(), httpx.Param(req, "org"))
	if err != nil {
		return h.writeServiceError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, resp)
}

// ListSystemWorkers handles GET /api/v1/system/workers. Superadmin only:
// returns every live worker, the built-in workers of each server node
// included, with the version each one runs.
func (h *Handler) ListSystemWorkers(writer http.ResponseWriter, req *http.Request) error {
	resp, err := h.svc.ListSystemWorkers(req.Context())
	if err != nil {
		return h.writeServiceError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, resp)
}

// UpdateAgent handles PATCH /api/v1/orgs/:org/agents/:uid.
func (h *Handler) UpdateAgent(writer http.ResponseWriter, req *http.Request) error {
	var body UpdateAgentRequest
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		return h.WriteError(writer, http.StatusBadRequest, base.ErrorCodeValidationError, "Invalid request body")
	}

	resp, err := h.svc.UpdateAgent(req.Context(), httpx.Param(req, "org"), httpx.Param(req, "uid"), &body)
	if err != nil {
		return h.writeServiceError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, resp)
}

// RevokeAgent handles DELETE /api/v1/orgs/:org/agents/:uid.
func (h *Handler) RevokeAgent(writer http.ResponseWriter, req *http.Request) error {
	if err := h.svc.RevokeAgent(req.Context(), httpx.Param(req, "org"), httpx.Param(req, "uid")); err != nil {
		return h.writeServiceError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, statusBody("revoked"))
}

// writeServiceError maps domain errors to HTTP responses.
func (h *Handler) writeServiceError(writer http.ResponseWriter, request *http.Request, err error) error {
	switch {
	case errors.Is(err, entcore.ErrEntitlementExceeded):
		var qe *entcore.QuotaError
		if !errors.As(err, &qe) {
			return h.WriteInternalError(writer, request, err)
		}

		body := entitlementshandler.FormatQuotaError(qe)
		body["code"] = string(base.ErrorCodeQuotaExceeded)

		return h.WriteJSON(writer, http.StatusPaymentRequired, body)
	case errors.Is(err, ErrOrgNotFound):
		return h.WriteErrorErr(
			writer, request, http.StatusNotFound, base.ErrorCodeOrganizationNotFound, "Organization not found", err)
	case errors.Is(err, ErrRegionNotFound):
		return h.WriteErrorErr(writer, request, http.StatusNotFound, base.ErrorCodeNotFound, "Private region not found", err)
	case errors.Is(err, ErrAgentNotFound):
		return h.WriteErrorErr(writer, request, http.StatusNotFound, base.ErrorCodeNotFound, "Agent not found", err)
	case errors.Is(err, agentcrypto.ErrInvalidDeviceCode):
		return h.WriteErrorErr(writer, request, http.StatusBadRequest, base.ErrorCodeValidationError, err.Error(), err)
	case errors.Is(err, ErrDeviceApproved), errors.Is(err, ErrDeviceEnrolled), errors.Is(err, ErrDeviceRevoked):
		return h.WriteErrorErr(writer, request, http.StatusConflict, base.ErrorCodeConflict, err.Error(), err)
	case errors.Is(err, ErrInvalidRegionKey):
		return h.WriteErrorErr(writer, request, http.StatusBadRequest, base.ErrorCodeValidationError, err.Error(), err)
	case errors.Is(err, ErrRegionKeyNotDistributed):
		var notDistributed *RegionKeyNotDistributedError
		if !errors.As(err, &notDistributed) {
			return h.WriteInternalError(writer, request, err)
		}

		// fields carries the same list as agents, in the shape the clients
		// already read from an error (uid as name, agent name as message).
		fields := make([]base.ValidationErrorField, 0, len(notDistributed.Agents))
		for i := range notDistributed.Agents {
			agent := &notDistributed.Agents[i]
			fields = append(fields, base.ValidationErrorField{Name: agent.UID, Message: agent.Name})
		}

		return h.WriteJSON(writer, http.StatusConflict, map[string]any{
			"fields": fields,
			"title": "Some active agents of the region do not hold the new region key: " +
				"distribute it to them, or send force: true",
			"code":        RegionKeyNotDistributedCode,
			"fingerprint": notDistributed.Fingerprint,
			"agents":      notDistributed.Agents,
		})
	case errors.Is(err, ErrRegionExists):
		return h.WriteErrorErr(writer, request, http.StatusConflict, base.ErrorCodeConflict, err.Error(), err)
	case errors.Is(err, ErrRegionHasAgents):
		return h.WriteErrorErr(writer, request, http.StatusConflict, base.ErrorCodeConflict, err.Error(), err)
	case errors.Is(err, regions.ErrInvalidPrivateRegionSlug), errors.Is(err, ErrInvalidExpiresIn),
		errors.Is(err, ErrInvalidName), errors.Is(err, ErrInvalidEmoji):
		return h.WriteErrorErr(writer, request, http.StatusBadRequest, base.ErrorCodeValidationError, err.Error(), err)
	default:
		return h.WriteInternalError(writer, request, err)
	}
}

// SetRegionKey handles PUT /api/v1/orgs/:org/private-regions/:slug/region-key.
func (h *Handler) SetRegionKey(writer http.ResponseWriter, req *http.Request) error {
	var body SetRegionKeyRequest
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		return h.WriteError(writer, http.StatusBadRequest, base.ErrorCodeValidationError, "Invalid request body")
	}

	key, err := h.svc.SetRegionKey(req.Context(), httpx.Param(req, "org"), httpx.Param(req, "slug"), &body)
	if err != nil {
		return h.writeServiceError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, key)
}

// DeleteRegionKey handles DELETE /api/v1/orgs/:org/private-regions/:slug/region-key.
func (h *Handler) DeleteRegionKey(writer http.ResponseWriter, req *http.Request) error {
	if err := h.svc.DeleteRegionKey(req.Context(), httpx.Param(req, "org"), httpx.Param(req, "slug")); err != nil {
		return h.writeServiceError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, statusBody("deleted"))
}
