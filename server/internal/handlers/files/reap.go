package files

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/handlers/filestorage"
)

// reapPageSize bounds how many `files` rows one page of the organization reap
// holds in memory: an organization can hold many screenshots.
const reapPageSize = 500

// ErrNoStorageConfig is returned by ReapOrganization without a configuration:
// it cannot tell which backend holds the blobs.
var ErrNoStorageConfig = errors.New("no file storage configuration")

// orgOwnedGroups lists every storage group whose blobs belong to an
// organization. GroupTypeAgentImages is deliberately absent: it lives under
// the nil org UUID and is shared by the whole instance.
//
//nolint:gochecknoglobals // A constant table; Go has no const slices.
var orgOwnedGroups = []filestorage.GroupType{
	filestorage.GroupTypeReports,
	filestorage.GroupTypeScreenshots,
	filestorage.GroupTypeOrgLogos,
	filestorage.GroupTypeStatusPageAssets,
	filestorage.GroupTypeCheckState,
	filestorage.GroupTypeArchives,
}

// ReapOrganization removes every stored blob of an organization, before the
// purge drops the rows that point at them (spec 2026-12-16-35). It returns how
// many blobs it removed.
//
// It first deletes the blob of every `files` row of the org, soft-deleted rows
// included, through the backend the row's own URI names: a file written before
// an operator switched backends is still found. It then clears every org-owned
// group on the current backend by prefix, for the blobs that have no row
// (result archives, orphans). A blob that is already gone is not an error.
//
// Any other storage error stops the reap and is returned: the caller must keep
// the rows, so the next run can find the blobs again. Rows are never touched.
func ReapOrganization(ctx context.Context, dbService db.Service, cfg *config.Config, orgUID string) (int, error) {
	if cfg == nil {
		return 0, ErrNoStorageConfig
	}

	orgUUID, err := uuid.Parse(orgUID)
	if err != nil {
		return 0, fmt.Errorf("organization uid: %w", err)
	}

	storageCfg := NewService(dbService, cfg).storageConfig()

	reaped, err := reapOrganizationRows(ctx, dbService, storageCfg, orgUID)
	if err != nil {
		return reaped, err
	}

	current, err := filestorage.NewFileStorage(storageCfg)
	if err != nil {
		return reaped, fmt.Errorf("current storage: %w", err)
	}

	for _, group := range orgOwnedGroups {
		count, prefixErr := current.DeletePrefix(ctx, orgUUID, group, "")
		if prefixErr != nil {
			return reaped, fmt.Errorf("delete %s blobs: %w", group, prefixErr)
		}

		reaped += count
	}

	return reaped, nil
}

// reapOrganizationRows deletes the blob of every `files` row of the org, page
// by page.
func reapOrganizationRows(
	ctx context.Context, dbService db.Service, storageCfg *filestorage.Config, orgUID string,
) (int, error) {
	reaped := 0
	afterUID := ""

	for {
		rows, err := dbService.ListOrganizationFilesForPurge(ctx, orgUID, afterUID, reapPageSize)
		if err != nil {
			return reaped, fmt.Errorf("list organization files: %w", err)
		}

		for _, row := range rows {
			if err := deleteBlob(ctx, storageCfg, row.FileURI); err != nil {
				return reaped, fmt.Errorf("file %s: %w", row.UID, err)
			}

			reaped++
		}

		if len(rows) < reapPageSize {
			return reaped, nil
		}

		afterUID = rows[len(rows)-1].UID
	}
}

// deleteBlob removes the blob a file URI names, through the backend of its
// own scheme.
func deleteBlob(ctx context.Context, storageCfg *filestorage.Config, uri string) error {
	storage, err := filestorage.GetStorageForURI(uri, storageCfg)
	if err != nil {
		return fmt.Errorf("resolve storage: %w", err)
	}

	orgUID, group, fileID, err := storage.ParseURI(uri)
	if err != nil {
		return fmt.Errorf("parse uri: %w", err)
	}

	if err := storage.DeleteFile(ctx, orgUID, group, fileID); err != nil {
		return fmt.Errorf("delete blob: %w", err)
	}

	return nil
}
