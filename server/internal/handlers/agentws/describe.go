package agentws

import (
	"context"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	agentcrypto "github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
)

// handleDescribe stores what the agent says it is. The rest of the frame is
// the report an older agent puts on its first claim.
func (h *Handler) handleDescribe(
	ctx context.Context, conn *websocket.Conn, state *connState, frame *agentcrypto.ClientFrame,
) {
	description := &models.AgentDescription{
		Device: frame.Device, Software: frame.Software, CheckTypes: frame.CheckTypes, Capabilities: frame.Capabilities,
	}

	err := description.Validate()
	if err != nil {
		_ = wsjson.Write(ctx, conn, agentcrypto.ServerFrame{
			Type: agentcrypto.MsgTypeError, ID: frame.ID,
			Code: string(base.ErrorCodeValidationError), Title: err.Error(),
		})

		return
	}

	// The connection goes on with the new description even when it cannot be
	// stored: the agent sends it again on the next one.
	if err = db.SetAgentDescription(ctx, h.dbService.DB(), state.agent, description); err != nil {
		h.logger.WarnContext(ctx, "could not store the agent's description", "error", err, "agent", state.agent.UID)
	}

	state.described = true
	state.caps, state.capsDirty = description.CapabilitySet(), true

	if frame.Version != "" {
		state.version, state.versionDirty = frame.Version, true
	}

	h.recordAgentReport(ctx, state, frame)
}

// recordAgentReport stores what a describe or claim frame reports besides the
// description.
func (h *Handler) recordAgentReport(ctx context.Context, state *connState, frame *agentcrypto.ClientFrame) {
	h.recordAgentEgress(ctx, state, frame)
	h.recordAgentPlugins(ctx, state, frame)
	h.recordAgentPool(ctx, state, frame)
}

// dropStaleDescription forgets the description of a SolidPing agent that went
// back to a version that sends none: it reports itself on its claims.
func (h *Handler) dropStaleDescription(ctx context.Context, state *connState, frame *agentcrypto.ClientFrame) {
	stored := state.agent.Description
	if state.described || frame.Version == "" || stored == nil || stored.Software != models.SoftwareSolidPing {
		return
	}

	if err := db.SetAgentDescription(ctx, h.dbService.DB(), state.agent, nil); err != nil {
		h.logger.WarnContext(ctx, "could not drop the agent's description", "error", err, "agent", state.agent.UID)
	}
}
