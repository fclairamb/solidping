package results

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/fclairamb/solidping/server/internal/audit"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// History reset event payload keys (issue #1211).
const (
	resetPayloadCheckUID         = "check_uid"
	resetPayloadCheckSlug        = "check_slug"
	resetPayloadCheckName        = "check_name"
	resetPayloadBefore           = "before"
	resetPayloadEffectiveBefore  = "effective_before"
	resetPayloadDeletedResults   = "deleted_results"
	resetPayloadDeletedIncidents = "deleted_incidents"
)

// ResetHistoryResponse is the answer of DELETE /checks/:checkUid/results.
type ResetHistoryResponse struct {
	CheckUID string `json:"checkUid"`
	// Before is the requested date.
	Before time.Time `json:"before"`
	// EffectiveBefore is the date the history was actually reset before: the
	// end of the aggregated bucket Before falls in, else Before.
	EffectiveBefore time.Time `json:"effectiveBefore"`
	// DeletedResults counts the result rows deleted, raw and aggregated.
	DeletedResults int64 `json:"deletedResults"`
	// DeletedIncidents counts the resolved incidents deleted.
	DeletedIncidents int `json:"deletedIncidents"`
	// DeletedPublications counts the status page publications withdrawn.
	DeletedPublications int `json:"deletedPublications"`
	// DryRun is true when nothing was deleted: the counts are what a real
	// reset would delete now.
	DryRun bool `json:"dryRun"`
}

// ResetHistory deletes the history of a check before `before` (issue #1211):
// its results, raw and aggregated, the archive files of the deleted hours and
// days, and its incidents resolved before the effective date with their status
// page publications. The current status of the check is not touched. A date in
// the future means now. dryRun only computes the outcome.
func (s *Service) ResetHistory(
	ctx context.Context, orgSlug, checkIdent string, before time.Time, dryRun bool,
) (*ResetHistoryResponse, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return nil, ErrOrganizationNotFound
	}

	check, err := s.db.GetCheckByUidOrSlug(ctx, org.UID, checkIdent)
	if err != nil || check == nil {
		return nil, ErrCheckNotFound
	}

	before = before.UTC()
	if now := time.Now().UTC(); before.After(now) {
		before = now
	}

	outcome, err := s.db.ResetCheckHistory(ctx, org.UID, check.UID, before, dryRun)
	if err != nil {
		return nil, fmt.Errorf("reset check history: %w", err)
	}

	resp := &ResetHistoryResponse{
		CheckUID:            check.UID,
		Before:              before,
		EffectiveBefore:     outcome.EffectiveBefore,
		DeletedResults:      outcome.DeletedResults,
		DeletedIncidents:    outcome.DeletedIncidents,
		DeletedPublications: outcome.DeletedPublications,
		DryRun:              dryRun,
	}

	if dryRun {
		return resp, nil
	}

	// The rows are gone: a file left behind is only storage, and the reset
	// already happened, so a storage error is logged, not returned.
	if s.archive != nil && len(outcome.Buckets) > 0 {
		if delErr := s.archive.DeleteBuckets(ctx, org.UID, check.UID, outcome.Buckets); delErr != nil {
			slog.WarnContext(ctx, "Failed to delete the archive files of a history reset",
				"error", delErr, "orgUid", org.UID, "checkUid", check.UID)
		}
	}

	s.recordHistoryReset(ctx, org.UID, check, resp)

	return resp, nil
}

// recordHistoryReset writes the check.history_reset audit event, with the
// acting user taken from the context.
func (s *Service) recordHistoryReset(
	ctx context.Context, orgUID string, check *models.Check, resp *ResetHistoryResponse,
) {
	name := ""

	switch {
	case check.Name != nil && *check.Name != "":
		name = *check.Name
	case check.Slug != nil:
		name = *check.Slug
	}

	event := audit.NewEvent(ctx, orgUID, models.EventTypeCheckHistoryReset,
		audit.Target{Type: "check", UID: check.UID, Name: name},
		models.JSONMap{
			resetPayloadCheckUID:         check.UID,
			resetPayloadCheckSlug:        check.Slug,
			resetPayloadCheckName:        check.Name,
			resetPayloadBefore:           resp.Before.Format(time.RFC3339),
			resetPayloadEffectiveBefore:  resp.EffectiveBefore.Format(time.RFC3339),
			resetPayloadDeletedResults:   resp.DeletedResults,
			resetPayloadDeletedIncidents: resp.DeletedIncidents,
		})
	event.CheckUID = &check.UID

	if err := s.db.CreateEvent(ctx, event); err != nil {
		slog.ErrorContext(ctx, "Failed to record the check.history_reset event",
			"error", err, "orgUid", orgUID, "checkUid", check.UID)
	}
}
