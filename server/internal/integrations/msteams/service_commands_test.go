package msteams

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/audit"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// linkedTenant sets up an org whose tenant is linked and whose bot has one
// captured channel, which is the state every command below assumes.
func linkedTenant(ctx context.Context, t *testing.T, svc *Service, slug string) *models.Organization {
	t.Helper()

	orgUID, code := startLinkFor(ctx, t, svc, slug)

	_, err := svc.LinkTenant(ctx, code, messageActivity(testTenantID, "19:channel-a", ""))
	require.NoError(t, err)

	org, err := svc.db.GetOrganization(ctx, orgUID)
	require.NoError(t, err)

	return org
}

// runCommand dispatches an @mention command and returns the connector's
// recorded replies.
func runCommand(ctx context.Context, t *testing.T, svc *Service, text string) {
	t.Helper()

	require.NoError(t, DispatchActivity(ctx, svc,
		messageActivity(testTenantID, "19:channel-a", "<at>SolidPing</at> "+text)))
}

// seedCheck creates a check in org directly, since `checks add` is refused
// from Teams (security finding BD2).
func seedCheck(ctx context.Context, t *testing.T, svc *Service, orgUID, slug string) {
	t.Helper()

	require.NoError(t, svc.db.CreateCheck(ctx, models.NewCheck(orgUID, slug, "http")))
}

// teamsMember creates a joined member of org with role and returns the actor a
// Teams command would carry once Teams senders can be mapped to members.
func teamsMember(
	ctx context.Context, t *testing.T, svc *Service, orgUID, email string, role models.MemberRole,
) models.ChatActor {
	t.Helper()

	user := models.NewUser(email)
	require.NoError(t, svc.db.CreateUser(ctx, user))
	require.NoError(t, svc.db.CreateOrganizationMember(ctx, models.NewOrganizationMember(orgUID, user.UID, role)))

	return models.ChatActor{UserUID: user.UID, Author: &models.ChatAuthor{
		Platform: string(models.ConnectionTypeMSTeamsBot), UserID: "aad-" + email, WorkspaceID: testTenantID,
	}}
}

// TestCommand_MutatingCommandsAreRefused: anyone in the tenant can message the
// bot, and Teams senders cannot be mapped to a SolidPing member yet, so
// `checks add`, `checks rm` and `config default-channel` are refused with a
// pointer to the dashboard and change nothing (security finding BD2). Before
// the fix, `checks rm` deleted the check for any sender.
func TestCommand_MutatingCommandsAreRefused(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc, connector := setupService(t)

	org := linkedTenant(ctx, t, svc, "teams-cmd-floor")
	seedCheck(ctx, t, svc, org.UID, "precious")

	_, err := svc.HandleInstall(ctx, installActivity(testTenantID, "19:channel-b", InstallActionAdd))
	r.NoError(err)

	for _, text := range []string{
		"checks rm precious",
		"checks delete precious",
		"checks add https://example.com -slug sneaky",
		"checks add",
		"config default-channel",
		"config default-channel 19:channel-b",
	} {
		activity := messageActivity(testTenantID, "19:channel-b", "<at>SolidPing</at> "+text)
		r.NoError(DispatchActivity(ctx, svc, activity))

		calls := connector.recorded()
		r.NotEmpty(calls, text)
		card := cardJSON(t, calls[len(calls)-1])
		r.Contains(card, "cannot tell which SolidPing user you are", text)
		r.Contains(card, "/orgs/teams-cmd-floor/", "the refusal points to the dashboard: %s", text)
	}

	check, err := svc.db.GetCheckByUidOrSlug(ctx, org.UID, "precious")
	r.NoError(err)
	r.NotNil(check, "the check must survive")

	sneaky, err := svc.db.GetCheckByUidOrSlug(ctx, org.UID, "sneaky")
	r.True(err != nil || sneaky == nil, "no check may be created")

	conn, err := svc.GetConnectionByTenantID(ctx, testTenantID)
	r.NoError(err)

	settings, err := models.MSTeamsBotSettingsFromJSONMap(conn.Settings)
	r.NoError(err)
	r.Equal("19:channel-a", settings.ChannelID, "the default channel must not move")
}

