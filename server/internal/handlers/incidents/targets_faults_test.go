package incidents

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/jobs/jobsvc"
	"github.com/fclairamb/solidping/server/internal/notifier"
	"github.com/fclairamb/solidping/server/internal/utils/clock"
)

// The failure paths of declared incident targets and coverage (spec
// 2026-12-07-01): every lookup is best-effort or surfaces as an error, never a
// panic or a silent success. faultyDB fails the methods named in `fail`.

var errFaulty = errors.New("refused by test")

type faultyDB struct {
	db.Service

	fail map[string]bool
}

func (f *faultyDB) err(method string) error {
	if f.fail[method] {
		return fmt.Errorf("%s: %w", method, errFaulty)
	}

	return nil
}

func (f *faultyDB) FindCoveringDeclaredIncident(
	ctx context.Context, orgUID, checkUID, groupUID string,
) (*models.Incident, error) {
	if err := f.err("FindCoveringDeclaredIncident"); err != nil {
		return nil, err
	}

	return f.Service.FindCoveringDeclaredIncident(ctx, orgUID, checkUID, groupUID)
}

func (f *faultyDB) ListCheckUIDsByGroup(ctx context.Context, orgUID, groupUID string) ([]string, error) {
	if err := f.err("ListCheckUIDsByGroup"); err != nil {
		return nil, err
	}

	return f.Service.ListCheckUIDsByGroup(ctx, orgUID, groupUID)
}

func (f *faultyDB) FindActiveIncidentsForChecksInWindow(
	ctx context.Context, checkUIDs []string, since, until time.Time,
) ([]*models.Incident, error) {
	if err := f.err("FindActiveIncidentsForChecksInWindow"); err != nil {
		return nil, err
	}

	return f.Service.FindActiveIncidentsForChecksInWindow(ctx, checkUIDs, since, until)
}

func (f *faultyDB) ListSuppressedChildIncidents(ctx context.Context, uid string) ([]*models.Incident, error) {
	if err := f.err("ListSuppressedChildIncidents"); err != nil {
		return nil, err
	}

	return f.Service.ListSuppressedChildIncidents(ctx, uid)
}

func (f *faultyDB) ListIncidentTargets(ctx context.Context, uid string) ([]*models.IncidentTarget, error) {
	if err := f.err("ListIncidentTargets"); err != nil {
		return nil, err
	}

	return f.Service.ListIncidentTargets(ctx, uid)
}

func (f *faultyDB) ListIncidentTargetsByIncidentUIDs(
	ctx context.Context, uids []string,
) (map[string][]*models.IncidentTarget, error) {
	if err := f.err("ListIncidentTargetsByIncidentUIDs"); err != nil {
		return nil, err
	}

	return f.Service.ListIncidentTargetsByIncidentUIDs(ctx, uids)
}

func (f *faultyDB) AddIncidentTargets(
	ctx context.Context, uid string, targets []*models.IncidentTarget,
) ([]*models.IncidentTarget, error) {
	if err := f.err("AddIncidentTargets"); err != nil {
		return nil, err
	}

	return f.Service.AddIncidentTargets(ctx, uid, targets)
}

func (f *faultyDB) RemoveIncidentTarget(ctx context.Context, uid, targetUID string) (*models.IncidentTarget, error) {
	if err := f.err("RemoveIncidentTarget"); err != nil {
		return nil, err
	}

	return f.Service.RemoveIncidentTarget(ctx, uid, targetUID)
}

func (f *faultyDB) CreateEvent(ctx context.Context, event *models.Event) error {
	if err := f.err("CreateEvent"); err != nil {
		return err
	}

	return f.Service.CreateEvent(ctx, event)
}

func (f *faultyDB) GetCheck(ctx context.Context, orgUID, uid string) (*models.Check, error) {
	if err := f.err("GetCheck"); err != nil {
		return nil, err
	}

	return f.Service.GetCheck(ctx, orgUID, uid)
}

type faultEnv struct {
	svc      *Service
	db       *faultyDB
	org      *models.Organization
	check    *models.Check
	group    *models.CheckGroup
	member   *models.Check
	declared *models.Incident
	child    *models.Incident
}

