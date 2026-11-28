package configpatch_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/configpatch"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/postgres"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/testsupport"
)

const portConfigPatchPG = 15997

//nolint:paralleltest // Shares one database across subtests
func TestApply_SQLite(t *testing.T) {
	svc, err := sqlite.New(t.Context(), sqlite.Config{DataDir: t.TempDir()})
	require.NoError(t, err)

	t.Cleanup(func() { _ = svc.Close() })
	require.NoError(t, svc.Initialize(t.Context()))

	runSuite(t, svc)
}

//nolint:paralleltest // Shares one database across subtests
func TestApply_Postgres(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping PostgreSQL test in short mode")
	}

	svc, err := postgres.NewEmbedded(t.Context(), "config-patch", portConfigPatchPG, false, "", false, 0)
	if err != nil {
		testsupport.PostgresUnavailable(t, err)

		return
	}

	t.Cleanup(func() { _ = svc.Close() })

	if err := svc.Initialize(t.Context()); err != nil {
		testsupport.PostgresInitFailed(t, err)

		return
	}

	runSuite(t, svc)
}

func newCheck(t *testing.T, svc db.Service, checkType string, cfg models.JSONMap) (*models.Check, *models.CheckJob) {
	t.Helper()

	org := models.NewOrganization("acme-"+uuid.NewString()[:8], "")
	require.NoError(t, svc.CreateOrganization(t.Context(), org))

	check := models.NewCheck(org.UID, "c-"+uuid.NewString()[:8], checkType)
	check.Config = cfg
	require.NoError(t, svc.CreateCheck(t.Context(), check))

	jobs, err := svc.ListCheckJobsByCheckUID(t.Context(), check.UID)
	require.NoError(t, err)
	require.NotEmpty(t, jobs)

	return check, jobs[0]
}

func runSuite(t *testing.T, svc db.Service) {
	t.Helper()

	vendor := string(checkerdef.CheckTypeVendorStatus)

	t.Run("sets absent keys on the check and its jobs", func(t *testing.T) {
		check, job := newCheck(t, svc, vendor, models.JSONMap{"url": "https://status.acme.com"})

		configpatch.Apply(t.Context(), svc, job, map[string]any{
			"url": "https://status.acme.com", "format": "uptime-com", "pageSlug": "acme",
		})

		stored, err := svc.GetCheck(t.Context(), check.OrganizationUID, check.UID)
		require.NoError(t, err)
		require.Equal(t, "uptime-com", stored.Config["format"])
		require.Equal(t, "acme", stored.Config["pageSlug"])

		jobs, err := svc.ListCheckJobsByCheckUID(t.Context(), check.UID)
		require.NoError(t, err)
		require.Equal(t, "uptime-com", jobs[0].Config["format"])
	})

	t.Run("does not overwrite and is skipped when the url changed", func(t *testing.T) {
		check, job := newCheck(t, svc, vendor, models.JSONMap{"url": "https://status.acme.com", "format": "statuspage"})

		configpatch.Apply(t.Context(), svc, job, map[string]any{"url": "https://status.acme.com", "format": "uptime-com"})
		configpatch.Apply(t.Context(), svc, job, map[string]any{"url": "https://old.acme.com", "pageSlug": "acme"})

		stored, err := svc.GetCheck(t.Context(), check.OrganizationUID, check.UID)
		require.NoError(t, err)
		require.Equal(t, "statuspage", stored.Config["format"])
		require.NotContains(t, stored.Config, "pageSlug")
	})

	t.Run("a key outside the allowlist is dropped", func(t *testing.T) {
		check, job := newCheck(t, svc, vendor, models.JSONMap{"url": "https://status.acme.com"})

		configpatch.Apply(t.Context(), svc, job, map[string]any{"url": "https://status.acme.com", "components": []any{"x"}})

		stored, err := svc.GetCheck(t.Context(), check.OrganizationUID, check.UID)
		require.NoError(t, err)
		require.NotContains(t, stored.Config, "components")
	})
}
