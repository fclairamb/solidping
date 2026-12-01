package slack

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// memberTeamID is the workspace the org-scoped install tests connect.
const memberTeamID = "T-MEMBER"

// slackInstallerEmail is the verified email the fake Slack OpenID endpoint of
// setupInstallService returns.
const slackInstallerEmail = "installer@acme.example"

// seedMemberOrg creates the org `acme` with one owner whose SolidPing email
// differs from the Slack identity's (installer@acme.example).
func seedMemberOrg(ctx context.Context, t *testing.T, svc *Service) (*models.Organization, *models.User) {
	t.Helper()

	return seedMemberOrgWithEmail(ctx, t, svc, models.MemberRoleOwner, "owner@acme.test", false)
}

// seedMemberOrgWithEmail is seedMemberOrg with the member's email, verified or
// not.
func seedMemberOrgWithEmail(
	ctx context.Context, t *testing.T, svc *Service, role models.MemberRole, email string, verified bool,
) (*models.Organization, *models.User) {
	t.Helper()

	org := models.NewOrganization("acme", "Acme")
	require.NoError(t, svc.db.CreateOrganization(ctx, org))

	member := models.NewUser(email)
	if verified {
		now := time.Now()
		member.EmailVerifiedAt = &now
	}

	require.NoError(t, svc.db.CreateUser(ctx, member))
	require.NoError(t, svc.db.CreateOrganizationMember(
		ctx, models.NewOrganizationMember(org.UID, member.UID, role)))

	return org, member
}

// runMemberCallback mints an org-scoped install URL for member and drives the
// real OAuthCallback handler with it.
func runMemberCallback(
	ctx context.Context, t *testing.T, svc *Service, org *models.Organization, member *models.User,
) *httptest.ResponseRecorder {
	t.Helper()

	authorizeURL, binding, err := svc.BuildOrgInstallURL(ctx, org.UID, org.Slug, "", member.UID)
	require.NoError(t, err)

	return driveMemberCallback(ctx, t, svc, authorizeURL, binding)
}

// driveMemberCallback drives the real OAuthCallback handler for authorizeURL,
// presenting binding as the install cookie when it is not empty.
func driveMemberCallback(
	ctx context.Context, t *testing.T, svc *Service, authorizeURL, binding string,
) *httptest.ResponseRecorder {
	t.Helper()

	handler := NewHandler(svc, svc.cfg)
	req := httptest.NewRequestWithContext(ctx, http.MethodGet,
		"/api/v1/integrations/slack/oauth?code=mock-code&state="+extractStateParam(t, authorizeURL), nil)

	if binding != "" {
		req.AddCookie(&http.Cookie{Name: InstallBindingCookie, Value: binding})
	}

	rec := httptest.NewRecorder()
	require.NoError(t, handler.OAuthCallback(rec, req))

	return rec
}

func TestMemberInstallKeepsInstallerSession(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc := setupInstallService(t, memberTeamID, nil)
	org, member := seedMemberOrg(ctx, t, svc)

	rec := runMemberCallback(ctx, t, svc, org, member)

	conn, err := svc.db.GetChannelByPropertyForOrg(
		ctx, org.UID, string(models.ConnectionTypeSlack), "team_id", memberTeamID)
	r.NoError(err)

	// Plain redirect to the connection: no handoff code, the member's own
	// session stays in place.
	r.Equal(http.StatusFound, rec.Code)
	r.Equal("http://localhost:4000/d/orgs/acme/integrations/"+conn.UID, rec.Header().Get("Location"))

	// No user created from the Slack email, no membership request.
	_, err = svc.db.GetUserByEmail(ctx, "installer@acme.example")
	r.ErrorIs(err, sql.ErrNoRows)

	requests, err := svc.db.ListMembershipRequests(ctx, models.ListMembershipRequestsFilter{OrganizationUID: org.UID})
	r.NoError(err)
	r.Empty(requests)

	// The Slack identity's email differs from the member's: no link is made
	// (security finding BC5), the member links from Account → Notifications.
	_, err = svc.db.GetUserProviderByProviderID(ctx, models.ProviderTypeSlack, "U-installer")
	r.ErrorIs(err, sql.ErrNoRows)

	// The org is recorded as the workspace's home org and routing follows it.
	home, err := svc.db.GetOrganizationProviderByProviderID(ctx, models.ProviderTypeSlack, memberTeamID)
	r.NoError(err)
	r.Equal(org.UID, home.OrganizationUID)

	routed, err := svc.GetConnectionByTeamID(ctx, memberTeamID)
	r.NoError(err)
	r.Equal(conn.UID, routed.UID)
}

