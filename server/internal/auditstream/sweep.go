package auditstream

import (
	"context"
	"fmt"
	"time"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/prommetrics"
)

// sweepLimit bounds how many due streams one sweep looks at.
const sweepLimit = 500

// Sweep finds the streams that are due and have something to deliver, and
// enqueues one delivery per stream. An idle stream costs one query and no
// job row. It returns how many deliveries were enqueued.
func Sweep(
	ctx context.Context, database db.Service, cfg *config.Config, now time.Time,
	enqueue func(ctx context.Context, streamUID string) error,
) (int, error) {
	if failing, err := database.CountFailingAuditStreams(ctx); err == nil {
		prommetrics.AuditStreamFailing.Set(float64(failing))
	}

	streams, err := database.ListDueAuditStreams(ctx, now, sweepLimit)
	if err != nil {
		return 0, fmt.Errorf("list due audit streams: %w", err)
	}

	enqueued := 0

	for _, stream := range streams {
		if stream.IntegrationUID == nil {
			continue
		}

		// A stopping stream always runs: it delivers its last word, or
		// applies the stop once the last-word limit has passed.
		if stream.StopAfterAt == nil {
			integration, getErr := database.GetChannelIncludingDeleted(ctx, *stream.IntegrationUID)
			if getErr != nil || !Usable(integration, cfg) {
				continue // paused (or gone: the delivery job cleans up a deleted one)
			}

			if len(stream.FoldState) == 0 {
				filter := EventFilter(stream, 1)
				settled := now.Add(-base.SettleWindow)
				filter.SettledBefore = &settled

				pending, listErr := database.ListEvents(ctx, filter)
				if listErr != nil || len(pending) == 0 {
					continue
				}
			}
		}

		if err := enqueue(ctx, stream.UID); err != nil {
			return enqueued, fmt.Errorf("enqueue audit stream delivery: %w", err)
		}

		enqueued++
	}

	return enqueued, nil
}
