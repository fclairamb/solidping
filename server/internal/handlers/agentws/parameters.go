package agentws

import (
	"context"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	agentcrypto "github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// connectionParameters lists, on the identity hello, the parameters an agent
// may set with set-parameter and their stored values (0: none set).
func connectionParameters(agent *models.Agent) map[string]int {
	stored := 0
	if seconds := agent.MaxIdleSeconds(); seconds != nil {
		stored = *seconds
	}

	return map[string]int{agentcrypto.ParamMaxIdleSeconds: stored}
}

// pingerScheduleFor is the pinger schedule of an agent with this stored idle
// window (nil: the legacy cadence).
func (h *Handler) pingerScheduleFor(maxIdleSeconds *int) pingerSchedule {
	return pingerSchedule{interval: h.pingInterval}.withMaxIdle(h.pingerWindow(maxIdleSeconds))
}

// syncWorkerParameters copies the agent's stored parameters onto its worker
// row when it has any, so the row's liveness follows them from the first
// heartbeat.
func (h *Handler) syncWorkerParameters(ctx context.Context, agent *models.Agent, workerUID string) {
	if agent.Parameters.IsEmpty() {
		return
	}

	if err := h.dbService.SetAgentParameters(ctx, agent.UID, workerUID, agent.Parameters); err != nil {
		h.logger.WarnContext(ctx, "failed to copy the agent parameters to the worker row",
			"agent", agent.UID, "error", err)
	}
}

// handleSetParameter applies one set-parameter frame (agentcrypto.MsgTypeSetParameter):
// it validates the value, stores it, applies it to the connection and answers
// with the value applied. A refused frame gets an error frame; the connection
// stays open.
func (h *Handler) handleSetParameter(
	ctx context.Context, conn *websocket.Conn, state *connState, frame *agentcrypto.ClientFrame,
) {
	if frame.Name != agentcrypto.ParamMaxIdleSeconds {
		parameterErr(ctx, conn, frame.ID, agentcrypto.UnknownParameterCode, "unknown parameter: "+frame.Name)

		return
	}

	requested, err := agentcrypto.ParseMaxIdleValue(frame.Value)
	if err != nil {
		parameterErr(ctx, conn, frame.ID, agentcrypto.InvalidParameterCode, err.Error())

		return
	}

	stored := agentcrypto.MaxIdleSecondsOf(
		agentcrypto.ClampMaxIdle(requested, agentcrypto.MinMaxIdle, agentcrypto.MaxMaxIdle))

	// Keep the other parameters: copy, then change this one.
	params := models.AgentParameters{}
	if state.agent.Parameters != nil {
		params = *state.agent.Parameters
	}

	params.MaxIdleSeconds = stored

	if err := h.dbService.SetAgentParameters(ctx, state.agent.UID, state.workerUID, &params); err != nil {
		h.logger.ErrorContext(ctx, "failed to store the agent idle window", "agent", state.agent.UID, "error", err)
		parameterErr(ctx, conn, frame.ID, "INTERNAL_ERROR", "could not store the parameter")

		return
	}

	state.agent.Parameters = &params

	// Latest schedule wins: replace one the pinger has not taken yet.
	schedule := h.pingerScheduleFor(stored)
	select {
	case <-state.schedules:
	default:
	}
	state.schedules <- schedule

	applied := 0
	if stored != nil {
		applied = *stored
	}

	h.logger.InfoContext(ctx, "agent idle window set",
		"agent", state.agent.UID, "requested_seconds", int(requested.Seconds()), "applied_seconds", applied)

	_ = wsjson.Write(ctx, conn, agentcrypto.ServerFrame{
		Type: agentcrypto.MsgTypeParameter, ID: frame.ID,
		ParameterName: agentcrypto.ParamMaxIdleSeconds, ParameterValue: &applied,
	})
}

// parameterErr answers a refused set-parameter frame.
func parameterErr(ctx context.Context, conn *websocket.Conn, frameID, code, title string) {
	_ = wsjson.Write(ctx, conn, agentcrypto.ServerFrame{
		Type: agentcrypto.MsgTypeError, ID: frameID, Code: code, Title: title,
	})
}