func TestMemberInstallLeavesForeignIdentityLinkUntouched(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc := setupInstallService(t, memberTeamID, nil)
	// Same verified email as the Slack identity, so only the existing link
	// stops the re-link.
	org, member := seedMemberOrgWithEmail(ctx, t, svc, models.MemberRoleAdmin, slackInstallerEmail, true)

	other := models.NewUser("other@acme.test")
	r.NoError(svc.db.CreateUser(ctx, other))
	r.NoError(svc.db.CreateUserProvider(ctx,
		models.NewUserProvider(other.UID, models.ProviderTypeSlack, "U-installer")))

	rec := runMemberCallback(ctx, t, svc, org, member)
	r.Equal(http.StatusFound, rec.Code)
	r.Contains(rec.Header().Get("Location"), "/d/orgs/acme/integrations/")

	link, err := svc.db.GetUserProviderByProviderID(ctx, models.ProviderTypeSlack, "U-installer")
	r.NoError(err)
	r.Equal(other.UID, link.UserUID, "an existing identity link is never re-linked")

	_, err = svc.db.GetChannelByPropertyForOrg(
		ctx, org.UID, string(models.ConnectionTypeSlack), "team_id", memberTeamID)
	r.NoError(err, "the bot is installed anyway")
}

// membershipMutation changes the installing member's standing between the
// moment the install URL is minted and the callback.
type membershipMutation func(
	ctx context.Context, t *testing.T, svc *Service, org *models.Organization, member *models.User,
)

func TestMemberInstallRejectedAfterMembershipLoss(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		mutate membershipMutation
	}{
		{"left the org", func(
			ctx context.Context, t *testing.T, svc *Service, org *models.Organization, member *models.User,
		) {
			t.Helper()

			m, err := svc.db.GetMemberByUserAndOrg(ctx, member.UID, org.UID)
			require.NoError(t, err)
			require.NoError(t, svc.db.DeleteOrganizationMember(ctx, m.UID))
		}},
		{"demoted to viewer", func(
			ctx context.Context, t *testing.T, svc *Service, org *models.Organization, member *models.User,
		) {
			t.Helper()

			m, err := svc.db.GetMemberByUserAndOrg(ctx, member.UID, org.UID)
			require.NoError(t, err)

			viewer := models.MemberRoleViewer
			require.NoError(t, svc.db.UpdateOrganizationMember(ctx, m.UID, models.OrganizationMemberUpdate{Role: &viewer}))
		}},
		{"user deleted", func(ctx context.Context, t *testing.T, svc *Service, _ *models.Organization, member *models.User) {
			t.Helper()

			require.NoError(t, svc.db.DeleteUser(ctx, member.UID))
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			ctx, svc := setupInstallService(t, memberTeamID, nil)
			org, member := seedMemberOrg(ctx, t, svc)

			authorizeURL, binding, err := svc.BuildOrgInstallURL(ctx, org.UID, org.Slug, "", member.UID)
			r.NoError(err)

			tc.mutate(ctx, t, svc, org, member)

			rec := driveMemberCallback(ctx, t, svc, authorizeURL, binding)

			r.Equal(http.StatusFound, rec.Code)
			r.Equal(installErrorPage+"?reason=install_not_authorized", rec.Header().Get("Location"))

			_, err = svc.db.GetChannelByPropertyForOrg(
				ctx, org.UID, string(models.ConnectionTypeSlack), "team_id", memberTeamID)
			r.ErrorIs(err, sql.ErrNoRows, "a rejected install changes nothing")

			_, err = svc.db.GetUserByEmail(ctx, "installer@acme.example")
			r.ErrorIs(err, sql.ErrNoRows)

			_, err = svc.db.GetOrganizationProviderByProviderID(ctx, models.ProviderTypeSlack, memberTeamID)
			r.ErrorIs(err, sql.ErrNoRows)
		})
	}
}

