package checkworker

import (
	"context"
	"errors"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkworker/backend"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// flakyRegisterBackend fails the first failures attempts, then succeeds.
type flakyRegisterBackend struct {
	backend.WorkerBackend

	failures atomic.Int32
	attempts atomic.Int32
	err      error
}

func (b *flakyRegisterBackend) Register(
	_ context.Context, worker *models.Worker,
) (*models.Worker, error) {
	attempt := b.attempts.Add(1)
	if attempt <= b.failures.Load() {
		return nil, b.err
	}

	return worker, nil
}

var (
	errTestDuplicateKey  = errors.New("duplicate key value violates unique constraint")
	errTestDBUnavailable = errors.New("database unavailable")
)

func discardLogger() *slog.Logger {
	return slog.New(slog.DiscardHandler)
}

// TestRetryRegisterSucceedsAfterTransientFailures proves a worker whose
// registration failed at boot recovers without killing its Run loop
// (issue #1582).
func TestRetryRegisterSucceedsAfterTransientFailures(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	fake := &flakyRegisterBackend{err: errTestDuplicateKey}
	fake.failures.Store(2)

	worker := &models.Worker{UID: "test-uid", Slug: "test-slug"}
	registered, err := retryRegister(
		context.Background(), fake, worker, discardLogger(), time.Millisecond, 4*time.Millisecond,
	)

	r.NoError(err)
	r.Same(worker, registered)
	r.Equal(int32(3), fake.attempts.Load())
}

// TestRetryRegisterAbandonsOnCanceledContext proves retryRegister returns
// promptly with the wrapped registration error once ctx is canceled, instead
// of spinning forever.
func TestRetryRegisterAbandonsOnCanceledContext(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	fake := &flakyRegisterBackend{err: errTestDBUnavailable}
	fake.failures.Store(1 << 30)

	worker := &models.Worker{UID: "test-uid", Slug: "test-slug"}
	started := time.Now()
	go func() {
		// Let the first attempt fail and the helper enter its backoff.
		time.Sleep(20 * time.Millisecond)
		cancel()
	}()

	registered, err := retryRegister(
		ctx, fake, worker, discardLogger(), 10*time.Millisecond, 100*time.Millisecond,
	)

	r.Nil(registered)
	require.Error(t, err)
	r.Contains(err.Error(), "worker registration abandoned")
	r.Contains(err.Error(), "database unavailable")
	r.Less(time.Since(started), time.Second)
	r.LessOrEqual(fake.attempts.Load(), int32(5))
}
