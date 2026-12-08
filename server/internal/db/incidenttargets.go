package db

import (
	"context"
	"fmt"
	"time"

	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/audit"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// Declared incident targets (spec 2026-12-07-01, issue #1272). The bodies are
// shared by both engines: every statement here is plain SQL both accept.

// Payload keys of the incident.targets_changed event written by a delete.
const (
	TargetsChangedKeyAdded   = "added"
	TargetsChangedKeyRemoved = "removed"
	TargetsChangedKeyReason  = "reason"
	TargetKeyCheckUID        = "checkUid"
	TargetKeyCheckGroupUID   = "checkGroupUid"
	TargetKeyName            = "name"

	// TargetsRemovedCheckDeleted and TargetsRemovedGroupDeleted are the
	// `reason` of a targets_changed event a delete wrote.
	TargetsRemovedCheckDeleted = "check_deleted"
	TargetsRemovedGroupDeleted = "check_group_deleted"
)

// InsertIncidentTargets inserts the rows that are not there yet and returns
// those it inserted, in input order. An existing target (same incident and
// same check or group) is skipped, not an error.
func InsertIncidentTargets(
	ctx context.Context, idb bun.IDB, targets []*models.IncidentTarget,
) ([]*models.IncidentTarget, error) {
	added := make([]*models.IncidentTarget, 0, len(targets))

	for _, target := range targets {
		res, err := idb.NewInsert().Model(target).On("CONFLICT DO NOTHING").Exec(ctx)
		if err != nil {
			return nil, fmt.Errorf("insert incident target: %w", err)
		}

		if affected, _ := res.RowsAffected(); affected > 0 {
			added = append(added, target)
		}
	}

	return added, nil
}

// ListIncidentTargetsOn returns an incident's targets, oldest first.
func ListIncidentTargetsOn(ctx context.Context, idb bun.IDB, incidentUID string) ([]*models.IncidentTarget, error) {
	var targets []*models.IncidentTarget

	err := idb.NewSelect().
		Model(&targets).
		Where("incident_uid = ?", incidentUID).
		Order("created_at ASC", "uid ASC").
		Scan(ctx)
	if err != nil {
		return nil, fmt.Errorf("list incident targets: %w", err)
	}

	return targets, nil
}

// ListIncidentTargetsByIncidentUIDsOn returns the targets of several
// incidents in one query, keyed by incident UID.
func ListIncidentTargetsByIncidentUIDsOn(
	ctx context.Context, idb bun.IDB, incidentUIDs []string,
) (map[string][]*models.IncidentTarget, error) {
	out := make(map[string][]*models.IncidentTarget, len(incidentUIDs))
	if len(incidentUIDs) == 0 {
		return out, nil
	}

	var targets []*models.IncidentTarget

	err := idb.NewSelect().
		Model(&targets).
		Where("incident_uid IN (?)", bun.List(incidentUIDs)).
		Order("created_at ASC", "uid ASC").
		Scan(ctx)
	if err != nil {
		return nil, fmt.Errorf("list incident targets by incidents: %w", err)
	}

	for _, target := range targets {
		out[target.IncidentUID] = append(out[target.IncidentUID], target)
	}

	return out, nil
}

// AddIncidentTargetsOn inserts targets on an incident and re-derives its
// legacy check_uid, in one transaction.
func AddIncidentTargetsOn(
	ctx context.Context, bdb *bun.DB, incidentUID string, targets []*models.IncidentTarget,
) ([]*models.IncidentTarget, error) {
	var added []*models.IncidentTarget

	err := bdb.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		var err error

		added, err = InsertIncidentTargets(ctx, tx, targets)
		if err != nil {
			return err
		}

		return SyncDeclaredCheckUID(ctx, tx, incidentUID)
	})
	if err != nil {
		return nil, err
	}

	return added, nil
}

// RemoveIncidentTargetOn deletes one target of an incident and re-derives its
// legacy check_uid. Returns sql.ErrNoRows when the incident has no such target.
func RemoveIncidentTargetOn(
	ctx context.Context, bdb *bun.DB, incidentUID, targetUID string,
) (*models.IncidentTarget, error) {
	target := new(models.IncidentTarget)

	err := bdb.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := tx.NewSelect().
			Model(target).
			Where("uid = ?", targetUID).
			Where("incident_uid = ?", incidentUID).
			Scan(ctx); err != nil {
			return err
		}

		if _, err := tx.NewDelete().
			Model((*models.IncidentTarget)(nil)).
			Where("uid = ?", targetUID).
			Exec(ctx); err != nil {
			return fmt.Errorf("delete incident target: %w", err)
		}

		return SyncDeclaredCheckUID(ctx, tx, incidentUID)
	})
	if err != nil {
		return nil, err
	}

	return target, nil
}

