package incidentpublications_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// TestPastIncidentsHiddenKeepsPublicEndpointAnswering pins the scope of
// settings.pastIncidents.hidden (issue #1593): it hides only the
// Show-past-incidents section on the public page; the public incidents
// endpoint and TV-mode resolved tiles keep answering.
func TestPastIncidentsHiddenKeepsPublicEndpointAnswering(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	s := newPubSetup(t, setupOptions{autoPublish: true, delaySeconds: 0})

	s.submit(models.ResultStatusDown)
	r.Len(s.publications(), 1)

	settings := s.page.Settings
	settings.PastIncidents = &models.PastIncidentsSettings{Hidden: true}
	r.NoError(s.dbSvc.UpdateStatusPage(t.Context(), s.page.UID, &models.StatusPageUpdate{Settings: &settings}))

	view, err := s.pubs.ViewPublicIncidents(t.Context(), s.org.Slug, s.page.Slug, false)
	r.NoError(err)
	r.Len(view.Incidents, 1, "pastIncidents.hidden must not gate the public incidents endpoint")
}
