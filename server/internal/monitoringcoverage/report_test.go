package monitoringcoverage_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/postgres"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/escalationcoverage"
	"github.com/fclairamb/solidping/server/internal/jobs/jobtypes"
	"github.com/fclairamb/solidping/server/internal/monitoringcoverage"
	"github.com/fclairamb/solidping/server/internal/testsupport"
)

const day = 24 * time.Hour

// scenarios run on SQLite always, and on PostgreSQL outside -short. Each one
// builds its own organization, so one database serves them all.
//
//nolint:gochecknoglobals // test table
var scenarios = map[string]func(*testing.T, db.Service){
	"routing":         testRouting,
	"gaps":            testGaps,
	"two_step":        testTwoStepPolicy,
	"members":         testMembers,
	"disabled":        testDisabled,
	"truncated":       testTruncated,
	"no_version":      testNoVersion,
	"empty_org":       testEmptyOrg,
	"former_author":   testFormerAuthor,
	"severity_routes": testSeverityConnections,
}

func TestReport_SQLite(t *testing.T) {
	t.Parallel()

	for name, run := range scenarios {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			run(t, newSQLite(t))
		})
	}
}

func newSQLite(t *testing.T) db.Service {
	t.Helper()

	ctx := context.Background()

	svc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	require.NoError(t, err)
	require.NoError(t, svc.Initialize(ctx))
	t.Cleanup(func() { _ = svc.Close() })

	return svc
}

func TestReport_Postgres(t *testing.T) {
	t.Parallel()

	if testing.Short() {
		t.Skip("skipping embedded-postgres test in -short mode")
	}

	ctx := t.Context()

	svc, err := postgres.New(ctx, &postgres.Config{Embedded: true, Port: testsupport.FreePort(t), RunMode: "test"})
	if err != nil {
		testsupport.PostgresUnavailable(t, err)
	}

	t.Cleanup(func() { _ = svc.Close() })

	if initErr := svc.Initialize(ctx); initErr != nil {
		testsupport.PostgresInitFailed(t, initErr)
	}

	for name, run := range scenarios {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			run(t, svc)
		})
	}
}

type fixture struct {
	t     *testing.T
	ctx   context.Context //nolint:containedctx // test fixture
	db    db.Service
	org   *models.Organization
	admin *models.User
}

func newFixture(t *testing.T, svc db.Service) *fixture {
	t.Helper()

	ctx := context.Background()
	slug := "acme-" + uuid.NewString()[:8]
	org := models.NewOrganization(slug, "Acme")
	require.NoError(t, svc.CreateOrganization(ctx, org))

	f := &fixture{t: t, ctx: ctx, db: svc, org: org}
	f.admin = f.user("admin", models.MemberRoleAdmin)

	return f
}

func (f *fixture) user(name string, role models.MemberRole) *models.User {
	f.t.Helper()

	user := models.NewUser(name + "-" + uuid.NewString()[:8] + "@acme.test")
	require.NoError(f.t, f.db.CreateUser(f.ctx, user))
	require.NoError(f.t, f.db.CreateOrganizationMember(f.ctx, models.NewOrganizationMember(f.org.UID, user.UID, role)))

	return user
}

type target struct {
	kind models.EscalationTargetType
	uid  *string
}

// policy creates a policy whose steps each have the given targets.
func (f *fixture) policy(name string, severityUID *string, steps ...[]target) *models.EscalationPolicy {
	f.t.Helper()

	pol := models.NewEscalationPolicy(f.org.UID, name)
	require.NoError(f.t, f.db.CreateEscalationPolicy(f.ctx, pol))

	if len(steps) == 0 {
		return pol
	}

	rows := make([]*models.EscalationPolicyStep, 0, len(steps))
	targets := map[int][]*models.EscalationPolicyTarget{}

	for i, stepTargets := range steps {
		step := models.NewEscalationPolicyStep(pol.UID, i, 0)
		step.SeverityUID = severityUID
		rows = append(rows, step)

		for j, tgt := range stepTargets {
			targets[i] = append(targets[i], models.NewEscalationPolicyTarget(step.UID, tgt.kind, tgt.uid, j))
		}
	}

	require.NoError(f.t, f.db.ReplaceEscalationPolicySteps(f.ctx, pol.UID, rows, targets))

	return pol
}

