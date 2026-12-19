package checks

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/discovery"
	"github.com/fclairamb/solidping/server/internal/listingtask"
)

// Errors of discovery from a check (spec 2026-12-19-02).
var (
	// ErrDiscoveryAdminOnly refuses a caller below the admin role who adds,
	// changes or removes the `discovery` key of a check. 403.
	ErrDiscoveryAdminOnly = errors.New("only an admin can change the discovery settings of a check")
	// ErrDiscoverySourceInUse refuses to delete a check another check was
	// promoted from with the relation "through". 409.
	ErrDiscoverySourceInUse = errors.New("a check promoted from this one runs through it")
)

// discoveryEditorKey carries whether the caller may change discovery settings.
type discoveryEditorKey struct{}

// WithDiscoveryEditor marks ctx with whether the caller holds the admin role
// in the organization, so the write paths can gate the `discovery` key. The
// REST handlers and MCP set it. A context without the mark is a system path
// (promotion, template sync, boot repair) and may change it.
func WithDiscoveryEditor(ctx context.Context, admin bool) context.Context {
	return context.WithValue(ctx, discoveryEditorKey{}, admin)
}

// CanEditDiscovery reports whether ctx may change the discovery settings of a
// check: allowed unless marked as a caller below admin.
func CanEditDiscovery(ctx context.Context) bool {
	admin, known := ctx.Value(discoveryEditorKey{}).(bool)

	return !known || admin
}

// validateDiscoveryGate refuses a caller below admin who adds, changes or
// removes the discovery settings of a check. The comparison is on the
// normalized settings, so a save that leaves them as they are passes. The
// stored check is the one being updated (withTunnelSelf), none on a create.
func (s *Service) validateDiscoveryGate(ctx context.Context, orgUID string, effective map[string]any) error {
	if CanEditDiscovery(ctx) {
		return nil
	}

	next, err := checkerdef.DiscoverySettingsFrom(effective)
	if err != nil {
		// The config validators report a malformed key.
		return nil //nolint:nilerr // not this gate's error
	}

	var stored checkerdef.DiscoverySettings

	if selfUID := tunnelSelfFrom(ctx); selfUID != "" && orgUID != "" {
		check, getErr := s.db.GetCheck(ctx, orgUID, selfUID)
		if getErr == nil && check != nil {
			stored, _ = checkerdef.DiscoverySettingsFrom(check.Config)
		}
	}

	if !next.Equal(stored) {
		return ErrDiscoveryAdminOnly
	}

	return nil
}

// syncDiscoveryStates keeps the listing state of a check in line with it,
// where its check_jobs rows are reconciled (spec 2026-12-19-02): one state row
// per region while it lists. Best-effort: logged, never fails the save.
func (s *Service) syncDiscoveryStates(ctx context.Context, check *models.Check) {
	if err := listingtask.SyncStates(ctx, s.db.DB(), check); err != nil {
		slog.WarnContext(ctx, "Failed to sync the listing state of a check", "check_uid", check.UID, "error", err)
	}
}

// discoveryTurnedOff applies the lifecycle of section 12 when a save turned
// the discovery of a check off. Best-effort: logged.
func (s *Service) discoveryTurnedOff(ctx context.Context, checkUID string, before, after map[string]any) {
	if !listingtask.DiscoveryOn(before) || listingtask.DiscoveryOn(after) {
		return
	}

	if err := listingtask.OffLifecycle(ctx, s.db.DB(), s.tasks, checkUID); err != nil {
		slog.WarnContext(ctx, "Failed to release the discovered checks of a check", "check_uid", checkUID,
			"error", err)
	}
}

// assertNotDiscoverySource refuses to delete a check a live check was
// promoted from with the relation "through": that check runs through it.
func (s *Service) assertNotDiscoverySource(ctx context.Context, check *models.Check) error {
	exists, err := s.db.DB().NewSelect().TableExpr("discovered_checks AS d").
		Join("JOIN checks AS c ON c.uid = d.promoted_to_check_uid").
		Where("d.source_check_uid = ?", check.UID).
		Where("d.relation = ?", models.DiscoveryRelationThrough).
		Where("d.deleted_at IS NULL").
		Where("c.deleted_at IS NULL").
		Exists(ctx)
	if err != nil {
		return fmt.Errorf("look for checks promoted through this one: %w", err)
	}

	if exists {
		return ErrDiscoverySourceInUse
	}

	return nil
}

// releaseDiscovery is the discovery side of a deleted check: as a source, its
// listing states and its rows go; as a promoted check, its row becomes
// dismissed. Best-effort: logged.
func (s *Service) releaseDiscovery(ctx context.Context, checkUID string) {
	idb := s.db.DB()

	if _, err := idb.NewDelete().Model((*models.CheckDiscoveryState)(nil)).
		Where("check_uid = ?", checkUID).Exec(ctx); err != nil {
		slog.WarnContext(ctx, "Failed to delete the listing states of a deleted check", "check_uid", checkUID,
			"error", err)
	}

	if err := discovery.DeleteSource(ctx, idb, checkUID); err != nil {
		slog.WarnContext(ctx, "Failed to remove the rows of a deleted source", "check_uid", checkUID, "error", err)
	}

	if err := discovery.ForgetPromoted(ctx, idb, checkUID); err != nil {
		slog.WarnContext(ctx, "Failed to dismiss the row of a deleted check", "check_uid", checkUID, "error", err)
	}
}