func TestMemberInstallKeepsExistingHomeOrg(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc := setupInstallService(t, memberTeamID, nil)
	org, member := seedMemberOrg(ctx, t, svc)

	first := models.NewOrganization("first", "First")
	r.NoError(svc.db.CreateOrganization(ctx, first))
	r.NoError(svc.db.CreateOrganizationProvider(ctx,
		models.NewOrganizationProvider(first.UID, models.ProviderTypeSlack, memberTeamID)))

	rec := runMemberCallback(ctx, t, svc, org, member)
	r.Equal(http.StatusFound, rec.Code)

	home, err := svc.db.GetOrganizationProviderByProviderID(ctx, models.ProviderTypeSlack, memberTeamID)
	r.NoError(err)
	r.Equal(first.UID, home.OrganizationUID, "an existing home org is never overwritten")
}

func TestPublicInstallReusesConnectedOrg(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc := setupInstallService(t, memberTeamID, nil)
	org, _ := seedMemberOrg(ctx, t, svc)

	// Connected by an org-scoped install that predates home-org recording.
	existing := slackConnectionFixture(org.UID, time.Now().Add(-time.Hour))
	r.NoError(svc.db.CreateChannel(ctx, existing))

	result := runInstallCallback(ctx, t, svc)
	r.Equal(org.Slug, result.OrgSlug, "no new org is created for a connected team")

	orgs, err := svc.db.ListOrganizations(ctx)
	r.NoError(err)
	r.Len(orgs, 1)

	// The connected org is NOT made the home org: that would arm workspace
	// auto-join without an admin (security finding BC6), so the installer is
	// left pending.
	_, err = svc.db.GetOrganizationProviderByProviderID(ctx, models.ProviderTypeSlack, memberTeamID)
	r.ErrorIs(err, sql.ErrNoRows)
	r.True(result.Pending)

	routed, err := svc.GetConnectionByTeamID(ctx, memberTeamID)
	r.NoError(err)
	r.Equal(org.UID, routed.OrganizationUID)
}

// slackConnectionFixture builds a Slack connection for memberTeamID in orgUID
// whose bot token genuinely belongs to it (see setupInstallService's auth.test).
func slackConnectionFixture(orgUID string, createdAt time.Time) *models.Integration {
	return slackConnectionFixtureWithToken(orgUID, memberTeamID, authTestTokenPrefix+memberTeamID, createdAt)
}

// slackConnectionFixtureWithToken builds a Slack connection whose team_id
// setting is teamID and whose bot token is token.
func slackConnectionFixtureWithToken(
	orgUID, teamID, token string, createdAt time.Time,
) *models.Integration {
	conn := models.NewIntegration(orgUID, models.ConnectionTypeSlack, "Acme")
	conn.Settings = models.JSONMap{settingsKeyTeamID: teamID, "access_token": token}
	conn.CreatedAt = createdAt
	conn.UpdatedAt = createdAt

	return conn
}

// seedSplitTeam reproduces the production split: `acme` connected the team
// first, then a public install created `acme-2` from Slack, linked it as home
// org and connected it too.
func seedSplitTeam(
	ctx context.Context, t *testing.T, svc *Service,
) (*models.Organization, *models.Organization) {
	t.Helper()

	return seedSplitTeamWithToken(ctx, t, svc, authTestTokenPrefix+memberTeamID)
}

// seedSplitTeamWithToken is seedSplitTeam with acme's (oldest) connection
// holding acmeToken.
func seedSplitTeamWithToken(
	ctx context.Context, t *testing.T, svc *Service, acmeToken string,
) (*models.Organization, *models.Organization) {
	t.Helper()

	start := time.Now().Add(-48 * time.Hour)

	acme := models.NewOrganization("acme", "Acme")
	acme.CreatedAt = start
	require.NoError(t, svc.db.CreateOrganization(ctx, acme))
	require.NoError(t, svc.db.CreateChannel(ctx,
		slackConnectionFixtureWithToken(acme.UID, memberTeamID, acmeToken, start.Add(time.Hour))))

	dupAt := start.Add(24 * time.Hour)
	dup := models.NewOrganization("acme-2", "Acme")
	dup.CreatedAt = dupAt
	require.NoError(t, svc.db.CreateOrganization(ctx, dup))

	link := models.NewOrganizationProvider(dup.UID, models.ProviderTypeSlack, memberTeamID)
	link.CreatedAt = dupAt.Add(time.Second)
	require.NoError(t, svc.db.CreateOrganizationProvider(ctx, link))
	require.NoError(t, svc.db.CreateChannel(ctx, slackConnectionFixture(dup.UID, dupAt.Add(2*time.Second))))

	return acme, dup
}

