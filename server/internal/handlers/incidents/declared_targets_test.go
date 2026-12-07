package incidents_test

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/incidents"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
	"github.com/fclairamb/solidping/server/internal/jobs/jobtypes"
)

// Declared incidents covering several checks and check groups (spec
// 2026-12-07-01, issue #1272). Driven through the real state machine
// (ProcessCheckResult) on the rollup setup's in-memory SQLite and fake clock.

// declare declares an incident on the given checks and groups (slugs).
func (s *rollupSetup) declare(t *testing.T, checks, groups []string) *models.Incident {
	t.Helper()

	declared, err := s.svc.DeclareIncident(t.Context(), s.org.Slug, &incidents.DeclareIncidentRequest{
		Title: "payments are slow", Checks: checks, CheckGroups: groups, Via: "web",
	})
	require.NoError(t, err)

	return declared
}

// group creates a check group.
func (s *rollupSetup) group(t *testing.T, slug string) *models.CheckGroup {
	t.Helper()

	group := models.NewCheckGroup(s.org.UID, strings.ToUpper(slug), slug)
	require.NoError(t, s.dbSvc.CreateCheckGroup(t.Context(), group))

	return group
}

// inGroup creates a check that belongs to the group.
func (s *rollupSetup) inGroup(t *testing.T, slug string, group *models.CheckGroup) *models.Check {
	t.Helper()

	return s.checkWith(t, slug, func(c *models.Check) { c.CheckGroupUID = &group.UID })
}

// channel creates an enabled webhook channel, connected to the checks.
func (s *rollupSetup) channel(t *testing.T, name string, checks ...*models.Check) *models.Integration {
	t.Helper()

	ctx := t.Context()
	conn := models.NewIntegration(s.org.UID, models.ConnectionTypeWebhook, name)
	conn.Enabled = true
	require.NoError(t, s.dbSvc.CreateChannel(ctx, conn))

	for _, check := range checks {
		require.NoError(t, s.dbSvc.CreateCheckConnection(ctx, models.NewCheckConnection(check.UID, conn.UID, s.org.UID)))
	}

	return conn
}

func (s *rollupSetup) events(t *testing.T, incidentUID string, eventType models.EventType) []*models.Event {
	t.Helper()

	events, err := s.dbSvc.ListEvents(t.Context(), &models.ListEventsFilter{
		OrganizationUID: s.org.UID, IncidentUID: &incidentUID, EventTypes: []models.EventType{eventType},
	})
	require.NoError(t, err)

	return events
}

// TestDeclareIncident_SeveralTargets: two checks and one group make three
// target rows on one incident, no legacy check, and the responses list them.
func TestDeclareIncident_SeveralTargets(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := t.Context()
	s := newRollupSetup(t)

	s.check(t, "api")
	s.check(t, "web")
	payments := s.group(t, "payments")

	declared := s.declare(t, []string{"api", "web", "api"}, []string{"payments"})
	r.Empty(declared.CheckUID)
	r.Nil(declared.CheckGroupUID, "the group lives on its target row")

	targets, err := s.dbSvc.ListIncidentTargets(ctx, declared.UID)
	r.NoError(err)
	r.Len(targets, 3, "the duplicate check is dropped")

	got, err := s.svc.GetIncident(ctx, s.org.Slug, declared.UID, nil)
	r.NoError(err)
	r.Len(got.Targets, 3)
	r.Equal("api", *got.Targets[0].CheckSlug)
	r.Equal(payments.UID, *got.Targets[2].CheckGroupUID)
	r.Equal("PAYMENTS", *got.Targets[2].CheckGroupName)

	created := s.events(t, declared.UID, models.EventTypeIncidentCreated)
	r.Len(created, 1)
	r.Len(created[0].Payload["targets"], 3)

	list, err := s.svc.ListIncidents(ctx, s.org.Slug, &incidents.ListIncidentsOptions{Size: 20})
	r.NoError(err)
	r.Len(list.Data, 1)
	r.Len(list.Data[0].Targets, 3)
}

// TestDeclareIncident_LegacyCheckField: the single `check` field still works:
// one row, check_uid set as before, plus the targets.
func TestDeclareIncident_LegacyCheckField(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := t.Context()
	s := newRollupSetup(t)

	api := s.check(t, "api")

	declared, err := s.svc.DeclareIncident(ctx, s.org.Slug, &incidents.DeclareIncidentRequest{
		Title: "api slow", Check: "api", Checks: []string{api.UID}, Via: "web",
	})
	r.NoError(err)
	r.Equal(api.UID, declared.CheckUID)

	response := s.svc.IncidentResponseFor(ctx, declared)
	r.Equal(api.UID, response.CheckUID)
	r.Len(response.Targets, 1)
	r.Equal(api.UID, *response.Targets[0].CheckUID)
}

