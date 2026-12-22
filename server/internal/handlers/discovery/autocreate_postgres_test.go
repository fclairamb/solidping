package discovery_test

import (
	"testing"

	"github.com/fclairamb/solidping/server/internal/db/postgres"
	"github.com/fclairamb/solidping/server/internal/testsupport"
)

// portAutoCreatePG is distinct from every other embedded-Postgres test port.
const portAutoCreatePG = 15897

// The queries of spec 2026-12-22-01 on Postgres: the rows to create checks for,
// the adoption by label, applied read and written as jsonb.
//
//nolint:paralleltest // one listing server per process
func TestAutoCreate_Postgres(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping embedded-postgres test in -short mode")
	}

	dbSvc, err := postgres.New(t.Context(), &postgres.Config{Embedded: true, Port: portAutoCreatePG, RunMode: "test"})
	if err != nil {
		testsupport.PostgresUnavailable(t, err)
	}

	t.Cleanup(func() { _ = dbSvc.Close() })

	if initErr := dbSvc.Initialize(t.Context()); initErr != nil {
		testsupport.PostgresInitFailed(t, initErr)
	}

	runAutoCreate(t, dbSvc)
}
