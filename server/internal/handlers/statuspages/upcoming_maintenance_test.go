package statuspages

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/maintenancewindows"
)

// --- Maintenance blocks on public pages (specs 2026-11-27-06, 2026-12-01-03) ---

type upcomingFixture struct {
	svc   *Service
	org   *models.Organization
	page  StatusPageResponse
	check *models.Check
}

type windowMaker func(start, end time.Time, rec string, checks, groups []string) *models.MaintenanceWindow

func newUpcomingFixture(t *testing.T) (*upcomingFixture, windowMaker) {
	t.Helper()

	r := require.New(t)
	ctx, svc, org := setupStatusPagesTest(t)
	page, section := seedPageWithSection(ctx, t, svc, org.Slug, "")

	check := models.NewCheck(org.UID, "api", "http")
	apiName := "api"
	check.Name = &apiName
	r.NoError(svc.db.CreateCheck(ctx, check))

	_, err := svc.CreateResource(ctx, org.Slug, page.UID, section.UID, CreateResourceRequest{CheckUID: check.UID})
	r.NoError(err)

	mk := func(start, end time.Time, rec string, checks, groups []string) *models.MaintenanceWindow {
		win := models.NewMaintenanceWindow(org.UID, "DB upgrade", start, end)
		desc := "Read-only mode"
		win.Description = &desc

		if rec != "" {
			win.Recurrence = rec
		}

		r.NoError(svc.db.CreateMaintenanceWindow(ctx, win))
		r.NoError(svc.db.SetMaintenanceWindowChecks(ctx, win.UID, checks, groups))
		// Publication is explicit: the window is linked to the page.
		r.NoError(svc.db.SetMaintenanceWindowStatusPages(ctx, win.UID, []string{page.UID}))

		return win
	}

	return &upcomingFixture{svc: svc, org: org, page: page, check: check}, mk
}

func (f *upcomingFixture) view(t *testing.T) StatusPageResponse {
	t.Helper()

	view, err := f.svc.ViewStatusPage(t.Context(), f.org.Slug, f.page.Slug, AllViewOptions())
	require.NoError(t, err)

	return view
}

func (f *upcomingFixture) maintenance(t *testing.T) *PublicMaintenanceBlocks {
	t.Helper()

	m := f.view(t).Maintenance
	require.NotNil(t, m)

	return m
}

func (f *upcomingFixture) setDays(t *testing.T, upcoming, past int) {
	t.Helper()

	require.NoError(t, f.svc.db.UpdateStatusPage(t.Context(), f.page.UID, &models.StatusPageUpdate{
		MaintenanceUpcomingDays: &upcoming, MaintenancePastDays: &past,
	}))
	f.svc.InvalidateOrg(f.org.UID)
}

func TestMaintenance_OneOffUpcoming(t *testing.T) {
	t.Parallel()

	f, mk := newUpcomingFixture(t)
	now := time.Now()
	win := mk(now.Add(2*time.Hour), now.Add(3*time.Hour), "", []string{f.check.UID}, nil)

	m := f.maintenance(t)
	require.Empty(t, m.Ongoing)
	require.Empty(t, m.Past)
	require.Len(t, m.Upcoming, 1)
	require.Equal(t, win.UID, m.Upcoming[0].UID)
	require.Equal(t, "DB upgrade", m.Upcoming[0].Title)
	require.Equal(t, "Read-only mode", m.Upcoming[0].Description)
	require.False(t, m.Upcoming[0].Active)
	require.Equal(t, []string{"api"}, m.Upcoming[0].AffectedResources)

	// The deprecated flat list still carries ongoing + upcoming.
	require.Len(t, f.view(t).UpcomingMaintenance, 1)
}

func TestMaintenance_InternalWindowNeverShown(t *testing.T) {
	t.Parallel()

	f, mk := newUpcomingFixture(t)
	now := time.Now()
	win := mk(now.Add(time.Hour), now.Add(2*time.Hour), "", []string{f.check.UID}, nil)

	// Same window and check, but not published on the page.
	require.NoError(t, f.svc.db.SetMaintenanceWindowStatusPages(t.Context(), win.UID, nil))
	f.svc.InvalidateOrg(f.org.UID)

	m := f.maintenance(t)
	require.Empty(t, m.Ongoing)
	require.Empty(t, m.Upcoming)
	require.Empty(t, m.Past)
}

