package results

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/archive"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/filestorage"
)

// resetEnv is an archive env with a raw row, hour rollups and incidents on
// both sides of a reset date.
type resetEnv struct {
	*archiveEnv
	// hour is the hour rollup the reset date falls in.
	hour time.Time
}

func newResetEnv(t *testing.T) *resetEnv {
	t.Helper()

	env := &resetEnv{archiveEnv: newArchiveEnv(t), hour: hoursAgo(24 * 3).Truncate(time.Hour)}

	// Hour rollups: two before the reset hour, the reset hour, one after.
	for offset := -2; offset <= 1; offset++ {
		env.addHourRollup(t, env.hour.Add(time.Duration(offset)*time.Hour), 60)
	}

	return env
}

func (e *resetEnv) addRaw(t *testing.T, at time.Time) string {
	t.Helper()

	status := int(models.ResultStatusUp)
	res := &models.Result{
		UID: uuid.Must(uuid.NewV7()).String(), OrganizationUID: e.org.UID, CheckUID: e.check.UID,
		PeriodType: models.PeriodTypeRaw, PeriodStart: at, Status: &status, CreatedAt: at,
	}
	require.NoError(t, e.db.CreateResult(t.Context(), res))

	return res.UID
}

func (e *resetEnv) addIncident(t *testing.T, started time.Time, resolved *time.Time) *models.Incident {
	t.Helper()

	incident := models.NewIncident(e.org.UID, e.check.UID, started, "down")
	if resolved != nil {
		incident.State = models.IncidentStateResolved
		incident.ResolvedAt = resolved
	}

	require.NoError(t, e.db.CreateIncident(t.Context(), incident))

	return incident
}

func (e *resetEnv) resultStarts(t *testing.T) map[string][]time.Time {
	t.Helper()

	list, err := e.db.ListResults(t.Context(), &models.ListResultsFilter{
		OrganizationUID: e.org.UID, CheckUIDs: []string{e.check.UID}, Limit: 1000,
	})
	require.NoError(t, err)

	starts := map[string][]time.Time{}
	for _, row := range list.Results {
		starts[row.PeriodType] = append(starts[row.PeriodType], row.PeriodStart.UTC())
	}

	return starts
}

func archiveExists(t *testing.T, storage filestorage.FileStorage, orgUID, fileID string) bool {
	t.Helper()

	reader, _, err := storage.ReadFile(t.Context(), uuid.MustParse(orgUID), filestorage.GroupTypeArchives, fileID)
	if err != nil {
		return false
	}

	_ = reader.Close()

	return true
}

