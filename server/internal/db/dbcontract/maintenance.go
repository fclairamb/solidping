package dbcontract

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

func runMaintenanceWindows(t *testing.T, fix *fixture) {
	t.Helper()

	ctx := t.Context()
	must := require.New(t)
	svc := fix.svc

	now := time.Now()
	win := models.NewMaintenanceWindow(fix.org.UID, "DB upgrade", now.Add(time.Hour), now.Add(2*time.Hour))
	must.NoError(svc.CreateMaintenanceWindow(ctx, win))

	got, err := svc.GetMaintenanceWindow(ctx, fix.org.UID, win.UID)
	must.NoError(err)
	must.Equal("DB upgrade", got.Title)

	upcoming, err := svc.ListMaintenanceWindows(ctx, fix.org.UID, models.ListMaintenanceWindowsFilter{Status: "upcoming"})
	must.NoError(err)
	must.Len(upcoming, 1)

	active, err := svc.ListMaintenanceWindows(ctx, fix.org.UID, models.ListMaintenanceWindowsFilter{Status: "active"})
	must.NoError(err)
	must.Empty(active, "a window starting in an hour is not active yet")

	group := models.NewCheckGroup(fix.org.UID, "Maintenance group", "maintenance-group")
	must.NoError(svc.CreateCheckGroup(ctx, group))

	must.NoError(svc.SetMaintenanceWindowChecks(ctx, win.UID, []string{fix.check.UID}, []string{group.UID}))
	links, err := svc.ListMaintenanceWindowChecks(ctx, win.UID)
	must.NoError(err)
	must.Len(links, 2)

	forGroup, err := svc.ListMaintenanceWindowsForCheckGroup(ctx, group.UID)
	must.NoError(err)
	must.Len(forGroup, 1)

	// Replacing the links drops the group.
	must.NoError(svc.SetMaintenanceWindowChecks(ctx, win.UID, []string{fix.check.UID}, nil))
	links, err = svc.ListMaintenanceWindowChecks(ctx, win.UID)
	must.NoError(err)
	must.Len(links, 1)

	title := "DB upgrade (extended)"
	end := now.Add(3 * time.Hour)
	must.NoError(svc.UpdateMaintenanceWindow(ctx, win.UID, &models.MaintenanceWindowUpdate{Title: &title, EndAt: &end}))
	got, err = svc.GetMaintenanceWindow(ctx, fix.org.UID, win.UID)
	must.NoError(err)
	must.Equal(title, got.Title)

	runMaintenanceWindowClear(t, fix, win.UID)
	runMaintenanceWindowStatusPages(t, fix, win.UID)

	must.NoError(svc.DeleteMaintenanceWindow(ctx, fix.org.UID, win.UID))
	_, err = svc.GetMaintenanceWindow(ctx, fix.org.UID, win.UID)
	must.Error(err)
}

func runMaintenanceWindowClear(t *testing.T, fix *fixture, uid string) {
	t.Helper()

	ctx := t.Context()
	must := require.New(t)
	svc := fix.svc
	now := time.Now()
	title := "DB upgrade (cleared)"

	// Clearing description / recurrence end sets them back to NULL.
	desc := "notes"
	recEnd := now.Add(48 * time.Hour)
	must.NoError(svc.UpdateMaintenanceWindow(ctx, uid, &models.MaintenanceWindowUpdate{
		Description: &desc, RecurrenceEnd: &recEnd,
	}))
	got, err := svc.GetMaintenanceWindow(ctx, fix.org.UID, uid)
	must.NoError(err)
	must.NotNil(got.Description)
	must.NotNil(got.RecurrenceEnd)

	// A plain update leaves them untouched.
	must.NoError(svc.UpdateMaintenanceWindow(ctx, uid, &models.MaintenanceWindowUpdate{Title: &title}))
	got, err = svc.GetMaintenanceWindow(ctx, fix.org.UID, uid)
	must.NoError(err)
	must.NotNil(got.Description)
	must.NotNil(got.RecurrenceEnd)

	must.NoError(svc.UpdateMaintenanceWindow(ctx, uid, &models.MaintenanceWindowUpdate{
		ClearDescription: true, ClearRecurrenceEnd: true,
	}))
	got, err = svc.GetMaintenanceWindow(ctx, fix.org.UID, uid)
	must.NoError(err)
	must.Nil(got.Description)
	must.Nil(got.RecurrenceEnd)
}

// runMaintenanceWindowStatusPages covers the publication link, the notify flag
// and the page horizons (spec 2026-12-01-03).
func runMaintenanceWindowStatusPages(t *testing.T, fix *fixture, windowUID string) {
	t.Helper()

	ctx := t.Context()
	must := require.New(t)
	svc := fix.svc

	page := models.NewStatusPage(fix.org.UID, "Maintenance page", "maint-page")
	must.NoError(svc.CreateStatusPage(ctx, page))

	runStatusPageHorizons(t, fix, page.UID)

	must.NoError(svc.SetMaintenanceWindowStatusPages(ctx, windowUID, []string{page.UID}))

	uids, err := svc.ListMaintenanceWindowStatusPageUIDs(ctx, windowUID)
	must.NoError(err)
	must.Equal([]string{page.UID}, uids)

	forPage, err := svc.ListMaintenanceWindowsForStatusPage(ctx, page.UID)
	must.NoError(err)
	must.Len(forPage, 1)
	must.Equal(windowUID, forPage[0].UID)

	yes := true
	must.NoError(svc.UpdateMaintenanceWindow(ctx, windowUID, &models.MaintenanceWindowUpdate{NotifySubscribers: &yes}))

	claimed, err := svc.ClaimMaintenanceWindowNotification(ctx, windowUID, time.Now())
	must.NoError(err)
	must.True(claimed)

	claimed, err = svc.ClaimMaintenanceWindowNotification(ctx, windowUID, time.Now())
	must.NoError(err)
	must.False(claimed, "the notification is claimed once")

	got, err := svc.GetMaintenanceWindow(ctx, fix.org.UID, windowUID)
	must.NoError(err)
	must.True(got.NotifySubscribers)
	must.NotNil(got.SubscribersNotifiedAt)

	must.NoError(svc.SetMaintenanceWindowStatusPages(ctx, windowUID, nil))

	uids, err = svc.ListMaintenanceWindowStatusPageUIDs(ctx, windowUID)
	must.NoError(err)
	must.Empty(uids)

	// Leave the shared fixture as found: other contract sections count pages.
	must.NoError(svc.DeleteStatusPage(ctx, page.UID))
}

func runStatusPageHorizons(t *testing.T, fix *fixture, pageUID string) {
	t.Helper()

	ctx := t.Context()
	must := require.New(t)
	svc := fix.svc

	gotPage, err := svc.GetStatusPage(ctx, fix.org.UID, pageUID)
	must.NoError(err)
	must.Equal(models.DefaultMaintenanceDays, gotPage.MaintenanceUpcomingDays)
	must.Equal(models.DefaultMaintenanceDays, gotPage.MaintenancePastDays)

	zero, thirty := 0, 30
	must.NoError(svc.UpdateStatusPage(ctx, pageUID, &models.StatusPageUpdate{
		MaintenanceUpcomingDays: &zero, MaintenancePastDays: &thirty,
	}))
	gotPage, err = svc.GetStatusPage(ctx, fix.org.UID, pageUID)
	must.NoError(err)
	must.Zero(gotPage.MaintenanceUpcomingDays)
	must.Equal(30, gotPage.MaintenancePastDays)
}
