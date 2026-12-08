package postgres

import (
	"context"
	"time"

	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// CreateIncidentPublication inserts a publication row. A duplicate
// (incident_uid, status_page_uid) is rejected by the partial unique index —
// callers recover by re-reading with FindIncidentPublication rather than
// minting a second public incident.
func (s *Service) CreateIncidentPublication(ctx context.Context, pub *models.IncidentPublication) error {
	_, err := s.db.NewInsert().Model(pub).Exec(ctx)

	return err
}

// GetIncidentPublication reads one live publication, scoped to the org.
func (s *Service) GetIncidentPublication(
	ctx context.Context, orgUID, uid string,
) (*models.IncidentPublication, error) {
	pub := new(models.IncidentPublication)

	err := s.db.NewSelect().
		Model(pub).
		Where("uid = ?", uid).
		Where("organization_uid = ?", orgUID).
		Where("deleted_at IS NULL").
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return pub, nil
}

// FindIncidentPublication returns the live publication for an (incident, page)
// pair, or sql.ErrNoRows when there is none.
func (s *Service) FindIncidentPublication(
	ctx context.Context, incidentUID, statusPageUID string,
) (*models.IncidentPublication, error) {
	pub := new(models.IncidentPublication)

	err := s.db.NewSelect().
		Model(pub).
		Where("incident_uid = ?", incidentUID).
		Where("status_page_uid = ?", statusPageUID).
		Where("deleted_at IS NULL").
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return pub, nil
}

// ListIncidentPublications returns publications matching the filter, newest
// first.
func (s *Service) ListIncidentPublications(
	ctx context.Context, filter *models.ListIncidentPublicationsFilter,
) ([]*models.IncidentPublication, error) {
	var pubs []*models.IncidentPublication

	query := s.db.NewSelect().
		Model(&pubs).
		Where("deleted_at IS NULL").
		Order("published_at DESC")

	if filter.OrganizationUID != "" {
		query = query.Where("organization_uid = ?", filter.OrganizationUID)
	}

	if filter.StatusPageUID != "" {
		query = query.Where("status_page_uid = ?", filter.StatusPageUID)
	}

	if filter.IncidentUID != "" {
		query = query.Where("incident_uid = ?", filter.IncidentUID)
	}

	if filter.State != "" {
		query = query.Where("public_state = ?", filter.State)
	}

	if filter.ActiveOnly {
		query = query.Where("public_state <> ?", string(models.PublicationStateResolved))
	}

	limit := filter.Limit
	if limit <= 0 {
		limit = 50
	} else if limit > 200 {
		limit = 200
	}

	query = query.Limit(limit)

	if filter.Offset > 0 {
		query = query.Offset(filter.Offset)
	}

	if err := query.Scan(ctx); err != nil {
		return nil, err
	}

	return pubs, nil
}

// UpdateIncidentPublication applies a tri-state patch. Nothing but the listed
// columns (plus updated_at) is written, so two concurrent writers touching
// different fields do not clobber each other's work.
func (s *Service) UpdateIncidentPublication(
	ctx context.Context, uid string, update *models.IncidentPublicationUpdate,
) error {
	_, err := incidentPublicationUpdateQuery(s.db, uid, update).Exec(ctx)

	return err
}

// incidentPublicationUpdateQuery builds UpdateIncidentPublication's query on
// db, a transaction or the pool.
func incidentPublicationUpdateQuery(
	db bun.IDB, uid string, update *models.IncidentPublicationUpdate,
) *bun.UpdateQuery {
	query := db.NewUpdate().
		Model((*models.IncidentPublication)(nil)).
		Set("updated_at = ?", time.Now()).
		Where("uid = ?", uid).
		Where("deleted_at IS NULL")

	if update.PublicTitle != nil {
		// A retitle replaces the templated title: its recipe goes with it, or
		// visitors in another language would keep reading the old one.
		query = query.Set("public_title = ?", *update.PublicTitle).
			Set("public_title_i18n = NULL")
	}

	if update.ClearTranslations {
		query = query.Set("translations = NULL")
	} else if update.Translations != nil {
		query = query.Set("translations = ?", update.Translations)
	}

	if update.PublicState != nil {
		query = query.Set("public_state = ?", string(*update.PublicState))
	}

	if update.ClearSeverity {
		query = query.Set("severity = NULL")
	} else if update.Severity != nil {
		query = query.Set("severity = ?", *update.Severity)
	}

	if update.HumanTouchedAt != nil {
		query = query.Set("human_touched_at = ?", *update.HumanTouchedAt)
	}

	if update.ClearResolvedAt {
		query = query.Set("resolved_at = NULL")
	} else if update.ResolvedAt != nil {
		query = query.Set("resolved_at = ?", *update.ResolvedAt)
	}

	if update.NotifyWindowStart != nil {
		query = query.Set("notify_window_start = ?", *update.NotifyWindowStart)
	}

	if update.NotifyWindowCount != nil {
		query = query.Set("notify_window_count = ?", *update.NotifyWindowCount)
	}

	return query
}

// SoftDeleteIncidentPublication unpublishes: the row stays for audit, but it
// leaves both the public page and the partial unique index, so the same
// incident can be republished later.
func (s *Service) SoftDeleteIncidentPublication(ctx context.Context, uid string) error {
	_, err := s.db.NewUpdate().
		Model((*models.IncidentPublication)(nil)).
		Set("deleted_at = ?", time.Now()).
		Where("uid = ?", uid).
		Where("deleted_at IS NULL").
		Exec(ctx)

	return err
}

// CountIncidentPublicationsForIncident counts live publications referencing an
// incident. The retention guard reads this before deleting an incident row.
func (s *Service) CountIncidentPublicationsForIncident(ctx context.Context, incidentUID string) (int, error) {
	return s.db.NewSelect().
		Model((*models.IncidentPublication)(nil)).
		Where("incident_uid = ?", incidentUID).
		Where("deleted_at IS NULL").
		Count(ctx)
}

// ListStatusPageTargetsForCheck returns every live status-page resource that
// displays the check — directly, through the check's group, or through an
// aggregate whose materialized members contain it (spec 2026-12-06-03). The
// aggregate arm is one probe of status_page_resource_members_check_idx.
//
// Written as raw SQL rather than through the query builder: this is a
// three-table join with no bun model behind it — the result set is a
// projection, not a row of any one table — so the Model-less
// TableExpr/ColumnExpr/Join form buys nothing but indirection over the join
// this actually is. `ListPublicStatusUpdates` is written the same way for the
// same reason. Placeholders are bun's `?`, never Postgres `$1`: bun formats
// the query itself and only substitutes `?`.
func (s *Service) ListStatusPageTargetsForCheck(
	ctx context.Context, checkUID string, checkGroupUID *string,
) ([]*db.StatusPageTarget, error) {
	type row struct {
		PageUID     string  `bun:"page_uid"`
		SectionUID  string  `bun:"section_uid"`
		ResourceUID string  `bun:"resource_uid"`
		AutoPublish *bool   `bun:"auto_publish"`
		PublicName  *string `bun:"public_name"`
		GroupUID    *string `bun:"check_group_uid"`
		CheckUID    *string `bun:"check_uid"`
	}

	const baseQuery = `SELECT sec.status_page_uid AS page_uid,
		        r.section_uid   AS section_uid,
		        r.uid           AS resource_uid,
		        r.auto_publish  AS auto_publish,
		        r.public_name   AS public_name,
		        r.check_group_uid AS check_group_uid,
		        r.check_uid     AS check_uid
		 FROM status_page_resources r
		 JOIN status_page_sections sec ON sec.uid = r.section_uid
		 JOIN status_pages p ON p.uid = sec.status_page_uid
		 WHERE sec.deleted_at IS NULL
		   AND p.deleted_at IS NULL
		   AND `

	// An aggregate row carries neither check_uid nor check_group_uid (the
	// exactly-one-target constraint), so it is told apart without reading the
	// selector JSON.
	const aggregateArm = " OR r.uid IN (SELECT m.resource_uid FROM status_page_resource_members m WHERE m.check_uid = ?)"

	var rows []row

	var err error

	if checkGroupUID != nil && *checkGroupUID != "" {
		err = s.db.NewRaw(
			// A component showing a group covers the checks of its sub-groups
			// (spec 2026-12-08-02): the check's group is in its subtree.
			baseQuery+"(r.check_uid = ? OR (r.check_group_uid IS NOT NULL AND ? IN ("+
				db.CheckGroupSubtreeSQL("r.check_group_uid")+"))"+aggregateArm+")",
			checkUID, *checkGroupUID, checkUID,
		).Scan(ctx, &rows)
	} else {
		err = s.db.NewRaw(baseQuery+"(r.check_uid = ?"+aggregateArm+")", checkUID, checkUID).Scan(ctx, &rows)
	}

	if err != nil {
		return nil, err
	}

	targets := make([]*db.StatusPageTarget, 0, len(rows))
	for idx := range rows {
		entry := &rows[idx]
		targets = append(targets, &db.StatusPageTarget{
			PageUID:             entry.PageUID,
			SectionUID:          entry.SectionUID,
			ResourceUID:         entry.ResourceUID,
			ResourceAutoPublish: entry.AutoPublish,
			ResourcePublicName:  entry.PublicName,
			ViaGroup:            entry.GroupUID != nil && *entry.GroupUID != "",
			ViaAggregate:        entry.GroupUID == nil && entry.CheckUID == nil,
		})
	}

	return targets, nil
}