func TestResetHistory_DeletesBeforeTheEndOfTheStraddledBucket(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	env := newResetEnv(t)
	ctx := t.Context()

	before := env.hour.Add(20 * time.Minute)
	effective := env.hour.Add(time.Hour)
	recentRaw := env.addRaw(t, hoursAgo(1))

	// Archive files: one for a deleted hour, one for the kept hour after.
	deletedHourFile := archive.HourFileID(env.check.UID, env.hour.Add(-time.Hour))
	keptHourFile := archive.HourFileID(env.check.UID, env.hour.Add(time.Hour))
	env.archiveRaw(t, env.org.UID, env.check.UID, env.hour.Add(-time.Hour).Add(5*time.Minute))
	env.archiveRaw(t, env.org.UID, env.check.UID, env.hour.Add(time.Hour).Add(5*time.Minute))

	oldResolved := env.hour.Add(-90 * time.Minute)
	insideResolved := env.hour.Add(40 * time.Minute) // after `before`, before the effective date
	lateResolved := effective.Add(30 * time.Minute)

	gone := env.addIncident(t, env.hour.Add(-2*time.Hour), &oldResolved)
	goneInside := env.addIncident(t, env.hour.Add(10*time.Minute), &insideResolved)
	keptLate := env.addIncident(t, env.hour, &lateResolved)
	keptOpen := env.addIncident(t, env.hour.Add(-2*time.Hour), nil)

	page := models.NewStatusPage(env.org.UID, "Public", "public")
	r.NoError(env.db.CreateStatusPage(ctx, page))

	pub := models.NewIncidentPublication(env.org.UID, page.UID, "Outage", oldResolved)
	pub.IncidentUID = &gone.UID
	r.NoError(env.db.CreateIncidentPublication(ctx, pub))

	keptPub := models.NewIncidentPublication(env.org.UID, page.UID, "Ongoing", oldResolved)
	keptPub.IncidentUID = &keptOpen.UID
	r.NoError(env.db.CreateIncidentPublication(ctx, keptPub))

	svc := env.service(true)

	// Dry run: the effective date and the counts, nothing deleted.
	dry, err := svc.ResetHistory(ctx, env.org.Slug, env.check.UID, before, true)
	r.NoError(err)
	r.True(dry.DryRun)
	r.Equal(effective, dry.EffectiveBefore)
	r.Equal(int64(3), dry.DeletedResults)
	r.Equal(2, dry.DeletedIncidents)
	r.Equal(1, dry.DeletedPublications)
	r.Len(env.resultStarts(t)[models.PeriodTypeHour], 4)
	r.True(archiveExists(t, env.storage, env.org.UID, deletedHourFile))

	resp, err := svc.ResetHistory(ctx, env.org.Slug, env.check.UID, before, false)
	r.NoError(err)
	r.False(resp.DryRun)
	r.Equal(before, resp.Before)
	r.Equal(effective, resp.EffectiveBefore)
	r.Equal(int64(3), resp.DeletedResults)
	r.Equal(2, resp.DeletedIncidents)

	// The rollups before the effective date are gone, the later ones stay.
	starts := env.resultStarts(t)
	r.Equal([]time.Time{env.hour.Add(time.Hour)}, starts[models.PeriodTypeHour])
	r.Len(starts[models.PeriodTypeRaw], 1)

	_, err = env.db.GetResult(ctx, recentRaw)
	r.NoError(err)

	// Archive files of the deleted hours go, the others stay.
	r.False(archiveExists(t, env.storage, env.org.UID, deletedHourFile))
	r.True(archiveExists(t, env.storage, env.org.UID, keptHourFile))

	// Incidents resolved before the effective date go with their publication.
	for _, uid := range []string{gone.UID, goneInside.UID} {
		_, err = env.db.GetIncident(ctx, env.org.UID, uid)
		r.Error(err, "incident %s should be deleted", uid)
	}

	for _, uid := range []string{keptLate.UID, keptOpen.UID} {
		_, err = env.db.GetIncident(ctx, env.org.UID, uid)
		r.NoError(err, "incident %s should stay", uid)
	}

	_, err = env.db.GetIncidentPublication(ctx, env.org.UID, pub.UID)
	r.Error(err)
	_, err = env.db.GetIncidentPublication(ctx, env.org.UID, keptPub.UID)
	r.NoError(err)

	// The audit event records the requested and the effective dates.
	events, err := env.db.ListEvents(ctx, &models.ListEventsFilter{
		OrganizationUID: env.org.UID,
		EventTypes:      []models.EventType{models.EventTypeCheckHistoryReset},
	})
	r.NoError(err)
	r.Len(events, 1)
	r.Equal(env.check.UID, *events[0].CheckUID)
	r.Equal(before.Format(time.RFC3339), events[0].Payload[resetPayloadBefore])
	r.Equal(effective.Format(time.RFC3339), events[0].Payload[resetPayloadEffectiveBefore])

	// A second reset at the same date finds nothing left and keeps the event.
	again, err := svc.ResetHistory(ctx, env.org.Slug, env.check.UID, before, false)
	r.NoError(err)
	r.Equal(int64(0), again.DeletedResults)
	r.Equal(0, again.DeletedIncidents)

	events, err = env.db.ListEvents(ctx, &models.ListEventsFilter{
		OrganizationUID: env.org.UID,
		EventTypes:      []models.EventType{models.EventTypeCheckHistoryReset},
	})
	r.NoError(err)
	r.Len(events, 2)
}

func TestResetHistory_RawDateIsKeptAndCheckStatusUntouched(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	env := newResetEnv(t)
	ctx := t.Context()

	r.NoError(env.db.UpdateCheckStatusAndClocks(
		ctx, env.check.UID, models.CheckStatusDown, 3, nil, models.IncidentClockUpdate{}))

	older := env.addRaw(t, hoursAgo(3))
	newer := env.addRaw(t, hoursAgo(1))
	before := hoursAgo(2)

	resp, err := env.service(false).ResetHistory(ctx, env.org.Slug, *env.check.Slug, before, false)
	r.NoError(err)

	// A date in the raw tier splits nothing: it is the effective date.
	r.Equal(before, resp.EffectiveBefore)
	r.Equal(int64(5), resp.DeletedResults) // 4 hour rollups + 1 raw row

	_, err = env.db.GetResult(ctx, older)
	r.Error(err)
	_, err = env.db.GetResult(ctx, newer)
	r.NoError(err)

	check, err := env.db.GetCheck(ctx, env.org.UID, env.check.UID)
	r.NoError(err)
	r.Equal(models.CheckStatusDown, check.Status)
}

func TestResetHistory_FutureDateMeansNow(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	env := newResetEnv(t)

	resp, err := env.service(false).ResetHistory(
		t.Context(), env.org.Slug, env.check.UID, time.Now().Add(24*time.Hour), true)
	r.NoError(err)
	r.False(resp.Before.After(time.Now()))
}

func TestResetHistory_UnknownCheck(t *testing.T) {
	t.Parallel()

	env := newResetEnv(t)

	_, err := env.service(false).ResetHistory(t.Context(), env.org.Slug, "nope", time.Now(), false)
	require.ErrorIs(t, err, ErrCheckNotFound)
}

