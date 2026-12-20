package db

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// Organization purge (GDPR storage limitation). Deleting an organization is a
// soft delete; this removes its rows for good once the grace period is over.
// Both engines delegate here: every query is plain bun.

// orgPurgeFirst lists, in order, the tables whose foreign key to the
// organization (or to a row that cascades from it) does NOT cascade, so they
// would block the final DELETE. The order follows their own references:
// status_updates points at incident_publications, which points at incidents
// and status pages. Every other org-scoped table cascades from organizations.
// TestPurgeOrganization seeds them to keep this list honest.
//
//nolint:gochecknoglobals // A constant table; Go has no const slices.
var orgPurgeFirst = []string{
	"status_updates",
	"incident_publications",
	"status_page_subscriber",
	"discovered_checks",
	"email_suppressions",
	"agent_enrollment_tokens",
	"agents",
	"slo_alert_policies",
	"slos",
	"report_schedules",
}

// ListOrganizationsDeletedBefore returns up to limit organizations
// soft-deleted before `before`, oldest first.
func ListOrganizationsDeletedBefore(
	ctx context.Context, idb bun.IDB, before time.Time, limit int,
) ([]*models.Organization, error) {
	var orgs []*models.Organization

	err := idb.NewSelect().
		Model(&orgs).
		Where("deleted_at IS NOT NULL").
		Where("deleted_at < ?", before).
		Order("deleted_at ASC").
		Limit(limit).
		Scan(ctx)
	if err != nil {
		return nil, fmt.Errorf("list deleted organizations: %w", err)
	}

	return orgs, nil
}

// ListOrganizationFilesForPurge returns up to limit `files` rows of an
// organization whose uid sorts after afterUID, in uid order, soft-deleted rows
// included: a row soft-deleted earlier still names a live blob, and the purge
// must reap it before the rows go. Pass "" for the first page, then the last
// uid of a page as afterUID to read the next one.
func ListOrganizationFilesForPurge(
	ctx context.Context, idb bun.IDB, orgUID, afterUID string, limit int,
) ([]*models.File, error) {
	var files []*models.File

	query := idb.NewSelect().
		Model(&files).
		Where("organization_uid = ?", orgUID).
		Order("uid ASC")

	// Postgres types uid as uuid: an empty cursor is no filter, not "".
	if afterUID != "" {
		query = query.Where("uid > ?", afterUID)
	}

	if limit > 0 {
		query = query.Limit(limit)
	}

	if err := query.Scan(ctx); err != nil {
		return nil, fmt.Errorf("list organization files: %w", err)
	}

	return files, nil
}

// ErrOrganizationNotDeleted is returned when asked to purge a live organization.
var ErrOrganizationNotDeleted = errors.New("organization is not soft-deleted")

// PurgeOrganization hard-deletes a soft-deleted organization and everything it
// owns, in one transaction. Support threads survive (they belong to the
// instance), detached from the organization. A live organization is refused.
func PurgeOrganization(ctx context.Context, idb bun.IDB, orgUID string) error {
	return idb.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		count, err := tx.NewSelect().
			Model((*models.Organization)(nil)).
			Where("uid = ?", orgUID).
			Where("deleted_at IS NOT NULL").
			Count(ctx)
		if err != nil {
			return fmt.Errorf("check organization: %w", err)
		}

		if count == 0 {
			return fmt.Errorf("%w: %s", ErrOrganizationNotDeleted, orgUID)
		}

		if _, err := tx.NewUpdate().
			TableExpr("support_threads").
			Set("organization_uid = NULL").
			Where("organization_uid = ?", orgUID).
			Exec(ctx); err != nil {
			return fmt.Errorf("detach support threads: %w", err)
		}

		for _, table := range orgPurgeFirst {
			if _, err := tx.NewDelete().
				TableExpr(table).
				Where("organization_uid = ?", orgUID).
				Exec(ctx); err != nil {
				return fmt.Errorf("delete %s: %w", table, err)
			}
		}

		if _, err := tx.NewDelete().
			Model((*models.Organization)(nil)).
			Where("uid = ?", orgUID).
			Exec(ctx); err != nil {
			return fmt.Errorf("delete organization: %w", err)
		}

		return nil
	})
}
