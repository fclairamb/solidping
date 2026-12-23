package backend

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/checkworker/checkjobsvc"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/version"
)

// describe sends the describe frame on a new connection and returns the
// capability set it was made from. It sends nothing, and returns nil, to a
// server that does not know the frame, or when ctx does not carry the check
// types: the first claim then reports the set, as older agents do.
func (b *WSBackend) describe(
	ctx context.Context, conn *websocket.Conn, hello *agents.ServerFrame,
) ([]string, error) {
	if !hello.AcceptsDescription || len(checkjobsvc.BuiltinTypesFromContext(ctx)) == 0 {
		return nil, nil
	}

	caps := b.claimCapabilities(ctx)

	if err := b.writeDescription(ctx, conn, caps); err != nil {
		_ = conn.Close(websocket.StatusProtocolError, "describe write failed")

		return nil, err
	}

	return caps, nil
}

// redescribe sends another describe frame when caps, the set just computed,
// differs from what this connection received. False: the connection never got
// one, and the claim carries the set.
func (b *WSBackend) redescribe(ctx context.Context, caps []string) (bool, error) {
	b.mu.Lock()
	conn, describes := b.conn, b.describes
	b.mu.Unlock()

	if conn == nil || !describes {
		return false, nil
	}

	if err := b.writeDescription(ctx, conn, caps); err != nil {
		b.retire(ctx, conn, "write error", err)

		return false, err
	}

	b.mu.Lock()
	if b.conn == conn {
		b.capsReported = caps
	}
	b.mu.Unlock()

	return true, nil
}

func (b *WSBackend) writeDescription(ctx context.Context, conn *websocket.Conn, caps []string) error {
	frame := descriptionFrame(ctx, caps)
	frame.AutoUpgrade = b.autoUpgrade()
	b.addRuntimeInfo(frame)

	b.mu.Lock()
	frame.Pool = b.pool
	b.mu.Unlock()

	writeCtx, cancel := context.WithTimeout(ctx, b.requestTimeout)
	defer cancel()

	if err := wsjson.Write(writeCtx, conn, frame); err != nil {
		return fmt.Errorf("agent ws write: %w", err)
	}

	b.noteOutbound()

	return nil
}

// descriptionFrame splits a capability set in the check types (carried by ctx,
// with their real names) and the rest.
func descriptionFrame(ctx context.Context, caps []string) *agents.ClientFrame {
	pluginTypes := checkjobsvc.PluginTypesFromContext(ctx)
	capabilities := []string{models.CapabilityStoredCredentials}

	for _, name := range caps {
		if !strings.HasPrefix(name, models.CheckTypeCapabilityPrefix) && !slices.Contains(pluginTypes, name) {
			capabilities = append(capabilities, name)
		}
	}

	return &agents.ClientFrame{
		Type:         agents.MsgTypeDescribe,
		Software:     models.SoftwareSolidPing,
		Version:      version.Get().Version,
		CheckTypes:   slices.Concat(checkjobsvc.BuiltinTypesFromContext(ctx), pluginTypes),
		Capabilities: capabilities,
	}
}
