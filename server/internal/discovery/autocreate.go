package discovery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// Automatic creation of the checks a listing suggests, and what becomes of
// them when their thing is removed (spec 2026-12-22-01).

// ItemLabelKey is the label of a promoted check naming the row it comes from.
// Creating the check and marking the row are two writes: a check that already
// carries the label is adopted instead of creating a second one.
const ItemLabelKey = "discovery-item"

// Keys of the applied column of a row created automatically.
const (
	// appliedEnabledKey holds whether discovery last left the check enabled.
	// Its presence is what marks a row as created automatically.
	appliedEnabledKey = "enabled"
	// appliedEnabledByHandKey is set once a person enabled or paused the
	// check: discovery then leaves it alone for good.
	appliedEnabledByHandKey = "enabledByHand"
)

// Reasons of the versions discovery writes when a thing goes and comes back.
const (
	reasonRemoved = "discovery: container removed"
	reasonBack    = "discovery: container listed again"
)

// AutoCreatable returns the rows of a source and region the mode creates a
// check for, after a complete listing started at since: new, seen by that
// listing, running, and asked for by the mode. A thing that did not ask for its
// checks must also have been listed before, so that a one-off container creates
// nothing (A5). It reads the stored rows, so a listing identical to the last
// one is covered.
func AutoCreatable(
	ctx context.Context, idb bun.IDB, sourceUID, region, mode string, since time.Time,
) ([]*models.DiscoveredCheck, error) {
	var rows []*models.DiscoveredCheck

	if err := idb.NewSelect().Model(&rows).
		Where("source_check_uid = ?", sourceUID).
		Where("region = ?", region).
		Where("deleted_at IS NULL").
		Where("promoted_to_check_uid IS NULL").
		Where("dismissed_at IS NULL").
		Where("missing_since IS NULL").
		Where("last_seen_at >= ?", since.UTC()).
		Order("group_key ASC", "item_key ASC").
		Scan(ctx); err != nil {
		return nil, fmt.Errorf("load the rows to create checks for: %w", err)
	}

	out := make([]*models.DiscoveredCheck, 0, len(rows))

	for _, row := range rows {
		if presenceOf(metadataString(row.Metadata, metadataKeyState)) == PresenceStopped {
			continue
		}

		switch metadataString(row.Metadata, metadataKeyAutoCreate) {
		case checkerdef.AutoCreateLabeled:
			out = append(out, row)
		case checkerdef.AutoCreateAll:
			if mode == checkerdef.AutoCreateAll && row.CreatedAt.Before(since) {
				out = append(out, row)
			}
		}
	}

	return out, nil
}

// AutoConfig returns the config values merged over the config of a row when its
// check is created automatically.
func AutoConfig(row *models.DiscoveredCheck) map[string]any {
	config, _ := configMap(row.Metadata)[metadataKeyAutoConfig].(map[string]any)

	return config
}

// RowPeriod returns the period a row asks for its check, "" for none.
func RowPeriod(row *models.DiscoveredCheck) string {
	return metadataString(row.Metadata, metadataKeyPeriod)
}

// MarkAutomatic marks the applied values of a row as those of a check created
// automatically, and enabled.
func MarkAutomatic(applied map[string]any) map[string]any {
	if applied == nil {
		applied = map[string]any{}
	}

	applied[appliedEnabledKey] = true

	return applied
}

// CreatedAutomatically reports whether the check of a promoted row was created
// automatically.
func CreatedAutomatically(row *models.DiscoveredCheck) bool {
	_, ok := row.Applied[appliedEnabledKey].(bool)

	return ok && row.PromotedToCheckUID != nil
}

// StoreCreationError keeps on a row why its check could not be created.
func StoreCreationError(ctx context.Context, idb bun.IDB, row *models.DiscoveredCheck, cause error) error {
	if row.ReconcileError != nil && *row.ReconcileError == clipError(cause.Error()) {
		return nil
	}

	return storeReconcileError(ctx, idb, row.UID, cause.Error())
}

// CreationReason is the reason of the first version of a check created
// automatically.
func CreationReason(source *models.Check) string {
	return "discovery: created from " + sourceName(source)
}