func (f *fixture) check(slug string, policy *models.EscalationPolicy, group *models.CheckGroup) *models.Check {
	f.t.Helper()

	check := models.NewCheck(f.org.UID, slug, "http")
	if policy != nil {
		check.EscalationPolicyUID = &policy.UID
	}

	if group != nil {
		check.CheckGroupUID = &group.UID
	}

	require.NoError(f.t, f.db.CreateCheck(f.ctx, check))

	return check
}

func (f *fixture) group(slug string, policy *models.EscalationPolicy, parent *models.CheckGroup) *models.CheckGroup {
	f.t.Helper()

	group := models.NewCheckGroup(f.org.UID, slug, slug)
	if policy != nil {
		group.EscalationPolicyUID = &policy.UID
	}

	if parent != nil {
		group.ParentUID = &parent.UID
	}

	require.NoError(f.t, f.db.CreateCheckGroup(f.ctx, group))

	return group
}

func (f *fixture) integration(name string, connType models.ConnectionType, enabled bool) *models.Integration {
	f.t.Helper()

	integration := models.NewIntegration(f.org.UID, connType, name)
	integration.Enabled = enabled
	require.NoError(f.t, f.db.CreateChannel(f.ctx, integration))

	return integration
}

func (f *fixture) build(from, until time.Time) *monitoringcoverage.Report {
	f.t.Helper()

	report, err := monitoringcoverage.Build(f.ctx, f.db, f.org.UID,
		monitoringcoverage.Period{From: from, To: until}, time.Now())
	require.NoError(f.t, err)

	return report
}

func (f *fixture) buildNow() *monitoringcoverage.Report {
	f.t.Helper()

	now := time.Now()

	return f.build(now.Add(-90*day), now)
}

func routingOf(report *monitoringcoverage.Report, checkUID string) *monitoringcoverage.CheckRouting {
	for i := range report.Checks {
		if report.Checks[i].CheckUID == checkUID {
			return &report.Checks[i]
		}
	}

	return nil
}

func policyOf(report *monitoringcoverage.Report, policyUID string) *monitoringcoverage.PolicyCoverage {
	for i := range report.Policies {
		if report.Policies[i].PolicyUID == policyUID {
			return &report.Policies[i]
		}
	}

	return nil
}

func userTarget(user *models.User) []target {
	return []target{{kind: models.EscalationTargetUser, uid: &user.UID}}
}

