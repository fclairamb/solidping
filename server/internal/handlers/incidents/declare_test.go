package incidents_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/handlers/incidents"
)

// memberWithRole creates a user and, unless role is "", a joined membership.
func memberWithRole(t *testing.T, dbSvc *sqlite.Service, orgUID, email string, role models.MemberRole) string {
	t.Helper()

	ctx := t.Context()
	user := models.NewUser(email)
	require.NoError(t, dbSvc.CreateUser(ctx, user))

	if role != "" {
		require.NoError(t, dbSvc.CreateOrganizationMember(ctx, models.NewOrganizationMember(orgUID, user.UID, role)))
	}

	return user.UID
}

func slackActor(userUID string) incidents.ChatActor {
	return incidents.ChatActor{UserUID: userUID, SlackUserID: "U-ALICE", SlackUsername: "alice", SlackTeamID: "T-ACME"}
}

// TestDeclareIncidentFromChat_NoCheck: a linked member declares an incident
// that names no check. It is stored as `declared` with a NULL check, gets a
// number, records the actor and the Slack author with via=slack, runs
// BeforeNotify before any notification job, and pages the org's default
// channels.
func TestDeclareIncidentFromChat_NoCheck(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := t.Context()
	s := newResolveSetup(t)

	def := models.NewIntegration(s.org.UID, models.ConnectionTypeWebhook, "default")
	def.Enabled = true
	def.IsDefault = true
	r.NoError(s.dbSvc.CreateChannel(ctx, def))

	userUID := memberWithRole(t, s.dbSvc, s.org.UID, "admin@acme.com", models.MemberRoleAdmin)

	jobsBeforeNotify := -1
	incident, err := s.svc.DeclareIncidentFromChat(ctx, s.org.UID, &incidents.DeclareIncidentRequest{
		Title: "Payments are slow", Severity: "critical", Description: "customers complain",
		ActorUID: userUID, Via: incidents.CommentSourceSlack, SlackUserID: "U-ALICE", SlackUsername: "alice",
		BeforeNotify: func(_ context.Context, inc *models.Incident) {
			r.NotEmpty(inc.UID)
			jobsBeforeNotify = pendingNotificationJobs(t, s.dbSvc, s.org.UID) //nolint:contextcheck // reads with t's context
		},
	})
	r.NoError(err)
	r.Equal(0, jobsBeforeNotify, "BeforeNotify runs before the fan-out")

	got, err := s.dbSvc.GetIncident(ctx, s.org.UID, incident.UID)
	r.NoError(err)
	r.Equal(models.IncidentSourceDeclared, got.Source)
	r.Empty(got.CheckUID)
	r.Positive(got.Number)
	r.Equal("critical", incidents.IncidentSeverity(got))
	r.Equal("customers complain", *got.Description)

	events := listIncidentEvents(t, s.dbSvc, s.org.UID, incident.UID)
	r.Len(events, 1)
	r.Equal(models.EventTypeIncidentCreated, events[0].EventType)
	r.Nil(events[0].CheckUID)
	r.Equal(userUID, *events[0].ActorUID)
	r.Equal("slack", events[0].Payload["via"])
	r.Equal("U-ALICE", events[0].Payload["slack_user_id"])
	r.Equal("declared", events[0].Payload["source"])

	r.Equal(1, pendingNotificationJobs(t, s.dbSvc, s.org.UID), "the default channel is paged")
}

// TestDeclareIncidentFromChat_Refused: a read-only member and an unlinked
// Slack user (no SolidPing user) are refused and nothing is created.
func TestDeclareIncidentFromChat_Refused(t *testing.T) {
	t.Parallel()

	viewerCase := func(t *testing.T, s *resolveSetup) string {
		t.Helper()

		return memberWithRole(t, s.dbSvc, s.org.UID, "viewer@acme.com", models.MemberRoleViewer)
	}

	for _, tc := range []struct {
		name    string
		actor   func(t *testing.T, s *resolveSetup) string
		wantErr error
	}{
		{name: "read-only", actor: viewerCase, wantErr: incidents.ErrRoleReadOnly},
		{name: "unlinked", actor: func(*testing.T, *resolveSetup) string { return "" }, wantErr: incidents.ErrNotOrgMember},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)
			s := newResolveSetup(t)

			_, err := s.svc.DeclareIncidentFromChat(t.Context(), s.org.UID, &incidents.DeclareIncidentRequest{
				Title: "Payments are slow", ActorUID: tc.actor(t, s), Via: incidents.CommentSourceSlack,
			})
			r.ErrorIs(err, tc.wantErr)

			list, _, err := s.dbSvc.ListIncidents(t.Context(), &models.ListIncidentsFilter{OrganizationUID: s.org.UID})
			r.NoError(err)
			r.Len(list, 1, "only the fixture's check incident exists")
		})
	}
}