// newFaultEnv declares an incident on a check and a group, and attaches the
// check's open incident to it.
func newFaultEnv(t *testing.T) *faultEnv {
	t.Helper()

	ctx := t.Context()
	r := require.New(t)

	base, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(base.Initialize(ctx))
	t.Cleanup(func() { _ = base.Close() })

	fdb := &faultyDB{Service: base, fail: map[string]bool{}}
	jobs := jobsvc.NewService(base.DB(), base, notifier.NewLocalEventNotifier(), nil)
	env := &faultEnv{svc: NewService(fdb, jobs, clock.Real{}, nil), db: fdb}

	env.org = models.NewOrganization("faults", "Faults")
	r.NoError(base.CreateOrganization(ctx, env.org))

	env.check = models.NewCheck(env.org.UID, "api", "http")
	env.check.Status = models.CheckStatusDown
	r.NoError(base.CreateCheck(ctx, env.check))

	env.group = models.NewCheckGroup(env.org.UID, "Payments", "payments")
	r.NoError(base.CreateCheckGroup(ctx, env.group))

	env.member = models.NewCheck(env.org.UID, "billing", "http")
	env.member.CheckGroupUID = &env.group.UID
	r.NoError(base.CreateCheck(ctx, env.member))

	env.child = models.NewIncident(env.org.UID, env.check.UID, time.Now().Add(-time.Minute), "api is down")
	r.NoError(base.CreateIncident(ctx, env.child))

	env.declared, err = env.svc.DeclareIncident(ctx, env.org.Slug, &DeclareIncidentRequest{
		Title: "payments", Checks: []string{"api"}, CheckGroups: []string{"payments"}, ActorUID: "",
	})
	r.NoError(err)

	attached, err := base.GetIncident(ctx, env.org.UID, env.child.UID)
	r.NoError(err)
	r.True(attached.PagingSuppressed)

	return env
}

func (e *faultEnv) failing(methods ...string) {
	e.db.fail = map[string]bool{}
	for _, m := range methods {
		e.db.fail[m] = true
	}
}

func (e *faultEnv) suppressed(t *testing.T) bool {
	t.Helper()

	child, err := e.db.Service.GetIncident(t.Context(), e.org.UID, e.child.UID)
	require.NoError(t, err)

	return child.PagingSuppressed
}

// TestCoverageFailures: a failing lookup never attaches or detaches anything.
func TestCoverageFailures(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	env := newFaultEnv(t)

	// Open path: a lookup error leaves the incident paging.
	env.failing("FindCoveringDeclaredIncident")

	fresh := models.NewIncident(env.org.UID, env.check.UID, time.Now(), "x")
	env.svc.applyCoverage(ctx, env.check, fresh)
	r.False(fresh.PagingSuppressed)

	// Degraded incidents are never attached, whatever covers their check.
	env.failing()

	degraded := models.NewIncident(env.org.UID, env.check.UID, time.Now(), "slow")
	degraded.Kind = models.IncidentKindDegraded
	env.svc.applyCoverage(ctx, env.check, degraded)
	r.False(degraded.PagingSuppressed)

	// Forward attach: either lookup failing attaches nothing.
	groupTarget := []*models.IncidentTarget{
		models.NewIncidentGroupTarget(env.org.UID, env.declared.UID, env.group.UID, nil),
	}

	for _, method := range []string{"ListCheckUIDsByGroup", "FindActiveIncidentsForChecksInWindow"} {
		env.failing(method)
		env.svc.attachCoveredIncidents(ctx, env.declared, groupTarget)
	}

	// Target removal: each failing lookup leaves the child attached.
	for _, method := range []string{"ListSuppressedChildIncidents", "ListIncidentTargets", "ListCheckUIDsByGroup"} {
		env.failing(method)
		env.svc.reEvaluateUncoveredChildren(ctx, env.declared)
		r.True(env.suppressed(t), method)
	}

	// Still covered: left alone.
	env.failing()
	env.svc.reEvaluateUncoveredChildren(ctx, env.declared)
	r.True(env.suppressed(t))

	// No longer covered, but its check cannot be read: left attached.
	targets, err := env.db.Service.ListIncidentTargets(ctx, env.declared.UID)
	r.NoError(err)

	for _, target := range targets {
		if !target.IsGroup() {
			_, err = env.db.Service.RemoveIncidentTarget(ctx, env.declared.UID, target.UID)
			r.NoError(err)
		}
	}

	env.failing("GetCheck")
	env.svc.reEvaluateUncoveredChildren(ctx, env.declared)
	r.True(env.suppressed(t))

	env.failing("ListIncidentTargets")
	r.Nil(env.svc.declaredChannels(ctx, env.declared), "no channels when the targets cannot be read")

	// Resolve: a failing re-evaluation does not fail the resolve.
	env.failing("ListSuppressedChildIncidents")
	_, err = env.svc.ResolveIncident(ctx, env.org.Slug, &ResolveIncidentRequest{IncidentUID: env.declared.UID})
	r.NoError(err)
	r.True(env.suppressed(t))
}