func testRouting(t *testing.T, svc db.Service) {
	t.Helper()

	f := newFixture(t, svc)
	must := require.New(t)

	own := f.policy("own", nil, userTarget(f.admin))
	parentPolicy := f.policy("parent", nil, userTarget(f.admin))
	groupPolicy := f.policy("group", nil, userTarget(f.admin))
	deleted := f.policy("deleted", nil, userTarget(f.admin))
	gone := f.user("gone", models.MemberRoleUser)
	nobody := f.policy("nobody", nil, userTarget(gone))
	defaultPolicy := f.policy("default", nil, userTarget(f.admin))

	parent := f.group("parent", parentPolicy, nil)
	child := f.group("child", nil, parent)
	direct := f.group("direct", groupPolicy, nil)

	checks := map[string]*models.Check{
		"own":       f.check("own", own, nil),
		"group":     f.check("group", nil, direct),
		"two_up":    f.check("two-up", nil, child),
		"fallthru":  f.check("fallthru", deleted, direct),
		"channel":   f.check("channel", nil, nil),
		"nothing":   f.check("nothing", nil, nil),
		"unreached": f.check("unreached", nobody, nil),
	}

	slack := f.integration("ops-slack", models.ConnectionTypeSlack, true)
	must.NoError(svc.SetCheckConnections(f.ctx, checks["channel"].UID, []string{slack.UID}))

	off := f.integration("off-hook", models.ConnectionTypeWebhook, false)
	must.NoError(svc.SetCheckConnections(f.ctx, checks["nothing"].UID, []string{off.UID}))

	must.NoError(svc.DeleteEscalationPolicy(f.ctx, deleted.UID))
	must.NoError(svc.DeleteUser(f.ctx, gone.UID))

	disabled := f.check("disabled", own, nil)
	off2 := false
	must.NoError(svc.UpdateCheck(f.ctx, disabled.UID, &models.CheckUpdate{Enabled: &off2}))

	report := f.buildNow()
	must.Nil(routingOf(report, disabled.UID), "a disabled check is not routed")

	expect := map[string]struct {
		routing monitoringcoverage.Routing
		policy  string
		source  escalationcoverage.PolicySource
		reason  string
	}{
		"own":      {monitoringcoverage.RoutingPaged, own.UID, escalationcoverage.PolicySourceCheck, ""},
		"group":    {monitoringcoverage.RoutingPaged, groupPolicy.UID, escalationcoverage.PolicySourceGroup, ""},
		"two_up":   {monitoringcoverage.RoutingPaged, parentPolicy.UID, escalationcoverage.PolicySourceGroup, ""},
		"fallthru": {monitoringcoverage.RoutingPaged, groupPolicy.UID, escalationcoverage.PolicySourceGroup, ""},
		"channel":  {monitoringcoverage.RoutingChannelOnly, "", escalationcoverage.PolicySourceNone, "no_policy"},
		"nothing":  {monitoringcoverage.RoutingNone, "", escalationcoverage.PolicySourceNone, "no_policy"},
		"unreached": {
			monitoringcoverage.RoutingNone, nobody.UID, escalationcoverage.PolicySourceCheck, "policy_reaches_nobody",
		},
	}

	assertRouting := func(report *monitoringcoverage.Report) {
		for name, want := range expect {
			row := routingOf(report, checks[name].UID)
			must.NotNil(row, name)
			must.Equal(want.routing, row.Routing, name)
			must.Equal(want.policy, row.PolicyUID, name)
			must.Equal(want.source, row.PolicySource, name)
			must.Equal(want.reason, row.Reason, name)

			// Agreement with the fan-out: the incident path resolves the same policy.
			stored, err := svc.GetCheck(f.ctx, f.org.UID, checks[name].UID)
			must.NoError(err)
			must.Equal(want.policy, jobtypes.ResolveEscalationPolicyUID(f.ctx, svc, stored), name)
		}
	}

	assertRouting(report)
	must.Equal([]string{"ops-slack"}, routingOf(report, checks["channel"].UID).Channels)
	must.Equal("own", routingOf(report, checks["own"].UID).PolicyName)
	must.Equal(7, report.Summary.Checks)
	must.Equal(4, report.Summary.ChecksPaged)
	must.Equal(1, report.Summary.ChecksChannelOnly)
	must.Equal(2, report.Summary.ChecksUnrouted)

	// With an org default, the checks without a policy inherit it.
	must.NoError(svc.UpdateOrganization(f.ctx, f.org.UID,
		models.OrganizationUpdate{DefaultEscalationPolicyUID: &defaultPolicy.UID}))

	for _, name := range []string{"channel", "nothing"} {
		expect[name] = struct {
			routing monitoringcoverage.Routing
			policy  string
			source  escalationcoverage.PolicySource
			reason  string
		}{monitoringcoverage.RoutingPaged, defaultPolicy.UID, escalationcoverage.PolicySourceOrgDefault, ""}
	}

	assertRouting(f.buildNow())
	must.True(policyOf(f.buildNow(), defaultPolicy.UID).UsedBy.OrgDefault)
}

