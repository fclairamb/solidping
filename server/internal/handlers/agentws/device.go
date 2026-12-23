package agentws

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	agentcrypto "github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/entitlements"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	entitlementshandler "github.com/fclairamb/solidping/server/internal/handlers/entitlements"
)

// Enrollment of a device, an agent too small to be configured like the others
// (an ESP32 board). The device shows the code of its key and calls EnrollDevice
// every few seconds. Once an admin approved the code, the call creates the
// agent, and the device opens the WebSocket like any returning agent. A device
// that was given a token during its setup sends it and skips the approval.
//
// Nothing is stored for a device nobody approved: the call is anonymous.

const (
	// maxDeviceBodyBytes bounds the anonymous request body.
	maxDeviceBodyBytes = 4 << 10
	// maxDeviceName and maxDeviceVersion bound what the device names itself.
	maxDeviceName    = 64
	maxDeviceVersion = 32
	// deviceRetryAfterSec is how long a device waits between two calls.
	deviceRetryAfterSec = "5"
)

// Statuses of an EnrollDevice response.
const (
	DeviceStatusPending  = "pending"
	DeviceStatusApproved = "approved"
)

// EnrollDeviceRequest is the body of POST /api/v1/agent/enroll-device. The
// request is signed with the key it carries (v2 challenge).
type EnrollDeviceRequest struct {
	Ed25519PublicKey string `json:"ed25519PublicKey"`
	Name             string `json:"name,omitempty"`
	Version          string `json:"version,omitempty"`
	// EnrollmentToken is the token of the setup code the device was given, if
	// any: it is enrolled at once, nobody has to approve its code.
	EnrollmentToken string `json:"enrollmentToken,omitempty"`
	// The description the device also sends on each connection (describe.go).
	models.AgentDescription
}

// EnrollDeviceResponse tells the device whether its code was approved and, if
// so, who it is.
type EnrollDeviceResponse struct {
	Status string `json:"status"`
	// DeviceCode is the code the server computed from the key.
	DeviceCode string `json:"deviceCode"`
	AgentUID   string `json:"agentUid,omitempty"`
	Region     string `json:"region,omitempty"`
}

// EnrollDevice handles POST /api/v1/agent/enroll-device.
func (h *Handler) EnrollDevice(writer http.ResponseWriter, req *http.Request) error {
	ctx := req.Context()

	body, err := io.ReadAll(http.MaxBytesReader(writer, req.Body, maxDeviceBodyBytes))
	if err != nil {
		return h.WriteError(writer, http.StatusBadRequest, base.ErrorCodeValidationError, "Invalid request body")
	}

	enroll, problem := parseEnrollDevice(body)
	if problem != "" {
		return h.WriteError(writer, http.StatusBadRequest, base.ErrorCodeValidationError, problem)
	}

	if err = verifyDeviceSignature(req, enroll.Ed25519PublicKey, body); err != nil {
		if errors.Is(err, agentcrypto.ErrClockSkew) || errors.Is(err, agentcrypto.ErrInvalidTimestamp) {
			return h.WriteError(writer, http.StatusUnauthorized, base.ErrorCodeInvalidToken,
				"Request timestamp outside the accepted clock skew")
		}

		return h.WriteError(writer, http.StatusUnauthorized, base.ErrorCodeInvalidToken, "Invalid signature")
	}

	code := agentcrypto.DeviceCode(enroll.Ed25519PublicKey)

	// A device that lost the answer to its enrollment asks again.
	agent, err := db.AgentByPublicKey(ctx, h.dbService.DB(), enroll.Ed25519PublicKey)
	if err != nil {
		return h.writeAuthUnavailable(ctx, writer, "device lookup failed", err)
	}

	agent, err = h.resolveDevice(ctx, agent, enroll, code)

	var quotaErr *entitlements.QuotaError

	switch {
	case errors.Is(err, db.ErrEnrollmentTokenInvalid):
		writer.Header().Set("Retry-After", deviceRetryAfterSec)

		return h.WriteJSON(writer, http.StatusAccepted, EnrollDeviceResponse{Status: DeviceStatusPending, DeviceCode: code})
	case errors.As(err, &quotaErr):
		quotaBody := entitlementshandler.FormatQuotaError(quotaErr)
		quotaBody["code"] = string(base.ErrorCodeQuotaExceeded)

		return h.WriteJSON(writer, http.StatusPaymentRequired, quotaBody)
	case err != nil:
		return h.writeAuthUnavailable(ctx, writer, "device enrollment failed", err)
	case agent.Status != models.AgentStatusActive:
		return h.WriteError(writer, http.StatusForbidden, base.ErrorCodeForbidden, "Agent has been revoked")
	}

	if err = h.recordDevice(ctx, agent, enroll); err != nil {
		return h.writeAuthUnavailable(ctx, writer, "device update failed", err)
	}

	return h.WriteJSON(writer, http.StatusOK, EnrollDeviceResponse{
		Status: DeviceStatusApproved, DeviceCode: code, AgentUID: agent.UID, Region: agent.Region,
	})
}

