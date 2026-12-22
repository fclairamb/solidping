package ctxerr_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/utils/ctxerr"
)

var errDatabase = errors.New("database unavailable")

func TestCallerCanceled(t *testing.T) {
	t.Parallel()

	canceled, cancel := context.WithCancel(t.Context())
	cancel()

	expired, cancelExpired := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	t.Cleanup(cancelExpired)

	tests := []struct {
		name string
		ctx  context.Context //nolint:containedctx // table input
		err  error
		want bool
	}{
		{"canceled", canceled, fmt.Errorf("query: %w", context.Canceled), true},
		{"canceled, transaction rolled back", canceled, sql.ErrTxDone, true},
		{"canceled, but another failure", canceled, errDatabase, false},
		{"live context, canceled elsewhere", t.Context(), context.Canceled, false},
		{"live context, transaction done", t.Context(), sql.ErrTxDone, false},
		{"deadline", expired, context.DeadlineExceeded, false},
		{"no context", nil, context.Canceled, false},
		{"no error", canceled, nil, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			require.Equal(t, tt.want, ctxerr.CallerCanceled(tt.ctx, tt.err))
		})
	}
}
