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
// teamsEnv is an org of its own with two viewers, two groups and two teams.
type teamsEnv struct {
	org          *models.Organization
	alice, bob   *models.User
	group, other *models.CheckGroup
	team, second *models.Team
}

func newTeamsEnv(t *testing.T, fix *fixture) *teamsEnv {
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

	return &teamsEnv{org: org, alice: alice, bob: bob, group: group, other: other, team: team, second: second}
}

func runTeams(t *testing.T, fix *fixture) {
	t.Helper()

	env := newTeamsEnv(t, fix)

	t.Run("get_by_uid_and_slug", func(t *testing.T) { teamsGetByUIDAndSlug(t, fix, env) })
	t.Run("update", func(t *testing.T) { teamsUpdate(t, fix, env) })
	t.Run("members", func(t *testing.T) { teamsMembers(t, fix, env) })
	t.Run("links", func(t *testing.T) { teamsLinks(t, fix, env) })
	t.Run("deleted_group_drops_its_links", func(t *testing.T) { teamsDeletedGroupDropsItsLinks(t, fix, env) })
	t.Run("remove_member", func(t *testing.T) { teamsRemoveMember(t, fix, env) })
	t.Run("delete", func(t *testing.T) { teamsDelete(t, fix, env) })
}

func teamsGetByUIDAndSlug(t *testing.T, fix *fixture, env *teamsEnv) {
	t.Helper()

	ctx := t.Context()
	svc := fix.svc
	org := env.org
	team := env.team
	must := require.New(t)

	byUID, err := svc.GetTeam(ctx, org.UID, team.UID)
	must.NoError(err)
	must.Equal("core-team", byUID.Slug)

	bySlug, err := svc.GetTeam(ctx, org.UID, "core-team")
	must.NoError(err)
	must.Equal(team.UID, bySlug.UID)

	_, err = svc.GetTeam(ctx, fix.org.UID, "core-team")
	must.ErrorIs(err, sql.ErrNoRows, "a team belongs to one organization")

	teams, err := svc.ListTeams(ctx, org.UID)
	must.NoError(err)
	must.Len(teams, 2)
	must.Equal("Another team", teams[0].Name, "listed by name")
}

func teamsUpdate(t *testing.T, fix *fixture, env *teamsEnv) {
	t.Helper()

	ctx := t.Context()
	svc := fix.svc
	org := env.org
	team := env.team
	must := require.New(t)

	name, description := "Core squad", "Owns the core"
	must.NoError(svc.UpdateTeam(ctx, team.UID, &models.TeamUpdate{Name: &name, Description: &description}))

	got, err := svc.GetTeam(ctx, org.UID, team.UID)
	must.NoError(err)
	must.Equal("Core squad", got.Name)
	must.Equal("core-team", got.Slug)
	must.NotNil(got.Description)
	must.Equal("Owns the core", *got.Description)
}

func teamsMembers(t *testing.T, fix *fixture, env *teamsEnv) {
	t.Helper()

	ctx := t.Context()
	svc := fix.svc
	org := env.org
	alice := env.alice
	bob := env.bob
	team := env.team
	second := env.second
	must := require.New(t)

	added, err := svc.AddTeamMember(ctx, models.NewTeamMember(org.UID, team.UID, alice.UID))
	must.NoError(err)
	must.True(added)

	added, err = svc.AddTeamMember(ctx, models.NewTeamMember(org.UID, team.UID, alice.UID))
	must.NoError(err)
	must.False(added, "adding a member twice inserts nothing")

	_, err = svc.AddTeamMember(ctx, models.NewTeamMember(org.UID, second.UID, bob.UID))
	must.NoError(err)

	members, err := svc.ListTeamMembers(ctx, org.UID, team.UID)
	must.NoError(err)
	must.Len(members, 1)
	must.NotNil(members[0].User)
	must.Equal("alice@acme.com", members[0].User.Email)

	all, err := svc.ListTeamMembers(ctx, org.UID, "")
	must.NoError(err)
	must.Len(all, 2)
}

