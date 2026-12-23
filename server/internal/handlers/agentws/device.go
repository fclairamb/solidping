package agentws

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	agentcrypto "github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/entitlements"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	entitlementshandler "github.com/fclairamb/solidping/server/internal/handlers/entitlements"
)

// Enrollment of a device, an agent too small to be given an enrollment token
// (an ESP32 board). The device shows the code of its key and calls EnrollDevice
// every few seconds. Once an admin approved the code, the call creates the
// agent, and the device opens the WebSocket like any returning agent.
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
	// Capabilities is all the device can do, and required: an agent that
	// declares nothing is taken for the usual one, which enrolls with a token.
	Capabilities []string `json:"capabilities"`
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

	if agent == nil {
		agent, err = h.enrollApprovedDevice(req, enroll, code)
	}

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

	if enroll.Capabilities == nil || models.ValidateCapabilitySet(enroll.Capabilities) != nil {
		return nil, "capabilities must list what the device can do"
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

// enrollApprovedDevice creates the agent of a device whose code was approved.
// Without an approval it returns db.ErrEnrollmentTokenInvalid.
func (h *Handler) enrollApprovedDevice(
	req *http.Request, enroll *EnrollDeviceRequest, code string,
) (*models.Agent, error) {
	ctx := req.Context()
	hash := agentcrypto.HashDeviceCode(code)

	token, err := h.dbService.GetAgentEnrollmentTokenByHash(ctx, hash)
	if err != nil {
		return nil, err
	}

	// The approval stays usable: the quota may be raised.
	if h.entitlements != nil {
		if quotaErr := h.entitlements.AgentCreateAllowed(ctx, token.OrgUID()); quotaErr != nil {
			return nil, quotaErr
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
	if err := db.SetAgentCapabilities(ctx, h.dbService.DB(), agent, enroll.Capabilities); err != nil {
		return err
	}

	if _, err := h.ensureWorkerRow(ctx, agent, enroll.Version); err != nil {
		return err
	}

	h.ensureLivenessMonitor(ctx, agent)

	return nil
}
