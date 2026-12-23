package auth

import (
	"context"
	"testing"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/postgres"
	"github.com/fclairamb/solidping/server/internal/signingkeys"
	"github.com/fclairamb/solidping/server/internal/testsupport"
)

// portGDPRPG is distinct from every other embedded-Postgres port claimed in
// the repo (see the port-numbering note in internal/db/incident_number_test.go).
const portGDPRPG = 15998

// TestGDPR_Postgres runs the account deletion and organization purge contracts
// on a real Postgres: its foreign keys, not SQLite's, decide whether the purge
// order in db.PurgeOrganization holds. Sub-tests share one database and use
// distinct slugs and emails.
func TestGDPR_Postgres(t *testing.T) {
	t.Parallel()

	if testing.Short() {
		t.Skip("skipping embedded-postgres test in -short mode")
	}

	ctx := t.Context()

	dbService, err := postgres.New(ctx, &postgres.Config{Embedded: true, Port: portGDPRPG, RunMode: "test"})
	if err != nil {
		testsupport.PostgresUnavailable(t, err)
	}

	t.Cleanup(func() { _ = dbService.Close() })

	if initErr := dbService.Initialize(ctx); initErr != nil {
		testsupport.PostgresInitFailed(t, initErr)
	}

	setup := func(t *testing.T) (*Service, db.Service, context.Context) {
		t.Helper()

		cfg := &config.Config{Auth: config.AuthConfig{Keys: signingkeys.Static([]byte("test-jwt-secret"))}}

		return NewService(dbService, cfg.Auth, cfg, nil, nil), dbService, t.Context()
	}

	t.Run("delete account", func(t *testing.T) {
		t.Parallel()
		testDeleteAccountErasesPersonalData(t, setup)
	})
	t.Run("sole owner", func(t *testing.T) {
		t.Parallel()
		testDeleteAccountRefusesSoleOwner(t, setup)
	})
	t.Run("purge organization", func(t *testing.T) {
		t.Parallel()
		testPurgeOrganization(t, setup)
	})
}
