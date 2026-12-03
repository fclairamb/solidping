package postgres

import (
	"context"
	"fmt"
	"sort"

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
//
//nolint:cyclop,funlen // one guard per rule of the write; splitting only hides the shape.
func applyImpactChanges(
	ctx context.Context, tx bun.Tx, orgUID, pubUID string,
	changes []models.ImpactChange, opts models.ImpactWriteOptions,
) ([]models.ImpactTransition, error) {
	if opts.StatusUpdate != nil {
		if _, err := tx.NewInsert().Model(opts.StatusUpdate).Exec(ctx); err != nil {
			return nil, fmt.Errorf("insert status update: %w", err)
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

	openByResource := make(map[string]*models.IncidentPublicationImpact, len(open))
	for _, row := range open {
		openByResource[row.StatusPageResourceUID] = row
	}

	wanted := make(map[string]models.ComponentImpact, len(changes)+len(open))
	order := make([]string, 0, len(changes)+len(open))

	if opts.CloseAll {
		resources := make([]string, 0, len(open))
		for resourceUID := range openByResource {
			resources = append(resources, resourceUID)
		}

		sort.Strings(resources)

		for _, resourceUID := range resources {
			wanted[resourceUID] = models.ComponentImpactOperational
			order = append(order, resourceUID)
		}
	}

	for _, change := range changes {
		if !change.Impact.IsValid() {
			return nil, fmt.Errorf("invalid component impact %q", change.Impact)
		}

		if _, seen := wanted[change.ResourceUID]; !seen {
			order = append(order, change.ResourceUID)
		}

		wanted[change.ResourceUID] = change.Impact
	}

	var statusUpdateUID *string
	if opts.StatusUpdate != nil {
		statusUpdateUID = &opts.StatusUpdate.UID
	}

	var transitions []models.ImpactTransition

	for _, resourceUID := range order {
		target := wanted[resourceUID]
		current := models.ComponentImpactOperational

		row := openByResource[resourceUID]
		if row != nil {
			// The automation never overwrites a person's level. A resolve
			// (CloseAll) is not the automation guessing a level: it closes
			// everything, a person's level included.
			if opts.AutomaticOnly && row.SetByUID != nil && !opts.CloseAll {
				continue
			}

			current = row.Impact
		}

		if target == current {
			continue
		}

		if row != nil {
			if _, err := tx.NewUpdate().Model((*models.IncidentPublicationImpact)(nil)).
				Set("ended_at = ?", opts.At).
				Where("uid = ?", row.UID).
				Exec(ctx); err != nil {
				return nil, fmt.Errorf("close impact: %w", err)
			}
		}

		next := models.NewIncidentPublicationImpact(orgUID, pubUID, resourceUID, target, opts.At)
		next.PreviousImpact = current
		next.StatusUpdateUID = statusUpdateUID
		next.SetByUID = opts.SetByUID

		if target == models.ComponentImpactOperational {
			// A removal only closes the open row; the operational row is closed
			// at once and exists for the timeline ("now operational").
			ended := opts.At
			next.EndedAt = &ended
		}

		if _, err := tx.NewInsert().Model(next).Exec(ctx); err != nil {
			return nil, fmt.Errorf("open impact: %w", err)
		}

		transitions = append(transitions, models.ImpactTransition{
			ResourceUID: resourceUID, From: current, To: target,
		})
	}

	return transitions, nil
}
