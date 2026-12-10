package agentws_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/stretchr/testify/require"

	agentcrypto "github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/checkworker/backend"
)

// TestIdentityHelloEchoesTheClampedIdleWindow: the identity hello carries the
// idle window the server applies, which is the agent's request clamped to
// [MinMaxIdle, MaxMaxIdle]. An agent that asks for none (or for nonsense) gets
// no window, so it keeps the legacy cadence.
func TestIdentityHelloEchoesTheClampedIdleWindow(t *testing.T) {
	t.Parallel()

	e := newEnv(t)

	conn, keys, enrolled := e.enroll(e.mintToken(), "dc1-agent")
	_ = conn.Close(websocket.StatusNormalClosure, "bye")

	for i, tc := range []struct {
		header string
		want   int
	}{
		{header: "", want: 0},
		{header: "junk", want: 0},
		{header: "-5", want: 0},
		{header: "90", want: 90},
		{header: "5", want: int(agentcrypto.MinMaxIdle / time.Second)},
		{header: "86400", want: int(agentcrypto.MaxMaxIdle / time.Second)},
	} {
		r := require.New(t)

		timestamp := time.Now().UTC().Format(time.RFC3339)
		nonce := "nonce-" + string(rune('a'+i))

		signature, err := keys.Sign(http.MethodGet, "/api/v1/agent/ws", timestamp, nonce)
		r.NoError(err)

		headers := http.Header{}
		headers.Set("X-Sp-Agent-Uid", enrolled.AgentUID)
		headers.Set("X-Sp-Timestamp", timestamp)
		headers.Set("X-Sp-Nonce", nonce)
		headers.Set("X-Sp-Signature", signature)

		if tc.header != "" {
			headers.Set(agentcrypto.HeaderMaxIdle, tc.header)
		}

		agentConn, _, err := e.dial(headers)
		r.NoError(err)

		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)

		var hello agentcrypto.ServerFrame
		r.NoError(wsjson.Read(ctx, agentConn, &hello))
		cancel()

		r.Equal(agentcrypto.MsgTypeHello, hello.Type)
		r.Equal(tc.want, hello.MaxIdleSeconds, "header %q", tc.header)

		_ = agentConn.Close(websocket.StatusNormalClosure, "bye")
	}
}

// TestWSBackendNegotiatesTheIdleWindow: an agent built WithMaxIdle asks for it
// on enrollment, learns the window the server applied, and stretches its
// fallback claim and its task poll to it. Without the option (positive
// control of the legacy path) nothing changes.
func TestWSBackendNegotiatesTheIdleWindow(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name         string
		opts         []backend.Option
		wantWindow   time.Duration
		wantFallback time.Duration
	}{
		{name: "legacy"},
		{
			name: "window", opts: []backend.Option{backend.WithMaxIdle(4 * time.Minute)},
			wantWindow: 4 * time.Minute, wantFallback: 4*time.Minute - 24*time.Second,
		},
		{
			name: "short window keeps the minute claim", opts: []backend.Option{backend.WithMaxIdle(30 * time.Second)},
			wantWindow: 30 * time.Second, wantFallback: time.Minute,
		},
		{
			name: "clamped", opts: []backend.Option{backend.WithMaxIdle(time.Hour)},
			wantWindow: agentcrypto.MaxMaxIdle, wantFallback: agentcrypto.MaxMaxIdle - agentcrypto.MaxMaxIdle/10,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)
			e := newEnv(t)

			keys, err := agentcrypto.GenerateAgentKeys()
			r.NoError(err)

			wsBackend := backend.NewWSBackend(
				e.server.URL, e.mintToken(), "idle-agent", &backend.Identity{AgentKeys: *keys},
				func(*backend.Identity) {}, tc.opts...,
			)

			_, err = wsBackend.Register(t.Context(), nil)
			r.NoError(err)

			r.Equal(tc.wantWindow, wsBackend.IdleWindow())
			r.Equal(tc.wantFallback, wsBackend.FallbackPollInterval())
			r.Equal(tc.wantWindow, wsBackend.TaskClient().IdleDelay())
		})
	}
}