func teamsLinks(t *testing.T, fix *fixture, env *teamsEnv) {
	t.Helper()

	ctx := t.Context()
	svc := fix.svc
	org := env.org
	alice := env.alice
	group := env.group
	other := env.other
	team := env.team
	second := env.second
	must := require.New(t)

	must.NoError(svc.SetTeamLink(ctx, models.NewTeamLink(
		org.UID, team.UID, models.TeamEntityCheckGroup, group.UID, models.TeamAccessView)))
	must.NoError(svc.SetTeamLink(ctx, models.NewTeamLink(
		org.UID, team.UID, models.TeamEntityCheckGroup, group.UID, models.TeamAccessEdit)))
	must.NoError(svc.SetTeamLink(ctx, models.NewTeamLink(
		org.UID, second.UID, models.TeamEntityCheckGroup, other.UID, models.TeamAccessEdit)))

	links, err := svc.ListTeamLinks(ctx, org.UID, db.TeamLinkFilter{TeamUID: team.UID})
	must.NoError(err)
	must.Len(links, 1, "setting a link twice updates it")
	must.Equal(models.TeamAccessEdit, links[0].Access)

	onGroup, err := svc.ListTeamLinks(ctx, org.UID, db.TeamLinkFilter{
		EntityType: models.TeamEntityCheckGroup, EntityUID: other.UID,
	})
	must.NoError(err)
	must.Len(onGroup, 1)
	must.Equal(second.UID, onGroup[0].TeamUID)

	aliceLinks, err := svc.ListUserTeamLinks(ctx, org.UID, alice.UID, models.TeamEntityCheckGroup)
	must.NoError(err)
	must.Len(aliceLinks, 1)
	must.Equal(group.UID, aliceLinks[0].EntityUID)

	removed, err := svc.RemoveTeamLink(ctx, second.UID, models.TeamEntityCheckGroup, other.UID)
	must.NoError(err)
	must.True(removed)

	removed, err = svc.RemoveTeamLink(ctx, second.UID, models.TeamEntityCheckGroup, other.UID)
	must.NoError(err)
	must.False(removed)
}

func teamsDeletedGroupDropsItsLinks(t *testing.T, fix *fixture, env *teamsEnv) {
	t.Helper()

	ctx := t.Context()
	svc := fix.svc
	org := env.org
	team := env.team
	must := require.New(t)

	doomed := models.NewCheckGroup(org.UID, "Doomed", "teams-doomed")
	must.NoError(svc.CreateCheckGroup(ctx, doomed))
	must.NoError(svc.SetTeamLink(ctx, models.NewTeamLink(
		org.UID, team.UID, models.TeamEntityCheckGroup, doomed.UID, models.TeamAccessEdit)))

	must.NoError(svc.DeleteCheckGroup(ctx, doomed.UID))

	links, err := svc.ListTeamLinks(ctx, org.UID, db.TeamLinkFilter{EntityUID: doomed.UID})
	must.NoError(err)
	must.Empty(links)
}

func teamsRemoveMember(t *testing.T, fix *fixture, env *teamsEnv) {
	t.Helper()

	ctx := t.Context()
	svc := fix.svc
	bob := env.bob
	second := env.second
	must := require.New(t)

	removed, err := svc.RemoveTeamMember(ctx, second.UID, bob.UID)
	must.NoError(err)
	must.True(removed)

	removed, err = svc.RemoveTeamMember(ctx, second.UID, bob.UID)
	must.NoError(err)
	must.False(removed)

	// The user UID comes from the URL: a value that is no UUID names nobody,
	// and must not reach the uuid column (Postgres would refuse the query).
	for _, uid := range nonCanonicalUIDs() {
		removed, err = svc.RemoveTeamMember(ctx, env.team.UID, uid)
		must.NoError(err, uid)
		must.False(removed, uid)
	}
}

func teamsDelete(t *testing.T, fix *fixture, env *teamsEnv) {
	t.Helper()

	ctx := t.Context()
	svc := fix.svc
	org := env.org
	alice := env.alice
	team := env.team
	must := require.New(t)

	must.NoError(svc.DeleteTeam(ctx, team.UID))

	_, err := svc.GetTeam(ctx, org.UID, team.UID)
	must.ErrorIs(err, sql.ErrNoRows)

	aliceLinks, err := svc.ListUserTeamLinks(ctx, org.UID, alice.UID, models.TeamEntityCheckGroup)
	must.NoError(err)
	must.Empty(aliceLinks, "a deleted team gives no right")

	// The slug of a deleted team is free again.
	must.NoError(svc.CreateTeam(ctx, models.NewTeam(org.UID, "Core team", "core-team")))
}