func TestResetHistoryHandler_RequiresAValidBefore(t *testing.T) {
	t.Parallel()

	env := newResetEnv(t)
	handler := NewHandler(env.service(false), nil)

	for name, query := range map[string]string{
		"missing": "",
		"invalid": "?before=yesterday",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			req := httptest.NewRequestWithContext(t.Context(), http.MethodDelete, "/results"+query, nil)
			rctx := chi.NewRouteContext()
			rctx.URLParams.Add("org", env.org.Slug)
			rctx.URLParams.Add("checkUid", env.check.UID)
			req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
			rec := httptest.NewRecorder()

			require.NoError(t, handler.ResetHistory(rec, req))
			require.Equal(t, http.StatusUnprocessableEntity, rec.Code)
		})
	}
}

// failingResetDB fails the reset and the audit event writes.
type failingResetDB struct {
	db.Service

	failReset bool
	failEvent bool
}

var errResetDBDown = errors.New("db down")

func (f *failingResetDB) ResetCheckHistory(
	ctx context.Context, orgUID, checkUID string, before time.Time, dryRun bool,
) (*models.CheckHistoryReset, error) {
	if f.failReset {
		return nil, errResetDBDown
	}

	return f.Service.ResetCheckHistory(ctx, orgUID, checkUID, before, dryRun)
}

func (f *failingResetDB) CreateEvent(ctx context.Context, event *models.Event) error {
	if f.failEvent {
		return errResetDBDown
	}

	return f.Service.CreateEvent(ctx, event)
}

// failingArchiveStorage fails every archive deletion.
type failingArchiveStorage struct {
	filestorage.FileStorage
}

func (failingArchiveStorage) DeleteFile(context.Context, uuid.UUID, filestorage.GroupType, string) error {
	return errResetDBDown
}

func (failingArchiveStorage) DeletePrefix(
	context.Context, uuid.UUID, filestorage.GroupType, string,
) (int, error) {
	return 0, errResetDBDown
}

func TestResetHistory_UnknownOrganization(t *testing.T) {
	t.Parallel()

	env := newResetEnv(t)

	_, err := env.service(false).ResetHistory(t.Context(), "no-such-org", env.check.UID, time.Now(), false)
	require.ErrorIs(t, err, ErrOrganizationNotFound)
}

func TestResetHistory_DatabaseError(t *testing.T) {
	t.Parallel()

	env := newResetEnv(t)
	svc := NewService(&failingResetDB{Service: env.db, failReset: true}, nil)

	_, err := svc.ResetHistory(t.Context(), env.org.Slug, env.check.UID, time.Now(), false)
	require.ErrorIs(t, err, errResetDBDown)
}

func TestResetHistory_ArchiveAndAuditFailuresDoNotFailTheReset(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	env := newResetEnv(t)
	svc := NewService(&failingResetDB{Service: env.db, failEvent: true}, nil)
	svc.SetArchiveReader(archive.NewReader(failingArchiveStorage{FileStorage: env.storage}))

	resp, err := svc.ResetHistory(t.Context(), env.org.Slug, env.check.UID, env.hour.Add(time.Hour), false)
	r.NoError(err)
	r.Positive(resp.DeletedResults)
	r.False(resp.DryRun)
}

func TestResetHistoryHandler_Outcomes(t *testing.T) {
	t.Parallel()

	env := newResetEnv(t)
	before := "?before=" + env.hour.Add(time.Hour).Format(time.RFC3339)

	tests := []struct {
		name     string
		svc      *Service
		org      string
		check    string
		query    string
		wantCode int
	}{
		{"dry run", env.service(false), env.org.Slug, env.check.UID, before + "&dryRun=true", http.StatusOK},
		{"reset", env.service(true), env.org.Slug, env.check.UID, before, http.StatusOK},
		{"unknown org", env.service(false), "nope", env.check.UID, before, http.StatusNotFound},
		{"unknown check", env.service(false), env.org.Slug, "nope", before, http.StatusNotFound},
		{
			"database error", NewService(&failingResetDB{Service: env.db, failReset: true}, nil),
			env.org.Slug, env.check.UID, before, http.StatusInternalServerError,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			req := httptest.NewRequestWithContext(t.Context(), http.MethodDelete, "/results"+tt.query, nil)
			rctx := chi.NewRouteContext()
			rctx.URLParams.Add("org", tt.org)
			rctx.URLParams.Add("checkUid", tt.check)
			req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
			rec := httptest.NewRecorder()

			require.NoError(t, NewHandler(tt.svc, nil).ResetHistory(rec, req))
			require.Equal(t, tt.wantCode, rec.Code)

			if tt.wantCode == http.StatusOK {
				require.Contains(t, rec.Body.String(), env.check.UID)
			}
		})
	}
}