func testGaps(t *testing.T, svc db.Service) {
	t.Helper()

	f := newFixture(t, svc)
	must := require.New(t)

	removed := f.user("removed", models.MemberRoleUser)
	member, err := svc.GetMemberByUserAndOrg(f.ctx, removed.UID, f.org.UID)
	must.NoError(err)
	must.NoError(svc.DeleteOrganizationMember(f.ctx, member.UID))

	goneSchedule := models.NewOnCallSchedule(f.org.UID, "gone", "UTC", models.RotationTypeDaily)
	must.NoError(svc.CreateOnCallSchedule(f.ctx, goneSchedule))
	must.NoError(svc.ReplaceOnCallScheduleUsers(f.ctx, goneSchedule.UID, []string{f.admin.UID}))
	must.NoError(svc.DeleteOnCallSchedule(f.ctx, goneSchedule.UID))

	empty := models.NewOnCallSchedule(f.org.UID, "empty", "UTC", models.RotationTypeDaily)
	must.NoError(svc.CreateOnCallSchedule(f.ctx, empty))
	must.NoError(svc.ReplaceOnCallScheduleUsers(f.ctx, empty.UID, []string{removed.UID}))

	future := models.NewOnCallSchedule(f.org.UID, "future", "UTC", models.RotationTypeDaily)
	future.StartAt = time.Now().Add(30 * day)
	must.NoError(svc.CreateOnCallSchedule(f.ctx, future))
	must.NoError(svc.ReplaceOnCallScheduleUsers(f.ctx, future.UID, []string{f.admin.UID}))

	live := models.NewOnCallSchedule(f.org.UID, "live", "UTC", models.RotationTypeDaily)
	must.NoError(svc.CreateOnCallSchedule(f.ctx, live))
	must.NoError(svc.ReplaceOnCallScheduleUsers(f.ctx, live.UID, []string{f.admin.UID}))

	disabledHook := f.integration("disabled-hook", models.ConnectionTypeWebhook, false)
	deletedHook := f.integration("deleted-hook", models.ConnectionTypeWebhook, true)
	must.NoError(svc.DeleteChannel(f.ctx, deletedHook.UID))

	slackOnly := models.NewSeverity(f.org.UID, "chat-"+uuid.NewString()[:6], "Chat only", []string{"slack"}, false)
	must.NoError(svc.CreateSeverity(f.ctx, slackOnly))

	cases := map[monitoringcoverage.GapKind]*models.EscalationPolicy{
		monitoringcoverage.GapNoSteps:   f.policy("no-steps", nil),
		monitoringcoverage.GapEmptyStep: f.policy("empty-step", nil, []target{}),
		monitoringcoverage.GapUserGone:  f.policy("user-gone", nil, userTarget(removed)),
		monitoringcoverage.GapScheduleGone: f.policy("schedule-gone", nil,
			[]target{{kind: models.EscalationTargetSchedule, uid: &goneSchedule.UID}}),
		monitoringcoverage.GapScheduleEmpty: f.policy("schedule-empty", nil,
			[]target{{kind: models.EscalationTargetSchedule, uid: &empty.UID}}),
		monitoringcoverage.GapScheduleNotStarted: f.policy("schedule-future", nil,
			[]target{{kind: models.EscalationTargetSchedule, uid: &future.UID}}),
		monitoringcoverage.GapIntegrationOff: f.policy("integration-off", nil,
			[]target{{kind: models.EscalationTargetConnection, uid: &disabledHook.UID}}),
		monitoringcoverage.GapSeveritySkipsPeople: f.policy("severity", &slackOnly.UID, userTarget(f.admin)),
	}

	deletedIntegration := f.policy("integration-deleted", nil,
		[]target{{kind: models.EscalationTargetConnection, uid: &deletedHook.UID}})
	schedulePolicy := f.policy("schedule-ok", nil, []target{{kind: models.EscalationTargetSchedule, uid: &live.UID}})
	adminsPolicy := f.policy("admins", nil, []target{{kind: models.EscalationTargetAllAdmins}})
	f.check("uses-admins", adminsPolicy, nil)

	report := f.buildNow()

	for kind, pol := range cases {
		row := policyOf(report, pol.UID)
		must.NotNil(row, kind)
		must.Len(row.Gaps, 1, kind)
		must.Equal(kind, row.Gaps[0].Kind, kind)
		must.NotEmpty(row.Gaps[0].Detail, kind)
		must.False(row.ReachesPerson, kind)
		must.False(row.ReachesAnyone, kind)
		must.True(row.Unused, kind)

		if kind != monitoringcoverage.GapNoSteps {
			must.Equal(1, row.Gaps[0].Step, kind)
		}
	}

	row := policyOf(report, deletedIntegration.UID)
	must.Equal(monitoringcoverage.GapIntegrationOff, row.Gaps[0].Kind)

	for _, pol := range []*models.EscalationPolicy{schedulePolicy, adminsPolicy} {
		row = policyOf(report, pol.UID)
		must.Empty(row.Gaps)
		must.True(row.ReachesPerson)
	}

	row = policyOf(report, adminsPolicy.UID)
	must.Equal(monitoringcoverage.PolicyUsage{Checks: 1}, row.UsedBy)
	must.False(row.Unused)
	must.Equal(len(cases)+1, report.Summary.PoliciesWithGaps)
	must.Equal(len(cases)+1, report.Summary.PoliciesReachingNobody)
}

