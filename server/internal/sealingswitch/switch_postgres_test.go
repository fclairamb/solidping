package sealingswitch_test

import (
	"testing"

	"github.com/fclairamb/solidping/server/internal/db/postgres"
	"github.com/fclairamb/solidping/server/internal/testsupport"
)

// portSealingSwitchPG is distinct from every other embedded-Postgres test port.
const portSealingSwitchPG = 15849

// TestConcurrentTriggersSwitchOnce_Postgres runs the concurrent switch on a
// real Postgres, where the advisory lock (dblock.ClassSealingRegionSwitch)
// serializes the evaluations across connections (issue #1177 part C).
func TestConcurrentTriggersSwitchOnce_Postgres(t *testing.T) {
	t.Parallel()

	if testing.Short() {
		t.Skip("skipping embedded-postgres test in -short mode")
	}

	dbSvc, err := postgres.New(t.Context(), &postgres.Config{Embedded: true, Port: portSealingSwitchPG, RunMode: "test"})
	if err != nil {
		testsupport.PostgresUnavailable(t, err)
	}

	t.Cleanup(func() { _ = dbSvc.Close() })

	if initErr := dbSvc.Initialize(t.Context()); initErr != nil {
		testsupport.PostgresInitFailed(t, initErr)
	}

	runConcurrentTriggersSwitchOnce(t, newEnvOn(t, dbSvc, "acme-pg"))
}