func TestRepairSplitHomeOrgs(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc := setupInstallService(t, memberTeamID, nil)
	acme, dup := seedSplitTeam(ctx, t, svc)

	routed, err := svc.GetConnectionByTeamID(ctx, memberTeamID)
	r.NoError(err)
	r.Equal(dup.UID, routed.OrganizationUID, "precondition: routed to the empty duplicate")

	repaired, err := svc.RepairSplitHomeOrgs(ctx)
	r.NoError(err)
	r.Equal(1, repaired)

	home, err := svc.db.GetOrganizationProviderByProviderID(ctx, models.ProviderTypeSlack, memberTeamID)
	r.NoError(err)
	r.Equal(acme.UID, home.OrganizationUID)

	routed, err = svc.GetConnectionByTeamID(ctx, memberTeamID)
	r.NoError(err)
	r.Equal(acme.UID, routed.OrganizationUID)

	// Both orgs see the re-point in their audit log, with a system actor.
	for _, orgUID := range []string{acme.UID, dup.UID} {
		event := homeOrgAuditEvent(ctx, t, svc, orgUID)
		r.Equal(homeOrgActionRepointed, event.Payload["action"])
		r.Equal(dup.UID, event.Payload["from_org_uid"])
		r.Equal(models.ActorTypeSystem, event.ActorType)
	}

	// Nothing deleted.
	_, err = svc.db.GetOrganization(ctx, dup.UID)
	r.NoError(err)
	_, err = svc.db.GetChannelByPropertyForOrg(ctx, dup.UID, string(models.ConnectionTypeSlack), "team_id", memberTeamID)
	r.NoError(err)

	// Idempotent.
	repaired, err = svc.RepairSplitHomeOrgs(ctx)
	r.NoError(err)
	r.Zero(repaired)

	home, err = svc.db.GetOrganizationProviderByProviderID(ctx, models.ProviderTypeSlack, memberTeamID)
	r.NoError(err)
	r.Equal(acme.UID, home.OrganizationUID)
}

func TestRepairSplitHomeOrgsSkipsHomeOrgWithChecks(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc := setupInstallService(t, memberTeamID, nil)
	_, dup := seedSplitTeam(ctx, t, svc)

	r.NoError(svc.db.CreateCheck(ctx, models.NewCheck(dup.UID, "api", "http")))

	repaired, err := svc.RepairSplitHomeOrgs(ctx)
	r.NoError(err)
	r.Zero(repaired)

	home, err := svc.db.GetOrganizationProviderByProviderID(ctx, models.ProviderTypeSlack, memberTeamID)
	r.NoError(err)
	r.Equal(dup.UID, home.OrganizationUID)
}

// attackerTeamID is a workspace the forging org genuinely installed the app in.
const attackerTeamID = "T-ATTACKER"

// seedForgedConnection gives the org `forger` a Slack connection whose
// team_id setting names memberTeamID while its bot token belongs to
// attackerTeamID: a team_id rewritten after an install of another workspace.
func seedForgedConnection(ctx context.Context, t *testing.T, svc *Service) (*models.Organization, *models.Integration) {
	t.Helper()

	forger := models.NewOrganization("forger", "Forger")
	require.NoError(t, svc.db.CreateOrganization(ctx, forger))

	conn := slackConnectionFixtureWithToken(
		forger.UID, memberTeamID, authTestTokenPrefix+attackerTeamID, time.Now().Add(-time.Hour))
	require.NoError(t, svc.db.CreateChannel(ctx, conn))

	return forger, conn
}

