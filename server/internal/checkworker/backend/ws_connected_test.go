package backend_test

import (
	"sync/atomic"
	"testing"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkworker/backend"
)

// TestWSBackendConnected: Connected follows the link, which is what agent
// mode's health listener reports to the container healthcheck (issue #995).
func TestWSBackendConnected(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	fake := newFakeAgentServer(t, "@acme/dc1")
	fake.handle(func(_ int, conn *websocket.Conn) { fake.serveReads(conn) })

	wsBackend := newWSBackend(t, fake)
	r.False(wsBackend.Connected(), "not connected before Register")

	_, err := wsBackend.Register(t.Context(), nil)
	r.NoError(err)
	r.True(wsBackend.Connected(), "connected once registered")

	wsBackend.Close()
	r.False(wsBackend.Connected(), "not connected after Close")
}

// TestWSBackendOnConnected: the callback runs once the agent reached its
// server, which is when a downloaded binary resets its crash counter (spec
// 2026-12-01-05).
func TestWSBackendOnConnected(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	fake := newFakeAgentServer(t, "@acme/dc1")
	fake.handle(func(_ int, conn *websocket.Conn) { fake.serveReads(conn) })

	var connected atomic.Int32

	wsBackend := newWSBackend(t, fake, backend.WithOnConnected(func() { connected.Add(1) }))
	r.Zero(connected.Load())

	_, err := wsBackend.Register(t.Context(), nil)
	r.NoError(err)
	r.Equal(int32(1), connected.Load())

	wsBackend.Close()
}
