package postgres

import (
	"context"
	"fmt"

	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// ListPublicationImpacts returns every impact row of a publication, oldest
// first: the current levels (ended_at NULL) and their history.
func (s *Service) ListPublicationImpacts(
	ctx context.Context, orgUID, pubUID string,
) ([]*models.IncidentPublicationImpact, error) {
	var rows []*models.IncidentPublicationImpact

	err := s.db.NewSelect().
		Model(&rows).
		Where("organization_uid = ?", orgUID).
		Where("incident_publication_uid = ?", pubUID).
		Order("started_at ASC", "uid ASC").
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return rows, nil
}

// ListOpenImpactsForPage returns the current impact rows of the page's live,
// non-resolved publications: what the component list renders instead of the
// live check status.
func (s *Service) ListOpenImpactsForPage(
	ctx context.Context, orgUID, pageUID string,
) ([]*models.IncidentPublicationImpact, error) {
	var rows []*models.IncidentPublicationImpact

	err := s.db.NewSelect().
		Model(&rows).
		Where("ipi.organization_uid = ?", orgUID).
		Where("ipi.ended_at IS NULL").
		Where("ipi.incident_publication_uid IN (?)", s.db.NewSelect().
			Table("incident_publications").
			Column("uid").
			Where("organization_uid = ?", orgUID).
			Where("status_page_uid = ?", pageUID).
			Where("deleted_at IS NULL").
			Where("resolved_at IS NULL").
			Where("public_state <> ?", string(models.PublicationStateResolved))).
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return rows, nil
}

// SetPublicationImpacts applies impact changes to a publication in one
// transaction: for each changed component it closes the open row and opens
// the next one. An operational change only closes the open row (recorded as
// an operational row closed at once, so the timeline keeps the change); a
// change to the current level is a no-op. Returns the transitions applied.
func (s *Service) SetPublicationImpacts(
	ctx context.Context, orgUID, pubUID string, changes []models.ImpactChange, opts models.ImpactWriteOptions,
) ([]models.ImpactTransition, error) {
	var transitions []models.ImpactTransition

	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		// Serialize every impact write on the publication: two writers closing
		// and opening the same component would otherwise both pass the read and
		// one would hit the partial unique index.
		if _, err := tx.NewSelect().Table("incident_publications").Column("uid").
			Where("uid = ?", pubUID).For("UPDATE").Exec(ctx); err != nil {
			return fmt.Errorf("lock publication: %w", err)
		}

		var err error

		transitions, err = applyImpactChanges(ctx, tx, orgUID, pubUID, changes, opts)

		return err
	})
	if err != nil {
		return nil, err
	}

	return transitions, nil
}

// applyImpactChanges is SetPublicationImpacts inside its transaction.
func applyImpactChanges(
	ctx context.Context, tx bun.Tx, orgUID, pubUID string,
	changes []models.ImpactChange, opts models.ImpactWriteOptions,
) ([]models.ImpactTransition, error) {
	if opts.Publication != nil {
		if _, err := incidentPublicationUpdateQuery(tx, pubUID, opts.Publication).Exec(ctx); err != nil {
			return nil, fmt.Errorf("update publication: %w", err)
		}
	}

	var open []*models.IncidentPublicationImpact

	if err := tx.NewSelect().Model(&open).
		Where("organization_uid = ?", orgUID).
		Where("incident_publication_uid = ?", pubUID).
		Where("ended_at IS NULL").
		Scan(ctx); err != nil {
		return nil, fmt.Errorf("read open impacts: %w", err)
	}

	planned, err := models.PlanImpactWrites(open, changes, opts)
	if err != nil {
		return nil, err
	}

	if opts.StatusUpdate != nil && opts.StatusUpdateOnlyIfChanged && len(planned) == 0 {
		// Nothing changed: no update to thread the changes on.
		opts.StatusUpdate = nil
	}

	if opts.StatusUpdate != nil {
		if _, err := tx.NewInsert().Model(opts.StatusUpdate).Exec(ctx); err != nil {
			return nil, fmt.Errorf("insert status update: %w", err)
		}
	}

	transitions := make([]models.ImpactTransition, 0, len(planned))

	for i := range planned {
		write := &planned[i]

		if write.Open != nil {
			if _, err := tx.NewUpdate().Model((*models.IncidentPublicationImpact)(nil)).
				Set("ended_at = ?", opts.At).
				Where("uid = ?", write.Open.UID).
				Exec(ctx); err != nil {
				return nil, fmt.Errorf("close impact: %w", err)
			}
		}

		if _, err := tx.NewInsert().Model(write.NextRow(orgUID, pubUID, &opts)).Exec(ctx); err != nil {
			return nil, fmt.Errorf("open impact: %w", err)
		}

		transitions = append(transitions, models.ImpactTransition{
			ResourceUID: write.ResourceUID, From: write.From, To: write.To,
		})
	}

	return transitions, nil
}
