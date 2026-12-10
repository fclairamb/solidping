package agents

import (
	"strconv"
	"strings"
	"time"
)

// HeaderMaxIdle carries the agent-declared idle window on the dial request.
//
// An agent that wants as little traffic as possible on its connection (a
// phone on a metered or battery-bound link) sends HeaderMaxIdle when it dials:
// the longest silence it is willing to see on the WebSocket. The server clamps
// it to [MinMaxIdle, MaxMaxIdle] and echoes the value it applies in the
// identity hello (ServerFrame.MaxIdleSeconds). From then on both sides only
// probe a silent link:
//
//   - the server pings only when it has heard nothing from the agent for the
//     window (any frame, ping or pong counts), instead of every 25 s;
//   - the agent's periodic claim, which it sends just inside the window, is
//     what keeps the link observed, so an idle agent exchanges one claim and
//     its answer per window and nothing else;
//   - the agent pings only when it has heard nothing from the server for one
//     and a half windows (the server is expected to have probed by then), to
//     detect a half-open link;
//   - the agent's worker-task poll (signed HTTP) sleeps the window too.
//
// An agent that does not send the header, or a server that does not echo the
// value, keeps the legacy cadence: pings every 25 s from both sides, a claim
// every minute, a task poll every 15 s.
const HeaderMaxIdle = "X-Sp-Agent-Max-Idle"

const (
	// MinMaxIdle is the shortest window the server applies: the legacy
	// keepalive cadence. A shorter request is raised to it.
	MinMaxIdle = 25 * time.Second
	// MaxMaxIdle is the longest window the server applies. It stays under the
	// 5-minute liveness window (regions.WorkerLivenessWindow, the private
	// location monitor): the agent's claim, sent inside the window, is what
	// refreshes its worker heartbeat and last_seen_at, so a longer silence
	// would make a healthy agent look offline.
	MaxMaxIdle = 4 * time.Minute
)

// ParseMaxIdle reads a HeaderMaxIdle value: a whole number of seconds. It
// returns 0 (no request: legacy cadence) for an empty, malformed or
// non-positive value.
func ParseMaxIdle(value string) time.Duration {
	seconds, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil || seconds <= 0 {
		return 0
	}

	return time.Duration(seconds) * time.Second
}

// FormatMaxIdle renders d as a HeaderMaxIdle value (whole seconds, at least
// 1), or "" when d is not positive.
func FormatMaxIdle(d time.Duration) string {
	if d <= 0 {
		return ""
	}

	return strconv.Itoa(max(int(d/time.Second), 1))
}

// ClampMaxIdle bounds a requested window to [lo, hi]. 0 (no request) stays 0.
func ClampMaxIdle(d, lo, hi time.Duration) time.Duration {
	if d <= 0 {
		return 0
	}

	return min(max(d, lo), hi)
}
