package notifications

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// TestGetSender_NotifyCapableTypesResolve asserts every CanNotify connection
// type resolves to a non-nil sender.
func TestGetSender_NotifyCapableTypesResolve(t *testing.T) {
	t.Parallel()

	notifyTypes := []models.ConnectionType{
		models.ConnectionTypeSlack,
		models.ConnectionTypeDiscord,
		models.ConnectionTypeWebhook,
		models.ConnectionTypeEmail,
		models.ConnectionTypeGoogleChat,
		models.ConnectionTypeMattermost,
		models.ConnectionTypeMSTeams,
		models.ConnectionTypeMSTeamsBot,
		models.ConnectionTypeSlackWebhook,
		models.ConnectionTypeNtfy,
		models.ConnectionTypeWaha,
		models.ConnectionTypeMatrix,
		models.ConnectionTypePagerduty,
		models.ConnectionTypePushover,
		models.ConnectionTypeWebPush,
		models.ConnectionTypeTwilio,
		models.ConnectionTypeSMSFactor,
	}

	for _, connType := range notifyTypes {
		t.Run(string(connType), func(t *testing.T) {
			t.Parallel()
			r := require.New(t)

			r.True(models.CapabilitiesFor(connType).CanNotify, "precondition: %s must be CanNotify", connType)

			sender, ok := GetSender(connType)
			r.True(ok, "%s should resolve a sender", connType)
			r.NotNil(sender, "%s sender must not be nil", connType)
		})
	}
}

// TestGetSender_FreeboxIsNotASink is the data-driven regression: GetSender
// returns (nil, false) for Freebox purely because CanNotify is false — no
// type-specific branch is involved.
func TestGetSender_FreeboxIsNotASink(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	r.False(models.CapabilitiesFor(models.ConnectionTypeFreebox).CanNotify)

	sender, ok := GetSender(models.ConnectionTypeFreebox)
	r.False(ok, "freebox must not resolve a notification sender")
	r.Nil(sender, "freebox sender must be nil")
}

// TestGetSender_UnknownTypeReturnsFalse ensures an unrecognized type does not
// resolve a sender even though it defaults to CanNotify (there is no concrete
// sender implementation for it).
func TestGetSender_UnknownTypeReturnsFalse(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	sender, ok := GetSender(models.ConnectionType("some-future-type"))
	r.False(ok)
	r.Nil(sender)
}

// TestAcceptsEventType_CommentOptOut pins the registry's only comment opt-out:
// Twilio (SMS/voice) never receives `incident.comment`, every other notify
// type does, and no event type other than comment is filtered at all.
func TestAcceptsEventType_CommentOptOut(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	r.False(AcceptsEventType(models.ConnectionTypeTwilio, "incident.comment"),
		"twilio must be opted out of comment fan-out")

	// Twilio still receives every lifecycle event — the opt-out is per event
	// class, not a mute of the whole integration.
	for _, eventType := range []string{
		"incident.created", "incident.resolved", "incident.escalated", "incident.reopened",
	} {
		r.True(AcceptsEventType(models.ConnectionTypeTwilio, eventType), eventType)
	}

	// Everything else, including email, is in the default comment set.
	for _, connType := range []models.ConnectionType{
		models.ConnectionTypeSlack,
		models.ConnectionTypeDiscord,
		models.ConnectionTypeWebhook,
		models.ConnectionTypeEmail,
		models.ConnectionTypeGoogleChat,
		models.ConnectionTypeMattermost,
		models.ConnectionTypeMSTeams,
		models.ConnectionTypeMSTeamsBot,
		models.ConnectionTypeSlackWebhook,
		models.ConnectionTypeNtfy,
		models.ConnectionTypeWaha,
		models.ConnectionTypeMatrix,
		models.ConnectionTypePagerduty,
		models.ConnectionTypePushover,
		models.ConnectionTypeWebPush,
	} {
		r.True(AcceptsEventType(connType, "incident.comment"), string(connType))
	}
}

func TestGetSender_SlackWebhookResolvesToItsOwnSender(t *testing.T) {
	t.Parallel()

	sender, ok := GetSender(models.ConnectionTypeSlackWebhook)
	require.True(t, ok)
	require.IsType(t, &SlackWebhookSender{}, sender)
}

// Reminders skip paid SMS (Twilio) and PagerDuty, which re-notifies on its own;
// every chat channel gets them (spec 2026-10-12-16).
func TestAcceptsEventType_ReminderOptOut(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	r.False(AcceptsEventType(models.ConnectionTypeTwilio, "incident.reminder"))
	r.False(AcceptsEventType(models.ConnectionTypePagerduty, "incident.reminder"))
	r.True(AcceptsEventType(models.ConnectionTypeSlack, "incident.reminder"))
	r.True(AcceptsEventType(models.ConnectionTypeEmail, "incident.reminder"))

	// Positive control: PagerDuty still gets the lifecycle events.
	r.True(AcceptsEventType(models.ConnectionTypePagerduty, "incident.created"))
}

// TestGetSender_A2A covers the AI agent (A2A) channel: its own sender, acks on,
// comments and reminders off (spec 2026-10-18-02).
func TestGetSender_A2A(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	sender, ok := GetSender(models.ConnectionTypeA2A)
	r.True(ok)
	r.IsType(&A2ASender{}, sender)

	caps := CapabilitiesForSender(models.ConnectionTypeA2A)
	r.False(caps.NotifiesComments, "the agent's own comments must never loop back to it")
	r.False(caps.NotifiesReminders)
	r.True(caps.NotifiesAcks)

	r.False(AcceptsEventType(models.ConnectionTypeA2A, "incident.comment"))
	r.False(AcceptsEventType(models.ConnectionTypeA2A, "incident.reminder"))
	r.True(AcceptsEventType(models.ConnectionTypeA2A, "incident.acknowledged"))
	r.True(AcceptsEventType(models.ConnectionTypeA2A, "incident.created"))
}
