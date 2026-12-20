package backend

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/fclairamb/solidping/server/internal/agents"
)

// storedIdleWindow is the idle window the identity hello says the server
// stores for this agent (0: none, also from an older server).
func storedIdleWindow(hello *agents.ServerFrame) time.Duration {
	return time.Duration(hello.Parameters[agents.ParamMaxIdleSeconds]) * time.Second
}

// syncIdleWindow sets the configured idle window (WithMaxIdle) when the server
// stores another one. It never sends set-parameter to a server whose hello
// does not list the parameter: an older server closes the connection on a
// frame type it does not know.
func (b *WSBackend) syncIdleWindow(ctx context.Context, hello *agents.ServerFrame) {
	stored, supported := hello.Parameters[agents.ParamMaxIdleSeconds]
	if !supported {
		if b.maxIdle > 0 {
			b.logger.InfoContext(ctx, "server takes no idle window (older server): legacy keepalive cadence",
				"requested", b.maxIdle)
		}

		return
	}

	wanted := int(b.maxIdle / time.Second)
	if b.maxIdle > 0 {
		wanted = max(wanted, 1)
	}

	if wanted == stored {
		if wanted > 0 {
			b.logger.InfoContext(ctx, "idle window applied", "window", b.IdleWindow())
		}

		return
	}

	applied, err := b.SetMaxIdle(ctx, wanted)
	if err != nil {
		b.logger.WarnContext(ctx, "could not set the idle window", "requested", b.maxIdle, "error", err)

		return
	}

	b.logger.InfoContext(ctx, "idle window applied", "requested", b.maxIdle, "window", applied)
}

// SetMaxIdle sets the idle window of the connection (and of the next ones:
// the server stores it) to seconds, 0 for none, and returns the window the
// server applied. It can be called at any time on a live connection.
func (b *WSBackend) SetMaxIdle(ctx context.Context, seconds int) (time.Duration, error) {
	resp, err := b.request(ctx, &agents.ClientFrame{
		Type:  agents.MsgTypeSetParameter,
		Name:  agents.ParamMaxIdleSeconds,
		Value: json.RawMessage(strconv.Itoa(seconds)),
	})
	if err != nil {
		return 0, err
	}

	if resp.Type != agents.MsgTypeParameter || resp.ParameterValue == nil {
		return 0, fmt.Errorf("%w: set-parameter answered with %q", ErrServerError, resp.Type)
	}

	applied := time.Duration(*resp.ParameterValue) * time.Second

	b.mu.Lock()
	b.idleWindow = applied
	b.mu.Unlock()

	select {
	case b.idleChanged <- struct{}{}:
	default:
	}

	return applied, nil
}
