package postgres

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/testsupport"
)

// TestMaintenancePublishBackfill_Postgres re-runs the backfill of 046 (spec
// 2026-12-01-03): every not-yet-ended window is linked to every page that
// shows one of its targeted checks or groups, backfilled links never notify,
// and a window that targets nothing the page shows (or already ended) stays
// internal.
func TestMaintenancePublishBackfill_Postgres(t *testing.T) {
	t.Parallel()

	if testing.Short() {
		t.Skip("skipping embedded-postgres test in -short mode")
	}

	ctx := t.Context()
	r := require.New(t)

	svc, err := New(ctx, &Config{Embedded: true, Port: testsupport.FreePort(t), RunMode: runModeTest})
	if err != nil {
		testsupport.PostgresUnavailable(t, err)
	}

	t.Cleanup(func() { _ = svc.Close() })

	if initErr := svc.Initialize(ctx); initErr != nil {
		testsupport.PostgresInitFailed(t, initErr)
	}

	org := models.NewOrganization("mw-bf", "mw-bf")
	r.NoError(svc.CreateOrganization(ctx, org))

	shown := models.NewCheck(org.UID, "shown", "http")
	hidden := models.NewCheck(org.UID, "hidden", "http")
	r.NoError(svc.CreateCheck(ctx, shown))
	r.NoError(svc.CreateCheck(ctx, hidden))

	page := models.NewStatusPage(org.UID, "Page", "bf-page")
	r.NoError(svc.CreateStatusPage(ctx, page))

	section := models.NewStatusPageSection(page.UID, "Services", "services", 0)
	r.NoError(svc.CreateStatusPageSection(ctx, section))

	resource := models.NewStatusPageResource(section.UID, shown.UID, 0)
	r.NoError(svc.CreateStatusPageResource(ctx, resource))

	now := time.Now()
	newWindow := func(title string, start, end time.Time, checkUID string) *models.MaintenanceWindow {
		window := models.NewMaintenanceWindow(org.UID, title, start, end)
		r.NoError(svc.CreateMaintenanceWindow(ctx, window))
		r.NoError(svc.SetMaintenanceWindowChecks(ctx, window.UID, []string{checkUID}, nil))

		return window
	}

	upcoming := newWindow("upcoming on shown", now.Add(time.Hour), now.Add(2*time.Hour), shown.UID)
	internal := newWindow("on hidden check", now.Add(time.Hour), now.Add(2*time.Hour), hidden.UID)
	ended := newWindow("ended", now.Add(-3*time.Hour), now.Add(-2*time.Hour), shown.UID)

	content, err := os.ReadFile(filepath.Join("migrations", "046_v0_61_0.tx.up.sql"))
	r.NoError(err)

	ran := 0

	for _, stmt := range strings.Split(string(content), "--bun:split") {
		if !strings.Contains(stripSQLComments(stmt), "insert into maintenance_window_status_pages") {
			continue
		}

		_, err = svc.DB().ExecContext(ctx, stmt)
		r.NoError(err)

		ran++
	}

	r.Equal(1, ran, "the backfill statement was not found in the migration")

	linked := func(w *models.MaintenanceWindow) []string {
		uids, listErr := svc.ListMaintenanceWindowStatusPageUIDs(ctx, w.UID)
		r.NoError(listErr)

		return uids
	}

	r.Equal([]string{page.UID}, linked(upcoming))
	r.Empty(linked(internal), "a window on a check the page does not show stays internal")
	r.Empty(linked(ended), "an ended window is not backfilled")

	got, err := svc.GetMaintenanceWindow(ctx, org.UID, upcoming.UID)
	r.NoError(err)
	r.False(got.NotifySubscribers, "backfilled links never notify")
}
