package jobtypes

import (
	"context"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// LoadIncidentCheck returns the check an incident is about. A declared
// incident that names no check (spec 2026-11-29-04) gets the stand-in from
// models.DeclaredIncidentCheck, so senders, reminders and escalation keep a
// check to read and fall back to the group's and the org's defaults.
// includeDeleted reads past deleted_at (an incident closed by its check's
// deletion still names that check).
func LoadIncidentCheck(
	ctx context.Context, dbSvc db.Service, incident *models.Incident, includeDeleted bool,
) (*models.Check, error) {
	if incident.CheckUID == "" {
		return models.DeclaredIncidentCheck(incident), nil
	}

	if includeDeleted {
		return dbSvc.GetCheckIncludingDeleted(ctx, incident.OrganizationUID, incident.CheckUID)
	}

	return dbSvc.GetCheck(ctx, incident.OrganizationUID, incident.CheckUID)
}
