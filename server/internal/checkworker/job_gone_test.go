package checkworker

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkworker/backend"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// jobGoneBackend rejects every submitted result as if the job had been deleted
// while it ran, and counts the submissions.
type jobGoneBackend struct {
	*claimFailBackend
	submits atomic.Int32
}

func (b *jobGoneBackend) SubmitResult(
	context.Context, *models.CheckJob, string, *backend.SubmitResultRequest,
) error {
	b.submits.Add(1)

	return fmt.Errorf("submit: %w", backend.ErrJobGone)
}

// TestRunnerLoopDropsResultOfGoneJobQuietly: when the backend reports the job
// no longer exists, the runner logs at debug (not error) and keeps serving
// the next jobs.
func TestRunnerLoopDropsResultOfGoneJobQuietly(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	fake := &jobGoneBackend{claimFailBackend: newClaimFailBackend(nil)}
	worker := newCheckWorker(&config.Config{}, fake)
	worker.setWorker(models.NewWorker("w", "W"))

	logs := &bytes.Buffer{}
	worker.logger = slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	worker.jobsChan = make(chan *models.CheckJob)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})

	worker.wg.Add(1)

	go func() {
		defer close(done)
		worker.runnerLoop(ctx, 0)
	}()

	// A job without a type is turned into an error result and submitted.
	for range 2 {
		select {
		case worker.jobsChan <- &models.CheckJob{CheckUID: "chk-gone"}:
		case <-time.After(2 * time.Second):
			t.Fatal("runner did not accept the job: the loop did not keep going")
		}
	}

	r.Eventually(func() bool { return fake.submits.Load() == 2 }, 2*time.Second, 10*time.Millisecond)

	cancel()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("runner did not stop")
	}

	r.Contains(logs.String(), "Result dropped: job no longer exists")
	r.Zero(countLevel(logs.String(), "ERROR"))
}
