package slack

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// linkSlackMember creates a SolidPing user with the given role in the org and
// links the Slack user slackID of the test workspace to it. It returns the
// user UID.
func linkSlackMember(
	t *testing.T, svc *Service, orgUID, email, slackID string, role models.MemberRole,
) string {
	t.Helper()

	r := require.New(t)
	ctx := t.Context()

	user := models.NewUser(email)
	r.NoError(svc.db.CreateUser(ctx, user))
	r.NoError(svc.db.CreateOrganizationMember(ctx, models.NewOrganizationMember(orgUID, user.UID, role)))

	team := msgTeamID
	contact := models.NewUserContact(user.UID, orgUID, models.UserContactTypeSlackUser, slackID, "Slack")
	contact.TeamID = &team
	r.NoError(svc.db.UpsertUserContact(ctx, contact))
	r.NoError(svc.db.EnsureUserNotificationRoute(ctx, user.UID, orgUID, contact.UID))

	return user.UID
}

// TestAcknowledgeButtonActsAsTheLinkedWriter: the Acknowledge button cancels
// the escalation, so like Resolve next to it, it acts as the linked SolidPing
// user with that user's role. A Slack user linked to nobody, a viewer and a
// removed member are refused ephemerally: the service is never called and the
// alert message is left as it is. A linked `user` acks as their account, and
// the message is rewritten.
func TestAcknowledgeButtonActsAsTheLinkedWriter(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()

	h, svc, org := solidpingSetup(t)
	calls := coverFakeSlack(t, svc)

	writerUID := linkSlackMember(t, svc, org.UID, "writer@acme.com", "U-WRITER", models.MemberRoleUser)
	linkSlackMember(t, svc, org.UID, "viewer@acme.com", "U-VIEWER", models.MemberRoleViewer)
	removedUID := linkSlackMember(t, svc, org.UID, "gone@acme.com", "U-GONE", models.MemberRoleUser)

	removed, err := svc.db.GetMemberByUserAndOrg(ctx, removedUID, org.UID)
	r.NoError(err)
	r.NoError(svc.db.DeleteOrganizationMember(ctx, removed.UID))

	chk := models.NewCheck(org.UID, "api", "http")
	r.NoError(svc.db.CreateCheck(ctx, chk))

	fake := &coverIncidentSvc{incident: models.NewIncident(org.UID, chk.UID, time.Now(), "down"), check: chk}
	svc.incidentsService = fake

	press := func(user string) *MessageResponse {
		resp, pressErr := h.handleInteraction(ctx, &Interaction{
			Type: "block_actions", Team: Team{ID: msgTeamID}, User: User{ID: user, Username: user + "-name"},
			Channel: Channel{ID: msgChannel}, Message: &InteractionMessage{Ts: "1.1"},
			Actions: []InteractionAction{{ActionID: "acknowledge_incident", Value: fake.incident.UID}},
		})
		r.NoError(pressErr)
		r.NotNil(resp)

		return resp
	}

	refusals := map[string]string{
		"U-STRANGER": "Account → Notifications",
		"U-VIEWER":   "read-only",
		// The identity link only resolves to live members, so a removed member
		// reads as unlinked.
		"U-GONE": "not linked to a SolidPing user",
	}
	for user, want := range refusals {
		resp := press(user)
		r.Equal(ResponseTypeEphemeral, resp.ResponseType, user)
		r.False(resp.ReplaceOriginal, user)
		r.Contains(resp.Text, want, user)
	}

	r.Empty(fake.ackActors, "a refused press must never reach the service")
	r.Zero(calls["/chat.postMessage"], "a refused press must post no acknowledgment reply")

	resp := press("U-WRITER")
	r.True(resp.ReplaceOriginal, "the alert message is rewritten as acknowledged")
	r.Contains(resp.Text+attachmentText(resp), "acknowledged")
	r.Equal([]models.ChatActor{{
		UserUID: writerUID, SlackUserID: "U-WRITER", SlackUsername: "U-WRITER-name", SlackTeamID: msgTeamID,
	}}, fake.ackActors, "the ack runs as the linked SolidPing user, with the Slack author kept")
	r.Equal(1, calls["/chat.postMessage"], "the thread hears who acknowledged")
}
