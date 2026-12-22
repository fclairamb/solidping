package backend

import (
	"testing"
	"time"

	"github.com/coder/websocket"
)

// TestPingLoopEndsWhenItsConnectionWasReplaced: with an idle window, the ping
// loop of a replaced connection ends at its next wake even though the new
// connection keeps hearing from the server.
func TestPingLoopEndsWhenItsConnectionWasReplaced(t *testing.T) {
	t.Parallel()

	backend := NewWSBackend("http://127.0.0.1:0", "", "agent", &Identity{}, nil)
	backend.idleWindow = 200 * time.Millisecond
	backend.conn = &websocket.Conn{} // the replacement

	stop := make(chan struct{})
	defer close(stop)

	go func() {
		for {
			select {
			case <-stop:
				return
			default:
				backend.noteInbound()
				time.Sleep(5 * time.Millisecond)
			}
		}
	}()

	done := make(chan struct{})

	go func() {
		defer close(done)

		backend.pingLoop(t.Context(), &websocket.Conn{})
	}()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the ping loop of a replaced connection never ended")
	}
}
