package dbcontract

import (
	"database/sql"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// runTeams pins the teams store (spec 2026-12-08-03): CRUD by UID and slug,
// idempotent membership, the link upsert, and what a member's rights are
// resolved from.
func runTeams(t *testing.T, fix *fixture) {
	t.Helper()

	ctx := t.Context()
	must := require.New(t)
	svc := fix.svc

	org := models.NewOrganization("teams-org", "Teams Org")
	must.NoError(svc.CreateOrganization(ctx, org))

	now := time.Now()
	newMember := func(email string) *models.User {
		user := models.NewUser(email)
		must.NoError(svc.CreateUser(ctx, user))

		member := models.NewOrganizationMember(org.UID, user.UID, models.MemberRoleViewer)
		member.JoinedAt = &now
		must.NoError(svc.CreateOrganizationMember(ctx, member))

		return user
	}

	alice := newMember("alice@acme.com")
	bob := newMember("bob@acme.com")

	group := models.NewCheckGroup(org.UID, "Core", "teams-core")
	must.NoError(svc.CreateCheckGroup(ctx, group))
	other := models.NewCheckGroup(org.UID, "Other", "teams-other")
	must.NoError(svc.CreateCheckGroup(ctx, other))

	team := models.NewTeam(org.UID, "Core team", "core-team")
	must.NoError(svc.CreateTeam(ctx, team))
	second := models.NewTeam(org.UID, "Another team", "another-team")
	must.NoError(svc.CreateTeam(ctx, second))

	t.Run("get_by_uid_and_slug", func(t *testing.T) {
		r := require.New(t)

		byUID, err := svc.GetTeam(ctx, org.UID, team.UID)
		r.NoError(err)
		r.Equal("core-team", byUID.Slug)

		bySlug, err := svc.GetTeam(ctx, org.UID, "core-team")
		r.NoError(err)
		r.Equal(team.UID, bySlug.UID)

		_, err = svc.GetTeam(ctx, fix.org.UID, "core-team")
		r.ErrorIs(err, sql.ErrNoRows, "a team belongs to one organization")

		teams, err := svc.ListTeams(ctx, org.UID)
		r.NoError(err)
		r.Len(teams, 2)
		r.Equal("Another team", teams[0].Name, "listed by name")
	})

	t.Run("update", func(t *testing.T) {
		r := require.New(t)

		name, description := "Core squad", "Owns the core"
		r.NoError(svc.UpdateTeam(ctx, team.UID, &models.TeamUpdate{Name: &name, Description: &description}))

		got, err := svc.GetTeam(ctx, org.UID, team.UID)
		r.NoError(err)
		r.Equal("Core squad", got.Name)
		r.Equal("core-team", got.Slug)
		r.NotNil(got.Description)
		r.Equal("Owns the core", *got.Description)
	})

	t.Run("members", func(t *testing.T) {
		r := require.New(t)

		added, err := svc.AddTeamMember(ctx, models.NewTeamMember(org.UID, team.UID, alice.UID))
		r.NoError(err)
		r.True(added)

		added, err = svc.AddTeamMember(ctx, models.NewTeamMember(org.UID, team.UID, alice.UID))
		r.NoError(err)
		r.False(added, "adding a member twice inserts nothing")

		_, err = svc.AddTeamMember(ctx, models.NewTeamMember(org.UID, second.UID, bob.UID))
		r.NoError(err)

		members, err := svc.ListTeamMembers(ctx, org.UID, team.UID)
		r.NoError(err)
		r.Len(members, 1)
		r.NotNil(members[0].User)
		r.Equal("alice@acme.com", members[0].User.Email)

		all, err := svc.ListTeamMembers(ctx, org.UID, "")
		r.NoError(err)
		r.Len(all, 2)
	})

	t.Run("links", func(t *testing.T) {
		r := require.New(t)

		r.NoError(svc.SetTeamLink(ctx, models.NewTeamLink(
			org.UID, team.UID, models.TeamEntityCheckGroup, group.UID, models.TeamAccessView)))
		r.NoError(svc.SetTeamLink(ctx, models.NewTeamLink(
			org.UID, team.UID, models.TeamEntityCheckGroup, group.UID, models.TeamAccessEdit)))
		r.NoError(svc.SetTeamLink(ctx, models.NewTeamLink(
			org.UID, second.UID, models.TeamEntityCheckGroup, other.UID, models.TeamAccessEdit)))

		links, err := svc.ListTeamLinks(ctx, org.UID, db.TeamLinkFilter{TeamUID: team.UID})
		r.NoError(err)
		r.Len(links, 1, "setting a link twice updates it")
		r.Equal(models.TeamAccessEdit, links[0].Access)

		onGroup, err := svc.ListTeamLinks(ctx, org.UID, db.TeamLinkFilter{
			EntityType: models.TeamEntityCheckGroup, EntityUID: other.UID,
		})
		r.NoError(err)
		r.Len(onGroup, 1)
		r.Equal(second.UID, onGroup[0].TeamUID)

		aliceLinks, err := svc.ListUserTeamLinks(ctx, org.UID, alice.UID, models.TeamEntityCheckGroup)
		r.NoError(err)
		r.Len(aliceLinks, 1)
		r.Equal(group.UID, aliceLinks[0].EntityUID)

		removed, err := svc.RemoveTeamLink(ctx, second.UID, models.TeamEntityCheckGroup, other.UID)
		r.NoError(err)
		r.True(removed)

		removed, err = svc.RemoveTeamLink(ctx, second.UID, models.TeamEntityCheckGroup, other.UID)
		r.NoError(err)
		r.False(removed)
	})

	t.Run("deleted_group_drops_its_links", func(t *testing.T) {
		r := require.New(t)

		doomed := models.NewCheckGroup(org.UID, "Doomed", "teams-doomed")
		r.NoError(svc.CreateCheckGroup(ctx, doomed))
		r.NoError(svc.SetTeamLink(ctx, models.NewTeamLink(
			org.UID, team.UID, models.TeamEntityCheckGroup, doomed.UID, models.TeamAccessEdit)))

		r.NoError(svc.DeleteCheckGroup(ctx, doomed.UID))

		links, err := svc.ListTeamLinks(ctx, org.UID, db.TeamLinkFilter{EntityUID: doomed.UID})
		r.NoError(err)
		r.Empty(links)
	})

	t.Run("remove_member", func(t *testing.T) {
		r := require.New(t)

		removed, err := svc.RemoveTeamMember(ctx, second.UID, bob.UID)
		r.NoError(err)
		r.True(removed)

		removed, err = svc.RemoveTeamMember(ctx, second.UID, bob.UID)
		r.NoError(err)
		r.False(removed)
	})

	t.Run("delete", func(t *testing.T) {
		r := require.New(t)

		r.NoError(svc.DeleteTeam(ctx, team.UID))

		_, err := svc.GetTeam(ctx, org.UID, team.UID)
		r.ErrorIs(err, sql.ErrNoRows)

		aliceLinks, err := svc.ListUserTeamLinks(ctx, org.UID, alice.UID, models.TeamEntityCheckGroup)
		r.NoError(err)
		r.Empty(aliceLinks, "a deleted team gives no right")

		// The slug of a deleted team is free again.
		r.NoError(svc.CreateTeam(ctx, models.NewTeam(org.UID, "Core team", "core-team")))
	})
}
