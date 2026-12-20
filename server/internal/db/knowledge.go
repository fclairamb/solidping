package db

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// Knowledge entries (spec 2026-12-11-11). Both engines delegate here: every
// query is plain bun, identical on PostgreSQL and SQLite.

// ErrKnowledgeVersionConflict is returned when an entry changed between the
// read and the write of an update.
var ErrKnowledgeVersionConflict = errors.New("knowledge entry was changed meanwhile")

// CreateKnowledgeEntry inserts a new entry.
func CreateKnowledgeEntry(ctx context.Context, idb bun.IDB, entry *models.KnowledgeEntry) error {
	if _, err := idb.NewInsert().Model(entry).Exec(ctx); err != nil {
		return fmt.Errorf("insert knowledge entry: %w", err)
	}

	return nil
}

// GetKnowledgeEntry loads a live entry of the organization. sql.ErrNoRows when
// it does not exist or was deleted.
func GetKnowledgeEntry(ctx context.Context, idb bun.IDB, orgUID, uid string) (*models.KnowledgeEntry, error) {
	entry := new(models.KnowledgeEntry)

	err := idb.NewSelect().Model(entry).
		Where("knowledge_entry.uid = ?", uid).
		Where("knowledge_entry.organization_uid = ?", orgUID).
		Where("knowledge_entry.deleted_at IS NULL").
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return entry, nil
}

// ListKnowledgeEntries lists the live entries matching the filter, newest
// first.
func ListKnowledgeEntries(
	ctx context.Context, idb bun.IDB, filter *models.KnowledgeFilter,
) ([]*models.KnowledgeEntry, error) {
	entries := make([]*models.KnowledgeEntry, 0)

	query := idb.NewSelect().Model(&entries).
		Where("knowledge_entry.organization_uid = ?", filter.OrganizationUID).
		Where("knowledge_entry.deleted_at IS NULL")

	if filter.Kind != "" {
		query = query.Where("knowledge_entry.kind = ?", filter.Kind)
	}

	if filter.Status != "" {
		query = query.Where("knowledge_entry.status = ?", filter.Status)
	}

	if len(filter.Scopes) > 0 {
		query = query.WhereGroup(" AND ", func(group *bun.SelectQuery) *bun.SelectQuery {
			for _, scope := range filter.Scopes {
				group = group.WhereGroup(" OR ", func(one *bun.SelectQuery) *bun.SelectQuery {
					return whereKnowledgeScope(one, scope)
				})
			}

			return group
		})
	}

	if err := query.
		OrderExpr("knowledge_entry.created_at DESC").
		OrderExpr("knowledge_entry.uid DESC").
		Scan(ctx); err != nil {
		return nil, fmt.Errorf("list knowledge entries: %w", err)
	}

	return entries, nil
}

func whereKnowledgeScope(query *bun.SelectQuery, scope models.KnowledgeScopeFilter) *bun.SelectQuery {
	if scope.CheckGroupUID != nil {
		query = query.Where("knowledge_entry.check_group_uid = ?", *scope.CheckGroupUID)
	} else {
		query = query.Where("knowledge_entry.check_group_uid IS NULL")
	}

	if scope.CheckUID != nil {
		return query.Where("knowledge_entry.check_uid = ?", *scope.CheckUID)
	}

	return query.Where("knowledge_entry.check_uid IS NULL")
}