// TestDeclareIncident_Validation covers the title, severity and check checks.
func TestDeclareIncident_Validation(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := t.Context()
	s := newResolveSetup(t)

	for _, tc := range []struct {
		req     incidents.DeclareIncidentRequest
		wantErr error
	}{
		{incidents.DeclareIncidentRequest{Title: "  "}, incidents.ErrDeclareTitleRequired},
		{incidents.DeclareIncidentRequest{Title: "x", Severity: "apocalyptic"}, incidents.ErrDeclareInvalidSeverity},
		{incidents.DeclareIncidentRequest{Title: "x", Check: "nope"}, incidents.ErrDeclareCheckNotFound},
		{incidents.DeclareIncidentRequest{Title: "x", CheckGroup: "nope"}, incidents.ErrDeclareGroupNotFound},
	} {
		_, err := s.svc.DeclareIncident(ctx, s.org.Slug, &tc.req)
		r.ErrorIs(err, tc.wantErr)
	}

	// A declaration on a check by slug pages that check's channels.
	incident, err := s.svc.DeclareIncident(ctx, s.org.Slug, &incidents.DeclareIncidentRequest{
		Title: "api feels slow", Check: "api", Via: "web",
	})
	r.NoError(err)
	r.Equal(s.check.UID, incident.CheckUID)
	r.Equal("major", incidents.IncidentSeverity(incident), "the default severity")
	r.Equal(1, pendingNotificationJobs(t, s.dbSvc, s.org.UID))
}

// TestDeclaredIncidentIsNotAutoResolved: a successful check result resolves
// the check's own incident but never a declared incident on the same check;
// and a failing result opens a separate check incident instead of bumping the
// declared one.
func TestDeclaredIncidentIsNotAutoResolved(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := t.Context()

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	s := newHoldSetup(t, dbSvc, "declared-auto")
	check := s.check(t, "payments", func(c *models.Check) { c.ConfirmationPeriodSeconds = 0 })

	declared, err := s.svc.DeclareIncident(ctx, s.org.Slug, &incidents.DeclareIncidentRequest{
		Title: "payments are slow", Check: *check.Slug, Via: "web",
	})
	r.NoError(err)

	s.at(0)
	check = s.fail(t, check)
	checkIncident := s.activeIncident(t, check)
	r.NotEqual(declared.UID, checkIncident.UID, "the failure opens the check's own incident")

	s.at(10 * time.Second)
	s.succeed(t, check)

	r.Equal(models.IncidentStateResolved, s.reload(t, checkIncident).State, "the check incident still auto-resolves")

	got := s.reload(t, declared)
	r.Equal(models.IncidentStateActive, got.State, "only a human resolves a declared incident")
	r.Equal(1, got.FailureCount, "the check pipeline never bumps a declared incident")
}

// TestResolveIncidentFromSlack covers the linked admin (resolved, audit trail
// with the actor and the Slack author), the read-only member and the unlinked
// Slack user (both refused, incident untouched).
func TestResolveIncidentFromSlack(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name    string
		role    models.MemberRole
		linked  bool
		wantErr error
	}{
		{name: "admin", role: models.MemberRoleAdmin, linked: true},
		{name: "read-only", role: models.MemberRoleViewer, linked: true, wantErr: incidents.ErrRoleReadOnly},
		{name: "unlinked", wantErr: incidents.ErrNotOrgMember},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)
			ctx := t.Context()
			s := newResolveSetup(t)

			userUID := ""
			if tc.linked {
				userUID = memberWithRole(t, s.dbSvc, s.org.UID, "resolver@acme.com", tc.role)
			}

			_, err := s.svc.ResolveIncidentFromSlack(ctx, s.org.UID, s.incident.UID, slackActor(userUID), "rolled back")

			got, getErr := s.dbSvc.GetIncident(ctx, s.org.UID, s.incident.UID)
			r.NoError(getErr)

			if tc.wantErr != nil {
				r.ErrorIs(err, tc.wantErr)
				r.Equal(models.IncidentStateActive, got.State)

				return
			}

			r.NoError(err)
			r.Equal(models.IncidentStateResolved, got.State)
			r.Equal(userUID, *got.ResolvedBy)

			var resolved *models.Event
			for _, e := range listIncidentEvents(t, s.dbSvc, s.org.UID, s.incident.UID) {
				if e.EventType == models.EventTypeIncidentResolved {
					resolved = e
				}
			}

			r.NotNil(resolved)
			r.Equal(userUID, *resolved.ActorUID)
			r.Equal("slack", resolved.Payload["via"])
			r.Equal("U-ALICE", resolved.Payload["slack_user_id"])
			r.Equal("alice", resolved.Payload["slack_username"])
			r.Equal("rolled back", resolved.Payload["note"])
		})
	}
}

