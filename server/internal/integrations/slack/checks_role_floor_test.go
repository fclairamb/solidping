package slack

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/checks"
)

// checksFloorEnv is a connected workspace with four Slack users: U-WRITER
// (linked, `user` role), U-VIEWER (linked, viewer), U-GONE (linked, then
// removed from the org) and U-STRANGER (linked to nobody).
type checksFloorEnv struct {
	h         *Handler
	svc       *Service
	org       *models.Organization
	writerUID string
	viewerUID string
	replies   []string
}

func newChecksFloorEnv(t *testing.T) *checksFloorEnv {
	t.Helper()

	r := require.New(t)
	ctx := t.Context()

	h, svc, org := solidpingSetup(t)
	coverFakeSlack(t, svc)

	env := &checksFloorEnv{h: h, svc: svc, org: org}

	h.respond = func(msg *MessageResponse) error {
		var text strings.Builder

		text.WriteString(msg.Text)

		for i := range msg.Blocks {
			if msg.Blocks[i].Text != nil {
				text.WriteString("\n" + msg.Blocks[i].Text.Text)
			}
		}

		env.replies = append(env.replies, text.String())

		return nil
	}

	env.writerUID = linkSlackMember(t, svc, org.UID, "writer@acme.com", "U-WRITER", models.MemberRoleUser)
	env.viewerUID = linkSlackMember(t, svc, org.UID, "viewer@acme.com", "U-VIEWER", models.MemberRoleViewer)
	removedUID := linkSlackMember(t, svc, org.UID, "gone@acme.com", "U-GONE", models.MemberRoleUser)

	removed, err := svc.db.GetMemberByUserAndOrg(ctx, removedUID, org.UID)
	r.NoError(err)
	r.NoError(svc.db.DeleteOrganizationMember(ctx, removed.UID))

	return env
}

// floorRefusals maps each refused Slack user to a fragment of its refusal.
// The identity link only resolves to live members, so a removed member reads
// as unlinked.
func floorRefusals() map[string]string {
	return map[string]string{
		"U-STRANGER": "not linked to a SolidPing user",
		"U-VIEWER":   "read-only",
		"U-GONE":     "not linked to a SolidPing user",
	}
}

// mention runs `@solidping <text>` as slackUser and returns the reply.
func (e *checksFloorEnv) mention(t *testing.T, slackUser, text string) string {
	t.Helper()

	e.replies = nil
	ev := &Event{TeamID: msgTeamID, Event: EventPayload{Channel: msgChannel, Ts: "1.1", User: slackUser}}
	require.NoError(t, e.h.handleMentionCommand(t.Context(), ev, ParseMentionText(text)))
	require.Len(t, e.replies, 1)

	return e.replies[0]
}

// slash runs `/solidping <text>` as slackUser (no response_url, so the reply
// is synchronous) and returns it.
func (e *checksFloorEnv) slash(t *testing.T, slackUser, text string) *MessageResponse {
	t.Helper()

	cmd := solidpingCmd(text)
	cmd.UserID = slackUser
	cmd.UserName = slackUser + "-name"

	resp, err := e.h.handleSolidpingCommand(t.Context(), cmd)
	require.NoError(t, err)
	require.NotNil(t, resp)

	return resp
}

