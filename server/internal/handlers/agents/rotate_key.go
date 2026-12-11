package agents

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"

	agentcrypto "github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/httpx"
	"github.com/fclairamb/solidping/server/internal/regions"
)

// Sealing key rotation of an agent, asked by an org admin (issue #1177 part B).

// Reason codes of a refused rotation request (409).
const (
	// CodeAgentOffline is an agent not connected to this server.
	CodeAgentOffline base.ErrorCode = "AGENT_OFFLINE"
	// CodeAgentCannotRotate is an agent without the rotate-key capability.
	CodeAgentCannotRotate base.ErrorCode = "AGENT_CANNOT_ROTATE"
	// CodeRotationInProgress is an agent whose previous rotation is still
	// re-wrapping sealed secrets.
	CodeRotationInProgress base.ErrorCode = agentcrypto.RotationInProgress
)

// Errors of RotateSealingKey.
var (
	ErrAgentOffline      = errors.New("the agent is not connected: start it, then retry")
	ErrAgentCannotRotate = errors.New(
		"this agent cannot rotate its sealing key itself (its identity comes from SP_AGENT_KEYS, or it is " +
			"too old): run `solidping agent keys rotate`, store the new SP_AGENT_KEYS and restart it")
	ErrRotationInProgress = errors.New(
		"the agent's previous rotation is still re-wrapping sealed secrets: retry once it is done")
)

// RotationRequester sends the rotate-key-request frame to a connected agent.
// Implemented by agentws.Handler.
type RotationRequester interface {
	RequestSealingKeyRotation(ctx context.Context, workerUID string) bool
}

// RegionSwitchEvaluator evaluates the switch of a per-agent region to hybrid
// sealing keys (sealingswitch.Service).
type RegionSwitchEvaluator interface {
	EvaluateRegion(ctx context.Context, orgUID, region string) error
}

// SetRegionSwitcher installs the region switch evaluation run when an agent
// leaves its region.
func (s *Service) SetRegionSwitcher(switcher RegionSwitchEvaluator) {
	s.regionSwitch = switcher
}

// SetRotationRequester installs the socket side of RotateSealingKey.
func (s *Service) SetRotationRequester(requester RotationRequester) {
	s.rotation = requester
}

// RotateSealingKey asks an org agent to rotate its sealing key. The agent
// rotates asynchronously: the agent.sealing_key_rotated event records it.
func (s *Service) RotateSealingKey(ctx context.Context, orgSlug, uid string) error {
	org, err := s.resolveOrg(ctx, orgSlug)
	if err != nil {
		return err
	}

	agent, err := s.db.GetAgent(ctx, uid)
	if err != nil || agent.OrgUID() != org.UID {
		return fmt.Errorf("%w: %s", ErrAgentNotFound, uid)
	}

	if s.rotation == nil || !regions.IsAgentLive(agent.Status, agent.LastSeenAt, agent.MaxIdleSeconds(), s.now()) {
		return ErrAgentOffline
	}

	worker, err := s.db.GetWorkerBySlug(ctx, agentcrypto.WorkerSlug(agent.UID))
	if err != nil || worker == nil {
		return ErrAgentOffline
	}

	if !slices.Contains(worker.Capabilities, agentcrypto.RotateKeyCapability) {
		return ErrAgentCannotRotate
	}

	if agent.PreviousSealingPublicKey != nil {
		inUse, inUseErr := db.SealingKeyInUse(ctx, s.db.DB(), org.UID,
			credentials.RecipientFingerprint(*agent.PreviousSealingPublicKey))
		if inUseErr != nil {
			return inUseErr
		}

		if inUse {
			return ErrRotationInProgress
		}
	}

	if !s.rotation.RequestSealingKeyRotation(ctx, worker.UID) {
		return ErrAgentOffline
	}

	return nil
}

// RotateSealingKey handles POST /api/v1/orgs/:org/agents/:uid/rotate-sealing-key.
func (h *Handler) RotateSealingKey(writer http.ResponseWriter, req *http.Request) error {
	err := h.svc.RotateSealingKey(req.Context(), httpx.Param(req, "org"), httpx.Param(req, "uid"))

	switch {
	case err == nil:
		return h.WriteJSON(writer, http.StatusAccepted, statusBody("requested"))
	case errors.Is(err, ErrAgentOffline):
		return h.WriteErrorErr(writer, req, http.StatusConflict, CodeAgentOffline, err.Error(), err)
	case errors.Is(err, ErrAgentCannotRotate):
		return h.WriteErrorErr(writer, req, http.StatusConflict, CodeAgentCannotRotate, err.Error(), err)
	case errors.Is(err, ErrRotationInProgress):
		return h.WriteErrorErr(writer, req, http.StatusConflict, CodeRotationInProgress, err.Error(), err)
	default:
		return h.writeServiceError(writer, req, err)
	}
}