func testTwoStepPolicy(t *testing.T, svc db.Service) {
	t.Helper()

	f := newFixture(t, svc)
	must := require.New(t)

	pol := f.policy("two-step", nil, []target{}, userTarget(f.admin))

	row := policyOf(f.buildNow(), pol.UID)
	must.True(row.ReachesPerson)
	must.True(row.ReachesAnyone)
	must.Len(row.Gaps, 1)
	must.Equal(monitoringcoverage.GapEmptyStep, row.Gaps[0].Kind)
	must.Equal(1, row.Gaps[0].Step)
}

// testSeverityConnections covers connection targets under a severity: a phone
// integration passes on sms, a webhook passes on its own type only.
func testSeverityConnections(t *testing.T, svc db.Service) {
	t.Helper()

	f := newFixture(t, svc)
	must := require.New(t)

	smsOnly := models.NewSeverity(f.org.UID, "sms-"+uuid.NewString()[:6], "SMS", []string{"sms"}, false)
	must.NoError(svc.CreateSeverity(f.ctx, smsOnly))

	phone := f.integration("phone", models.ConnectionTypeTwilio, true)
	hook := f.integration("hook", models.ConnectionTypeWebhook, true)

	phonePolicy := f.policy("phone", &smsOnly.UID, []target{{kind: models.EscalationTargetConnection, uid: &phone.UID}})
	hookPolicy := f.policy("hook", &smsOnly.UID, []target{{kind: models.EscalationTargetConnection, uid: &hook.UID}})
	plainHook := f.policy("plain-hook", nil, []target{{kind: models.EscalationTargetConnection, uid: &hook.UID}})
	check := f.check("hooked", plainHook, nil)

	report := f.buildNow()
	must.True(policyOf(report, phonePolicy.UID).ReachesAnyone)
	must.False(policyOf(report, phonePolicy.UID).ReachesPerson)
	must.False(policyOf(report, hookPolicy.UID).ReachesAnyone)
	must.True(policyOf(report, plainHook.UID).ReachesAnyone)

	routing := routingOf(report, check.UID)
	must.Equal(monitoringcoverage.RoutingChannelOnly, routing.Routing)
	must.Equal(monitoringcoverage.ReasonPolicyReachesNoPerson, routing.Reason)
}

func testMembers(t *testing.T, svc db.Service) {
	t.Helper()

	f := newFixture(t, svc)
	must := require.New(t)

	viewer := f.user("viewer", models.MemberRoleViewer)
	onCall := f.user("oncall", models.MemberRoleUser)

	telegram := models.NewUserContact(viewer.UID, f.org.UID, models.UserContactTypeTelegram, "12345", "")
	now := time.Now()
	telegram.VerifiedAt = &now
	must.NoError(svc.UpsertUserContact(f.ctx, telegram))
	must.NoError(svc.EnsureUserNotificationRoute(f.ctx, viewer.UID, f.org.UID, telegram.UID))

	sched := models.NewOnCallSchedule(f.org.UID, "primary", "UTC", models.RotationTypeDaily)
	must.NoError(svc.CreateOnCallSchedule(f.ctx, sched))
	must.NoError(svc.ReplaceOnCallScheduleUsers(f.ctx, sched.UID, []string{onCall.UID}))
	f.check("scheduled", f.policy("rota", nil, []target{{kind: models.EscalationTargetSchedule, uid: &sched.UID}}), nil)

	admins := f.policy("admins", nil, []target{{kind: models.EscalationTargetAllAdmins}})
	must.NoError(svc.UpdateOrganization(f.ctx, f.org.UID,
		models.OrganizationUpdate{DefaultEscalationPolicyUID: &admins.UID}))

	report := f.buildNow()
	must.Len(report.Members, 3)
	must.Equal(1, report.Summary.MembersUnreached)

	byUser := map[string]monitoringcoverage.MemberCoverage{}
	for _, row := range report.Members {
		byUser[row.UserUID] = row
	}

	must.Equal(escalationcoverage.CoveredByOrgDefault, byUser[f.admin.UID].CoveredBy)
	must.Equal(escalationcoverage.CoveredBySomeChecks, byUser[onCall.UID].CoveredBy)
	must.True(byUser[onCall.UID].EmailFallbackOnly)
	must.False(byUser[onCall.UID].Unreached)

	reader := byUser[viewer.UID]
	must.Equal(escalationcoverage.CoveredByNone, reader.CoveredBy)
	must.Equal("viewer", reader.Role)
	must.True(reader.Unreached)
	must.True(reader.HasUnusedMethods)
	must.False(reader.EmailFallbackOnly)
	must.Equal([]escalationcoverage.ChannelCoverage{
		{Type: models.UserContactTypeTelegram, Verified: true, Enabled: true},
	}, reader.Channels, "types and flags only, never the chat id")
}