func (e *checksFloorEnv) checkSlugs(t *testing.T) []string {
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

// TestChecksRemoveNeedsLinkedWriter: `@solidping checks rm` deletes a check
// of the org, so an unlinked Slack user, a viewer and a removed member are
// refused and the check stays. A linked `user` removes it.
func TestChecksRemoveNeedsLinkedWriter(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	env := newChecksFloorEnv(t)
	r.NoError(env.svc.db.CreateCheck(t.Context(), models.NewCheck(env.org.UID, "api", "http")))

	for user, want := range floorRefusals() {
		reply := env.mention(t, user, "checks rm api")
		r.Contains(reply, want, user)
		r.NotContains(reply, "removed", user)
		r.Equal([]string{"api"}, env.checkSlugs(t), "%s must not delete the check", user)
	}

	r.Contains(env.mention(t, "U-WRITER", "checks rm api"), "Check `api` removed")
	r.Empty(env.checkSlugs(t))
}

// TestChecksAddNeedsLinkedWriter: `@solidping checks add` and its
// `/solidping create` alias create a check in the org; only a linked `user`
// may.
func TestChecksAddNeedsLinkedWriter(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	env := newChecksFloorEnv(t)

	for user, want := range floorRefusals() {
		reply := env.mention(t, user, "checks add https://acme.com")
		r.Contains(reply, want, user)
		r.NotContains(reply, "added", user)

		resp := env.slash(t, user, "create https://acme.com")
		r.Equal(ResponseTypeEphemeral, resp.ResponseType, user)
		r.Contains(resp.Text, want, user)
	}

	r.Empty(env.checkSlugs(t), "a refused author must create no check")

	r.Contains(env.mention(t, "U-WRITER", "checks add https://acme.com"), "added")
	r.Contains(env.slash(t, "U-WRITER", "create https://acme.org").Text, "added")
	r.Len(env.checkSlugs(t), 2)
}

// TestSolidpingCheckNeedsLinkedWriter: `/solidping check <url>` is refused
// synchronously (before the ACK) for anyone but a linked `user`.
func TestSolidpingCheckNeedsLinkedWriter(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	env := newChecksFloorEnv(t)

	for user, want := range floorRefusals() {
		resp := env.slash(t, user, "check https://acme.com")
		r.Equal(ResponseTypeEphemeral, resp.ResponseType, user)
		r.Contains(resp.Text, want, user)
	}

	r.Empty(env.checkSlugs(t), "a refused author must create no check")

	resp := env.slash(t, "U-WRITER", "check https://acme.com")
	r.Equal(ResponseTypeInChannel, resp.ResponseType)
	r.Contains(resp.Text, "Check created")
	r.Len(env.checkSlugs(t), 1)
}

// TestConfigDefaultChannelNeedsLinkedWriter: `config default-channel`
// rewires where the org's alerts go. It takes the same floor as editing the
// integration in the dashboard (`user`), so the default channel only moves
// for a linked `user`.
func TestConfigDefaultChannelNeedsLinkedWriter(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	env := newChecksFloorEnv(t)

	defaultChannel := func() string {
		conn, err := env.svc.GetConnectionByTeamID(t.Context(), msgTeamID)
		r.NoError(err)
		settings, err := Settings(t.Context(), env.svc.creds, conn)
		r.NoError(err)

		return settings.ChannelID
	}

	before := defaultChannel()
	r.NotEqual("C-NEW", before)

	for user, want := range floorRefusals() {
		reply := env.mention(t, user, "config default-channel <#C-NEW|alerts>")
		r.Contains(reply, want, user)
		r.Equal(before, defaultChannel(), "%s must not move the default channel", user)

		resp := env.slash(t, user, "config default-channel <#C-NEW|alerts>")
		r.Contains(resp.Text, want, user)
		r.Equal(before, defaultChannel(), "%s must not move the default channel", user)
	}

	r.Contains(env.mention(t, "U-WRITER", "config default-channel <#C-NEW|alerts>"), "Default channel updated")
	r.Equal("C-NEW", defaultChannel())
}

// TestChecksListStaysOpen documents the read decision: `checks list` shows
// what the org already posts into the workspace, so an unlinked Slack user
// still gets the answer.
func TestChecksListStaysOpen(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	env := newChecksFloorEnv(t)
	r.NoError(env.svc.db.CreateCheck(t.Context(), models.NewCheck(env.org.UID, "api", "http")))

	reply := env.mention(t, "U-STRANGER", "checks list")
	r.Contains(reply, "api")
	r.NotContains(reply, ":lock:")
}

// TestServiceCheckHelpersRefuseWithoutWriter: the service helpers re-check
// the actor, so an entry point that forgets the handler gate still cannot
// create or delete a check.
func TestServiceCheckHelpersRefuseWithoutWriter(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	env := newChecksFloorEnv(t)
	r.NoError(env.svc.db.CreateCheck(ctx, models.NewCheck(env.org.UID, "api", "http")))

	_, err := env.svc.CreateCheck(ctx, msgTeamID, models.ChatActor{}, "https://acme.com")
	r.ErrorIs(err, ErrChatNotMember)

	_, err = env.svc.CreateCheckWithOptions(ctx, msgTeamID,
		models.ChatActor{UserUID: env.viewerUID}, "https://acme.com", "", "")
	r.ErrorIs(err, ErrChatRoleTooLow)

	r.ErrorIs(env.svc.DeleteCheck(ctx, msgTeamID, models.ChatActor{}, "api"), ErrChatNotMember)
	r.ErrorIs(env.svc.DeleteCheck(ctx, msgTeamID, models.ChatActor{UserUID: env.viewerUID}, "api"), ErrChatRoleTooLow)
	r.Equal([]string{"api"}, env.checkSlugs(t))

	r.NoError(env.svc.DeleteCheck(ctx, msgTeamID, models.ChatActor{UserUID: env.writerUID}, "api"))
	r.Empty(env.checkSlugs(t))
}
