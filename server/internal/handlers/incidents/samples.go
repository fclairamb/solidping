package incidents

import (
	"context"
	"log/slog"
	"time"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/realtime"
)

// First-boot samples (spec 2026-12-16-21). A pending sample is a check the
// startup job seeded on a fresh install and that has not worked here yet. Its
// failures never open an incident: after models.SampleGracePeriod without a
// single success the server pauses it, with the reason. One success makes it
// an ordinary check (ok).

// Payload keys of the check.sample_unavailable event.
const (
	keySampleCheckType      = "check_type"
	keySampleFirstFailureAt = "first_failure_at"
	keySampleError          = "error"
)

// markSampleOK records a pending sample's first successful run. Best-effort:
// a failed write leaves the sample pending, and the next success retries it.
func (s *Service) markSampleOK(ctx context.Context, check *models.Check) {
	if !check.IsPendingSample() {
		return
	}

	changed, err := s.db.MarkSampleOK(ctx, check.UID)
	if err != nil {
		slog.WarnContext(ctx, "Failed to mark the sample as working",
			"checkUID", check.UID, "error", err)

		return
	}

	state := models.SampleStateOK
	check.SampleState = &state

	if changed {
		s.rt.PublishImmediate(ctx, check.OrganizationUID, check.UID, realtime.KindChecks)
	}
}

// handlePendingSampleFailure replaces the incident open for a pending sample:
// nothing happens inside the grace period, and the first failing result at
// or after its end pauses the sample.
func (s *Service) handlePendingSampleFailure(
	ctx context.Context, check *models.Check, result *models.Result,
) error {
	now := s.clock.Now()

	firstFailure := now
	if check.FirstFailureAt != nil {
		firstFailure = *check.FirstFailureAt
	}

	if now.Before(firstFailure.Add(models.SampleGracePeriod)) {
		return nil
	}

	paused, err := s.db.PauseUnavailableSample(ctx, check.UID, now)
	if err != nil {
		return err
	}

	if !paused {
		return nil
	}

	errText := sampleResultError(result)

	payload := models.JSONMap{
		keyCheckUID:             check.UID,
		keyCheckSlug:            derefSlug(check.Slug),
		keyCheckName:            derefSlug(check.Name),
		keySampleCheckType:      check.Type,
		keySampleFirstFailureAt: firstFailure.UTC().Format(time.RFC3339),
		keySampleError:          errText,
	}

	event := models.NewEvent(check.OrganizationUID, models.EventTypeCheckSampleUnavailable, models.ActorTypeSystem)
	event.CheckUID = &check.UID
	event.Payload = payload

	if err := s.db.CreateEvent(ctx, event); err != nil {
		slog.WarnContext(ctx, "Failed to record the paused sample",
			"checkUID", check.UID, "error", err)
	}

	state := models.SampleStateUnavailable
	check.SampleState = &state
	check.Enabled = false
	check.FirstFailureAt = nil
	check.FirstSuccessSinceFailureAt = nil

	s.rt.PublishImmediate(ctx, check.OrganizationUID, check.UID, realtime.KindChecks, realtime.KindEvents)

	slog.InfoContext(ctx, "Paused a sample check that never worked on this server",
		"checkSlug", derefSlug(check.Slug), "checkType", check.Type, "error", errText)

	return nil
}

// sampleResultError is the failing result's error text, cut to
// models.SampleErrorMaxLen characters.
func sampleResultError(result *models.Result) string {
	// A nil Output reads as no error: indexing a nil map is safe.
	text, _ := result.Output[checkerdef.OutputKeyError].(string)

	runes := []rune(text)
	if len(runes) > models.SampleErrorMaxLen {
		return string(runes[:models.SampleErrorMaxLen])
	}

	return text
}
