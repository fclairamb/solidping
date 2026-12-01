package maintenancewindows

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/handlers/statusupdates"
)

type fakeNotifier struct {
	mu     sync.Mutex
	events []*statusupdates.SubscriberUpdateEvent
}

func (f *fakeNotifier) NotifyStatusUpdate(_ context.Context, ev *statusupdates.SubscriberUpdateEvent) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.events = append(f.events, ev)
}

func (f *fakeNotifier) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()

	return len(f.events)
}

type publishFixture struct {
	svc      *Service
	notifier *fakeNotifier
	org      *models.Organization
	page     *models.StatusPage
}

func newPublishFixture(t *testing.T) *publishFixture {
	t.Helper()

	ctx := t.Context()
	r := require.New(t)

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	t.Cleanup(func() { _ = dbSvc.Close() })
	r.NoError(dbSvc.Initialize(ctx))

	org := models.NewOrganization("mw-pub", "mw-pub")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	page := models.NewStatusPage(org.UID, "Main", "main-page")
	r.NoError(dbSvc.CreateStatusPage(ctx, page))

	svc := NewService(dbSvc)
	notifier := &fakeNotifier{}
	svc.SetSubscriberNotifier(notifier)

	return &publishFixture{svc: svc, notifier: notifier, org: org, page: page}
}

func (f *publishFixture) create(t *testing.T, req *CreateRequest) MaintenanceWindowResponse {
	t.Helper()

	resp, err := f.svc.CreateMaintenanceWindow(t.Context(), f.org.Slug, req)
	require.NoError(t, err)

	return resp
}

func TestPublish_CreateAndUpdateRoundTrip(t *testing.T) {
	t.Parallel()

	f := newPublishFixture(t)
	now := time.Now()

	resp := f.create(t, &CreateRequest{
		Title: "DB", StartAt: now.Add(time.Hour), EndAt: now.Add(2 * time.Hour),
		StatusPageUIDs: []string{f.page.UID, f.page.UID},
	})
	require.Equal(t, []string{f.page.UID}, resp.StatusPageUIDs)
	require.False(t, resp.NotifySubscribers)

	got, err := f.svc.GetMaintenanceWindow(t.Context(), f.org.Slug, resp.UID)
	require.NoError(t, err)
	require.Equal(t, []string{f.page.UID}, got.StatusPageUIDs)

	// Absent keeps the pages, an empty list unpublishes.
	title := "DB v2"
	kept, err := f.svc.UpdateMaintenanceWindow(t.Context(), f.org.Slug, resp.UID, &UpdateRequest{Title: &title})
	require.NoError(t, err)
	require.Equal(t, []string{f.page.UID}, kept.StatusPageUIDs)

	cleared, err := f.svc.UpdateMaintenanceWindow(t.Context(), f.org.Slug, resp.UID,
		&UpdateRequest{StatusPageUIDs: []string{}})
	require.NoError(t, err)
	require.Empty(t, cleared.StatusPageUIDs)
	require.NotNil(t, cleared.StatusPageUIDs, "always an array in the payload")

	listed, err := f.svc.ListMaintenanceWindows(t.Context(), f.org.Slug, "", 10)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	require.Empty(t, listed[0].StatusPageUIDs)
}

func TestPublish_ForeignOrgPageRejected(t *testing.T) {
	t.Parallel()

	f := newPublishFixture(t)
	ctx := t.Context()

	other := models.NewOrganization("mw-other", "mw-other")
	require.NoError(t, f.svc.db.CreateOrganization(ctx, other))

	foreign := models.NewStatusPage(other.UID, "Foreign", "foreign-page")
	require.NoError(t, f.svc.db.CreateStatusPage(ctx, foreign))

	now := time.Now()
	_, err := f.svc.CreateMaintenanceWindow(ctx, f.org.Slug, &CreateRequest{
		Title: "x", StartAt: now.Add(time.Hour), EndAt: now.Add(2 * time.Hour),
		StatusPageUIDs: []string{foreign.UID},
	})

	var unknown *UnknownUIDError
	require.ErrorAs(t, err, &unknown)
	require.Equal(t, "statusPageUids[0]", unknown.Field)

	win := f.create(t, &CreateRequest{Title: "ok", StartAt: now.Add(time.Hour), EndAt: now.Add(2 * time.Hour)})
	_, err = f.svc.UpdateMaintenanceWindow(ctx, f.org.Slug, win.UID, &UpdateRequest{
		StatusPageUIDs: []string{"not-a-uuid"},
	})
	require.ErrorAs(t, err, &unknown)
}

func TestPublish_NotifyOnce(t *testing.T) {
	t.Parallel()

	f := newPublishFixture(t)
	now := time.Now()

	resp := f.create(t, &CreateRequest{
		Title: "DB", StartAt: now.Add(time.Hour), EndAt: now.Add(2 * time.Hour),
		StatusPageUIDs: []string{f.page.UID}, NotifySubscribers: true,
	})
	f.svc.notifyWG.Wait()
	require.Equal(t, 1, f.notifier.count())
	require.Equal(t, statusupdates.SubscriberKindMaintenanceWindow, f.notifier.events[0].Kind)
	require.Equal(t, f.page.UID, f.notifier.events[0].StatusPageUID)
	require.Equal(t, "DB", f.notifier.events[0].Title)
	require.NotNil(t, resp.SubscribersNotifiedAt)

	// A second save (even a date change) does not re-notify.
	end := now.Add(3 * time.Hour)
	_, err := f.svc.UpdateMaintenanceWindow(t.Context(), f.org.Slug, resp.UID, &UpdateRequest{EndAt: &end})
	require.NoError(t, err)
	f.svc.notifyWG.Wait()
	require.Equal(t, 1, f.notifier.count())
}

func TestPublish_NotifyRules(t *testing.T) {
	t.Parallel()

	f := newPublishFixture(t)
	now := time.Now()
	yes := true

	// Flag off by default: nothing is sent.
	off := f.create(t, &CreateRequest{
		Title: "off", StartAt: now.Add(time.Hour), EndAt: now.Add(2 * time.Hour),
		StatusPageUIDs: []string{f.page.UID},
	})

	// Flag on but no page: nothing to notify.
	f.create(t, &CreateRequest{
		Title: "nopage", StartAt: now.Add(time.Hour), EndAt: now.Add(2 * time.Hour), NotifySubscribers: true,
	})

	// Already ended: nobody is told about the past.
	f.create(t, &CreateRequest{
		Title: "past", StartAt: now.Add(-3 * time.Hour), EndAt: now.Add(-2 * time.Hour),
		StatusPageUIDs: []string{f.page.UID}, NotifySubscribers: true,
	})
	f.svc.notifyWG.Wait()
	require.Zero(t, f.notifier.count())

	// Turning the flag on later notifies, once; pages added afterwards do not.
	_, err := f.svc.UpdateMaintenanceWindow(t.Context(), f.org.Slug, off.UID, &UpdateRequest{NotifySubscribers: &yes})
	require.NoError(t, err)
	f.svc.notifyWG.Wait()
	require.Equal(t, 1, f.notifier.count())

	second := models.NewStatusPage(f.org.UID, "Second", "second-page")
	require.NoError(t, f.svc.db.CreateStatusPage(t.Context(), second))

	_, err = f.svc.UpdateMaintenanceWindow(t.Context(), f.org.Slug, off.UID, &UpdateRequest{
		StatusPageUIDs: []string{f.page.UID, second.UID},
	})
	require.NoError(t, err)
	f.svc.notifyWG.Wait()
	require.Equal(t, 1, f.notifier.count(), "pages added later are not notified")
}
