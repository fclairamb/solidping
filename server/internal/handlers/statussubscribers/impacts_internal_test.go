package statussubscribers

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/handlers/statusupdates"
	"github.com/fclairamb/solidping/server/internal/i18n"
)

// TestComponentLinesAndWebhookChanges (spec 2026-12-03-03): the subscriber
// mail lists the update's impact changes in the reader's language, else the
// current components; the subscriber webhook carries the changes.
func TestComponentLinesAndWebhookChanges(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	change := &UpdateEvent{ComponentChanges: []statusupdates.ComponentChange{
		{Name: "API", From: "major_outage", To: "degraded_performance"},
	}}
	r.Equal([]string{"API: Major outage → Degraded performance"}, componentLines(i18n.English, change))
	r.Equal([]string{"API : Panne majeure → Performances dégradées"},
		componentLines(i18n.New("fr", "UTC"), change))

	current := &UpdateEvent{Components: []statusupdates.ComponentChange{{Name: "API", To: "partial_outage"}}}
	r.Equal([]string{"API: Partial outage"}, componentLines(i18n.English, current))

	r.Nil(componentLines(i18n.English, &UpdateEvent{}))

	r.Equal([]WebhookComponentChange{{Name: "API", From: "major_outage", To: "degraded_performance"}},
		webhookComponentChanges(change))
	r.Nil(webhookComponentChanges(&UpdateEvent{}))
}