func TestMaintenance_PublishedWithoutShownCheck(t *testing.T) {
	t.Parallel()

	f, mk := newUpcomingFixture(t)
	other := models.NewCheck(f.org.UID, "internal", "http")
	require.NoError(t, f.svc.db.CreateCheck(t.Context(), other))

	now := time.Now()
	mk(now.Add(time.Hour), now.Add(2*time.Hour), "", []string{other.UID}, nil)

	m := f.maintenance(t)
	require.Len(t, m.Upcoming, 1, "an explicit link publishes even when the page shows none of the checks")
	require.Empty(t, m.Upcoming[0].AffectedResources)
}

func TestMaintenance_Ongoing(t *testing.T) {
	t.Parallel()

	f, mk := newUpcomingFixture(t)
	now := time.Now()
	mk(now.Add(-time.Hour), now.Add(time.Hour), "", []string{f.check.UID}, nil)

	m := f.maintenance(t)
	require.Len(t, m.Ongoing, 1)
	require.True(t, m.Ongoing[0].Active)
	require.Empty(t, m.Upcoming)
	require.Empty(t, m.Past)
}

func TestMaintenance_UpcomingHorizonAndZero(t *testing.T) {
	t.Parallel()

	f, mk := newUpcomingFixture(t)
	now := time.Now()
	mk(now.Add(8*24*time.Hour), now.Add(8*24*time.Hour+time.Hour), "", []string{f.check.UID}, nil)

	require.Empty(t, f.maintenance(t).Upcoming, "default horizon is 7 days")

	f.setDays(t, 10, 7)
	require.Len(t, f.maintenance(t).Upcoming, 1)

	f.setDays(t, 0, 7)
	require.Empty(t, f.maintenance(t).Upcoming, "0 hides the block")
}

func TestMaintenance_PastHorizonAndZero(t *testing.T) {
	t.Parallel()

	f, mk := newUpcomingFixture(t)
	now := time.Now()
	recent := mk(now.Add(-3*24*time.Hour), now.Add(-3*24*time.Hour+time.Hour), "", []string{f.check.UID}, nil)
	mk(now.Add(-20*24*time.Hour), now.Add(-20*24*time.Hour+time.Hour), "", []string{f.check.UID}, nil)

	past := f.maintenance(t).Past
	require.Len(t, past, 1, "only the window that ended within 7 days")
	require.Equal(t, recent.UID, past[0].UID)
	require.False(t, past[0].Active)

	f.setDays(t, 7, 30)
	require.Len(t, f.maintenance(t).Past, 2)

	f.setDays(t, 7, 0)
	require.Empty(t, f.maintenance(t).Past, "0 hides the block")
}

func TestMaintenance_RecurringOneRowPerBlock(t *testing.T) {
	t.Parallel()

	f, mk := newUpcomingFixture(t)
	now := time.Now()
	// Started 10 days ago, daily, one hour long: one past, one upcoming, no more.
	mk(now.Add(-10*24*time.Hour+30*time.Minute), now.Add(-10*24*time.Hour+90*time.Minute),
		models.RecurrenceDaily, []string{f.check.UID}, nil)

	m := f.maintenance(t)
	require.Len(t, m.Upcoming, 1)
	require.True(t, m.Upcoming[0].StartsAt.After(now))
	require.Len(t, m.Past, 1)
	require.True(t, m.Past[0].EndsAt.Before(now) || m.Past[0].EndsAt.Equal(now))
	require.LessOrEqual(t, len(m.Ongoing), 1)
}

func TestMaintenance_GroupListedWithPublicName(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	f, mk := newUpcomingFixture(t)
	ctx := t.Context()

	group := models.NewCheckGroup(f.org.UID, "Web frontend", "web-frontend")
	r.NoError(f.svc.db.CreateCheckGroup(ctx, group))

	sections, err := f.svc.db.ListStatusPageSections(ctx, f.page.UID)
	r.NoError(err)

	_, err = f.svc.CreateResource(ctx, f.org.Slug, f.page.UID, sections[0].UID,
		CreateResourceRequest{CheckGroupUID: group.UID})
	r.NoError(err)

	now := time.Now()
	mk(now.Add(time.Hour), now.Add(2*time.Hour), "", nil, []string{group.UID})

	got := f.maintenance(t).Upcoming
	r.Len(got, 1)
	r.Equal([]string{"Web frontend"}, got[0].AffectedResources)
}

