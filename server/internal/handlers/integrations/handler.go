package integrations

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/fclairamb/solidping/server/internal/analytics"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/httpx"
	mw "github.com/fclairamb/solidping/server/internal/middleware"
	"github.com/fclairamb/solidping/server/internal/notifications"
)

// Validation-error field/message constants. Kept as constants to satisfy
// goconst and to keep the messages consistent across endpoints.
const (
	invalidJSONField   = "body"
	invalidJSONMessage = "Invalid JSON format"
)

// fieldNameType is the validation field name of the connection type.
const fieldNameType = "type"

// isAdmin returns true if the request context has an admin or super admin role.
func isAdmin(req *http.Request) bool {
	claims, ok := mw.GetClaimsFromContext(req.Context())
	if !ok || claims == nil {
		return false
	}

	return claims.HasOrgRole(models.MemberRoleAdmin)
}

// requireAdmin writes a 403 and returns true when the caller is not an org
// admin. Every integration write is admin-only (GHSA-jccr-gw48-wq9m): the
// route table already puts these handlers behind RequireOrgAdmin, and this is
// the defense in depth for any other wiring of them. Returns false when the
// request may proceed.
func (h *Handler) requireAdmin(writer http.ResponseWriter, req *http.Request) (bool, error) {
	if isAdmin(req) {
		return false, nil
	}

	err := h.WriteError(
		writer, http.StatusForbidden, base.ErrorCodeForbidden,
		"admin access required to manage integrations")

	return true, err
}

// canReadCredentials reports whether the caller reads the credential settings
// of the request's organization in full, on its live membership role.
func (h *Handler) canReadCredentials(req *http.Request) bool {
	user, userOK := mw.GetUserFromContext(req.Context())
	org, orgOK := mw.GetOrganizationFromContext(req.Context())

	if !userOK || !orgOK {
		return false
	}

	return h.svc.CanReadCredentials(req.Context(), user, org.UID)
}

// Handler provides HTTP handlers for connection management endpoints.
type Handler struct {
	base.HandlerBase
	svc *Service
}

// NewHandler creates a new connections handler.
func NewHandler(service *Service, cfg *config.Config) *Handler {
	return &Handler{
		HandlerBase: base.NewHandlerBase(cfg),
		svc:         service,
	}
}

// ListIntegrations handles listing all connections of an organization.
func (h *Handler) ListIntegrations(writer http.ResponseWriter, req *http.Request) error {
	orgSlug := httpx.Param(req, "org")
	connType := req.URL.Query().Get("type")

	var typeFilter *string
	if connType != "" {
		typeFilter = &connType
	}

	connections, err := h.svc.ListIntegrations(req.Context(), orgSlug, typeFilter)
	if err != nil {
		return h.handleError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, connections)
}

// GetIntegration handles getting a specific connection by UID.
func (h *Handler) GetIntegration(writer http.ResponseWriter, req *http.Request) error {
	orgSlug := httpx.Param(req, "org")
	connectionUID := httpx.Param(req, "uid")

	connection, err := h.svc.GetIntegration(req.Context(), orgSlug, connectionUID)
	if err != nil {
		return h.handleError(writer, req, err)
	}

	// The route is open to every member, viewers included: the credential
	// settings are shown in full to org admins only (spec 2026-12-18-13).
	if !h.canReadCredentials(req) {
		MaskCredentials(connection)
	}

	return h.WriteJSON(writer, http.StatusOK, connection)
}

