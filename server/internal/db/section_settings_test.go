package db_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/postgres"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/testsupport"
)

// portSectionSettingsPG is distinct from every other embedded-Postgres port.
const portSectionSettingsPG = 15752

func TestSectionSettings_SQLite(t *testing.T) {
	t.Parallel()

	svc, err := sqlite.New(t.Context(), sqlite.Config{DataDir: t.TempDir()})
	require.NoError(t, err)
	t.Cleanup(func() { _ = svc.Close() })
	require.NoError(t, svc.Initialize(t.Context()))

	testSectionSettings(t, svc, svc.DB(), filepath.Join("sqlite", "migrations"))
}

func TestSectionSettings_Postgres(t *testing.T) {
	t.Parallel()

	if testing.Short() {
		t.Skip("skipping embedded-postgres test in -short mode")
	}

	ctx := t.Context()

	svc, err := postgres.New(ctx, &postgres.Config{Embedded: true, Port: portSectionSettingsPG, RunMode: "test"})
	if err != nil {
		testsupport.PostgresUnavailable(t, err)
	}

	t.Cleanup(func() { _ = svc.Close() })

	if initErr := svc.Initialize(ctx); initErr != nil {
		testsupport.PostgresInitFailed(t, initErr)
	}

	testSectionSettings(t, svc, svc.DB(), filepath.Join("postgres", "migrations"))
}

func intPtr(v int) *int { return &v }

// testSectionSettings pins spec 2026-12-03-04 on one engine: the merge patch
// (parity), and the 050 migration round trip.
func testSectionSettings(t *testing.T, svc db.Service, bunDB *bun.DB, migrationsDir string) {
	t.Helper()

	r := require.New(t)
	ctx := t.Context()

	org := models.NewOrganization("sect-settings", "Acme")
	r.NoError(svc.CreateOrganization(ctx, org))

	page := models.NewStatusPage(org.UID, "Page", "page")
	r.NoError(svc.CreateStatusPage(ctx, page))

	section := models.NewStatusPageSection(page.UID, "Core", "core", 0)
	r.NoError(svc.CreateStatusPageSection(ctx, section))

	read := func() models.StatusPageSectionSettings {
		got, err := svc.GetStatusPageSection(ctx, page.UID, section.UID)
		r.NoError(err)

		return got.Settings
	}

	r.Equal(1, read().EffectiveColumns(), "a fresh section has one column")
	r.Nil(read().Columns)

	r.NoError(svc.UpdateStatusPageSection(ctx, section.UID, &models.StatusPageSectionUpdate{
		Settings: &models.StatusPageSectionSettings{Columns: intPtr(3)},
	}))
	r.Equal(3, read().EffectiveColumns())

	// A patch that leaves columns unset must not clear it.
	r.NoError(svc.UpdateStatusPageSection(ctx, section.UID, &models.StatusPageSectionUpdate{
		Settings: &models.StatusPageSectionSettings{},
	}))
	r.Equal(3, read().EffectiveColumns(), "an empty patch keeps the stored value")

	r.NoError(svc.UpdateStatusPageSection(ctx, section.UID, &models.StatusPageSectionUpdate{
		Settings: &models.StatusPageSectionSettings{Columns: intPtr(2)},
	}))
	r.Equal(2, read().EffectiveColumns())

	testMigration050RoundTrip(t, bunDB, migrationsDir, section.UID)
}

func settingsColumnDefault(t *testing.T, bunDB *bun.DB, migrationsDir string) bool {
	t.Helper()

	query := `select count(*) from information_schema.columns
		where table_name = 'status_page_sections' and column_name = 'settings'`
	if strings.HasPrefix(migrationsDir, "sqlite") {
		query = `select count(*) from pragma_table_info('status_page_sections') where name = 'settings'`
	}

	var count int

	require.NoError(t, bunDB.QueryRowContext(t.Context(), query).Scan(&count))

	return count == 1
}

// testMigration050RoundTrip runs the 050 down then up again: the column goes
// away and comes back defaulting to {}, so an existing row decodes to one
// column.
func testMigration050RoundTrip(t *testing.T, bunDB *bun.DB, migrationsDir, sectionUID string) {
	t.Helper()

	r := require.New(t)
	ctx := t.Context()

	script := func(file string) string {
		content, err := os.ReadFile(filepath.Join(migrationsDir, file))
		r.NoError(err)

		return string(content)
	}

	r.True(settingsColumnDefault(t, bunDB, migrationsDir), "up: the column exists")

	_, err := bunDB.ExecContext(ctx, script("050_v0_64_0.tx.down.sql"))
	r.NoError(err)
	r.False(settingsColumnDefault(t, bunDB, migrationsDir), "down: the column is gone")

	_, err = bunDB.ExecContext(ctx, script("050_v0_64_0.tx.up.sql"))
	r.NoError(err)
	r.True(settingsColumnDefault(t, bunDB, migrationsDir), "up again: the column is back")

	var raw string

	r.NoError(bunDB.QueryRowContext(ctx,
		`select cast(settings as text) from status_page_sections where uid = ?`, sectionUID).Scan(&raw))
	r.JSONEq(`{}`, raw, "an existing row gets the default")
}