// TestDeclareIncident_RefusedTargets: an unknown check or group, or more than
// 50 targets, refuses the declaration and creates nothing.
func TestDeclareIncident_RefusedTargets(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := t.Context()
	s := newRollupSetup(t)

	s.check(t, "api")

	declare := func(checks, groups []string) error {
		_, err := s.svc.DeclareIncident(ctx, s.org.Slug, &incidents.DeclareIncidentRequest{
			Title: "x", Checks: checks, CheckGroups: groups, Via: "web",
		})

		return err
	}

	r.ErrorIs(declare([]string{"api", "nope"}, nil), incidents.ErrDeclareCheckNotFound)
	r.ErrorIs(declare([]string{"api"}, []string{"nope"}), incidents.ErrDeclareGroupNotFound)

	many := make([]string, 0, 51)
	for i := range 51 {
		many = append(many, s.check(t, fmt.Sprintf("bulk-%02d", i)).UID)
	}

	r.ErrorIs(declare(many, nil), incidents.ErrTooManyTargets)
	r.ErrorIs(declare(append(many, many...), nil), incidents.ErrTooManyTargets,
		"a huge list is refused before it is resolved")

	list, err := s.svc.ListIncidents(ctx, s.org.Slug, &incidents.ListIncidentsOptions{Size: 20})
	r.NoError(err)
	r.Empty(list.Data, "nothing was created")
}

// TestCoverage_CoveredCheckOpensSuppressed: a covered check that fails opens
// its own incident, suppressed and caused by the declared one, and queues no
// notification. A check added to a covered group later is covered too. The
// positive control, an uncovered check failing in the same test, pages.
func TestCoverage_CoveredCheckOpensSuppressed(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := t.Context()
	s := newRollupSetup(t)

	api := s.check(t, "api")
	payments := s.group(t, "payments")
	other := s.check(t, "other")
	s.channel(t, "ops", api, other)

	declared := s.declare(t, []string{"api"}, []string{"payments"})

	// Added to the group after the declaration: covered all the same.
	late := s.inGroup(t, "late-member", payments)
	s.channel(t, "late-ops", late)

	before := pendingNotificationJobs(t, s.dbSvc, s.org.UID)

	for _, check := range []*models.Check{api, late} {
		s.fail(t, check)

		inc := s.activeIncident(t, check)
		r.True(inc.PagingSuppressed, check.UID)
		r.Equal(declared.UID, *inc.CausedByIncidentUID)
	}

	r.Equal(before, pendingNotificationJobs(t, s.dbSvc, s.org.UID), "covered failures page nobody")

	s.fail(t, other)
	r.False(s.activeIncident(t, other).PagingSuppressed)
	r.Greater(pendingNotificationJobs(t, s.dbSvc, s.org.UID), before, "an uncovered failure pages")

	// The check's page lists the declared incident covering it through its group.
	list, err := s.svc.ListIncidents(ctx, s.org.Slug, &incidents.ListIncidentsOptions{
		CheckUIDs: []string{"late-member"}, Size: 20,
	})
	r.NoError(err)

	uids := make([]string, 0, len(list.Data))
	for _, inc := range list.Data {
		uids = append(uids, inc.UID)
	}

	r.Contains(uids, declared.UID)
	r.Len(uids, 2, "its own incident and the declared one")
}

// TestCoverage_AttachesAlreadyOpenIncidents: an automatic incident open before
// the declaration is attached (it stops paging, so its pending escalation
// steps and reminders find it suppressed and send nothing), and one rolled_up
// event records it.
func TestCoverage_AttachesAlreadyOpenIncidents(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	s := newRollupSetup(t)

	s.defaultPagingPolicy(t)

	api := s.check(t, "api")
	other := s.check(t, "other")
	s.fail(t, api)
	s.fail(t, other)

	open := s.activeIncident(t, api)
	r.False(open.PagingSuppressed)

	// Its step was queued when it opened, before the declaration.
	pending := s.escalationJob(t, open.UID)

	declared := s.declare(t, []string{"api"}, nil)

	attached := s.reload(t, open)
	r.True(attached.PagingSuppressed)
	r.Equal(declared.UID, *attached.CausedByIncidentUID)
	r.Len(s.rolledUpEvents(t, open), 1)
	r.False(s.reload(t, declared).PagingSuppressed, "the declared incident itself is never attached")

	// The pending step fires and sends nothing.
	before := pendingNotificationJobs(t, s.dbSvc, s.org.UID)
	s.runJob(t, pending)
	r.Equal(before, pendingNotificationJobs(t, s.dbSvc, s.org.UID), "the attached incident pages nobody")
	r.Empty(s.events(t, open.UID, models.EventTypeIncidentEscalated))

	// Positive control: the uncovered incident's step escalates.
	s.runJob(t, s.escalationJob(t, s.activeIncident(t, other).UID))
	r.Len(s.events(t, s.activeIncident(t, other).UID, models.EventTypeIncidentEscalated), 1)
}

