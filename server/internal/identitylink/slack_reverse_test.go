package identitylink_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/identitylink"
)

// TestSlackUserToMember covers the reverse lookup the Slack chat-ops writes
// rely on (spec 2026-11-29-04): a workspace-scoped `slack_user` contact links
// a Slack id to its member, the admin's mapping outranks it, an unknown id and
// an id claimed by two members both resolve to nobody.
func TestSlackUserToMember(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	org := models.NewOrganization("acme", "ACME")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	conn := models.NewIntegration(org.UID, models.ConnectionTypeSlack, "acme slack")
	conn.Settings = models.JSONMap{"team_id": "T-ACME", "access_token": "xoxb", "channel_id": "C-1"}
	r.NoError(dbSvc.CreateChannel(ctx, conn))

	member := func(email string) string {
		user := models.NewUser(email)
		r.NoError(dbSvc.CreateUser(ctx, user))
		r.NoError(dbSvc.CreateOrganizationMember(ctx, models.NewOrganizationMember(org.UID, user.UID, models.MemberRoleUser)))

		return user.UID
	}

	slackContact := func(userUID, slackID string) {
		team := "T-ACME"
		contact := models.NewUserContact(userUID, org.UID, models.UserContactTypeSlackUser, slackID, "Slack")
		contact.TeamID = &team
		r.NoError(dbSvc.UpsertUserContact(ctx, contact))
		r.NoError(dbSvc.EnsureUserNotificationRoute(ctx, userUID, org.UID, contact.UID))
	}

	alice := member("alice@acme.com")
	bob := member("bob@acme.com")
	carol := member("carol@acme.com")

	slackContact(alice, "U-ALICE")
	r.Equal(alice, identitylink.SlackUserToMember(ctx, dbSvc, conn, "U-ALICE"))
	r.Empty(identitylink.SlackUserToMember(ctx, dbSvc, conn, "U-NOBODY"))
	r.Empty(identitylink.SlackUserToMember(ctx, dbSvc, conn, ""))

	// Two members claiming one Slack id is ambiguous: nobody.
	slackContact(bob, "U-SHARED")
	slackContact(carol, "U-SHARED")
	r.Empty(identitylink.SlackUserToMember(ctx, dbSvc, conn, "U-SHARED"))

	// The admin's mapping wins over declared identities.
	r.NoError(dbSvc.UpsertUserIntegrationIdentity(ctx,
		models.NewUserIntegrationIdentity(org.UID, conn.UID, carol, "U-SHARED", "carol", models.IdentitySourceManual)))
	r.Equal(carol, identitylink.SlackUserToMember(ctx, dbSvc, conn, "U-SHARED"))

	// Another workspace's integration never matches.
	other := models.NewIntegration(org.UID, models.ConnectionTypeSlack, "other slack")
	other.Settings = models.JSONMap{"team_id": "T-OTHER", "access_token": "xoxb", "channel_id": "C-2"}
	r.NoError(dbSvc.CreateChannel(ctx, other))
	r.Empty(identitylink.SlackUserToMember(ctx, dbSvc, other, "U-ALICE"))
}
