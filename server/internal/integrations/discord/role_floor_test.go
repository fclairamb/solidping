package discord

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/audit"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/checks"
)

// linkDiscordMember creates a member of orgUID with role, bound to the
// Discord account discordID through a Discord sign-in, and returns its uid.
func linkDiscordMember(
	t *testing.T, svc *Service, orgUID, email, discordID string, role models.MemberRole,
) string {
	t.Helper()

	r := require.New(t)
	ctx := t.Context()

	user := models.NewUser(email)
	r.NoError(svc.db.CreateUser(ctx, user))
	r.NoError(svc.db.CreateOrganizationMember(ctx, models.NewOrganizationMember(orgUID, user.UID, role)))
	r.NoError(svc.db.CreateUserProvider(ctx, models.NewUserProvider(user.UID, models.ProviderTypeDiscord, discordID)))

	return user.UID
}

// floorEnv is a connected guild with D-WRITER (`user`), D-VIEWER (viewer),
// D-ADMIN (admin), D-GONE (bound, then removed from the org) and D-STRANGER
// (bound to nobody).
type floorEnv struct {
	svc       *Service
	org       *models.Organization
	guild     string
	writerUID string
	adminUID  string
}

func newFloorEnv(t *testing.T) *floorEnv {
	t.Helper()

	r := require.New(t)
	ctx, svc, _, orgUID, fake := installedServiceWithDiscord(t)

	org, err := svc.db.GetOrganization(ctx, orgUID)
	r.NoError(err)

	env := &floorEnv{svc: svc, org: org, guild: fake.guild.ID}
	env.writerUID = linkDiscordMember(t, svc, orgUID, "writer@acme.com", "D-WRITER", models.MemberRoleUser)
	env.adminUID = linkDiscordMember(t, svc, orgUID, "admin@acme.com", "D-ADMIN", models.MemberRoleAdmin)
	linkDiscordMember(t, svc, orgUID, "viewer@acme.com", "D-VIEWER", models.MemberRoleViewer)
	goneUID := linkDiscordMember(t, svc, orgUID, "gone@acme.com", "D-GONE", models.MemberRoleUser)

	gone, err := svc.db.GetMemberByUserAndOrg(ctx, goneUID, orgUID)
	r.NoError(err)
	r.NoError(svc.db.DeleteOrganizationMember(ctx, gone.UID))

	return env
}

func (e *floorEnv) run(t *testing.T, discordUser, command, sub string, args ...string) *CommandResponse {
	t.Helper()

	resp, err := DispatchCommand(t.Context(), e.svc, &Command{
		GuildID: e.guild, ChannelID: "C-ALERTS", UserID: discordUser, UserName: discordUser + "-name",
		Command: command, Subcommand: sub, Args: args,
	})
	require.NoError(t, err)
	require.NotNil(t, resp)

	return resp
}

func (e *floorEnv) checkSlugs(t *testing.T) []string {
	t.Helper()

	listed, err := e.svc.checksService.ListChecks(t.Context(), e.org.Slug, checks.ListChecksOptions{})
	require.NoError(t, err)

	slugs := make([]string, 0, len(listed.Data))
	for i := range listed.Data {
		if listed.Data[i].Slug != nil {
			slugs = append(slugs, *listed.Data[i].Slug)
		}
	}

	return slugs
}

func (e *floorEnv) defaultChannel(t *testing.T) string {
	t.Helper()

	conn, err := e.svc.GetConnectionByGuildID(t.Context(), e.guild)
	require.NoError(t, err)

	settings, err := models.DiscordSettingsFromJSONMap(conn.Settings)
	require.NoError(t, err)

	return settings.ChannelID
}

func (e *floorEnv) events(t *testing.T, eventType models.EventType) []*models.Event {
	t.Helper()

	events, err := e.svc.db.ListEvents(t.Context(), &models.ListEventsFilter{
		OrganizationUID: e.org.UID, EventTypes: []models.EventType{eventType},
	})
	require.NoError(t, err)

	return events
}

// floorRefusals maps each refused Discord user to a fragment of its refusal
// for a `user`-floor command. A removed member is not bound to a live member
// any more, so it reads as unlinked.
func floorRefusals() map[string]string {
	return map[string]string{
		"D-STRANGER": "not linked to a SolidPing user",
		"D-VIEWER":   "read-only",
		"D-GONE":     "not linked to a SolidPing user",
	}
}

// TestChecksRemoveNeedsBoundWriter: `checks rm` from anyone in the guild used
// to delete the check (security finding BD2). A Discord user bound to nobody,
// a viewer and a removed member are refused and the check stays; a bound
// `user` removes it, and the audit trail names both accounts.
func TestChecksRemoveNeedsBoundWriter(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	env := newFloorEnv(t)
	seedCheck(t.Context(), t, env.svc, env.org.UID, "api")

	for user, refusal := range floorRefusals() {
		resp := env.run(t, user, cmdChecks, subRm, "api")
		r.True(resp.Ephemeral, user)
		r.Contains(resp.Text, refusal, user)
		r.Contains(env.checkSlugs(t), "api", "the check must survive %s", user)
	}

	resp := env.run(t, "D-WRITER", cmdChecks, "remove", "api")
	r.Contains(resp.Text, "removed")
	r.NotContains(env.checkSlugs(t), "api")

	deleted := env.events(t, models.EventTypeCheckDeleted)
	r.Len(deleted, 1)
	r.NotNil(deleted[0].ActorUID)
	r.Equal(env.writerUID, *deleted[0].ActorUID)

	origin, ok := deleted[0].Payload[audit.PayloadKeyChatOrigin].(map[string]any)
	r.True(ok, "the event must carry the Discord author")
	r.Equal("discord", origin["platform"])
	r.Equal("D-WRITER", origin["user_id"])
	r.Equal(env.guild, origin["workspace_id"])
}

