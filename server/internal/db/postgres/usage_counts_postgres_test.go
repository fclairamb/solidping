package postgres

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/testsupport"
)

// TestGetUsageCounts_Postgres checks the usage-ping census on PostgreSQL:
// live rows counted, soft-deleted rows excluded, types grouped, pending global
// job lookup. Self-skips under -short.
func TestGetUsageCounts_Postgres(t *testing.T) {
	t.Parallel()

	if testing.Short() {
		t.Skip("skipping embedded-postgres test in -short mode")
	}

	ctx := t.Context()
	r := require.New(t)

	s, err := New(ctx, &Config{Embedded: true, Port: testsupport.FreePort(t), RunMode: runModeTest})
	if err != nil {
		testsupport.PostgresUnavailable(t, err)
	}
	t.Cleanup(func() { _ = s.Close() })

	if initErr := s.Initialize(ctx); initErr != nil {
		testsupport.PostgresInitFailed(t, initErr)
	}

	org := models.NewOrganization("usage-pg-org", "Usage PG Org")
	r.NoError(s.CreateOrganization(ctx, org))

	r.NoError(s.CreateCheck(ctx, models.NewCheck(org.UID, "c-http", "http")))
	r.NoError(s.CreateCheck(ctx, models.NewCheck(org.UID, "c-tcp", "tcp")))

	dead := models.NewCheck(org.UID, "c-dead", "http")
	r.NoError(s.CreateCheck(ctx, dead))
	r.NoError(s.DeleteCheck(ctx, dead.UID))

	r.NoError(s.CreateChannel(ctx, models.NewIntegration(org.UID, models.ConnectionTypeSlack, "s")))
	r.NoError(s.CreateStatusPage(ctx, models.NewStatusPage(org.UID, "Status", "status")))

	counts, err := s.GetUsageCounts(ctx)
	r.NoError(err)
	r.Equal(1, counts.Orgs)
	r.Equal(2, counts.Checks)
	r.Equal(map[string]int{"http": 1, "tcp": 1}, counts.ChecksByType)
	r.Equal(1, counts.Integrations)
	r.Equal(map[string]int{"slack": 1}, counts.IntegrationsByType)
	r.Equal(1, counts.StatusPages)
	r.NotNil(counts.OldestOrgCreatedAt)

	at, err := s.NextPendingGlobalJobAt(ctx, "usage")
	r.NoError(err)
	r.Nil(at)
}
