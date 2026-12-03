package app

import (
	"context"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/incidentpublications"
	"github.com/fclairamb/solidping/server/internal/handlers/statuspages"
)

// publicIncidentAdapter converts incidentpublications' public projection into
// the statuspages wire type.
//
// The two structs are field-identical by design. They are separate types so the
// import edge stays one-way: statuspages declares the small provider interface
// it needs, incidentpublications knows nothing about statuspages, and neither
// imports the other. The cost is this adapter; the alternative is an import
// cycle or one package reaching into the other's response shapes.
type publicIncidentAdapter struct {
	svc *incidentpublications.Service
}

var _ statuspages.PublicIncidentProvider = publicIncidentAdapter{}

// ListPublicIncidents implements statuspages.PublicIncidentProvider.
func (a publicIncidentAdapter) ListPublicIncidents(
	ctx context.Context, page *models.StatusPage, activeOnly bool,
) ([]statuspages.PublicIncident, error) {
	incidents, err := a.svc.ListPublicIncidents(ctx, page, activeOnly)
	if err != nil {
		return nil, err
	}

	out := make([]statuspages.PublicIncident, 0, len(incidents))

	for i := range incidents {
		out = append(out, publicIncidentEntry(&incidents[i]))
	}

	return out, nil
}

// publicComponentChanges copies an update's impact changes to the wire type.
func publicComponentChanges(
	changes []incidentpublications.ComponentChangeResponse,
) []statuspages.PublicIncidentComponentChange {
	if len(changes) == 0 {
		return nil
	}

	out := make([]statuspages.PublicIncidentComponentChange, 0, len(changes))
	for idx := range changes {
		change := &changes[idx]
		out = append(out, statuspages.PublicIncidentComponentChange{
			ResourceUID: change.ResourceUID,
			Name:        change.Name,
			From:        change.From,
			To:          change.To,
		})
	}

	return out
}

// publicIncidentEntry copies one public incident to the statuspages wire type.
func publicIncidentEntry(inc *incidentpublications.PublicIncident) statuspages.PublicIncident {
	entry := statuspages.PublicIncident{
		UID:               inc.UID,
		Title:             inc.Title,
		TitleI18n:         inc.TitleI18n,
		Translations:      inc.Translations,
		State:             inc.State,
		Severity:          inc.Severity,
		StartedAt:         inc.StartedAt,
		ResolvedAt:        inc.ResolvedAt,
		AffectedResources: inc.AffectedResources,
	}

	for idx := range inc.Components {
		component := &inc.Components[idx]
		entry.Components = append(entry.Components, statuspages.PublicIncidentComponent{
			ResourceUID: component.ResourceUID,
			Name:        component.Name,
			Impact:      component.Impact,
			Since:       component.Since,
		})
	}

	for j := range inc.Updates {
		upd := &inc.Updates[j]
		entry.Updates = append(entry.Updates, statuspages.PublicIncidentUpdate{
			UID:              upd.UID,
			Kind:             upd.Kind,
			Title:            upd.Title,
			BodyMarkdown:     upd.BodyMarkdown,
			TitleI18n:        upd.TitleI18n,
			BodyI18n:         upd.BodyI18n,
			Translations:     upd.Translations,
			PublishedAt:      upd.PublishedAt,
			ComponentChanges: publicComponentChanges(upd.ComponentChanges),
		})
	}

	return entry
}
