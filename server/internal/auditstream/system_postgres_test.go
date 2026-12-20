package auditstream_test

import (
	"testing"

	"github.com/fclairamb/solidping/server/internal/db/postgres"
	"github.com/fclairamb/solidping/server/internal/testsupport"
)

// TestSystemStreamDeliversEveryOrganizationInOrder_Postgres runs the
// cross-organization delivery on PostgreSQL, where events.uid is a uuid
// column the empty cursor of a fresh stream must not be compared with.
func TestSystemStreamDeliversEveryOrganizationInOrder_Postgres(t *testing.T) {
	t.Parallel()

	if testing.Short() {
		t.Skip("skipping embedded-postgres test in -short mode")
	}

	ctx := t.Context()

	dbSvc, err := postgres.New(ctx, &postgres.Config{Embedded: true, Port: testsupport.FreePort(t), RunMode: "test"})
	if err != nil {
		testsupport.PostgresUnavailable(t, err)
	}

	t.Cleanup(func() { _ = dbSvc.Close() })

	if initErr := dbSvc.Initialize(ctx); initErr != nil {
		testsupport.PostgresInitFailed(t, initErr)
	}

	runSystemStreamOrder(t, dbSvc)
}
