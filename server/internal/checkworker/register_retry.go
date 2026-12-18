package checkworker

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/fclairamb/solidping/server/internal/checkworker/backend"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// retryRegister calls workerBackend.Register until it succeeds or ctx is done. Worker
// registration must never kill a Run loop (issue #1582): a DB blip at boot
// or a slug collision used to exit the check worker / passive evaluator
// permanently and leave the region offline until a restart. Retry forever
// with capped backoff — a deterministic failure stays visible as a WARN
// every maxDelay interval, which beats a silently dead goroutine.
func retryRegister(
	ctx context.Context,
	workerBackend backend.WorkerBackend,
	worker *models.Worker,
	logger *slog.Logger,
	initial, maxDelay time.Duration,
) (*models.Worker, error) {
	delay := initial
	for attempt := 1; ; attempt++ {
		registered, err := workerBackend.Register(ctx, worker)
		if err == nil {
			if attempt > 1 {
				logger.InfoContext(ctx, "Worker registered after retries",
					"worker_slug", worker.Slug, "attempts", attempt)
			}
			return registered, nil
		}

		if ctx.Err() != nil {
			return nil, fmt.Errorf("worker registration abandoned: %w", err)
		}

		logger.WarnContext(ctx, "Worker registration failed, retrying",
			"worker_slug", worker.Slug, "attempt", attempt, "retry_in", delay, "error", err)

		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("worker registration abandoned: %w", err)
		case <-time.After(delay):
		}

		if delay *= 2; delay > maxDelay {
			delay = maxDelay
		}
	}
}