// CreateIntegration handles creating a new connection.
func (h *Handler) CreateIntegration(writer http.ResponseWriter, req *http.Request) error {
	orgSlug := httpx.Param(req, "org")

	var createReq CreateIntegrationRequest
	if err := json.NewDecoder(req.Body).Decode(&createReq); err != nil {
		return h.WriteValidationError(writer, "Invalid JSON", []base.ValidationErrorField{
			{Name: invalidJSONField, Message: invalidJSONMessage},
		})
	}

	// Validate required fields
	var validationErrors []base.ValidationErrorField
	if createReq.Type == "" {
		validationErrors = append(validationErrors, base.ValidationErrorField{
			Name: fieldNameType, Message: "Type is required",
		})
	}

	if createReq.Name == "" {
		validationErrors = append(validationErrors, base.ValidationErrorField{
			Name: "name", Message: "Name is required",
		})
	}

	if len(validationErrors) > 0 {
		return h.WriteValidationError(writer, "Validation error", validationErrors)
	}

	if blocked, err := h.requireAdmin(writer, req); blocked {
		return err
	}

	connection, err := h.svc.CreateIntegration(req.Context(), orgSlug, createReq)
	if err != nil {
		return h.handleError(writer, req, err)
	}

	// Product analytics (spec 2026-08-02-08). No-op unless PostHog is
	// configured. Only the integration TYPE travels — never the connection
	// name, webhook URL, token or any other operator-supplied text.
	captureIntegrationConnected(req, createReq.Type)

	return h.WriteJSON(writer, http.StatusCreated, connection)
}

// captureIntegrationConnected records the integration_connected product event.
// Pseudonymous by construction: org UID + user UID only.
func captureIntegrationConnected(req *http.Request, connType string) {
	var orgUID, userUID string
	if org, ok := mw.GetOrganizationFromContext(req.Context()); ok && org != nil {
		orgUID = org.UID
	}

	if claims, ok := mw.GetClaimsFromContext(req.Context()); ok && claims != nil {
		userUID = claims.UserUID
	}

	analytics.Capture(req.Context(), analytics.Event{
		Name:       analytics.EventIntegrationConnected,
		OrgUID:     orgUID,
		UserUID:    userUID,
		Properties: map[string]any{"integrationType": connType},
	})
}

// UpdateIntegration handles updating a connection.
func (h *Handler) UpdateIntegration(writer http.ResponseWriter, req *http.Request) error {
	orgSlug := httpx.Param(req, "org")
	connectionUID := httpx.Param(req, "uid")

	var updateReq UpdateIntegrationRequest
	if err := json.NewDecoder(req.Body).Decode(&updateReq); err != nil {
		return h.WriteValidationError(writer, "Invalid JSON", []base.ValidationErrorField{
			{Name: invalidJSONField, Message: invalidJSONMessage},
		})
	}

	if blocked, gErr := h.requireAdmin(writer, req); blocked {
		return gErr
	}

	connection, err := h.svc.UpdateIntegration(req.Context(), orgSlug, connectionUID, updateReq)
	if err != nil {
		return h.handleError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, connection)
}

// DeleteIntegration handles deleting a connection.
func (h *Handler) DeleteIntegration(writer http.ResponseWriter, req *http.Request) error {
	orgSlug := httpx.Param(req, "org")
	connectionUID := httpx.Param(req, "uid")

	if blocked, gErr := h.requireAdmin(writer, req); blocked {
		return gErr
	}

	if err := h.svc.DeleteIntegration(req.Context(), orgSlug, connectionUID); err != nil {
		// Checks take their broker from it (issue #1410): the message names them.
		if errors.Is(err, ErrIntegrationInUse) {
			return h.WriteError(writer, http.StatusConflict, base.ErrorCodeConflict, err.Error())
		}

		return h.handleError(writer, req, err)
	}

	writer.WriteHeader(http.StatusNoContent)

	return nil
}