// fakePublications is a publication hook that also appends updates.
type fakePublications struct {
	appended []string
}

func (f *fakePublications) OnIncidentOpened(context.Context, *models.Incident)       {}
func (f *fakePublications) OnIncidentResolved(context.Context, *models.Incident)     {}
func (f *fakePublications) OnIncidentReopened(context.Context, *models.Incident)     {}
func (f *fakePublications) OnIncidentCheckDeleted(context.Context, *models.Incident) {}

func (f *fakePublications) AppendIncidentUpdate(
	_ context.Context, _ *models.Incident, _ string, kind models.StatusUpdateKind, body string,
) ([]string, error) {
	f.appended = append(f.appended, string(kind)+":"+body)

	return []string{"Acme status"}, nil
}

// TestPostIncidentUpdateFromSlack: a linked member's update becomes an
// attributed incident comment and reaches the status pages; a bad status and
// a read-only member are refused.
func TestPostIncidentUpdateFromSlack(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := t.Context()
	s := newResolveSetup(t)

	pubs := &fakePublications{}
	s.svc.SetPublicationHook(pubs)

	userUID := memberWithRole(t, s.dbSvc, s.org.UID, "updater@acme.com", models.MemberRoleUser)
	viewerUID := memberWithRole(t, s.dbSvc, s.org.UID, "viewer@acme.com", models.MemberRoleViewer)

	comment, pages, err := s.svc.PostIncidentUpdateFromSlack(
		ctx, s.org.UID, s.incident.UID, slackActor(userUID), "identified", "bad deploy, rolling back")
	r.NoError(err)
	r.Equal([]string{"Acme status"}, pages)
	r.Equal([]string{"identified:bad deploy, rolling back"}, pubs.appended)
	r.Equal("Update (identified): bad deploy, rolling back", comment.Payload["text"])
	r.Equal(userUID, *comment.ActorUID)
	r.Equal("U-ALICE", comment.Payload["slackUserId"])
	r.Equal("slack", comment.Payload["via"])

	_, _, err = s.svc.PostIncidentUpdateFromSlack(ctx, s.org.UID, s.incident.UID, slackActor(userUID), "panicking", "x")
	r.ErrorIs(err, incidents.ErrInvalidUpdateStatus)

	_, _, err = s.svc.PostIncidentUpdateFromSlack(ctx, s.org.UID, s.incident.UID, slackActor(viewerUID), "", "x")
	r.ErrorIs(err, incidents.ErrRoleReadOnly)

	_, _, err = s.svc.PostIncidentUpdateFromSlack(ctx, s.org.UID, s.incident.UID, slackActor(""), "", "x")
	r.ErrorIs(err, incidents.ErrNotOrgMember)

	r.Len(pubs.appended, 1, "refused updates reach no status page")
}