// FollowPresence pauses the checks created automatically whose thing is gone,
// and resumes them when it is listed again, after a listing started at since.
// canPause is false for a listing that cannot tell a removed thing from a
// stopped one, or that is not complete. A check a person enabled or paused is
// left alone for good. A failure on one check is kept on its row.
func (s *Sink) FollowPresence(
	ctx context.Context, idb bun.IDB, source *models.Check, region string, since time.Time, canPause bool,
) error {
	if s.Updater == nil {
		return nil
	}

	var rows []*models.DiscoveredCheck

	if err := idb.NewSelect().Model(&rows).
		Where("source_check_uid = ?", source.UID).
		Where("region = ?", region).
		Where("deleted_at IS NULL").
		Where("dismissed_at IS NULL").
		Where("promoted_to_check_uid IS NOT NULL").
		Where("applied IS NOT NULL").
		Scan(ctx); err != nil {
		return fmt.Errorf("load the checks created automatically: %w", err)
	}

	followed := make([]*models.DiscoveredCheck, 0, len(rows))
	uids := make([]string, 0, len(rows))

	for _, row := range rows {
		if byHand, _ := row.Applied[appliedEnabledByHandKey].(bool); !byHand && CreatedAutomatically(row) {
			followed = append(followed, row)
			uids = append(uids, *row.PromotedToCheckUID)
		}
	}

	if len(followed) == 0 {
		return nil
	}

	var checks []*models.Check
	if err := idb.NewSelect().Model(&checks).
		Where("uid IN (?)", bun.List(uids)).
		Where("organization_uid = ?", source.OrganizationUID).
		Where("deleted_at IS NULL").
		Scan(ctx); err != nil {
		return fmt.Errorf("load the checks to pause or resume: %w", err)
	}

	byUID := make(map[string]*models.Check, len(checks))
	for _, check := range checks {
		byUID[check.UID] = check
	}

	for _, row := range followed {
		check, ok := byUID[*row.PromotedToCheckUID]
		if !ok {
			continue
		}

		if err := s.followOne(ctx, idb, check, row, since, canPause); err != nil {
			slog.WarnContext(ctx, "Failed to follow a check created automatically", "check_uid", check.UID,
				"error", err)
		}
	}

	return nil
}

// followOne applies the three-way rule to the enabled state of one check.
func (s *Sink) followOne(
	ctx context.Context, idb bun.IDB, check *models.Check, row *models.DiscoveredCheck, since time.Time, canPause bool,
) error {
	applied, _ := row.Applied[appliedEnabledKey].(bool)

	if check.Enabled != applied {
		row.Applied[appliedEnabledByHandKey] = true

		return storeAppliedOnly(ctx, idb, row.UID, row.Applied)
	}

	present := row.GoneAt == nil && row.LastSeenAt != nil && !row.LastSeenAt.Before(since)

	var (
		want   bool
		reason string
	)

	switch {
	case row.GoneAt != nil && canPause && applied:
		want, reason = false, reasonRemoved
	case present && !applied:
		want, reason = true, reasonBack
	default:
		return nil
	}

	err := s.Updater.UpdateFromDiscovery(ctx, check, &CheckUpdate{Enabled: &want, Reason: reason})
	if err != nil {
		if errors.Is(err, ErrManagedCheck) {
			err = errManagedReconcile
		}

		return StoreCreationError(ctx, idb, row, err)
	}

	row.Applied[appliedEnabledKey] = want

	return storeApplied(ctx, idb, row.UID, row.Applied)
}

// errManagedReconcile is ReconcileErrorManaged as an error.
var errManagedReconcile = errors.New(ReconcileErrorManaged)

// storeAppliedOnly stores the applied values and leaves the reconcile error.
func storeAppliedOnly(ctx context.Context, idb bun.IDB, rowUID string, applied map[string]any) error {
	raw, err := json.Marshal(applied)
	if err != nil {
		return fmt.Errorf("encode applied values: %w", err)
	}

	if _, err := idb.NewUpdate().TableExpr("discovered_checks").
		Set("applied = ?", string(raw)).
		Set("updated_at = ?", time.Now().UTC()).
		Where("uid = ?", rowUID).
		Exec(ctx); err != nil {
		return fmt.Errorf("store applied values: %w", err)
	}

	return nil
}