// StartFreeboxPairing kicks off the Freebox LCD-pairing flow. On
// success, returns the new connectionUid + trackId; the dashboard then
// polls GetFreeboxPairingStatus every 2 s until the user approves the
// prompt on the Freebox.
func (h *Handler) StartFreeboxPairing(writer http.ResponseWriter, req *http.Request) error {
	if blocked, err := h.requireAdmin(writer, req); blocked {
		return err
	}

	orgSlug := httpx.Param(req, "org")

	var body StartFreeboxPairingRequest
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
		return h.WriteValidationError(writer, "Invalid JSON", []base.ValidationErrorField{
			{Name: invalidJSONField, Message: invalidJSONMessage},
		})
	}

	resp, err := h.svc.StartFreeboxPairing(req.Context(), orgSlug, body)
	if err != nil {
		return h.handleError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusCreated, resp)
}

// GetFreeboxPairingStatus returns the current Freebox pairing status
// for a channel. The dashboard polls this every ~2 s until the response
// is `granted`, `denied`, or `timeout`.
func (h *Handler) GetFreeboxPairingStatus(writer http.ResponseWriter, req *http.Request) error {
	orgSlug := httpx.Param(req, "org")
	connectionUID := httpx.Param(req, "uid")

	resp, err := h.svc.CheckFreeboxPairingStatus(req.Context(), orgSlug, connectionUID)
	if err != nil {
		return h.handleError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, resp)
}

// RotateWebhookSecret rotates the signing secret of a webhook channel. The
// current secret becomes the previous one (valid for a 24 h grace window) and
// a fresh secret is generated. Returns the updated channel.
func (h *Handler) RotateWebhookSecret(writer http.ResponseWriter, req *http.Request) error {
	if blocked, err := h.requireAdmin(writer, req); blocked {
		return err
	}

	orgSlug := httpx.Param(req, "org")
	connectionUID := httpx.Param(req, "uid")

	connection, err := h.svc.RotateWebhookSecret(req.Context(), orgSlug, connectionUID)
	if err != nil {
		return h.handleError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, connection)
}

// TestIntegration sends a sample notification through the integration and
// reports the outcome. Always returns HTTP 200 for a notifiable integration —
// the caller inspects the `success` field to know whether delivery worked.
func (h *Handler) TestIntegration(writer http.ResponseWriter, req *http.Request) error {
	orgSlug := httpx.Param(req, "org")
	connectionUID := httpx.Param(req, "uid")

	result, err := h.svc.TestIntegration(req.Context(), orgSlug, connectionUID)
	if err != nil {
		return h.handleError(writer, req, err)
	}

	// The route is open to every member, viewers included: a failure error
	// quotes the URL the delivery was attempted on, and that URL is a
	// credential, so below admin every absolute URL in it is masked (spec
	// 2026-12-18-13). A nil user (a service request) reads nothing in full.
	if result != nil && !h.canReadCredentials(req) {
		result.Error = notifications.MaskCredentialURLsInText(result.Error)
		result.Detail = notifications.MaskCredentialURLsInText(result.Detail)
	}

	return h.WriteJSON(writer, http.StatusOK, result)
}

// TestAuditStream sends one synthetic audit event through the integration's
// audit sink (spec 2026-12-16-02) and reports the outcome in the shape of
// the integration test. Admin-only; HTTP 200 whatever the outcome.
func (h *Handler) TestAuditStream(writer http.ResponseWriter, req *http.Request) error {
	if blocked, err := h.requireAdmin(writer, req); blocked {
		return err
	}

	result, err := h.svc.TestAuditStream(req.Context(), httpx.Param(req, "org"), httpx.Param(req, "uid"))
	if err != nil {
		return h.handleError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, result)
}

// RetryAuditStream makes the audit stream due now. Admin-only.
func (h *Handler) RetryAuditStream(writer http.ResponseWriter, req *http.Request) error {
	if blocked, err := h.requireAdmin(writer, req); blocked {
		return err
	}

	if err := h.svc.RetryAuditStream(req.Context(), httpx.Param(req, "org"), httpx.Param(req, "uid")); err != nil {
		return h.handleError(writer, req, err)
	}

	writer.WriteHeader(http.StatusNoContent)

	return nil
}

