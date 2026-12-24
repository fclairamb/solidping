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
	"github.com/fclairamb/solidping/server/internal/checkworker/checkjobsvc"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// jobGoneBackend rejects every submitted result with err (by default as if
// the job had been deleted while it ran), and counts the submissions.
type jobGoneBackend struct {
	*claimFailBackend
	submits atomic.Int32
	err     error
}

func (b *jobGoneBackend) SubmitResult(
	context.Context, *models.CheckJob, string, *backend.SubmitResultRequest,
) error {
	b.submits.Add(1)

	if b.err != nil {
		return fmt.Errorf("submit: %w", b.err)
	}

	return fmt.Errorf("submit: %w", backend.ErrJobGone)
}

// TestRunnerLoopDropsResultOfGoneJobQuietly: when the backend reports the job
// no longer exists, the runner logs at debug (not error) and keeps serving
// the next jobs.
func TestRunnerLoopDropsResultOfGoneJobQuietly(t *testing.T) {
	t.Parallel()

	logs := runTwoRejectedJobs(t, nil)
	require.Contains(t, logs, "Result dropped: job no longer exists")
	require.Zero(t, countLevel(logs, "ERROR"))
}

// TestRunnerLoopLogsReclaimedLeaseAsInfo: a result the server stored after the
// job's lease was re-claimed (a phone held back by Android) is an INFO line,
// not an "Error executing job", and the runner keeps serving.
func TestRunnerLoopLogsReclaimedLeaseAsInfo(t *testing.T) {
	t.Parallel()

	logs := runTwoRejectedJobs(t, backend.ErrLeaseReclaimed)
	require.Contains(t, logs, "Result recorded late: the job was re-claimed meanwhile")
	require.Zero(t, countLevel(logs, "ERROR"))

	// In process, the lost lease was logged by the release: no second line.
	logs = runTwoRejectedJobs(t, checkjobsvc.ErrJobReclaimedBySelf)
	require.Zero(t, countLevel(logs, "ERROR"))
	require.Zero(t, countLevel(logs, "WARN"))

	// Positive control: any other submit error is still an ERROR.
	logs = runTwoRejectedJobs(t, backend.ErrServerError)
	require.Contains(t, logs, "Error executing job")
}

// runTwoRejectedJobs runs two jobs through a runner whose backend rejects
// every result with submitErr (nil: job gone), and returns the logs.
func runTwoRejectedJobs(t *testing.T, submitErr error) string {
	t.Helper()
	r := require.New(t)

	fake := &jobGoneBackend{claimFailBackend: newClaimFailBackend(nil), err: submitErr}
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

	return logs.String()
}