// setVersionTimes moves the versions of a check to the given ages.
func (f *fixture) setVersionTimes(check *models.Check, now time.Time, ages ...time.Duration) {
	f.t.Helper()

	for i, age := range ages {
		_, err := f.db.DB().NewUpdate().Table("check_versions").
			Set("created_at = ?", now.Add(-age).UTC()).
			Where("check_uid = ? AND version = ?", check.UID, i+1).
			Exec(f.ctx)
		require.NoError(f.t, err)
	}
}

func (f *fixture) toggle(check *models.Check, states ...bool) {
	f.t.Helper()

	for _, state := range states {
		require.NoError(f.t, f.db.UpdateCheck(f.ctx, check.UID, &models.CheckUpdate{Enabled: &state}))
	}
}

func disabledOf(report *monitoringcoverage.Report, checkUID string) *monitoringcoverage.DisabledCheck {
	for i := range report.DisabledChecks {
		if report.DisabledChecks[i].CheckUID == checkUID {
			return &report.DisabledChecks[i]
		}
	}

	return nil
}

func testDisabled(t *testing.T, svc db.Service) {
	t.Helper()

	f := newFixture(t, svc)
	must := require.New(t)
	now := time.Now().UTC().Truncate(time.Second)
	from := now.Add(-3 * day)

	// Disabled before the period, enabled inside it.
	before := f.check("before", nil, nil)
	f.toggle(before, false, true)
	f.setVersionTimes(before, now, 10*day, 5*day, day)

	// Disabled inside the period, still disabled at its end.
	inside := f.check("inside", nil, nil)
	f.toggle(inside, false)
	f.setVersionTimes(inside, now, 10*day, day)

	// Toggled three times inside the period.
	thrice := f.check("thrice", nil, nil)
	f.toggle(thrice, false, true, false)
	f.setVersionTimes(thrice, now, 10*day, 2*day, 36*time.Hour, day)

	// Never disabled.
	never := f.check("never", nil, nil)
	f.setVersionTimes(never, now, 10*day)

	// The first toggle is made by the admin: the actor is their email.
	_, err := svc.DB().NewUpdate().Table("check_versions").
		Set("actor_user_uid = ?", f.admin.UID).
		Where("check_uid = ? AND version = 2", inside.UID).
		Exec(f.ctx)
	must.NoError(err)

	report := f.build(from, now)

	row := disabledOf(report, before.UID)
	must.NotNil(row)
	must.Len(row.Intervals, 1)
	must.True(row.Intervals[0].StartedBeforePeriod)
	must.Equal(from, row.Intervals[0].From)
	must.Equal(now.Add(-day), row.Intervals[0].To.UTC())
	must.Equal("system", row.Intervals[0].EnabledBy)
	must.Equal(int64((2 * day).Seconds()), row.DisabledSeconds)
	must.False(row.CurrentlyDisabled)
	must.False(row.HistoryTruncated)

	row = disabledOf(report, inside.UID)
	must.NotNil(row)
	must.Len(row.Intervals, 1)
	must.Nil(row.Intervals[0].To)
	must.Equal(f.admin.Email, row.Intervals[0].DisabledBy)
	must.True(row.CurrentlyDisabled)
	must.Equal(int64(day.Seconds()), row.DisabledSeconds)

	row = disabledOf(report, thrice.UID)
	must.NotNil(row)
	must.Len(row.Intervals, 2)
	must.Equal(int64((12*time.Hour + day).Seconds()), row.DisabledSeconds)

	must.Nil(disabledOf(report, never.UID), "never disabled: not listed")

	// Positive control: the same check with one toggle is listed.
	f.toggle(never, false)
	must.NotNil(disabledOf(f.build(from, time.Now()), never.UID))

	must.Equal(3, report.Summary.ChecksDisabledInPeriod)
	must.Equal(int64((2*day + day + 12*time.Hour + day).Seconds()), report.Summary.DisabledSecondsTotal)
}

