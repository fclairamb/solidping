package postgres

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/testsupport"
)

// TestAttentionNameKeyFoldsASCIIOnly_Postgres pins the sort=attention name key
// to the string SQLite's LOWER() produces: ASCII letters folded, non-ASCII
// letters left alone. It evaluates the key under a Unicode-aware collation,
// where PostgreSQL's LOWER() would fold "É" to "é" and the two stores would
// order the dashboard's checks differently (spec 2026-12-18-10).
func TestAttentionNameKeyFoldsASCIIOnly_Postgres(t *testing.T) {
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

	// "und-x-icu" ships with every ICU-enabled build (the embedded one
	// included); under it LOWER() folds non-ASCII letters.
	const row = `(SELECT name COLLATE "und-x-icu" AS name, '' AS slug FROM (VALUES ('Étoile'), ('école')) v(name)) t`

	var lowered []string
	r.NoError(s.db.NewRaw("SELECT LOWER(name) FROM "+row+" ORDER BY 1").Scan(ctx, &lowered))
	r.Equal([]string{"école", "étoile"}, lowered,
		"the collation must fold non-ASCII letters for this test to mean anything")

	var keys []string
	r.NoError(s.db.NewRaw("SELECT "+attentionNameKeyExpr+" AS k FROM "+row+" ORDER BY k").Scan(ctx, &keys))
	r.Equal([]string{"Étoile", "école"}, keys,
		"the key folds ASCII letters only and compares bytes, as SQLite's LOWER() and BINARY collation do")
}