// TestService_CreateCheckNeedsAWriter is the defense in depth: the service
// refuses an actor with no member behind it, or a viewer, whatever transport
// calls it. A joined `user` creates the check in the linked org, and the audit
// trail names the member and the Teams author.
func TestService_CreateCheckNeedsAWriter(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc, _ := setupService(t)

	org := linkedTenant(ctx, t, svc, "teams-svc-add")
	other := models.NewOrganization("teams-svc-other", "")
	r.NoError(svc.db.CreateOrganization(ctx, other))

	viewer := teamsMember(ctx, t, svc, org.UID, "viewer@acme.com", models.MemberRoleViewer)
	writer := teamsMember(ctx, t, svc, org.UID, "writer@acme.com", models.MemberRoleUser)
	outsider := teamsMember(ctx, t, svc, other.UID, "outsider@acme.com", models.MemberRoleAdmin)

	_, err := svc.CreateCheckWithOptions(ctx, testTenantID, models.ChatActor{}, "https://example.com", "a", "")
	r.ErrorIs(err, ErrChatNotMember)
	_, err = svc.CreateCheckWithOptions(ctx, testTenantID, outsider, "https://example.com", "a", "")
	r.ErrorIs(err, ErrChatNotMember)
	_, err = svc.CreateCheckWithOptions(ctx, testTenantID, viewer, "https://example.com", "a", "")
	r.ErrorIs(err, ErrChatRoleTooLow)

	result, err := svc.CreateCheckWithOptions(ctx, testTenantID, writer, "https://example.com", "my-check", "")
	r.NoError(err)
	r.Equal("my-check", result.Slug)

	mine, err := svc.db.GetCheckByUidOrSlug(ctx, org.UID, "my-check")
	r.NoError(err)
	r.NotNil(mine)
	r.Equal("https://example.com", mine.Config["url"])

	theirs, err := svc.db.GetCheckByUidOrSlug(ctx, other.UID, "my-check")
	r.True(err != nil || theirs == nil, "the check must not be visible to another org")

	events, err := svc.db.ListEvents(ctx, &models.ListEventsFilter{
		OrganizationUID: org.UID, EventTypes: []models.EventType{models.EventTypeCheckCreated},
	})
	r.NoError(err)
	r.Len(events, 1)
	r.Equal(writer.UserUID, *events[0].ActorUID)

	origin, ok := events[0].Payload[audit.PayloadKeyChatOrigin].(map[string]any)
	r.True(ok)
	r.Equal("aad-writer@acme.com", origin["user_id"])
}

// TestService_DeleteCheckNeedsAWriter: same floor for deletion.
func TestService_DeleteCheckNeedsAWriter(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc, _ := setupService(t)

	org := linkedTenant(ctx, t, svc, "teams-svc-rm")
	seedCheck(ctx, t, svc, org.UID, "doomed")

	viewer := teamsMember(ctx, t, svc, org.UID, "viewer@acme.com", models.MemberRoleViewer)
	writer := teamsMember(ctx, t, svc, org.UID, "writer@acme.com", models.MemberRoleUser)

	r.ErrorIs(svc.DeleteCheck(ctx, testTenantID, models.ChatActor{}, "doomed"), ErrChatNotMember)
	r.ErrorIs(svc.DeleteCheck(ctx, testTenantID, viewer, "doomed"), ErrChatRoleTooLow)

	check, err := svc.db.GetCheckByUidOrSlug(ctx, org.UID, "doomed")
	r.NoError(err)
	r.NotNil(check)

	r.Error(svc.DeleteCheck(ctx, testTenantID, writer, "no-such-check"))
	r.NoError(svc.DeleteCheck(ctx, testTenantID, writer, "doomed"))

	gone, err := svc.db.GetCheckByUidOrSlug(ctx, org.UID, "doomed")
	r.True(err != nil || gone == nil, "the check must be gone")
}

// TestCommand_ChecksListShowsChecks exercises the read path, which stays open
// to anyone in the tenant.
func TestCommand_ChecksListShowsChecks(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc, connector := setupService(t)

	org := linkedTenant(ctx, t, svc, "teams-cmd-list")
	seedCheck(ctx, t, svc, org.UID, "listed-check")

	runCommand(ctx, t, svc, "checks list")

	calls := connector.recorded()
	r.NotEmpty(calls)
	r.Contains(cardJSON(t, calls[len(calls)-1]), "listed-check")
}

// TestCommand_ChecksListEmpty covers the empty state.
func TestCommand_ChecksListEmpty(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc, connector := setupService(t)

	linkedTenant(ctx, t, svc, "teams-cmd-empty")

	runCommand(ctx, t, svc, "checks list")

	r.True(connector.containsText("No checks found"))
}

// TestCommand_ResultsForKnownCheck exercises the results command against a
// real, existing check — proving the tenant → org → check resolution chain
// works end to end rather than erroring out.
func TestCommand_ResultsForKnownCheck(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc, connector := setupService(t)

	org := linkedTenant(ctx, t, svc, "teams-cmd-res")
	seedCheck(ctx, t, svc, org.UID, "res-check")

	runCommand(ctx, t, svc, "results -check res-check")

	calls := connector.recorded()
	r.NotEmpty(calls)

	last := calls[len(calls)-1].Activity.Text
	r.Contains(last, "res-check")
	r.NotContains(last, "not found", "the check must resolve, whatever its result history")
}

// TestCommand_ResultsUnknownCheck covers the not-found path.
func TestCommand_ResultsUnknownCheck(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc, connector := setupService(t)

	linkedTenant(ctx, t, svc, "teams-cmd-res404")

	runCommand(ctx, t, svc, "results -check nope")

	calls := connector.recorded()
	r.Contains(cardJSON(t, calls[len(calls)-1]), "not found")
}
