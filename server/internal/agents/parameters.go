package agents

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// Connection parameters (spec 2026-12-10-02).
//
// An agent tunes its connection with a set-parameter frame, at any point of
// the connection and as often as it likes:
//
//	{"type":"set-parameter","id":"7","name":"maxIdleSeconds","value":180}
//
// The server validates the value, stores it on the agent row (it outlives the
// connection: the next one starts with it, and the dashboard shows it), applies
// it at once, and answers with the value it applied:
//
//	{"type":"parameter","id":"7","name":"maxIdleSeconds","value":180}
//
// An unknown name or an invalid value gets an error frame (UnknownParameterCode,
// InvalidParameterCode), never a close. The identity hello lists the parameters
// the server accepts with their stored values (ServerFrame.Parameters): an agent
// sends set-parameter only to a server that lists the name, because an older
// server closes the connection on any frame type it does not know.
const (
	// MsgTypeSetParameter sets one connection parameter (client -> server).
	MsgTypeSetParameter = "set-parameter"
	// MsgTypeParameter answers a set-parameter frame with the value applied.
	MsgTypeParameter = "parameter"
)

// Error codes of a refused set-parameter frame.
const (
	UnknownParameterCode = "UNKNOWN_PARAMETER"
	InvalidParameterCode = "INVALID_PARAMETER"
)

// ParamMaxIdleSeconds is the longest silence, in whole seconds, the agent
// wants on its WebSocket. 0 goes back to the legacy cadence.
//
// With a window set, both sides only probe a silent link:
//
//   - the server pings only when it has heard nothing from the agent for the
//     window (any frame, ping or pong counts), instead of every 25 s;
//   - the agent's periodic claim, sent just inside the window, is what keeps
//     the link observed, so an idle agent exchanges one claim and its answer
//     per window and nothing else;
//   - the agent pings only when it has heard nothing from the server for one
//     and a half windows, to detect a half-open link;
//   - the agent's worker-task poll (signed HTTP) sleeps the window too;
//   - the agent counts as offline after max(5 minutes, 5 × the window)
//     without news (regions.LivenessWindow), instead of 5 minutes.
//
// The server clamps a value to [MinMaxIdle, MaxMaxIdle].
const ParamMaxIdleSeconds = "maxIdleSeconds"

const (
	// MinMaxIdle is the shortest window the server applies: the legacy
	// keepalive cadence. A shorter request is raised to it.
	MinMaxIdle = 25 * time.Second
	// MaxMaxIdle is the longest window the server applies. An agent with it
	// counts as offline after 2.5 hours of silence.
	MaxMaxIdle = 30 * time.Minute
)

// ErrInvalidParameterValue reports a set-parameter value of the wrong type.
var ErrInvalidParameterValue = errors.New("invalid parameter value")

// ParseMaxIdleValue reads the value of a maxIdleSeconds set-parameter frame: a
// whole number of seconds, 0 or more. 0 means no window.
func ParseMaxIdleValue(raw json.RawMessage) (time.Duration, error) {
	var seconds int
	if err := json.Unmarshal(raw, &seconds); err != nil || seconds < 0 {
		return 0, fmt.Errorf("%w: %s must be a whole number of seconds, 0 or more", ErrInvalidParameterValue,
			ParamMaxIdleSeconds)
	}

	return time.Duration(seconds) * time.Second, nil
}

// ClampMaxIdle bounds a requested window to [lo, hi]. 0 (no window) stays 0.
func ClampMaxIdle(d, lo, hi time.Duration) time.Duration {
	if d <= 0 {
		return 0
	}

	return min(max(d, lo), hi)
}

// MaxIdleSecondsOf is the stored form of a window: nil for none.
func MaxIdleSecondsOf(d time.Duration) *int {
	if d <= 0 {
		return nil
	}

	seconds := int(d / time.Second)

	return &seconds
}

// MaxIdleOf is the window of a stored value (nil or 0: none).
func MaxIdleOf(seconds *int) time.Duration {
	if seconds == nil || *seconds <= 0 {
		return 0
	}

	return time.Duration(*seconds) * time.Second
}
