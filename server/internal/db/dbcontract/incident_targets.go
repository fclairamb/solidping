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

// runIncidentTargets covers the declared incident targets (spec 2026-12-07-01):
// the rows, the legacy check_uid kept in step, the covering lookup, the
// checkUid list filter and what a check or group delete does to them.
func runIncidentTargets(t *testing.T, fix *fixture) {
	t.Helper()

	ctx := t.Context()
	must := require.New(t)
	svc := fix.svc

	// Its own org: the events it writes must not show in other groups' lists.
	org := models.NewOrganization("targets-org", "Targets Org")
	must.NoError(svc.CreateOrganization(ctx, org))
	orgUID := org.UID

	group := models.NewCheckGroup(orgUID, "Targets", "targets-group")
	must.NoError(svc.CreateCheckGroup(ctx, group))

	checkA := models.NewCheck(orgUID, "targets-a", "http")
	checkB := models.NewCheck(orgUID, "targets-b", "http")
	member := models.NewCheck(orgUID, "targets-member", "http")
	member.CheckGroupUID = &group.UID
	outsider := models.NewCheck(orgUID, "targets-outsider", "http")

	for _, check := range []*models.Check{checkA, checkB, member, outsider} {
		must.NoError(svc.CreateCheck(ctx, check))
	}

	// Declared on one check: check_uid is set, one row.
	single := declaredIncident(orgUID, checkA.UID, "single")
	must.NoError(svc.CreateIncidentWithTargets(ctx, single, []*models.IncidentTarget{
		models.NewIncidentCheckTarget(orgUID, single.UID, checkA.UID, &fix.user.UID),
	}))

	rows, err := svc.ListIncidentTargets(ctx, single.UID)
	must.NoError(err)
	must.Len(rows, 1)
	must.Equal(checkA.UID, *rows[0].CheckUID)
	must.False(rows[0].IsGroup())

	// Declared on a check and a group: no check_uid.
	multi := declaredIncident(orgUID, "", "multi")
	must.NoError(svc.CreateIncidentWithTargets(ctx, multi, []*models.IncidentTarget{
		models.NewIncidentCheckTarget(orgUID, multi.UID, checkB.UID, nil),
		models.NewIncidentGroupTarget(orgUID, multi.UID, group.UID, nil),
	}))

	byIncident, err := svc.ListIncidentTargetsByIncidentUIDs(ctx, []string{single.UID, multi.UID})
	must.NoError(err)
	must.Len(byIncident[single.UID], 1)
	must.Len(byIncident[multi.UID], 2)

	empty, err := svc.ListIncidentTargetsByIncidentUIDs(ctx, nil)
	must.NoError(err)
	must.Empty(empty)

	// Adding an existing target is a no-op; a new one is returned, and a
	// second target clears the legacy check_uid.
	added, err := svc.AddIncidentTargets(ctx, single.UID, []*models.IncidentTarget{
		models.NewIncidentCheckTarget(orgUID, single.UID, checkA.UID, nil),
		models.NewIncidentCheckTarget(orgUID, single.UID, outsider.UID, nil),
	})
	must.NoError(err)
	must.Len(added, 1)
	must.Equal(outsider.UID, *added[0].CheckUID)

	got, err := svc.GetIncident(ctx, orgUID, single.UID)
	must.NoError(err)
	must.Empty(got.CheckUID, "two targets: no legacy check")

	// Removing it brings the single check back.
	removed, err := svc.RemoveIncidentTarget(ctx, single.UID, added[0].UID)
	must.NoError(err)
	must.Equal(outsider.UID, *removed.CheckUID)

	got, err = svc.GetIncident(ctx, orgUID, single.UID)
	must.NoError(err)
	must.Equal(checkA.UID, got.CheckUID)

	_, err = svc.RemoveIncidentTarget(ctx, single.UID, uuid.New().String())
	must.ErrorIs(err, sql.ErrNoRows)

	// Covering lookup: directly, through the group, and not at all.
	covering, err := svc.FindCoveringDeclaredIncident(ctx, orgUID, checkA.UID, "")
	must.NoError(err)
	must.Equal(single.UID, covering.UID)

	covering, err = svc.FindCoveringDeclaredIncident(ctx, orgUID, member.UID, group.UID)
	must.NoError(err)
	must.Equal(multi.UID, covering.UID)

	_, err = svc.FindCoveringDeclaredIncident(ctx, orgUID, outsider.UID, "")
	must.ErrorIs(err, sql.ErrNoRows)

	// The checkUid filter, widened, lists the declared incident covering the
	// member through its group; narrow, it does not.
	list := func(include bool, checkUID string) []string {
		incidents, _, listErr := svc.ListIncidents(ctx, &models.ListIncidentsFilter{
			OrganizationUID: orgUID, CheckUIDs: []string{checkUID}, IncludeCoveringDeclared: include,
		})
		must.NoError(listErr)

		uids := make([]string, 0, len(incidents))
		for _, inc := range incidents {
			uids = append(uids, inc.UID)
		}

		return uids
	}
	must.Equal([]string{multi.UID}, list(true, member.UID))
	must.Empty(list(false, member.UID))
	must.Equal([]string{single.UID}, list(true, checkA.UID))

	// Deleting a covered check keeps the incident open, drops the row and
	// records the change.
	must.NoError(svc.DeleteCheck(ctx, checkA.UID))

	got, err = svc.GetIncident(ctx, orgUID, single.UID)
	must.NoError(err)
	must.Equal(models.IncidentStateActive, got.State)
	must.Empty(got.CheckUID)

	rows, err = svc.ListIncidentTargets(ctx, single.UID)
	must.NoError(err)
	must.Empty(rows)
	must.Equal(1, countTargetsChanged(t, svc, orgUID, single.UID))

	// Deleting the group does the same for the group row.
	must.NoError(svc.DeleteCheckGroup(ctx, group.UID))

	rows, err = svc.ListIncidentTargets(ctx, multi.UID)
	must.NoError(err)
	must.Len(rows, 1)
	must.Equal(checkB.UID, *rows[0].CheckUID)
	must.Equal(1, countTargetsChanged(t, svc, orgUID, multi.UID))

	got, err = svc.GetIncident(ctx, orgUID, multi.UID)
	must.NoError(err)
	must.Equal(checkB.UID, got.CheckUID, "one check left: the legacy column follows")

	// A resolved incident keeps its rows when its check goes.
	resolvedState := models.IncidentStateResolved
	must.NoError(svc.UpdateIncident(ctx, multi.UID, &models.IncidentUpdate{State: &resolvedState}))
	must.NoError(svc.DeleteCheck(ctx, checkB.UID))

	rows, err = svc.ListIncidentTargets(ctx, multi.UID)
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