// defaultPagingPolicy makes a one-step all-admins policy the org default, so
// every incident queues an escalation_step job when it opens.
func (s *rollupSetup) defaultPagingPolicy(t *testing.T) {
	t.Helper()

	ctx := t.Context()
	r := require.New(t)

	policy := models.NewEscalationPolicy(s.org.UID, "paging")
	r.NoError(s.dbSvc.CreateEscalationPolicy(ctx, policy))

	step := models.NewEscalationPolicyStep(policy.UID, 0, 0)
	r.NoError(s.dbSvc.ReplaceEscalationPolicySteps(ctx, policy.UID,
		[]*models.EscalationPolicyStep{step},
		map[int][]*models.EscalationPolicyTarget{0: {{
			UID: uuid.New().String(), StepUID: step.UID, TargetType: models.EscalationTargetAllAdmins,
		}}},
	))
	r.NoError(s.dbSvc.UpdateOrganization(ctx, s.org.UID, models.OrganizationUpdate{
		DefaultEscalationPolicyUID: &policy.UID,
	}))
}

// escalationJob is the escalation_step job queued for an incident.
func (s *rollupSetup) escalationJob(t *testing.T, incidentUID string) *models.Job {
	t.Helper()

	jobs, err := s.dbSvc.ListJobs(t.Context(), &s.org.UID, 100)
	require.NoError(t, err)

	for _, job := range jobs {
		if job.Type == string(jobdef.JobTypeEscalationStep) && job.Config["incidentUid"] == incidentUID {
			return job
		}
	}

	require.FailNow(t, "no escalation step queued", incidentUID)

	return nil
}

// runJob runs an escalation_step job the way the worker does.
func (s *rollupSetup) runJob(t *testing.T, job *models.Job) {
	t.Helper()

	raw, err := json.Marshal(job.Config)
	require.NoError(t, err)

	runner, err := (&jobtypes.EscalationStepJobDefinition{}).CreateJobRun(raw)
	require.NoError(t, err)
	require.NoError(t, runner.Run(t.Context(), &jobdef.JobContext{
		DB: s.dbSvc.DB(), DBService: s.dbSvc, Logger: slog.Default(),
	}))
}

// TestCoverage_RollupParentWins: an incident that rolled up under a hard
// parent keeps that parent when a declared incident covers its check too.
func TestCoverage_RollupParentWins(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	s := newRollupSetup(t)

	parent := s.check(t, "database")
	child := s.check(t, "api")
	s.hardEdge(t, parent, child)

	s.fail(t, parent)
	parentInc := s.activeIncident(t, parent)

	// Declared before the child fails: the open path finds the rollup parent first.
	s.declare(t, []string{"api"}, nil)

	s.clk.Advance(30 * time.Second)
	s.fail(t, child)

	childInc := s.activeIncident(t, child)
	r.True(childInc.PagingSuppressed)
	r.Equal(parentInc.UID, *childInc.CausedByIncidentUID)

	// Declared after: the already-attached child is not stolen.
	s.declare(t, []string{"api"}, nil)
	r.Equal(parentInc.UID, *s.reload(t, childInc).CausedByIncidentUID)
}