// TestPublicInstallIgnoresForgedConnection: a connection whose team_id names
// the workspace but whose token belongs to another one never attracts the
// public install. A new org gets the workspace, its bot token and its
// installer, and becomes its home org.
func TestPublicInstallIgnoresForgedConnection(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc := setupInstallService(t, memberTeamID, nil)
	forger, forged := seedForgedConnection(ctx, t, svc)

	result := runInstallCallback(ctx, t, svc)
	r.NotEqual(forger.Slug, result.OrgSlug)

	newOrg, err := svc.db.GetOrganizationBySlug(ctx, result.OrgSlug)
	r.NoError(err)

	home, err := svc.db.GetOrganizationProviderByProviderID(ctx, models.ProviderTypeSlack, memberTeamID)
	r.NoError(err)
	r.Equal(newOrg.UID, home.OrganizationUID, "no home org points at the forging org")

	// The freshly granted bot token lands in the new org's connection.
	conn, err := svc.db.GetChannelByPropertyForOrg(
		ctx, newOrg.UID, string(models.ConnectionTypeSlack), "team_id", memberTeamID)
	r.NoError(err)
	token, err := BotToken(ctx, svc.creds, conn)
	r.NoError(err)
	r.Equal("xoxb-bot", token)

	// The forged row is untouched: it never receives the token.
	stored, err := svc.db.GetChannel(ctx, forged.UID)
	r.NoError(err)
	token, err = BotToken(ctx, svc.creds, stored)
	r.NoError(err)
	r.Equal(authTestTokenPrefix+attackerTeamID, token)

	// The installer is not admitted into the forging org.
	members, err := svc.db.ListMembersByOrg(ctx, forger.UID)
	r.NoError(err)
	r.Empty(members)

	routed, err := svc.GetConnectionByTeamID(ctx, memberTeamID)
	r.NoError(err)
	r.Equal(newOrg.UID, routed.OrganizationUID)
}

// TestPublicInstallSkipsForgedForGenuineConnection: when a forged connection
// is older than a genuine one, the genuine org is reused.
func TestPublicInstallSkipsForgedForGenuineConnection(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc := setupInstallService(t, memberTeamID, nil)
	_, _ = seedForgedConnection(ctx, t, svc)

	org, _ := seedMemberOrg(ctx, t, svc)
	r.NoError(svc.db.CreateChannel(ctx, slackConnectionFixture(org.UID, time.Now().Add(-time.Minute))))

	result := runInstallCallback(ctx, t, svc)
	r.Equal(org.Slug, result.OrgSlug)

	// A public install reuses the genuine org without recording it as home:
	// only an admin's install or an org created from Slack arms auto-join.
	_, err := svc.db.GetOrganizationProviderByProviderID(ctx, models.ProviderTypeSlack, memberTeamID)
	r.ErrorIs(err, sql.ErrNoRows)
}

// TestRepairSplitHomeOrgsIgnoresForgedConnection: a forged oldest connection
// does not attract the home org.
func TestRepairSplitHomeOrgsIgnoresForgedConnection(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc := setupInstallService(t, memberTeamID, nil)
	_, dup := seedSplitTeamWithToken(ctx, t, svc, authTestTokenPrefix+attackerTeamID)

	repaired, err := svc.RepairSplitHomeOrgs(ctx)
	r.NoError(err)
	r.Zero(repaired)

	home, err := svc.db.GetOrganizationProviderByProviderID(ctx, models.ProviderTypeSlack, memberTeamID)
	r.NoError(err)
	r.Equal(dup.UID, home.OrganizationUID)
}

// TestMismatchedTeamConnections: the boot sweep names the forged connection
// only; a genuine one and one whose token cannot be checked are left out.
func TestMismatchedTeamConnections(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc := setupInstallService(t, memberTeamID, nil)
	_, forged := seedForgedConnection(ctx, t, svc)

	org, _ := seedMemberOrg(ctx, t, svc)
	r.NoError(svc.db.CreateChannel(ctx, slackConnectionFixture(org.UID, time.Now())))
	r.NoError(svc.db.CreateChannel(ctx,
		slackConnectionFixtureWithToken(org.UID, "T-UNCHECKABLE", "xoxb-revoked", time.Now())))

	mismatched, err := svc.MismatchedTeamConnections(ctx)
	r.NoError(err)
	r.Len(mismatched, 1)
	r.Equal(forged.UID, mismatched[0].UID)

	svc.ReportMismatchedTeamConnections(ctx)
}
