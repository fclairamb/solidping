package notifications

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
)

const redactionSecret = "s3cr3t-token-path"

// newDroppingServer returns a server that closes every connection without
// answering, so the HTTP client fails with a *url.Error carrying the full URL.
func newDroppingServer(t *testing.T) *httptest.Server {
	t.Helper()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hj, ok := w.(http.Hijacker)
		if !ok {
			return
		}

		conn, _, err := hj.Hijack()
		if err != nil {
			return
		}

		_ = conn.Close()
	}))
	t.Cleanup(srv.Close)

	return srv
}

// TestSenders_RequestFailureDoesNotLeakWebhookURL pins that a failed request
// (connection dropped) returns an error that names the host but never the
// secret path of the webhook URL.
func TestSenders_RequestFailureDoesNotLeakWebhookURL(t *testing.T) {
	t.Parallel()

	srv := newDroppingServer(t)
	secretURL := srv.URL + "/hooks/" + redactionSecret + "?key=" + redactionSecret

	discord := discordBotPayload(t, eventTypeIncidentCreated)
	discordSettings, err := (&models.DiscordSettings{WebhookURL: secretURL}).ToJSONMap()
	require.NoError(t, err)

	discord.Integration.Settings = discordSettings

	ntfy := gotifyPayload(eventTypeIncidentCreated, nil)
	ntfy.Integration = &models.Integration{
		UID: "chan-1", OrganizationUID: "org-1",
		Type:     models.ConnectionTypeNtfy,
		Settings: models.JSONMap{"server_url": srv.URL + "/" + redactionSecret, "topic": "alerts"},
	}

	tests := []struct {
		name    string
		sender  Sender
		payload *Payload
		wantMsg string
	}{
		{"discord", &DiscordSender{}, discord, "sending discord webhook"},
		{
			"googlechat", &GoogleChatSender{},
			googleChatPayload(models.JSONMap{"webhook_url": secretURL}), "sending google chat webhook",
		},
		{
			"mattermost", &MattermostSender{},
			mattermostPayload(models.JSONMap{"webhook_url": secretURL}), "sending mattermost webhook",
		},
		{
			"msteams", &MSTeamsSender{},
			msTeamsPayload(eventTypeIncidentCreated, secretURL), "sending microsoft teams webhook",
		},
		{"ntfy", &NtfySender{}, ntfy, "sending ntfy notification"},
		{
			"slackwebhook", &SlackWebhookSender{},
			slackWebhookPayload(eventTypeIncidentCreated, models.JSONMap{"webhook_url": secretURL}),
			"sending slack webhook",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)

			err := tt.sender.Send(t.Context(), &jobdef.JobContext{}, tt.payload)
			r.Error(err)
			r.Contains(err.Error(), tt.wantMsg)
			r.Contains(err.Error(), srv.Listener.Addr().String())
			r.NotContains(err.Error(), redactionSecret)
		})
	}
}