// TestChecksAddNeedsBoundWriter: `checks add` and the `check` shorthand spend
// the org's quota, so a viewer and an unbound user are refused and nothing is
// created. A bound `user` creates the check, attributed to them.
func TestChecksAddNeedsBoundWriter(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	env := newFloorEnv(t)

	for user, refusal := range floorRefusals() {
		r.Contains(env.run(t, user, cmdChecks, subAdd, "acme.com").Text, refusal, user)
		r.Contains(env.run(t, user, cmdCheck, "", "acme.com").Text, refusal, user)
	}

	r.Empty(env.checkSlugs(t))
	r.Empty(env.events(t, models.EventTypeCheckCreated))

	r.Contains(env.run(t, "D-WRITER", cmdChecks, subAdd, "acme.com").Text, "created")
	r.Len(env.checkSlugs(t), 1)

	created := env.events(t, models.EventTypeCheckCreated)
	r.Len(created, 1)
	r.Equal(env.writerUID, *created[0].ActorUID)
}

// TestConfigDefaultChannelNeedsAdmin: re-pointing the org's alerts is an admin
// action. A bound `user` and an unbound user are refused and the channel is
// unchanged; an admin moves it, and the change lands in the audit trail.
func TestConfigDefaultChannelNeedsAdmin(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	env := newFloorEnv(t)

	resp := env.run(t, "D-WRITER", cmdConfig, subDefaultChannel, "<#C-GENERAL>")
	r.True(resp.Ephemeral)
	r.Contains(resp.Text, "not enough")
	r.Contains(resp.Text, "`admin`")
	r.Contains(env.run(t, "D-STRANGER", cmdConfig, subDefaultChannel, "<#C-GENERAL>").Text,
		"not linked to a SolidPing user")
	r.Equal("C-ALERTS", env.defaultChannel(t))

	r.Contains(env.run(t, "D-ADMIN", cmdConfig, subDefaultChannel, "<#C-GENERAL>").Text, "C-GENERAL")
	r.Equal("C-GENERAL", env.defaultChannel(t))

	updated := env.events(t, models.EventTypeIntegrationUpdated)
	r.Len(updated, 1)
	r.Equal(env.adminUID, *updated[0].ActorUID)
	r.Equal([]any{"channel_id"}, updated[0].Payload[audit.PayloadKeyChangedFields])

	origin, ok := updated[0].Payload[audit.PayloadKeyChatOrigin].(map[string]any)
	r.True(ok)
	r.Equal("D-ADMIN", origin["user_id"])
}

// TestCommentNeedsBoundWriter: a comment lands in the incident timeline, so an
// unbound guild user is refused before the incident is even looked up.
func TestCommentNeedsBoundWriter(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc, incidents, orgUID := installedService(t)
	linkDiscordMember(t, svc, orgUID, "viewer@acme.com", "D-VIEWER", models.MemberRoleViewer)

	for _, user := range []string{"D-STRANGER", "D-VIEWER"} {
		resp, err := DispatchCommand(ctx, svc, &Command{
			Command: cmdComment, GuildID: "G-ACME", UserID: user, Args: []string{"#1", "hello"},
		})
		r.NoError(err)
		r.Contains(resp.Text, "🔒")
	}

	r.Empty(incidents.CommentIncident())
}

// TestReadCommandsStayOpen: listing checks and incidents and the help text
// need no SolidPing account.
func TestReadCommandsStayOpen(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	env := newFloorEnv(t)
	seedCheck(t.Context(), t, env.svc, env.org.UID, "api")

	r.Contains(env.run(t, "D-STRANGER", cmdChecks, subList).Text, "`api`")
	r.Contains(env.run(t, "D-STRANGER", cmdIncidents, "").Text, "No incidents")
	r.Contains(env.run(t, "D-STRANGER", cmdHelp, "").Text, "SolidPing commands")
}

// TestServiceWritesNeedAMember is the defense in depth: the service methods
// refuse an actor that is not a joined member with the floor role, whatever
// transport called them.
func TestServiceWritesNeedAMember(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	env := newFloorEnv(t)
	seedCheck(ctx, t, env.svc, env.org.UID, "api")

	nobody := models.ChatActor{Author: &models.ChatAuthor{UserID: "D-STRANGER"}}
	writer := models.ChatActor{UserUID: env.writerUID, Author: &models.ChatAuthor{UserID: "D-WRITER"}}

	_, err := env.svc.CreateCheck(ctx, env.guild, nobody, "https://acme.com")
	r.ErrorIs(err, ErrChatNotMember)
	r.ErrorIs(env.svc.DeleteCheck(ctx, env.guild, nobody, "api"), ErrChatNotMember)
	r.ErrorIs(env.svc.SetDefaultChannel(ctx, env.guild, nobody, "C-GENERAL", false), ErrChatNotMember)
	r.ErrorIs(env.svc.SetDefaultChannel(ctx, env.guild, writer, "C-GENERAL", false), ErrChatRoleTooLow)

	r.Contains(env.checkSlugs(t), "api")
	r.Equal("C-ALERTS", env.defaultChannel(t))
}