// parseEnrollDevice reads the body, or says what is wrong with it.
func parseEnrollDevice(body []byte) (*EnrollDeviceRequest, string) {
	var enroll EnrollDeviceRequest
	if err := json.Unmarshal(body, &enroll); err != nil {
		return nil, "Invalid request body"
	}

	if len(enroll.Name) > maxDeviceName || len(enroll.Version) > maxDeviceVersion {
		return nil, "Name or version too long"
	}

	if err := enroll.Validate(); err != nil {
		return nil, err.Error()
	}

	return &enroll, ""
}

// verifyDeviceSignature checks that the caller holds the private half of the
// key it sent. No nonce is remembered: replaying the call within the skew
// yields the agent UID, which is worth nothing without the key.
func verifyDeviceSignature(req *http.Request, publicKey string, body []byte) error {
	timestamp := req.Header.Get(headerTimestamp)

	if err := agentcrypto.ValidateTimestamp(timestamp, time.Now(), agentcrypto.DefaultClockSkew); err != nil {
		return err
	}

	return agentcrypto.VerifySignatureV2(
		publicKey, req.Method, req.URL.RequestURI(), timestamp, req.Header.Get(headerNonce), body,
		req.Header.Get(headerSignature),
	)
}

// resolveDevice returns the agent of a device, created when the device brings a
// usable token or when its code was approved. known is the agent it already has.
// Without any of them it returns db.ErrEnrollmentTokenInvalid.
func (h *Handler) resolveDevice(
	ctx context.Context, known *models.Agent, enroll *EnrollDeviceRequest, code string,
) (*models.Agent, error) {
	if strings.HasPrefix(enroll.EnrollmentToken, agentcrypto.EnrollmentTokenPrefix) {
		hash := agentcrypto.HashEnrollmentToken(enroll.EnrollmentToken)

		token, err := h.dbService.GetAgentEnrollmentTokenByHash(ctx, hash)
		if err == nil && !token.IsSystem() {
			return h.enrollDevice(ctx, known, enroll, token, hash)
		}

		// A used token is normal: the device did not get the answer.
		if err != nil && !errors.Is(err, db.ErrEnrollmentTokenInvalid) {
			return nil, err
		}
	}

	if known != nil {
		return known, nil
	}

	hash := agentcrypto.HashDeviceCode(code)

	token, err := h.dbService.GetAgentEnrollmentTokenByHash(ctx, hash)
	if err != nil {
		return nil, err
	}

	return h.enrollDevice(ctx, nil, enroll, token, hash)
}

// enrollDevice creates the agent of a device where the token says. A device set
// up again for the location it is in keeps its agent. For another location, or
// after it was revoked, the new agent replaces the known one: the device signed
// the request, and an admin of the new place gave it the token.
func (h *Handler) enrollDevice(
	ctx context.Context, known *models.Agent, enroll *EnrollDeviceRequest,
	token *models.AgentEnrollmentToken, hash string,
) (*models.Agent, error) {
	active := known != nil && known.Status == models.AgentStatusActive
	sameOrg := known != nil && known.OrgUID() == token.OrgUID()

	if active && sameOrg && known.Region == token.Region {
		return known, db.UseEnrollmentToken(ctx, h.dbService.DB(), token.UID, known.UID, time.Now())
	}

	// The token stays usable: the quota may be raised. A device that only
	// changes location takes no more room.
	if h.entitlements != nil && (!active || !sameOrg) {
		if quotaErr := h.entitlements.AgentCreateAllowed(ctx, token.OrgUID()); quotaErr != nil {
			return nil, quotaErr
		}
	}

	if active {
		if err := h.dbService.RevokeAgent(ctx, known.OrgUID(), known.UID); err != nil {
			return nil, err
		}
	}

	if known != nil {
		if err := h.dbService.PurgeAgent(ctx, known.UID); err != nil {
			return nil, err
		}
	}

	name := enroll.Name
	if name == "" {
		name = defaultAgentName
	}

	return h.dbService.EnrollAgent(
		ctx, hash, name, enroll.Ed25519PublicKey, "", agentcrypto.KeyFingerprint(enroll.Ed25519PublicKey),
	)
}

// recordDevice stores what an enrolled device says about itself. It says it at
// each start: a new firmware may do more.
func (h *Handler) recordDevice(ctx context.Context, agent *models.Agent, enroll *EnrollDeviceRequest) error {
	if err := db.SetAgentDescription(ctx, h.dbService.DB(), agent, &enroll.AgentDescription); err != nil {
		return err
	}

	if _, err := h.ensureWorkerRow(ctx, agent, enroll.Version); err != nil {
		return err
	}

	h.ensureLivenessMonitor(ctx, agent)

	return nil
}
