package dbcontract

import (
	"database/sql"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// targetsEnv is the org, checks, group and incidents runIncidentTargets
// builds and its phases share.
type targetsEnv struct {
	svc      db.Service
	orgUID   string
	userUID  string
	group    *models.CheckGroup
	checkA   *models.Check
	checkB   *models.Check
	member   *models.Check
	outsider *models.Check
	single   *models.Incident
	multi    *models.Incident
}

// runIncidentTargets covers the declared incident targets (spec 2026-12-07-01):
// the rows, the legacy check_uid kept in step, the covering lookup, the
// checkUid list filter and what a check or group delete does to them.
func runIncidentTargets(t *testing.T, fix *fixture) {
	t.Helper()

	env := newTargetsEnv(t, fix)

	t.Run("rows", func(t *testing.T) { targetsRows(t, env) })
	t.Run("covering", func(t *testing.T) { targetsCovering(t, env) })
	t.Run("deletes", func(t *testing.T) { targetsDeletes(t, env) })
}

func newTargetsEnv(t *testing.T, fix *fixture) *targetsEnv {
	t.Helper()

	ctx := t.Context()
	must := require.New(t)
	svc := fix.svc

	// Its own org: the events it writes must not show in other groups' lists.
	org := models.NewOrganization("targets-org", "Targets Org")
	must.NoError(svc.CreateOrganization(ctx, org))

	env := &targetsEnv{svc: svc, orgUID: org.UID, userUID: fix.user.UID}

	env.group = models.NewCheckGroup(org.UID, "Targets", "targets-group")
	must.NoError(svc.CreateCheckGroup(ctx, env.group))

	env.checkA = models.NewCheck(org.UID, "targets-a", "http")
	env.checkB = models.NewCheck(org.UID, "targets-b", "http")
	env.member = models.NewCheck(org.UID, "targets-member", "http")
	env.member.CheckGroupUID = &env.group.UID
	env.outsider = models.NewCheck(org.UID, "targets-outsider", "http")

	for _, check := range []*models.Check{env.checkA, env.checkB, env.member, env.outsider} {
		must.NoError(svc.CreateCheck(ctx, check))
	}

	// Declared on one check, and on a check and a group.
	env.single = declaredIncident(org.UID, env.checkA.UID, "single")
	must.NoError(svc.CreateIncidentWithTargets(ctx, env.single, []*models.IncidentTarget{
		models.NewIncidentCheckTarget(org.UID, env.single.UID, env.checkA.UID, &env.userUID),
	}))

	env.multi = declaredIncident(org.UID, "", "multi")
	must.NoError(svc.CreateIncidentWithTargets(ctx, env.multi, []*models.IncidentTarget{
		models.NewIncidentCheckTarget(org.UID, env.multi.UID, env.checkB.UID, nil),
		models.NewIncidentGroupTarget(org.UID, env.multi.UID, env.group.UID, nil),
	}))

	return env
}

// targetsRows: listing, batch listing, an idempotent add and a remove, with
// the legacy check_uid following.
func targetsRows(t *testing.T, env *targetsEnv) {
	t.Helper()

	ctx := t.Context()
	must := require.New(t)
	svc := env.svc

	rows, err := svc.ListIncidentTargets(ctx, env.single.UID)
	must.NoError(err)
	must.Len(rows, 1)
	must.Equal(env.checkA.UID, *rows[0].CheckUID)
	must.False(rows[0].IsGroup())

	byIncident, err := svc.ListIncidentTargetsByIncidentUIDs(ctx, []string{env.single.UID, env.multi.UID})
	must.NoError(err)
	must.Len(byIncident[env.single.UID], 1)
	must.Len(byIncident[env.multi.UID], 2)

	empty, err := svc.ListIncidentTargetsByIncidentUIDs(ctx, nil)
	must.NoError(err)
	must.Empty(empty)

	// Adding an existing target is a no-op; a new one is returned, and a
	// second target clears the legacy check_uid.
	added, err := svc.AddIncidentTargets(ctx, env.single.UID, []*models.IncidentTarget{
		models.NewIncidentCheckTarget(env.orgUID, env.single.UID, env.checkA.UID, nil),
		models.NewIncidentCheckTarget(env.orgUID, env.single.UID, env.outsider.UID, nil),
	})
	must.NoError(err)
	must.Len(added, 1)
	must.Equal(env.outsider.UID, *added[0].CheckUID)

	got, err := svc.GetIncident(ctx, env.orgUID, env.single.UID)
	must.NoError(err)
	must.Empty(got.CheckUID, "two targets: no legacy check")

	// Removing it brings the single check back.
	removed, err := svc.RemoveIncidentTarget(ctx, env.single.UID, added[0].UID)
	must.NoError(err)
	must.Equal(env.outsider.UID, *removed.CheckUID)

	got, err = svc.GetIncident(ctx, env.orgUID, env.single.UID)
	must.NoError(err)
	must.Equal(env.checkA.UID, got.CheckUID)

	_, err = svc.RemoveIncidentTarget(ctx, env.single.UID, uuid.New().String())
	must.ErrorIs(err, sql.ErrNoRows)
}

// targetsCovering: the covering lookup and the widened checkUid filter.
func targetsCovering(t *testing.T, env *targetsEnv) {
	t.Helper()

	ctx := t.Context()
	must := require.New(t)
	svc := env.svc

	covering, err := svc.FindCoveringDeclaredIncident(ctx, env.orgUID, env.checkA.UID, "")
	must.NoError(err)
	must.Equal(env.single.UID, covering.UID)

	covering, err = svc.FindCoveringDeclaredIncident(ctx, env.orgUID, env.member.UID, env.group.UID)
	must.NoError(err)
	must.Equal(env.multi.UID, covering.UID)

	_, err = svc.FindCoveringDeclaredIncident(ctx, env.orgUID, env.outsider.UID, "")
	must.ErrorIs(err, sql.ErrNoRows)

	// The checkUid filter, widened, lists the declared incident covering the
	// member through its group; narrow, it does not.
	list := func(include bool, checkUID string) []string {
		incidents, _, listErr := svc.ListIncidents(ctx, &models.ListIncidentsFilter{
			OrganizationUID: env.orgUID, CheckUIDs: []string{checkUID}, IncludeCoveringDeclared: include,
		})
		must.NoError(listErr)

		uids := make([]string, 0, len(incidents))
		for _, inc := range incidents {
			uids = append(uids, inc.UID)
		}

		return uids
	}
	must.Equal([]string{env.multi.UID}, list(true, env.member.UID))
	must.Empty(list(false, env.member.UID))
	must.Equal([]string{env.single.UID}, list(true, env.checkA.UID))
}

// targetsDeletes: a check or group delete drops the rows of open incidents,
// keeps them open and records the change; resolved incidents keep theirs.
func targetsDeletes(t *testing.T, env *targetsEnv) {
	t.Helper()

	ctx := t.Context()
	must := require.New(t)
	svc := env.svc

	must.NoError(svc.DeleteCheck(ctx, env.checkA.UID))

	got, err := svc.GetIncident(ctx, env.orgUID, env.single.UID)
	must.NoError(err)
	must.Equal(models.IncidentStateActive, got.State)
	must.Empty(got.CheckUID)

	rows, err := svc.ListIncidentTargets(ctx, env.single.UID)
	must.NoError(err)
	must.Empty(rows)
	must.Equal(1, countTargetsChanged(t, svc, env.orgUID, env.single.UID))

	must.NoError(svc.DeleteCheckGroup(ctx, env.group.UID))

	rows, err = svc.ListIncidentTargets(ctx, env.multi.UID)
	must.NoError(err)
	must.Len(rows, 1)
	must.Equal(env.checkB.UID, *rows[0].CheckUID)
	must.Equal(1, countTargetsChanged(t, svc, env.orgUID, env.multi.UID))

	got, err = svc.GetIncident(ctx, env.orgUID, env.multi.UID)
	must.NoError(err)
	must.Equal(env.checkB.UID, got.CheckUID, "one check left: the legacy column follows")

	resolvedState := models.IncidentStateResolved
	must.NoError(svc.UpdateIncident(ctx, env.multi.UID, &models.IncidentUpdate{State: &resolvedState}))
	must.NoError(svc.DeleteCheck(ctx, env.checkB.UID))

	rows, err = svc.ListIncidentTargets(ctx, env.multi.UID)
	must.NoError(err)
	must.Len(rows, 1)
}

func declaredIncident(orgUID, checkUID, title string) *models.Incident {
	incident := models.NewIncident(orgUID, checkUID, time.Now(), title)
	incident.Source = models.IncidentSourceDeclared

	return incident
}

func countTargetsChanged(t *testing.T, svc db.Service, orgUID, incidentUID string) int {
	t.Helper()

	events, err := svc.ListEvents(t.Context(), &models.ListEventsFilter{
		OrganizationUID: orgUID,
		IncidentUID:     &incidentUID,
		EventTypes:      []models.EventType{models.EventTypeIncidentTargetsChanged},
	})
	require.NoError(t, err)

	return len(events)
}
