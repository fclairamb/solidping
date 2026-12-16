package sqlite

import (
	"io/fs"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/require"
)

// TestMigration060ExistingChecksReadNullSampleState boots a database on the
// migrations up to 059, seeds a check, then upgrades: the row predates the
// sample marker, so it must read NULL (not a sample) (spec 2026-12-16-21).
func TestMigration060ExistingChecksReadNullSampleState(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := require.New(t)
	dir := t.TempDir()

	before := fstest.MapFS{}

	entries, err := fs.ReadDir(migrationsFS, "migrations")
	r.NoError(err)

	for _, entry := range entries {
		if seq, convErr := strconv.Atoi(strings.SplitN(entry.Name(), "_", 2)[0]); convErr == nil && seq >= 60 {
			continue
		}

		body, readErr := fs.ReadFile(migrationsFS, "migrations/"+entry.Name())
		r.NoError(readErr)

		before["migrations/"+entry.Name()] = &fstest.MapFile{Data: body}
	}

	old, err := newService(ctx, &Config{DataDir: dir}, before)
	r.NoError(err)
	r.NoError(old.Initialize(ctx))
	r.False(tableHasColumn(t, old, "checks", "sample_state"), "no marker column before 060")

	_, err = old.db.ExecContext(ctx, `insert into organizations (uid, slug, name)
		values ('00000000-0000-0000-0000-000000000060', 'acme-060', 'Acme')`)
	r.NoError(err)

	_, err = old.db.ExecContext(ctx, `insert into checks (uid, organization_uid, slug, type, config)
		values ('00000000-0000-0000-0000-000000006001', '00000000-0000-0000-0000-000000000060', 'pre-060', 'http', '{}')`)
	r.NoError(err)
	r.NoError(old.Close())

	svc, err := New(ctx, Config{DataDir: dir})
	r.NoError(err)
	t.Cleanup(func() { _ = svc.Close() })

	r.NoError(svc.Initialize(ctx))
	r.True(tableHasColumn(t, svc, "checks", "sample_state"))

	var state *string
	r.NoError(svc.db.NewRaw("SELECT sample_state FROM checks WHERE slug = 'pre-060'").Scan(ctx, &state))
	r.Nil(state, "an existing check is not a sample")
}