// TestDeclaredResolve_ReEvaluatesChildren: resolving the declared incident
// detaches a recovered child silently and makes a failing one page.
func TestDeclaredResolve_ReEvaluatesChildren(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := t.Context()
	s := newRollupSetup(t)

	recovering := s.checkWith(t, "recovering", func(c *models.Check) { c.RecoveryPeriodSeconds = 3600 })
	failing := s.check(t, "failing")
	s.channel(t, "ops", recovering, failing)

	declared := s.declare(t, []string{"recovering", "failing"}, nil)

	s.fail(t, recovering)
	s.fail(t, failing)

	recoveredInc := s.activeIncident(t, recovering)
	failingInc := s.activeIncident(t, failing)
	r.True(recoveredInc.PagingSuppressed)
	r.True(failingInc.PagingSuppressed)

	// Up again, but its incident stays open for its recovery period.
	s.clk.Advance(time.Minute)
	r.Equal(models.CheckStatusUp, s.succeed(t, recovering).Status)

	before := pendingNotificationJobs(t, s.dbSvc, s.org.UID)

	_, err := s.svc.ResolveIncident(ctx, s.org.Slug, &incidents.ResolveIncidentRequest{
		IncidentUID: declared.UID, Via: "web",
	})
	r.NoError(err)

	r.False(s.reload(t, recoveredInc).PagingSuppressed)
	r.Len(s.events(t, recoveredInc.UID, models.EventTypeIncidentRollupDetached), 1, "detached silently")

	r.False(s.reload(t, failingInc).PagingSuppressed)
	r.Len(s.events(t, failingInc.UID, models.EventTypeIncidentReopened), 1)
	r.Greater(pendingNotificationJobs(t, s.dbSvc, s.org.UID), before, "the failing child pages now")
}

// TestDeclaredChannels_Union: two checks sharing one channel and each with a
// channel of its own reach three channels, not four. With no channel at all,
// the org's default channels.
func TestDeclaredChannels_Union(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	s := newRollupSetup(t)

	first := s.check(t, "first")
	second := s.check(t, "second")
	s.channel(t, "shared", first, second)
	s.channel(t, "first-only", first)
	s.channel(t, "second-only", second)

	before := pendingNotificationJobs(t, s.dbSvc, s.org.UID)
	s.declare(t, []string{"first", "second"}, nil)
	r.Equal(before+3, pendingNotificationJobs(t, s.dbSvc, s.org.UID))

	silent := s.check(t, "silent")
	def := s.channel(t, "default")
	def.IsDefault = true
	isDefault := true
	r.NoError(s.dbSvc.UpdateChannel(t.Context(), def.UID, &models.IntegrationUpdate{IsDefault: &isDefault}))

	before = pendingNotificationJobs(t, s.dbSvc, s.org.UID)
	s.declare(t, []string{silent.UID}, nil)
	r.Equal(before+1, pendingNotificationJobs(t, s.dbSvc, s.org.UID), "no channel: the org default")
}