// UpdateKnowledgeEntry writes next over prev. When the content (title, body,
// fields) changed, next.Version must be prev.Version+1: prev is kept in
// knowledge_entry_versions and only the latest KnowledgeVersionRetention
// versions are kept. The write is refused with ErrKnowledgeVersionConflict
// when the row is no longer at prev.Version.
func UpdateKnowledgeEntry(ctx context.Context, idb bun.IDB, prev, next *models.KnowledgeEntry) error {
	return idb.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if next.Version != prev.Version {
			version := &models.KnowledgeEntryVersion{
				EntryUID:   prev.UID,
				Version:    prev.Version,
				Title:      prev.Title,
				Body:       prev.Body,
				Fields:     prev.Fields,
				AuthorType: prev.AuthorType,
				AuthorUID:  prev.AuthorUID,
				CreatedAt:  prev.UpdatedAt,
			}

			if _, err := tx.NewInsert().Model(version).Exec(ctx); err != nil {
				return fmt.Errorf("insert knowledge version: %w", err)
			}
		}

		res, err := tx.NewUpdate().Model(next).
			Column("title", "body", "fields", "trigger", "status", "author_type", "author_uid",
				"validated_at", "validated_by", "version", "updated_at").
			Where("uid = ?", prev.UID).
			Where("version = ?", prev.Version).
			Where("deleted_at IS NULL").
			Exec(ctx)
		if err != nil {
			return fmt.Errorf("update knowledge entry: %w", err)
		}

		if rows, _ := res.RowsAffected(); rows == 0 {
			return ErrKnowledgeVersionConflict
		}

		return pruneKnowledgeVersions(ctx, tx, prev.UID)
	})
}

func pruneKnowledgeVersions(ctx context.Context, tx bun.Tx, entryUID string) error {
	keep := tx.NewSelect().
		Model((*models.KnowledgeEntryVersion)(nil)).
		Column("version").
		Where("entry_uid = ?", entryUID).
		OrderExpr("version DESC").
		Limit(models.KnowledgeVersionRetention)

	if _, err := tx.NewDelete().
		Model((*models.KnowledgeEntryVersion)(nil)).
		Where("entry_uid = ?", entryUID).
		Where("version NOT IN (?)", keep).
		Exec(ctx); err != nil {
		return fmt.Errorf("prune knowledge versions: %w", err)
	}

	return nil
}

// DeleteKnowledgeEntry soft-deletes an entry.
func DeleteKnowledgeEntry(ctx context.Context, idb bun.IDB, uid string) error {
	now := time.Now()

	if _, err := idb.NewUpdate().
		Model((*models.KnowledgeEntry)(nil)).
		Where("uid = ?", uid).
		Where("deleted_at IS NULL").
		Set("deleted_at = ?", now).
		Set("updated_at = ?", now).
		Exec(ctx); err != nil {
		return fmt.Errorf("delete knowledge entry: %w", err)
	}

	return nil
}

// SoftDeleteKnowledgeOfScope soft-deletes the entries of a check or a check
// group (column is "check_uid" or "check_group_uid"), in the transaction that
// soft-deletes the check or group.
func SoftDeleteKnowledgeOfScope(ctx context.Context, idb bun.IDB, column, uid string) error {
	now := time.Now()

	if _, err := idb.NewUpdate().
		Model((*models.KnowledgeEntry)(nil)).
		Where("? = ?", bun.Ident(column), uid).
		Where("deleted_at IS NULL").
		Set("deleted_at = ?", now).
		Set("updated_at = ?", now).
		Exec(ctx); err != nil {
		return fmt.Errorf("delete knowledge of %s: %w", column, err)
	}

	return nil
}

// ListKnowledgeEntryVersions lists the previous versions of an entry, newest
// first.
func ListKnowledgeEntryVersions(
	ctx context.Context, idb bun.IDB, entryUID string,
) ([]*models.KnowledgeEntryVersion, error) {
	versions := make([]*models.KnowledgeEntryVersion, 0)

	if err := idb.NewSelect().Model(&versions).
		Where("entry_uid = ?", entryUID).
		OrderExpr("version DESC").
		Scan(ctx); err != nil {
		return nil, fmt.Errorf("list knowledge versions: %w", err)
	}

	return versions, nil
}

// GetKnowledgeEntryVersion loads one previous version. sql.ErrNoRows when it
// is not kept.
func GetKnowledgeEntryVersion(
	ctx context.Context, idb bun.IDB, entryUID string, version int,
) (*models.KnowledgeEntryVersion, error) {
	row := new(models.KnowledgeEntryVersion)

	if err := idb.NewSelect().Model(row).
		Where("entry_uid = ?", entryUID).
		Where("version = ?", version).
		Scan(ctx); err != nil {
		return nil, err
	}

	return row, nil
}
