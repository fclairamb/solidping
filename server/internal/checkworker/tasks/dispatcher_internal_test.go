package tasks

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// An empty claim clears the pending work only when no signal arrived since it
// started (the generation check).
func TestDispatcherSettleKeepsLaterSignal(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	work := newDispatcher()

	work.signal()
	gen := work.generation()

	work.signal() // arrives during the claim started at gen
	work.settle(gen)

	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()

	r.True(work.wait(ctx), "the later signal is still pending")

	work.settle(work.generation())

	short, cancelShort := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancelShort()

	r.False(work.wait(short), "nothing pending once settled at the current generation")
}
