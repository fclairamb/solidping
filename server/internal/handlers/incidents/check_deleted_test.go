package incidents_test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/incidents"
)

// TestNotifyCheckDeletedIncidentsQueuesOneResolved pins the resolved open
// question of spec 2026-10-08-02: a single-check delete sends exactly one
// "resolved" notification per incident it closed, recorded with
// resolution_type check_deleted.
func TestNotifyCheckDeletedIncidentsQueuesOneResolved(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := context.Background()
	s := newResolveSetup(t)

	r.NoError(s.dbSvc.DeleteCheck(ctx, s.check.UID))
	r.Equal(0, pendingNotificationJobs(t, s.dbSvc, s.org.UID),
		"the DB layer resolves silently: notifying is the service's job")

	s.svc.NotifyCheckDeletedIncidents(ctx, s.org.UID, s.check, []string{s.incident.UID})

	r.Equal(1, pendingNotificationJobs(t, s.dbSvc, s.org.UID),
		"one resolved notification for the one bound channel")

	var resolved []*models.Event
	for _, event := range listIncidentEvents(t, s.dbSvc, s.org.UID, s.incident.UID) {
		if event.EventType == models.EventTypeIncidentResolved {
			resolved = append(resolved, event)
		}
	}

	r.Len(resolved, 1)
	r.Equal(models.ResolutionTypeCheckDeleted, resolved[0].Payload["resolution_type"])
	r.Equal(s.check.UID, resolved[0].Payload["check_uid"])
}

// TestNotifyCheckDeletedIncidentsSkipsOtherResolutions: an incident resolved
// some other way in between was already announced; it is not told twice.
func TestNotifyCheckDeletedIncidentsSkipsOtherResolutions(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := context.Background()
	s := newResolveSetup(t)

	// Still active: nothing to say.
	s.svc.NotifyCheckDeletedIncidents(ctx, s.org.UID, s.check, []string{s.incident.UID})
	r.Equal(0, pendingNotificationJobs(t, s.dbSvc, s.org.UID))

	_, err := s.svc.ResolveIncident(ctx, s.org.Slug, &incidents.ResolveIncidentRequest{IncidentUID: s.incident.UID})
	r.NoError(err)

	before := pendingNotificationJobs(t, s.dbSvc, s.org.UID)

	r.NoError(s.dbSvc.DeleteCheck(ctx, s.check.UID))
	s.svc.NotifyCheckDeletedIncidents(ctx, s.org.UID, s.check, []string{s.incident.UID})

	r.Equal(before, pendingNotificationJobs(t, s.dbSvc, s.org.UID),
		"a manually resolved incident is not re-announced as check deleted")
}

// TestResultForDeletedCheckOpensNoIncident closes the race of spec
// 2026-10-08-02: a result in flight when its check was deleted must not open
// an incident that nothing would ever close.
func TestResultForDeletedCheckOpensNoIncident(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	// Positive control: the same failure on a live check opens an incident.
	live := newFlapSetup(t)
	live.submit(t, models.ResultStatusDown)
	r.NotNil(live.activeIncident(t), "a live check's failure opens an incident")

	s := newFlapSetup(t)
	r.NoError(s.dbSvc.DeleteCheck(t.Context(), s.check.UID))

	// s.check is the worker's stale snapshot, taken before the delete.
	s.submit(t, models.ResultStatusDown)
	r.Nil(s.activeIncident(t), "a deleted check's in-flight result opens no incident")
}

// TestResultForDeletedCheckDoesNotReopen: the incident DeleteCheck resolved
// must not be reopened by a failure that was already in flight.
func TestResultForDeletedCheckDoesNotReopen(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	s := newFlapSetup(t)

	s.submit(t, models.ResultStatusDown)
	inc := s.activeIncident(t)
	r.NotNil(inc)

	r.NoError(s.dbSvc.DeleteCheck(t.Context(), s.check.UID))

	s.submit(t, models.ResultStatusDown)
	r.Nil(s.activeIncident(t), "the check_deleted incident stays resolved")

	got, err := s.dbSvc.GetIncident(t.Context(), s.org.UID, inc.UID)
	r.NoError(err)
	r.Equal(models.IncidentStateResolved, got.State)
	r.Equal(models.ResolutionTypeCheckDeleted, *got.ResolutionType)
}

// TestResultForDeletedCheckDoesNotReopenAutoResolved: an incident that had
// already recovered before the delete is a reopen candidate within its
// cooldown, and the reopen itself must not land on a deleted check (spec
// 2026-12-03-02: the guard is the write, serialized with DeleteCheck).
func TestResultForDeletedCheckDoesNotReopenAutoResolved(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	s := newFlapSetup(t)

	s.submit(t, models.ResultStatusDown)
	inc := s.activeIncident(t)
	r.NotNil(inc)

	s.submit(t, models.ResultStatusUp)
	r.Nil(s.activeIncident(t), "the success resolves the incident")

	r.NoError(s.dbSvc.DeleteCheck(t.Context(), s.check.UID))

	// Still within the reopen cooldown, from the worker's stale snapshot.
	s.submit(t, models.ResultStatusDown)
	r.Nil(s.activeIncident(t), "a deleted check's in-flight result reopens nothing")

	got, err := s.dbSvc.GetIncident(t.Context(), s.org.UID, inc.UID)
	r.NoError(err)
	r.Equal(models.IncidentStateResolved, got.State)
	r.Equal(models.ResolutionTypeAuto, *got.ResolutionType, "its own resolution is kept")
	r.Equal(0, got.RelapseCount)
}

// TestReopenWriteFailureIsAnError: a failed reopen write is surfaced, not
// mistaken for a deleted check.
func TestReopenWriteFailureIsAnError(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	s := newFlapSetup(t)

	s.submit(t, models.ResultStatusDown)
	inc := s.activeIncident(t)
	r.NotNil(inc)
	s.submit(t, models.ResultStatusUp)

	s.dbSvc.DB().AddQueryHook(&cancelQuery{fragments: []string{`UPDATE "incidents"`, inc.UID, "relapse_count"}})

	result := models.NewResult(s.org.UID, s.check.UID, models.ResultStatusDown, 0)
	result.PeriodStart = s.clk.Now()
	r.NoError(s.dbSvc.CreateResult(t.Context(), result))

	err := s.svc.ProcessCheckResult(context.Background(), s.check, result)
	r.ErrorContains(err, "failed to reopen incident")
}

// cancelQuery fails every query containing all its fragments.
type cancelQuery struct {
	fragments []string
}

func (h *cancelQuery) BeforeQuery(ctx context.Context, event *bun.QueryEvent) context.Context {
	for _, fragment := range h.fragments {
		if !strings.Contains(event.Query, fragment) {
			return ctx
		}
	}

	canceled, cancel := context.WithCancel(ctx)
	cancel()

	return canceled
}

func (h *cancelQuery) AfterQuery(context.Context, *bun.QueryEvent) {}
