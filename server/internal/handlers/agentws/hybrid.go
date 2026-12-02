package agentws

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	agentcrypto "github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/sealing"
)

// Hybrid (post-quantum) sealing keys, server side of the agent protocol
// (issue #1177 part C).

// RegionSwitcher evaluates the switch of a per-agent region to hybrid keys.
// Implemented by sealingswitch.Service.
type RegionSwitcher interface {
	EvaluateRegion(ctx context.Context, orgUID, region string) error
	RewrapRegion(ctx context.Context, orgUID, region string) error
}

// SetRegionSwitcher installs the region switch evaluation.
func (h *Handler) SetRegionSwitcher(switcher RegionSwitcher) {
	h.regionSwitch = switcher
}

// ErrClassicSealingKey refuses the enrollment of an agent with a classic key.
var ErrClassicSealingKey = errors.New("agent enrolled with a classic sealing key")

// refuseClassicEnrollment checks the enroll frame's sealing key: a valid age
// recipient (parsed with the parser of its kind), and hybrid. An agent too
// old to generate a hybrid key is refused with SEALING_KEY_CLASSIC, which
// names the version to install. Reconnects are never refused for their key.
func (h *Handler) refuseClassicEnrollment(
	ctx context.Context, conn *websocket.Conn, frame *agentcrypto.ClientFrame,
) error {
	kind, err := credentials.KeyKind(frame.X25519PublicKey)
	if err != nil {
		return fmt.Errorf("x25519PublicKey must be an age recipient: %w", err)
	}

	if kind == credentials.KindHybrid {
		return nil
	}

	_ = wsjson.Write(ctx, conn, agentcrypto.ServerFrame{
		Type: agentcrypto.MsgTypeError, ID: frame.ID, Code: agentcrypto.SealingKeyClassicCode,
		Title: fmt.Sprintf("this agent generated a classic (X25519) sealing key, which is not post-quantum: "+
			"install solidping %s or later, then enroll again", agentcrypto.MinAgentVersion),
	})

	return ErrClassicSealingKey
}

// deferKeyInClassicRegion moves the hybrid key of an agent just enrolled in
// a classic per-agent region to next: it waits for the switch.
func (h *Handler) deferKeyInClassicRegion(ctx context.Context, agent *models.Agent) error {
	if agent.IsSystem() || agent.OrgUID() == "" {
		return nil
	}

	classic, err := sealing.IsClassicPerAgentRegion(ctx, h.dbService, agent.OrgUID(), agent.Region)
	if err != nil || !classic {
		return err
	}

	key := agent.SealingPublicKey
	if err := db.DeferAgentSealingKey(ctx, h.dbService.DB(), agent.UID, key, time.Now().UTC()); err != nil {
		return err
	}

	agent.SealingPublicKey = ""
	agent.NextSealingPublicKey = &key

	h.evaluateRegion(ctx, agent)

	return nil
}

// evaluateRegion evaluates the switch of the agent's region, detached.
func (h *Handler) evaluateRegion(ctx context.Context, agent *models.Agent) {
	if h.regionSwitch == nil || agent.IsSystem() || agent.OrgUID() == "" {
		return
	}

	h.eventsWG.Add(1)

	go func() {
		defer h.eventsWG.Done()

		evalCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), rotationRewrapTimeout)
		defer cancel()

		if err := h.regionSwitch.EvaluateRegion(evalCtx, agent.OrgUID(), agent.Region); err != nil {
			h.logger.WarnContext(evalCtx, "Could not evaluate the region's switch to hybrid sealing keys",
				"agent", agent.UID, "region", agent.Region, "error", err)
		}
	}()
}

// rewrapRegion re-wraps the region's blobs to include a late agent's key.
func (h *Handler) rewrapRegion(ctx context.Context, agent *models.Agent) {
	if h.regionSwitch == nil || agent.IsSystem() || agent.OrgUID() == "" {
		return
	}

	h.eventsWG.Add(1)

	go func() {
		defer h.eventsWG.Done()

		rewrapCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), rotationRewrapTimeout)
		defer cancel()

		if err := h.regionSwitch.RewrapRegion(rewrapCtx, agent.OrgUID(), agent.Region); err != nil {
			h.logger.WarnContext(rewrapCtx, "Could not start the re-wrap for an agent's new sealing key",
				"agent", agent.UID, "error", err)
		}
	}()
}
