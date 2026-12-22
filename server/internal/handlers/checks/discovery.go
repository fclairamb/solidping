package checks

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/db/dbctx"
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

// discoveryEditorKey carries who may change discovery settings.
type discoveryEditorKey struct{}

// discoveryEditor is the mark a write path leaves on its context.
type discoveryEditor int

const (
	discoveryEditorBelowAdmin discoveryEditor = iota + 1
	discoveryEditorAdmin
	discoveryEditorSystem
)

// WithDiscoveryEditor marks ctx with whether the caller holds the admin role
// in the organization, so the write paths can gate the `discovery` key. Every
// caller-driven path sets it: the REST handlers and MCP.
func WithDiscoveryEditor(ctx context.Context, admin bool) context.Context {
	mark := discoveryEditorBelowAdmin
	if admin {
		mark = discoveryEditorAdmin
	}

	return context.WithValue(ctx, discoveryEditorKey{}, mark)
}

// WithDiscoverySystem marks ctx as a system path that may change the
// discovery settings of a check: promotion, the reconciliation of promoted
// checks, internal monitors. Never set it on a path a caller drives.
func WithDiscoverySystem(ctx context.Context) context.Context {
	return context.WithValue(ctx, discoveryEditorKey{}, discoveryEditorSystem)
}

// CanEditDiscovery reports whether ctx may change the discovery settings of a
// check: an admin caller or a system path. The gate fails closed: a context
// without a mark may not (spec 2026-12-20-01), so a new write path that forgets
// to mark its context cannot turn discovery on.
func CanEditDiscovery(ctx context.Context) bool {
	mark, _ := ctx.Value(discoveryEditorKey{}).(discoveryEditor)

	return mark == discoveryEditorAdmin || mark == discoveryEditorSystem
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

// NormalizeConfig returns a config as a save stores it: the reconciliation of
// promoted checks compares values after it (spec 2026-12-19-03). A config the
// normalizer refuses is returned as is.
func (s *Service) NormalizeConfig(checkType string, config map[string]any) map[string]any {
	normalized, err := normalizeCheckConfig(checkType, config)
	if err != nil || normalized == nil {
		return config
	}

	return normalized
}

// UpdateFromDiscovery updates the owned fields of a check promoted from a
// listing (spec 2026-12-19-03), or pauses and resumes one created automatically
// (spec 2026-12-22-01): through UpdateCheck, so validation and the check_jobs
// follow, as one system version with the discovery reason. A check under
// config-as-code is refused with discovery.ErrManagedCheck: its manifest owns
// it. Secret keys are left out of the config, so the stored secrets stay.
func (s *Service) UpdateFromDiscovery(
	ctx context.Context, check *models.Check, update *discovery.CheckUpdate,
) error {
	labels, err := s.storedLabelMap(ctx, check.UID)
	if err != nil {
		return err
	}

	if _, managed := labels[ManagedLabelKey]; managed {
		return discovery.ErrManagedCheck
	}

	org, err := s.db.GetOrganization(ctx, check.OrganizationUID)
	if err != nil || org == nil {
		return ErrOrganizationNotFound
	}

	req := &UpdateCheckRequest{Name: update.Name, Enabled: update.Enabled}

	if update.Config != nil {
		patch := make(map[string]any, len(update.Config))
		for key, value := range update.Config {
			patch[key] = value
		}

		for _, key := range s.secretFieldsForType(ctx, check.OrganizationUID, check.Type) {
			delete(patch, key)
		}

		// A listing never decides whether the check it updates lists: only an
		// admin does (spec 2026-12-20-01). Left out, the stored settings stay.
		delete(patch, checkerdef.DiscoveryConfigKey)

		req.Config = &patch
	}

	ctx = WithDiscoverySystem(dbctx.WithChange(ctx, &dbctx.ChangeSource{
		Origin: string(models.CheckVersionOriginSystem),
		Reason: update.Reason,
	}))

	_, err = s.UpdateCheck(ctx, org.Slug, check.UID, req)

	return err
}

// discoveryOf builds the discovery object of the checks promoted from a live
// row, by check uid (spec 2026-12-19-03). One query.
func (s *Service) discoveryOf(ctx context.Context, checks []*models.Check) (map[string]*CheckDiscovery, error) {
	out := map[string]*CheckDiscovery{}
	if len(checks) == 0 {
		return out, nil
	}

	byUID := make(map[string]*models.Check, len(checks))
	uids := make([]string, 0, len(checks))

	for _, check := range checks {
		byUID[check.UID] = check
		uids = append(uids, check.UID)
	}

	var rows []*models.DiscoveredCheck
	if err := s.db.DB().NewSelect().Model(&rows).
		Where("promoted_to_check_uid IN (?)", bun.List(uids)).
		Where("dismissed_at IS NULL").
		Scan(ctx); err != nil {
		return nil, fmt.Errorf("load the discovery of checks: %w", err)
	}

	for _, row := range rows {
		check := byUID[*row.PromotedToCheckUID]
		if check == nil || row.SourceCheckUID == nil {
			continue
		}

		relation := ""
		if row.Relation != nil {
			relation = *row.Relation
		}

		edited := discovery.HandEdited(check, discovery.OwnedFields(row.Metadata), row.Applied, s.NormalizeConfig)
		if edited == nil {
			edited = []string{}
		}

		out[check.UID] = &CheckDiscovery{
			SourceCheckUID: *row.SourceCheckUID,
			SourceRegion:   row.Region,
			Relation:       relation,
			LastSeenAt:     row.LastSeenAt,
			MissingSince:   row.MissingSince,
			GoneAt:         row.GoneAt,
			ReconcileError: row.ReconcileError,
			HandEdited:     edited,
		}
	}

	return out, nil
}

// CheckDiscovery is where a promoted check comes from and how it stands with
// its source (spec 2026-12-19-03). Absent on a check no live row points to.
type CheckDiscovery struct {
	SourceCheckUID string     `json:"sourceCheckUid"`
	SourceRegion   string     `json:"sourceRegion"`
	Relation       string     `json:"relation"`
	LastSeenAt     *time.Time `json:"lastSeenAt"`
	MissingSince   *time.Time `json:"missingSince"`
	// GoneAt is set once the thing missed discovery.goneAfter listings.
	GoneAt *time.Time `json:"goneAt"`
	// ReconcileError is why discovery could not update the check: the
	// validation message, or "managed" for a check under config-as-code.
	ReconcileError *string `json:"reconcileError"`
	// HandEdited lists the owned fields a person changed, which discovery
	// leaves alone.
	HandEdited []string `json:"handEdited"`
}