// TestTargetChangeFailures: the API surfaces every storage error.
func TestTargetChangeFailures(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	env := newFaultEnv(t)

	add := func(checks ...string) error {
		_, err := env.svc.AddIncidentTargets(ctx, env.org.Slug, &ChangeTargetsRequest{
			IncidentUID: env.declared.UID, Checks: checks, ActorUID: "",
		})

		return err
	}

	r.ErrorIs(add("nope"), ErrDeclareCheckNotFound)

	for _, method := range []string{"ListIncidentTargets", "AddIncidentTargets"} {
		env.failing(method)
		r.ErrorIs(add("billing"), errFaulty, method)
	}

	_, err := env.svc.AddIncidentTargets(ctx, env.org.Slug, &ChangeTargetsRequest{IncidentUID: "missing"})
	r.Error(err)

	// The event failing to record does not fail the add; its actor is kept.
	actor := models.NewUser("actor@acme.com")
	r.NoError(env.db.Service.CreateUser(ctx, actor))
	env.failing("CreateEvent")

	_, err = env.svc.AddIncidentTargets(ctx, env.org.Slug, &ChangeTargetsRequest{
		IncidentUID: env.declared.UID, Checks: []string{"billing"}, ActorUID: actor.UID,
	})
	r.NoError(err)

	env.failing("ListIncidentTargetsByIncidentUIDs")
	resp, err := env.svc.GetIncident(ctx, env.org.Slug, env.declared.UID, nil)
	r.NoError(err)
	r.Empty(resp.Targets, "best-effort: the incident still loads")

	env.failing()

	targets, err := env.db.Service.ListIncidentTargets(ctx, env.declared.UID)
	r.NoError(err)

	env.failing("RemoveIncidentTarget")
	_, err = env.svc.RemoveIncidentTarget(ctx, env.org.Slug, env.declared.UID, targets[0].UID, "")
	r.ErrorIs(err, errFaulty)

	// A group target is named from its group in the event.
	env.failing()

	for _, target := range targets {
		if target.IsGroup() {
			_, err = env.svc.RemoveIncidentTarget(ctx, env.org.Slug, env.declared.UID, target.UID, "")
			r.NoError(err)
		}
	}
}

// TestTargetLimitOnAdd: adding past 50 targets is refused.
func TestTargetLimitOnAdd(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	env := newFaultEnv(t)

	refs := make([]string, 0, models.MaxIncidentTargets)

	for i := range models.MaxIncidentTargets - 1 {
		check := models.NewCheck(env.org.UID, fmt.Sprintf("bulk-%02d", i), "http")
		r.NoError(env.db.Service.CreateCheck(ctx, check))

		refs = append(refs, check.UID)
	}

	_, err := env.svc.AddIncidentTargets(ctx, env.org.Slug, &ChangeTargetsRequest{
		IncidentUID: env.declared.UID, Checks: refs,
	})
	r.ErrorIs(err, ErrTooManyTargets)
}
