package postgres

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/testsupport"
)

// TestChecksLastResultAtIsNotIndexed_Postgres keeps the update made by every
// result a heap-only one: an index on last_result_at makes PostgreSQL write a
// new entry in every index of checks, for each result (see 068_v0_79_0).
func TestChecksLastResultAtIsNotIndexed_Postgres(t *testing.T) {
	t.Parallel()

	if testing.Short() {
		t.Skip("skipping embedded-postgres test in -short mode")
	}

	ctx := t.Context()
	r := require.New(t)

	svc, err := New(ctx, &Config{Embedded: true, Port: testsupport.FreePort(t), RunMode: runModeTest})
	if err != nil {
		testsupport.PostgresUnavailable(t, err)
	}

	t.Cleanup(func() { _ = svc.Close() })

	r.NoError(svc.Initialize(ctx))

	var definitions []string

	r.NoError(svc.DB().NewRaw(
		"select indexdef from pg_indexes where schemaname = current_schema() and tablename = 'checks'",
	).Scan(ctx, &definitions))

	r.NotEmpty(definitions, "positive control: checks has other indexes")

	for _, definition := range definitions {
		r.NotContains(definition, "last_result_at")
	}
}
