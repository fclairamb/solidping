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
	if agent.MaxIdleSeconds != nil {
		stored = *agent.MaxIdleSeconds
	}

	return map[string]int{agentcrypto.ParamMaxIdleSeconds: stored}
}

// pingerScheduleFor is the pinger schedule of an agent with this stored idle
// window (nil: the legacy cadence).
func (h *Handler) pingerScheduleFor(maxIdleSeconds *int) pingerSchedule {
	return pingerSchedule{interval: h.pingInterval}.withMaxIdle(h.pingerWindow(maxIdleSeconds))
}

// syncWorkerMaxIdle copies the agent's stored idle window onto its worker row
// when it has one, so the row's liveness follows it from the first heartbeat.
func (h *Handler) syncWorkerMaxIdle(ctx context.Context, agent *models.Agent, workerUID string) {
	if agent.MaxIdleSeconds == nil {
		return
	}

	if err := h.dbService.SetAgentMaxIdle(ctx, agent.UID, workerUID, agent.MaxIdleSeconds); err != nil {
		h.logger.WarnContext(ctx, "failed to copy the idle window to the worker row",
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

	if err := h.dbService.SetAgentMaxIdle(ctx, state.agent.UID, state.workerUID, stored); err != nil {
		h.logger.ErrorContext(ctx, "failed to store the agent idle window", "agent", state.agent.UID, "error", err)
		parameterErr(ctx, conn, frame.ID, "INTERNAL_ERROR", "could not store the parameter")

		return
	}

	state.agent.MaxIdleSeconds = stored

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