func testTruncated(t *testing.T, svc db.Service) {
	t.Helper()

	f := newFixture(t, svc)
	must := require.New(t)
	now := time.Now().UTC().Truncate(time.Second)

	check := f.check("pruned", nil, nil)
	f.toggle(check, false, true, false)
	f.setVersionTimes(check, now, 10*day, 9*day, 2*day, day)

	// The two oldest versions were pruned, and the check predates the period.
	_, err := svc.DB().NewDelete().Table("check_versions").
		Where("check_uid = ? AND version <= 2", check.UID).Exec(f.ctx)
	must.NoError(err)

	_, err = svc.DB().NewUpdate().Table("checks").Set("created_at = ?", now.Add(-10*day)).
		Where("uid = ?", check.UID).Exec(f.ctx)
	must.NoError(err)

	row := disabledOf(f.build(now.Add(-3*day), now), check.UID)
	must.NotNil(row)
	must.True(row.HistoryTruncated)
	must.Equal(monitoringcoverage.NoteHistoryTruncated, row.Notes)
	must.NotNil(row.HistoryStartsAt)
	must.True(now.Add(-2*day).Equal(*row.HistoryStartsAt), "the oldest kept version")
	must.Len(row.Intervals, 1, "the time before the oldest kept version is not counted")
	must.Equal(int64(day.Seconds()), row.DisabledSeconds)
}

func testNoVersion(t *testing.T, svc db.Service) {
	t.Helper()

	f := newFixture(t, svc)
	must := require.New(t)
	now := time.Now().UTC().Truncate(time.Second)

	check := f.check("legacy", nil, nil)
	f.toggle(check, false)

	_, err := svc.DB().NewDelete().Table("check_versions").Where("check_uid = ?", check.UID).Exec(f.ctx)
	must.NoError(err)

	_, err = svc.DB().NewUpdate().Table("checks").Set("created_at = ?", now.Add(-10*day)).
		Where("uid = ?", check.UID).Exec(f.ctx)
	must.NoError(err)

	row := disabledOf(f.build(now.Add(-3*day), now), check.UID)
	must.NotNil(row, "no history: the current state held over the whole period")
	must.Equal(int64((3 * day).Seconds()), row.DisabledSeconds)
}

func testFormerAuthor(t *testing.T, svc db.Service) {
	t.Helper()

	f := newFixture(t, svc)
	must := require.New(t)
	now := time.Now().UTC().Truncate(time.Second)

	former := models.NewUser("former-" + uuid.NewString()[:8] + "@acme.test")
	must.NoError(svc.CreateUser(f.ctx, former))

	check := f.check("authored", nil, nil)
	f.toggle(check, false, true)
	f.setVersionTimes(check, now, 10*day, 2*day, day)

	_, err := svc.DB().NewUpdate().Table("check_versions").Set("actor_user_uid = ?", former.UID).
		Where("check_uid = ? AND version = 2", check.UID).Exec(f.ctx)
	must.NoError(err)

	_, err = svc.DB().NewUpdate().Table("check_versions").Set("actor_user_uid = ?", uuid.NewString()).
		Where("check_uid = ? AND version = 3", check.UID).Exec(f.ctx)
	must.NoError(err)

	row := disabledOf(f.build(now.Add(-3*day), now), check.UID)
	must.NotNil(row)
	must.Equal(former.Email, row.Intervals[0].DisabledBy, "a former member is still named")
	must.Equal("system", row.Intervals[0].EnabledBy, "an unknown user falls back to the origin")
}

func testEmptyOrg(t *testing.T, svc db.Service) {
	t.Helper()

	f := newFixture(t, svc)
	must := require.New(t)

	report := f.buildNow()
	must.Empty(report.Checks)
	must.Empty(report.Policies)
	must.Empty(report.DisabledChecks)
	must.Len(report.Members, 1)
	must.True(report.Members[0].Unreached)
	must.False(report.Members[0].HasUnusedMethods)
}
