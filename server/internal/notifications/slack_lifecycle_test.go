package notifications

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// TestSlackAlertButtonsFollowAcknowledgment: an unacknowledged alert offers
// acknowledge/unavailable/escalate, an acknowledged one offers Resolve, and
// both offer Post update (spec 2026-11-29-04).
func TestSlackAlertButtonsFollowAcknowledgment(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	sender := &SlackSender{}
	incident := models.NewIncident("org", "chk", time.Now(), "api is down")

	raw, err := json.Marshal(sender.buildIncidentActionButtons(incident))
	r.NoError(err)
	r.Contains(string(raw), `"acknowledge_incident"`)
	r.Contains(string(raw), `"post_update_incident"`)
	r.NotContains(string(raw), `"resolve_incident"`)

	now := time.Now()
	incident.AcknowledgedAt = &now

	raw, err = json.Marshal(sender.buildIncidentActionButtons(incident))
	r.NoError(err)
	r.Contains(string(raw), `"resolve_incident"`)
	r.NotContains(string(raw), `"acknowledge_incident"`)
}

// TestThreadInChannel: the opening alert of an incident whose message is
// already in this channel (posted by the Slack declare path) is not posted
// again; another channel still gets it.
func TestThreadInChannel(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	entry := &models.StateEntry{Value: &models.JSONMap{slackKeyChannelID: "C-1", slackKeyThreadTS: "1.2"}}

	r.True(threadInChannel(entry, "C-1"))
	r.False(threadInChannel(entry, "C-2"))
	r.False(threadInChannel(nil, "C-1"))
	r.False(threadInChannel(&models.StateEntry{}, "C-1"))
}

// TestSlackCreatedMessageForDeclaredIncidentWithoutCheck: the stand-in check
// of a declared incident without a check renders a message, with no check
// link.
func TestSlackCreatedMessageForDeclaredIncidentWithoutCheck(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	incident := models.NewIncident("org", "", time.Now(), "Payments are slow")
	incident.Source = models.IncidentSourceDeclared

	msg := (&SlackSender{}).buildMessage(&Payload{
		EventType: eventTypeIncidentCreated, Incident: incident, Check: models.DeclaredIncidentCheck(incident),
		AppBaseURL: "https://solidping.acme.com", OrgSlug: "acme",
	})

	raw, err := json.Marshal(msg)
	r.NoError(err)
	r.Contains(string(raw), "Payments are slow")
	r.NotContains(string(raw), "/checks/")
}
