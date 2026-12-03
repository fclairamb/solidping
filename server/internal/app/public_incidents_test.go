package app

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/incidentpublications"
)

// The status page's public incidents carry the declared component impacts and
// each update's impact changes (spec 2026-12-03-03).
func TestPublicIncidentEntryCopiesComponentImpacts(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	since := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	inc := &incidentpublications.PublicIncident{
		UID:   "pub-1",
		Title: "Elevated errors",
		State: "investigating",
		Components: []incidentpublications.PublicComponentImpact{
			{ResourceUID: "res-api", Name: "API", Impact: models.ComponentImpactPartial, Since: since},
		},
		Updates: []incidentpublications.PublicIncidentUpdate{
			{UID: "upd-1", Kind: "identified", ComponentChanges: []incidentpublications.ComponentChangeResponse{
				{ResourceUID: "res-api", Name: "API", From: models.ComponentImpactMajor, To: models.ComponentImpactPartial},
			}},
			{UID: "upd-2", Kind: "update"},
		},
	}

	entry := publicIncidentEntry(inc)

	r.Equal("pub-1", entry.UID)
	r.Len(entry.Components, 1)
	r.Equal("res-api", entry.Components[0].ResourceUID)
	r.Equal("API", entry.Components[0].Name)
	r.Equal(models.ComponentImpactPartial, entry.Components[0].Impact)
	r.Equal(since, entry.Components[0].Since)

	r.Len(entry.Updates, 2)
	r.Len(entry.Updates[0].ComponentChanges, 1)
	r.Equal(models.ComponentImpactMajor, entry.Updates[0].ComponentChanges[0].From)
	r.Equal(models.ComponentImpactPartial, entry.Updates[0].ComponentChanges[0].To)
	r.Nil(entry.Updates[1].ComponentChanges)
}