// SyncDeclaredCheckUID keeps a declared incident's legacy check_uid in step
// with its targets: the check when its only target is one check, NULL
// otherwise. Readers that predate the targets (event rows, the checkUid
// filter, the status-page hook) keep working for a single-check incident.
func SyncDeclaredCheckUID(ctx context.Context, idb bun.IDB, incidentUID string) error {
	_, err := idb.NewUpdate().
		Model((*models.Incident)(nil)).
		Set("check_uid = (SELECT t.check_uid FROM incident_targets AS t "+
			"WHERE t.incident_uid = ? "+
			"AND (SELECT count(*) FROM incident_targets AS t2 WHERE t2.incident_uid = ?) = 1)",
			incidentUID, incidentUID).
		Set("updated_at = ?", time.Now()).
		Where("uid = ?", incidentUID).
		Where("source = ?", models.IncidentSourceDeclared).
		Exec(ctx)
	if err != nil {
		return fmt.Errorf("sync declared incident check: %w", err)
	}

	return nil
}

// FindCoveringDeclaredIncidentOn returns the oldest active, non-deleted
// declared incident with a target on the check or on its group. Returns
// sql.ErrNoRows when none covers it. checkGroupUID may be empty.
func FindCoveringDeclaredIncidentOn(
	ctx context.Context, idb bun.IDB, orgUID, checkUID, checkGroupUID string,
) (*models.Incident, error) {
	incident := new(models.Incident)

	covers := "SELECT 1 FROM incident_targets AS t WHERE t.incident_uid = incident.uid AND (t.check_uid = ?"
	args := []any{checkUID}

	if checkGroupUID != "" {
		// A target on the group or on a group above it covers the check
		// (spec 2026-12-08-02).
		covers += " OR (t.check_group_uid IS NOT NULL AND ? IN (" + CheckGroupSubtreeSQL("t.check_group_uid") + "))"

		args = append(args, checkGroupUID)
	}

	err := idb.NewSelect().
		Model(incident).
		Where("incident.organization_uid = ?", orgUID).
		Where("incident.source = ?", models.IncidentSourceDeclared).
		Where("incident.state = ?", models.IncidentStateActive).
		Where("incident.deleted_at IS NULL").
		Where("EXISTS ("+covers+"))", args...).
		Order("incident.started_at ASC", "incident.uid ASC").
		Limit(1).
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return incident, nil
}

// DetachDeletedTargets removes, inside a delete's transaction, the target
// rows on `column` (check_uid or check_group_uid) = uid of every ACTIVE
// incident, re-derives each incident's check_uid and writes one
// incident.targets_changed event per incident. Resolved incidents keep their
// rows: they are the record of what the incident covered (spec 2026-12-07-01,
// Decision 10).
func DetachDeletedTargets(ctx context.Context, tx bun.Tx, column, uid, reason string) error {
	var targets []*models.IncidentTarget

	err := tx.NewSelect().
		Model(&targets).
		Where("incident_target."+column+" = ?", uid).
		Where("EXISTS (SELECT 1 FROM incidents AS i WHERE i.uid = incident_target.incident_uid "+
			"AND i.state = ? AND i.deleted_at IS NULL)", models.IncidentStateActive).
		Scan(ctx)
	if err != nil {
		return fmt.Errorf("list targets to detach: %w", err)
	}

	for _, target := range targets {
		if _, err := tx.NewDelete().
			Model((*models.IncidentTarget)(nil)).
			Where("uid = ?", target.UID).
			Exec(ctx); err != nil {
			return fmt.Errorf("detach target: %w", err)
		}

		if err := SyncDeclaredCheckUID(ctx, tx, target.IncidentUID); err != nil {
			return err
		}

		removed := models.JSONMap{}
		if target.CheckUID != nil {
			removed[TargetKeyCheckUID] = *target.CheckUID
		}

		if target.CheckGroupUID != nil {
			removed[TargetKeyCheckGroupUID] = *target.CheckGroupUID
		}

		incidentUID := target.IncidentUID
		event := models.NewEvent(target.OrganizationUID, models.EventTypeIncidentTargetsChanged, models.ActorTypeSystem)
		event.IncidentUID = &incidentUID
		event.Payload = models.JSONMap{
			TargetsChangedKeyAdded:   []any{},
			TargetsChangedKeyRemoved: []any{removed},
			TargetsChangedKeyReason:  reason,
		}
		audit.StampImpersonation(ctx, event)

		if _, err := tx.NewInsert().Model(event).Exec(ctx); err != nil {
			return fmt.Errorf("record detached target: %w", err)
		}
	}

	return nil
}
