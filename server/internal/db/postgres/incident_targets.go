package postgres

import (
	"context"

	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// CreateIncidentWithTargets inserts a declared incident and its target rows in
// one transaction (spec 2026-12-07-01).
func (s *Service) CreateIncidentWithTargets(
	ctx context.Context, incident *models.Incident, targets []*models.IncidentTarget,
) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := s.createIncident(ctx, tx, incident); err != nil {
			return err
		}

		_, err := db.InsertIncidentTargets(ctx, tx, targets)

		return err
	})
}

// ListIncidentTargets returns an incident's targets, oldest first.
func (s *Service) ListIncidentTargets(ctx context.Context, incidentUID string) ([]*models.IncidentTarget, error) {
	return db.ListIncidentTargetsOn(ctx, s.db, incidentUID)
}

// ListIncidentTargetsByIncidentUIDs returns the targets of several incidents.
func (s *Service) ListIncidentTargetsByIncidentUIDs(
	ctx context.Context, incidentUIDs []string,
) (map[string][]*models.IncidentTarget, error) {
	return db.ListIncidentTargetsByIncidentUIDsOn(ctx, s.db, incidentUIDs)
}

// AddIncidentTargets inserts the targets not there yet and returns them.
func (s *Service) AddIncidentTargets(
	ctx context.Context, incidentUID string, targets []*models.IncidentTarget,
) ([]*models.IncidentTarget, error) {
	return db.AddIncidentTargetsOn(ctx, s.db, incidentUID, targets)
}

// RemoveIncidentTarget deletes one target of an incident.
func (s *Service) RemoveIncidentTarget(
	ctx context.Context, incidentUID, targetUID string,
) (*models.IncidentTarget, error) {
	return db.RemoveIncidentTargetOn(ctx, s.db, incidentUID, targetUID)
}

// FindCoveringDeclaredIncident returns the oldest active declared incident
// covering the check, directly or through its group.
func (s *Service) FindCoveringDeclaredIncident(
	ctx context.Context, orgUID, checkUID, checkGroupUID string,
) (*models.Incident, error) {
	return db.FindCoveringDeclaredIncidentOn(ctx, s.db, orgUID, checkUID, checkGroupUID)
}
