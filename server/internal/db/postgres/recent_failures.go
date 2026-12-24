package postgres

import (
	"context"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// ListRecentFailures returns the failed runs of the non-deleted, non-internal
// checks matching filter, one entry per check (spec 2026-12-24-01).
func (s *Service) ListRecentFailures(
	ctx context.Context, orgUID string, filter *models.ListChecksFilter, opts *models.RecentFailuresOptions,
) ([]models.CheckRecentFailures, int, error) {
	matching := s.db.NewSelect().
		TableExpr("checks").
		Column("uid").
		Where("organization_uid = ?", orgUID).
		Where("deleted_at IS NULL")

	return db.ListRecentFailures(
		ctx, s.db, orgUID, applyChecksFilter(matching, orgUID, db.CheckStatsScope(filter)), opts)
}