// SkipAuditStream moves the audit stream's cursor to now, recording the skip
// in the trail. Admin-only.
func (h *Handler) SkipAuditStream(writer http.ResponseWriter, req *http.Request) error {
	if blocked, err := h.requireAdmin(writer, req); blocked {
		return err
	}

	if err := h.svc.SkipAuditStream(req.Context(), httpx.Param(req, "org"), httpx.Param(req, "uid")); err != nil {
		return h.handleError(writer, req, err)
	}

	writer.WriteHeader(http.StatusNoContent)

	return nil
}

// handleError maps service errors to HTTP responses.
func (h *Handler) handleError(writer http.ResponseWriter, request *http.Request, err error) error {
	switch {
	case errors.Is(err, ErrOrganizationNotFound):
		return h.WriteError(writer, http.StatusNotFound, base.ErrorCodeOrganizationNotFound, "Organization not found")
	case errors.Is(err, ErrConnectionNotFound):
		return h.WriteError(writer, http.StatusNotFound, base.ErrorCodeIntegrationNotFound, "Connection not found")
	case errors.Is(err, ErrInvalidConnectionType):
		return h.WriteValidationError(writer, "Invalid connection type", []base.ValidationErrorField{
			{Name: fieldNameType, Message: "Type must be one of: slack, discord, webhook, email, freebox, kubernetes"},
		})
	case errors.Is(err, ErrIntegrationTypeDisabled):
		return h.WriteValidationError(writer, "Integration type disabled", []base.ValidationErrorField{
			{Name: fieldNameType, Message: err.Error()},
		})
	case errors.Is(err, ErrFreeboxNotPairing):
		return h.WriteError(writer, http.StatusConflict, base.ErrorCodeConflict,
			"Freebox channel is not in pairing state")
	case errors.Is(err, ErrFreeboxTypeMismatch):
		return h.WriteError(writer, http.StatusBadRequest, base.ErrorCodeValidationError,
			"Channel is not a Freebox connection")
	case errors.Is(err, ErrNotWebhookChannel):
		return h.WriteError(writer, http.StatusBadRequest, base.ErrorCodeValidationError,
			"Channel is not a webhook connection")
	case errors.Is(err, ErrIntegrationNotNotifiable):
		return h.WriteError(writer, http.StatusBadRequest, base.ErrorCodeValidationError,
			"This integration type cannot send notifications")
	case errors.Is(err, ErrSlackManualCreate):
		return h.WriteError(writer, http.StatusBadRequest, base.ErrorCodeValidationError,
			"Slack channels are added by installing the Slack app")
	case errors.Is(err, ErrMSTeamsBotManualCreate):
		return h.WriteError(writer, http.StatusBadRequest, base.ErrorCodeValidationError,
			"Microsoft Teams bot channels are added with a link code from the integration setup page")
	case errors.Is(err, ErrMSTeamsBotUnknownDestination):
		return h.WriteError(writer, http.StatusBadRequest, base.ErrorCodeValidationError,
			"That Microsoft Teams channel is not one this bot has been added to")
	case errors.Is(err, ErrFreeboxPairingFailed):
		return h.WriteError(writer, http.StatusBadGateway, base.ErrorCodeInternalError, err.Error())
	case errors.Is(err, ErrInvalidAuditStream), errors.Is(err, ErrInvalidSettings):
		return h.WriteError(writer, http.StatusBadRequest, base.ErrorCodeValidationError, err.Error())
	default:
		return h.handleAuditStreamError(writer, request, err)
	}
}

// handleAuditStreamError maps the errors of the audit stream endpoints.
func (h *Handler) handleAuditStreamError(writer http.ResponseWriter, request *http.Request, err error) error {
	if errors.Is(err, ErrAuditStreamNotFound) {
		return h.WriteError(writer, http.StatusNotFound, base.ErrorCodeNotFound, "This integration has no audit stream")
	}

	return h.WriteInternalError(writer, request, err)
}
