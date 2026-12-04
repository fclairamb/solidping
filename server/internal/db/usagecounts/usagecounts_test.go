package usagecounts_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/db/usagecounts"
)

func TestQueryFailsOnBrokenDatabase(t *testing.T) {
	t.Parallel()

	for _, table := range []string{"status_pages", "organizations", "users", "checks", "integrations", "jobs"} {
		t.Run(table, func(t *testing.T) {
			t.Parallel()

			broken, openErr := sqlite.New(t.Context(), sqlite.Config{InMemory: true})
			require.NoError(t, openErr)
			require.NoError(t, broken.Initialize(t.Context()))
			t.Cleanup(func() { _ = broken.Close() })

			_, execErr := broken.DB().ExecContext(t.Context(), "PRAGMA foreign_keys = OFF")
			require.NoError(t, execErr)
			_, execErr = broken.DB().ExecContext(t.Context(), "DROP TABLE "+table)
			require.NoError(t, execErr)

			var err error

			if table == "jobs" {
				_, err = usagecounts.NextPendingGlobalJobAt(t.Context(), broken.DB(), "usage")
			} else {
				_, err = usagecounts.Query(t.Context(), broken.DB())
			}

			require.Error(t, err)
		})
	}
}

func TestQueryCountsRows(t *testing.T) {
	t.Parallel()

	database, openErr := sqlite.New(t.Context(), sqlite.Config{InMemory: true})
	require.NoError(t, openErr)
	require.NoError(t, database.Initialize(t.Context()))
	t.Cleanup(func() { _ = database.Close() })

	empty, err := usagecounts.Query(t.Context(), database.DB())
	require.NoError(t, err)
	require.Nil(t, empty.OldestOrgCreatedAt)

	org := models.NewOrganization("acme", "Acme")
	require.NoError(t, database.CreateOrganization(t.Context(), org))
	require.NoError(t, database.CreateChannel(t.Context(),
		models.NewIntegration(org.UID, models.ConnectionTypeWebhook, "hook")))

	counts, err := usagecounts.Query(t.Context(), database.DB())
	require.NoError(t, err)
	require.Equal(t, 1, counts.Orgs)
	require.Equal(t, 1, counts.Integrations)
	require.Equal(t, 1, counts.IntegrationsByType["webhook"])
	require.NotNil(t, counts.OldestOrgCreatedAt)
}
