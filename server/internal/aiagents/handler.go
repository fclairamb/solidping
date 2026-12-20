package aiagents

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/httpx"
)

// Handler serves the agent tokens of an A2A integration (admin only).
type Handler struct {
	base.HandlerBase

	svc *Service
}

// NewHandler builds the handler.
func NewHandler(svc *Service, cfg *config.Config) *Handler {
	return &Handler{HandlerBase: base.NewHandlerBase(cfg), svc: svc}
}

// List handles GET /orgs/:org/integrations/:uid/agent-tokens.
func (h *Handler) List(writer http.ResponseWriter, req *http.Request) error {
	list, err := h.svc.ListTokens(req.Context(), httpx.Param(req, "org"), httpx.Param(req, "uid"))
	if err != nil {
		return h.handleError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, list)
}

// Create handles POST /orgs/:org/integrations/:uid/agent-tokens.
func (h *Handler) Create(writer http.ResponseWriter, req *http.Request) error {
	var body CreateTokenRequest
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
		return h.WriteValidationError(writer, "Invalid JSON", []base.ValidationErrorField{
			{Name: "body", Message: "Invalid JSON format"},
		})
	}

	token, err := h.svc.CreateToken(req.Context(), httpx.Param(req, "org"), httpx.Param(req, "uid"), &body)
	if err != nil {
		return h.handleError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusCreated, token)
}

// Revoke handles DELETE /orgs/:org/integrations/:uid/agent-tokens/:tokenUid.
func (h *Handler) Revoke(writer http.ResponseWriter, req *http.Request) error {
	err := h.svc.RevokeToken(req.Context(), httpx.Param(req, "org"), httpx.Param(req, "uid"),
		httpx.Param(req, "tokenUid"))
	if err != nil {
		return h.handleError(writer, req, err)
	}

	writer.WriteHeader(http.StatusNoContent)

	return nil
}

func (h *Handler) handleError(writer http.ResponseWriter, req *http.Request, err error) error {
	switch {
	case errors.Is(err, ErrOrganizationNotFound):
		return h.WriteErrorErr(writer, req, http.StatusNotFound, base.ErrorCodeOrganizationNotFound, err.Error(), err)
	case errors.Is(err, ErrIntegrationNotFound), errors.Is(err, ErrTokenNotFound):
		return h.WriteErrorErr(writer, req, http.StatusNotFound, base.ErrorCodeNotFound, err.Error(), err)
	case errors.Is(err, ErrNotAgentIntegration):
		return h.WriteErrorErr(writer, req, http.StatusBadRequest, base.ErrorCodeValidationError, err.Error(), err)
	default:
		return h.WriteInternalError(writer, req, err)
	}
}
