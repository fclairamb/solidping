package backend_test

import (
	"context"
	"errors"
	"testing"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/checkworker/backend"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// TestWSBackendSubmitResultJobGone: a result the server answers NOT_FOUND
// (its job was deleted while the agent ran it) surfaces as ErrJobGone, so the
// worker drops it quietly; a CONFLICT answer (its lease was re-claimed after
// the result was stored) surfaces as ErrLeaseReclaimed; a FORBIDDEN answer
// stays a plain server error.
func TestWSBackendSubmitResultJobGone(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		code      string
		gone      bool
		reclaimed bool
	}{
		{code: "NOT_FOUND", gone: true},
		{code: "CONFLICT", reclaimed: true},
		{code: "FORBIDDEN"},
	} {
		t.Run(tc.code, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)
			ctx := t.Context()

			token := "claim-1"
			sentToken := make(chan string, 1)

			fake := newFakeAgentServer(t, "@acme/dc1")
			fake.handle(func(_ int, conn *websocket.Conn) {
				for {
					var frame agents.ClientFrame
					if err := wsjson.Read(context.Background(), conn, &frame); err != nil {
						return
					}

					if frame.Type == agents.MsgTypeResult {
						sentToken <- frame.LeaseToken
						_ = wsjson.Write(context.Background(), conn, agents.ServerFrame{
							Type: agents.MsgTypeError, ID: frame.ID, Code: tc.code, Title: "rejected",
						})
					}
				}
			})

			wsBackend := newWSBackend(t, fake)

			worker, err := wsBackend.Register(ctx, nil)
			r.NoError(err)

			job := &models.CheckJob{UID: "00000000-0000-0000-0000-000000000001", LeaseToken: &token}
			err = wsBackend.SubmitResult(ctx, job, worker.UID, &backend.SubmitResultRequest{
				Status: int(models.ResultStatusUp),
			})

			r.ErrorIs(err, backend.ErrServerError)
			r.Equal(token, <-sentToken, "the result names the claim it belongs to")
			r.Equal(tc.gone, errors.Is(err, backend.ErrJobGone))
			r.Equal(tc.reclaimed, errors.Is(err, backend.ErrLeaseReclaimed))
		})
	}
}
