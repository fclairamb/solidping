package checks_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/postgres"
	"github.com/fclairamb/solidping/server/internal/handlers/checks"
	"github.com/fclairamb/solidping/server/internal/notifier"
	"github.com/fclairamb/solidping/server/internal/testsupport"
)

const portPromotedDiscoveryPG = 15731

// The queries of spec 2026-12-19-03 on Postgres: the reconciliation of a
// promoted check (applied read and written as jsonb), the discovery object
// and the goneFromSource filter.
//
//nolint:paralleltest // shares dev-machine resources (embedded-postgres pwfile extraction) with its siblings
func TestPromotedDiscovery_Postgres(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping embedded-postgres test in -short mode")
	}

	ctx := t.Context()
	r := require.New(t)

	dbSvc, err := postgres.New(ctx, &postgres.Config{Embedded: true, Port: portPromotedDiscoveryPG, RunMode: "test"})
	if err != nil {
		testsupport.PostgresUnavailable(t, err)
	}
	t.Cleanup(func() { _ = dbSvc.Close() })

	if initErr := dbSvc.Initialize(ctx); initErr != nil {
		testsupport.PostgresInitFailed(t, initErr)
	}

	org := models.NewOrganization("acme-promoted-pg", "acme")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	svc := checks.NewService(dbSvc, notifier.NewLocalEventNotifier(), disabledCreds(t), nil)
	f := newPromotedFixtureOn(t, svc, dbSvc, org)

	r.NotNil(f.check(f.promoted).Discovery)
	r.Nil(f.check(f.plain).Discovery)

	f.miss()
	f.miss()
	r.Len(f.listChecks("?goneFromSource=true&with=discovery"), 1)

	// A rename at the source updates the promoted check.
	_, err = f.sink.RecordFindings(ctx, dbSvc.DB(), f.source, "", []checkerdef.Finding{{
		Key: "c1", Label: "acme-api", Facts: map[string]any{"name": "acme-api"},
	}})
	r.NoError(err)

	promoted := f.check(f.promoted)
	r.Equal("acme-api", promoted.Config["containerName"])
	applied, ok := f.row().Applied["config"].(map[string]any)
	r.True(ok)
	r.Equal("acme-api", applied["containerName"])
	r.Nil(promoted.Discovery.GoneAt)
	r.Empty(f.listChecks("?goneFromSource=true"))
}