// TestIncidentTargets_AddAndRemove: targets come and go while the incident is
// open, each change writes one event, an existing target is a no-op, and the
// changes are refused on a resolved incident and on a check incident.
func TestIncidentTargets_AddAndRemove(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := t.Context()
	s := newRollupSetup(t)

	api := s.check(t, "api")
	web := s.check(t, "web")
	s.group(t, "billing")

	declared := s.declare(t, []string{"api"}, nil)

	resp, err := s.svc.AddIncidentTargets(ctx, s.org.Slug, &incidents.ChangeTargetsRequest{
		IncidentUID: declared.UID, Checks: []string{"api", "web"}, CheckGroups: []string{"billing"},
	})
	r.NoError(err)
	r.Len(resp.Targets, 3)
	r.Empty(resp.CheckUID, "several targets: no legacy check")

	changed := s.events(t, declared.UID, models.EventTypeIncidentTargetsChanged)
	r.Len(changed, 1)
	r.Len(changed[0].Payload["added"], 2, "the existing target is not re-added")

	_, err = s.svc.AddIncidentTargets(ctx, s.org.Slug, &incidents.ChangeTargetsRequest{
		IncidentUID: declared.UID, Checks: []string{"web"},
	})
	r.NoError(err)
	r.Len(s.events(t, declared.UID, models.EventTypeIncidentTargetsChanged), 1, "a no-op writes nothing")

	// web is covered; once removed, its failing child pages.
	s.fail(t, web)
	webInc := s.activeIncident(t, web)
	r.True(webInc.PagingSuppressed)

	var webTarget string

	for _, target := range resp.Targets {
		if target.CheckUID != nil && *target.CheckUID == web.UID {
			webTarget = target.UID
		}
	}

	resp, err = s.svc.RemoveIncidentTarget(ctx, s.org.Slug, declared.UID, webTarget, "")
	r.NoError(err)
	r.Len(resp.Targets, 2)
	r.Len(s.events(t, declared.UID, models.EventTypeIncidentTargetsChanged), 2)

	// The camelCase payload names its actor as actorUid (spec 2026-12-07-01).
	actor := models.NewUser("actor@acme.com")
	r.NoError(s.dbSvc.CreateUser(ctx, actor))

	resp, err = s.svc.AddIncidentTargets(ctx, s.org.Slug, &incidents.ChangeTargetsRequest{
		IncidentUID: declared.UID, Checks: []string{"web"}, ActorUID: actor.UID,
	})
	r.NoError(err)

	attributed := s.events(t, declared.UID, models.EventTypeIncidentTargetsChanged)
	r.Len(attributed, 3)

	var withActor *models.Event

	for _, event := range attributed {
		if event.ActorUID != nil {
			withActor = event
		}
	}

	r.NotNil(withActor)
	r.Equal(actor.UID, *withActor.ActorUID)
	r.Equal(actor.UID, withActor.Payload["actorUid"])
	r.NotContains(withActor.Payload, "actor_uid")

	resp, err = s.svc.RemoveIncidentTarget(ctx, s.org.Slug, declared.UID, targetUIDOf(resp, web.UID), "")
	r.NoError(err)
	r.False(s.reload(t, webInc).PagingSuppressed, "no longer covered and still down: it pages")

	_, err = s.svc.RemoveIncidentTarget(ctx, s.org.Slug, declared.UID, uuid.New().String(), "")
	r.ErrorIs(err, incidents.ErrTargetNotFound)

	_, err = s.svc.RemoveIncidentTarget(ctx, s.org.Slug, declared.UID, "not-a-uuid", "")
	r.ErrorIs(err, incidents.ErrTargetNotFound)

	// Refused on a check incident...
	s.fail(t, api)
	apiInc := s.activeIncident(t, api)
	_, err = s.svc.AddIncidentTargets(ctx, s.org.Slug, &incidents.ChangeTargetsRequest{
		IncidentUID: apiInc.UID, Checks: []string{"web"},
	})
	r.ErrorIs(err, incidents.ErrTargetsNotDeclared)

	// ...and once the declared incident is resolved.
	_, err = s.svc.ResolveIncident(ctx, s.org.Slug, &incidents.ResolveIncidentRequest{IncidentUID: declared.UID})
	r.NoError(err)

	_, err = s.svc.AddIncidentTargets(ctx, s.org.Slug, &incidents.ChangeTargetsRequest{
		IncidentUID: declared.UID, Checks: []string{"web"},
	})
	r.ErrorIs(err, incidents.ErrTargetsIncidentResolved)

	_, err = s.svc.RemoveIncidentTarget(ctx, s.org.Slug, declared.UID, resp.Targets[0].UID, "")
	r.ErrorIs(err, incidents.ErrTargetsIncidentResolved)

	_, err = s.svc.AddIncidentTargets(ctx, "nope", &incidents.ChangeTargetsRequest{IncidentUID: declared.UID})
	r.ErrorIs(err, incidents.ErrOrganizationNotFound)

	_, err = s.svc.RemoveIncidentTarget(ctx, "nope", declared.UID, webTarget, "")
	r.ErrorIs(err, incidents.ErrOrganizationNotFound)
}

// TestIncidentTargets_AddRace pins both orders of a target add racing a
// covered check's failure: the target first (the open path sees the row) and
// the failure first (the attach on add sees the incident). Either way the
// incident ends attached and suppressed.
func TestIncidentTargets_AddRace(t *testing.T) {
	t.Parallel()

	for _, targetFirst := range []bool{true, false} {
		t.Run(fmt.Sprintf("target_first_%v", targetFirst), func(t *testing.T) {
			t.Parallel()
			r := require.New(t)
			s := newRollupSetup(t)

			s.check(t, "anchor")
			api := s.check(t, "api")
			declared := s.declare(t, []string{"anchor"}, nil)

			add := func() {
				_, err := s.svc.AddIncidentTargets(t.Context(), s.org.Slug, &incidents.ChangeTargetsRequest{
					IncidentUID: declared.UID, Checks: []string{"api"},
				})
				r.NoError(err)
			}

			if targetFirst {
				add()
				s.fail(t, api)
			} else {
				s.fail(t, api)
				r.False(s.activeIncident(t, api).PagingSuppressed)
				add()
			}

			inc := s.activeIncident(t, api)
			r.True(inc.PagingSuppressed)
			r.Equal(declared.UID, *inc.CausedByIncidentUID)
		})
	}
}

// targetUIDOf is the UID of the response's target row for one check.
func targetUIDOf(resp *incidents.IncidentResponse, checkUID string) string {
	for _, target := range resp.Targets {
		if target.CheckUID != nil && *target.CheckUID == checkUID {
			return target.UID
		}
	}

	return ""
}
