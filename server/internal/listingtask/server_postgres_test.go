package listingtask

import (
	"testing"

	"github.com/fclairamb/solidping/server/internal/db/postgres"
	"github.com/fclairamb/solidping/server/internal/testsupport"
)

// portListingTaskPG is distinct from every other embedded-Postgres test port.
const portListingTaskPG = 15861

// TestLifecycle_Postgres runs the life of listed rows on a real Postgres (the
// partial unique index of the upsert, jsonb, the CASE updates of a miss).
//
//nolint:paralleltest // AfterResult reaches the last server registered
func TestLifecycle_Postgres(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping embedded-postgres test in -short mode")
	}

	dbSvc, err := postgres.New(t.Context(), &postgres.Config{Embedded: true, Port: portListingTaskPG, RunMode: "test"})
	if err != nil {
		testsupport.PostgresUnavailable(t, err)
	}

	t.Cleanup(func() { _ = dbSvc.Close() })

	if initErr := dbSvc.Initialize(t.Context()); initErr != nil {
		testsupport.PostgresInitFailed(t, initErr)
	}

	runLifecycle(t, dbSvc)
}