func TestMaintenance_BlockCap(t *testing.T) {
	t.Parallel()

	f, mk := newUpcomingFixture(t)
	now := time.Now()

	for i := range maintenanceBlockMax + 3 {
		start := now.Add(time.Duration(i+1) * time.Hour)
		mk(start, start.Add(time.Minute), "", []string{f.check.UID}, nil)
	}

	require.Len(t, f.maintenance(t).Upcoming, maintenanceBlockMax)
}

func TestMaintenance_AdminPayloadHasNone(t *testing.T) {
	t.Parallel()

	f, mk := newUpcomingFixture(t)
	now := time.Now()
	mk(now.Add(time.Hour), now.Add(2*time.Hour), "", []string{f.check.UID}, nil)

	pages, err := f.svc.ListStatusPages(t.Context(), f.org.Slug)
	require.NoError(t, err)
	require.NotEmpty(t, pages)

	for i := range pages {
		require.Empty(t, pages[i].UpcomingMaintenance)
		require.Nil(t, pages[i].Maintenance)
	}
}

func TestMaintenanceDays_Validation(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc, org := setupStatusPagesTest(t)
	page, _ := seedPageWithSection(ctx, t, svc, org.Slug, "")

	bad := models.MaxMaintenanceDays + 1
	_, err := svc.UpdateStatusPage(ctx, org.Slug, page.UID, &UpdateStatusPageRequest{MaintenancePastDays: &bad})
	r.ErrorIs(err, ErrInvalidMaintenanceDays)

	neg := -1
	_, err = svc.UpdateStatusPage(ctx, org.Slug, page.UID, &UpdateStatusPageRequest{MaintenanceUpcomingDays: &neg})
	r.ErrorIs(err, ErrInvalidMaintenanceDays)

	zero, ninety := 0, models.MaxMaintenanceDays
	got, err := svc.UpdateStatusPage(ctx, org.Slug, page.UID, &UpdateStatusPageRequest{
		MaintenanceUpcomingDays: &zero, MaintenancePastDays: &ninety,
	})
	r.NoError(err)
	r.Zero(got.MaintenanceUpcomingDays)
	r.Equal(models.MaxMaintenanceDays, got.MaintenancePastDays)
}

func TestMaintenance_WindowWriteInvalidatesMemo(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc, _, org := memoTestSetup(t)
	page := seedMemoPage(ctx, t, svc, org)

	checks, _, err := svc.db.ListChecks(ctx, org.UID, nil)
	r.NoError(err)
	r.NotEmpty(checks)

	first, err := svc.ViewStatusPage(ctx, org.Slug, page.Slug, AllViewOptions())
	r.NoError(err)
	r.Empty(first.Maintenance.Upcoming)

	mwSvc := maintenancewindows.NewService(svc.db)
	mwSvc.SetPageMemoInvalidator(svc)

	now := time.Now()
	win, err := mwSvc.CreateMaintenanceWindow(ctx, org.Slug, &maintenancewindows.CreateRequest{
		Title: "Planned", StartAt: now.Add(time.Hour), EndAt: now.Add(2 * time.Hour),
	})
	r.NoError(err)
	r.NoError(mwSvc.SetChecks(ctx, org.Slug, win.UID, maintenancewindows.SetChecksRequest{
		CheckUIDs: []string{checks[0].UID},
	}))

	// Not published yet: the check link alone shows nothing.
	mid, err := svc.ViewStatusPage(ctx, org.Slug, page.Slug, AllViewOptions())
	r.NoError(err)
	r.Empty(mid.Maintenance.Upcoming)

	_, err = mwSvc.UpdateMaintenanceWindow(ctx, org.Slug, win.UID, &maintenancewindows.UpdateRequest{
		StatusPageUIDs: []string{page.UID},
	})
	r.NoError(err)

	second, err := svc.ViewStatusPage(ctx, org.Slug, page.Slug, AllViewOptions())
	r.NoError(err)
	r.Len(second.Maintenance.Upcoming, 1, "the link change must evict the memoized page")
}
