package integrations_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/postgres"
	"github.com/fclairamb/solidping/server/internal/testsupport"
)

// portMQTTInUsePG is distinct from every other embedded-Postgres port of the
// repo.
const portMQTTInUsePG = 15591

// TestListChecksByConnectionUID_Postgres runs the delete guard's lookup on a
// real Postgres: its JSONB predicate (`config->>'connectionUid'`) differs from
// SQLite's json_extract, which the in-memory suite alone cannot catch.
func TestListChecksByConnectionUID_Postgres(t *testing.T) {
	t.Parallel()

	if testing.Short() {
		t.Skip("skipping embedded-postgres test in -short mode")
	}

	ctx := t.Context()
	r := require.New(t)

	dbSvc, err := postgres.New(ctx, &postgres.Config{Embedded: true, Port: portMQTTInUsePG, RunMode: "test"})
	if err != nil {
		testsupport.PostgresUnavailable(t, err)
	}

	t.Cleanup(func() { _ = dbSvc.Close() })

	if initErr := dbSvc.Initialize(ctx); initErr != nil {
		testsupport.PostgresInitFailed(t, initErr)
	}

	org := models.NewOrganization("mqtt-pg-org", "")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	other := models.NewOrganization("mqtt-pg-other", "")
	r.NoError(dbSvc.CreateOrganization(ctx, other))

	const connUID = "0190c0de-0000-7000-8000-00000000c0de"

	for _, tc := range []struct {
		org, slug, checkType string
	}{
		{org.UID, "mqtt-b", "mqtt"},
		{org.UID, "mqtt-a", "mqtt"},
		{org.UID, "http-same-key", "http"},
		{other.UID, "mqtt-foreign", "mqtt"},
	} {
		check := models.NewCheck(tc.org, tc.slug, tc.checkType)
		check.Config = models.JSONMap{"connectionUid": connUID}
		r.NoError(dbSvc.CreateCheck(ctx, check))
	}

	plain := models.NewCheck(org.UID, "mqtt-plain", "mqtt")
	plain.Config = models.JSONMap{"host": "broker.acme.com"}
	r.NoError(dbSvc.CreateCheck(ctx, plain))

	got, err := dbSvc.ListChecksByConnectionUID(ctx, org.UID, "mqtt", connUID)
	r.NoError(err)

	slugs := make([]string, 0, len(got))
	for _, check := range got {
		slugs = append(slugs, *check.Slug)
	}

	r.Equal([]string{"mqtt-a", "mqtt-b"}, slugs)
}