// TestDraftPostmortem: an open incident cannot be drafted; a resolved one is
// drafted from its timeline, saved with its author and an
// incident.postmortem_updated event; a second draft keeps what exists; an edit
// replaces it.
func TestDraftPostmortem(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := t.Context()
	s := newResolveSetup(t)

	userUID := memberWithRole(t, s.dbSvc, s.org.UID, "writer@acme.com", models.MemberRoleUser)
	viewerUID := memberWithRole(t, s.dbSvc, s.org.UID, "viewer@acme.com", models.MemberRoleViewer)

	_, _, err := s.svc.DraftPostmortemFromSlack(ctx, s.org.UID, s.incident.UID, slackActor(userUID))
	r.ErrorIs(err, incidents.ErrPostmortemNotResolved)

	_, err = s.svc.ResolveIncidentFromSlack(ctx, s.org.UID, s.incident.UID, slackActor(userUID), "")
	r.NoError(err)

	_, _, err = s.svc.DraftPostmortemFromSlack(ctx, s.org.UID, s.incident.UID, slackActor(viewerUID))
	r.ErrorIs(err, incidents.ErrRoleReadOnly)

	_, _, err = s.svc.DraftPostmortemFromSlack(ctx, s.org.UID, s.incident.UID, slackActor(""))
	r.ErrorIs(err, incidents.ErrNotOrgMember)

	incident, created, err := s.svc.DraftPostmortemFromSlack(ctx, s.org.UID, s.incident.UID, slackActor(userUID))
	r.NoError(err)
	r.True(created)
	r.Contains(*incident.Postmortem, "## Root cause")
	r.Contains(*incident.Postmortem, "Resolved by @alice (via slack)")

	got, err := s.dbSvc.GetIncident(ctx, s.org.UID, s.incident.UID)
	r.NoError(err)
	r.Equal(*incident.Postmortem, *got.Postmortem)
	r.Equal(userUID, *got.PostmortemUpdatedBy)
	r.NotNil(got.PostmortemUpdatedAt)

	again, created, err := s.svc.DraftPostmortemFromSlack(ctx, s.org.UID, s.incident.UID, slackActor(userUID))
	r.NoError(err)
	r.False(created, "an existing post-mortem is never overwritten by a draft")
	r.Equal(*got.Postmortem, *again.Postmortem)

	edited, err := s.svc.UpdatePostmortem(ctx, s.org.Slug, s.incident.UID, userUID, "# Edited")
	r.NoError(err)
	r.Equal("# Edited", *edited.Postmortem)

	var updates []*models.Event
	for _, e := range listIncidentEvents(t, s.dbSvc, s.org.UID, s.incident.UID) {
		if e.EventType == models.EventTypeIncidentPostmortemUpdated {
			updates = append(updates, e)
		}
	}

	r.Len(updates, 2)
	r.Equal("edited", updates[0].Payload["action"])
	r.Equal("drafted", updates[1].Payload["action"])
	r.Equal("slack", updates[1].Payload["via"])
	r.Equal(userUID, *updates[1].ActorUID)
}

// TestDeclareIncidentFromSlack_CheckOrGroupField: the Slack form's single
// "check or check group" field names a check when one matches, else a group.
func TestDeclareIncidentFromSlack_CheckOrGroupField(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := t.Context()
	s := newResolveSetup(t)

	group := models.NewCheckGroup(s.org.UID, "Payments", "payments")
	r.NoError(s.dbSvc.CreateCheckGroup(ctx, group))

	userUID := memberWithRole(t, s.dbSvc, s.org.UID, "admin@acme.com", models.MemberRoleAdmin)
	noop := func(context.Context, *models.Incident) {}

	onCheck, err := s.svc.DeclareIncidentFromSlack(ctx, s.org.UID, slackActor(userUID), "api slow", "", "", "api", noop)
	r.NoError(err)
	r.Equal(s.check.UID, onCheck.CheckUID)
	r.Nil(onCheck.CheckGroupUID)

	onGroup, err := s.svc.DeclareIncidentFromSlack(
		ctx, s.org.UID, slackActor(userUID), "payments slow", "", "", "payments", noop)
	r.NoError(err)
	r.Empty(onGroup.CheckUID)
	r.Nil(onGroup.CheckGroupUID, "the group lives on the target row (spec 2026-12-07-01)")

	targets, err := s.dbSvc.ListIncidentTargets(ctx, onGroup.UID)
	r.NoError(err)
	r.Len(targets, 1)
	r.Equal(group.UID, *targets[0].CheckGroupUID)

	_, err = s.svc.DeclareIncidentFromSlack(ctx, s.org.UID, slackActor(userUID), "x", "", "", "nothing", noop)
	r.ErrorIs(err, incidents.ErrDeclareCheckNotFound)
}

// TestCheckDisableLeavesDeclaredIncidentsOpen: disabling a check resolves its
// own incidents but not a declared incident that names it.
func TestCheckDisableLeavesDeclaredIncidentsOpen(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := t.Context()
	s := newResolveSetup(t)

	declared, err := s.svc.DeclareIncident(ctx, s.org.Slug, &incidents.DeclareIncidentRequest{
		Title: "api feels slow", Check: "api", Via: "web",
	})
	r.NoError(err)

	resolved, err := s.svc.ResolveOnCheckDisable(ctx, s.org.UID, s.check.UID)
	r.NoError(err)
	r.Equal([]string{s.incident.UID}, resolved)

	got, err := s.dbSvc.GetIncident(ctx, s.org.UID, declared.UID)
	r.NoError(err)
	r.Equal(models.IncidentStateActive, got.State)
}
