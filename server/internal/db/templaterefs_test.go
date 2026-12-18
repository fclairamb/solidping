package db_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/sqlitedialect"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlitedriver"
)

// newBareTemplateRefsDB is a SQLite database with no schema: each step of
// TestTemplateRefsFailurePaths adds the table the next query needs, so every
// failure of the rename helpers is reached and surfaces as an error.
func newBareTemplateRefsDB(t *testing.T) *bun.DB {
	t.Helper()

	sqldb, err := sql.Open(sqlitedriver.Name, ":memory:")
	require.NoError(t, err)
	sqldb.SetMaxOpenConns(1)

	bunDB := bun.NewDB(sqldb, sqlitedialect.New())
	t.Cleanup(func() { _ = bunDB.Close() })

	return bunDB
}

func execAll(ctx context.Context, t *testing.T, idb bun.IDB, statements ...string) {
	t.Helper()

	for _, statement := range statements {
		_, err := idb.ExecContext(ctx, statement)
		require.NoError(t, err, statement)
	}
}

// TestTemplateRefsFailurePaths pins that a rename helper never swallows a
// database error: the write it runs in must roll back (spec 2026-12-17-30).
func TestTemplateRefsFailurePaths(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	bunDB := newBareTemplateRefsDB(t)

	// No table at all.
	_, err := db.RewriteTemplateRefLabels(ctx, bunDB, "acme/a", "acme/b", false)
	r.Error(err)
	r.Error(db.FollowTemplateRename(ctx, bunDB, "c1", "b"))
	r.Error(db.FollowOrganizationRename(ctx, bunDB, "o1", "acme2"))

	execAll(ctx, t, bunDB,
		`CREATE TABLE checks (uid TEXT, organization_uid TEXT, slug TEXT, deleted_at TIMESTAMP)`,
		`CREATE TABLE organizations (uid TEXT, slug TEXT)`,
		`INSERT INTO checks VALUES ('c1', 'o1', 'a', NULL)`,
		`INSERT INTO organizations VALUES ('o1', 'acme')`,
	)

	// Unknown rows and unchanged slugs are no-ops.
	r.NoError(db.FollowTemplateRename(ctx, bunDB, "missing", "b"))
	r.NoError(db.FollowTemplateRename(ctx, bunDB, "c1", "a"))
	r.NoError(db.FollowOrganizationRename(ctx, bunDB, "missing", "acme2"))
	r.NoError(db.FollowOrganizationRename(ctx, bunDB, "o1", "acme"))

	// No label tables: the template test and the rewrite fail.
	r.Error(db.FollowTemplateRename(ctx, bunDB, "c1", "b"))
	r.Error(db.FollowOrganizationRename(ctx, bunDB, "o1", "acme2"))

	_, err = bunDB.NewCreateTable().Model((*models.Label)(nil)).Exec(ctx)
	r.NoError(err)
	execAll(ctx, t, bunDB,
		`CREATE TABLE check_labels (check_uid TEXT, label_uid TEXT)`,
		`INSERT INTO labels (uid, organization_uid, key, value, created_at) VALUES
			('l1', 'o1', 'solidping-template', 'private', CURRENT_TIMESTAMP),
			('l2', 'o1', 'solidping-template-linked', 'acme/a', CURRENT_TIMESTAMP),
			('l3', 'o1', 'solidping-template-linked', 'acme/b', CURRENT_TIMESTAMP)`,
		`INSERT INTO check_labels VALUES ('c1', 'l1'), ('c2', 'l2')`,
	)

	// A check that is not a template is left alone.
	execAll(ctx, t, bunDB, `INSERT INTO checks VALUES ('c3', 'o1', 'plain', NULL)`)
	r.NoError(db.FollowTemplateRename(ctx, bunDB, "c3", "plain-renamed"))

	// The template's organization is gone.
	execAll(ctx, t, bunDB, `ALTER TABLE organizations RENAME TO organizations_gone`)
	r.Error(db.FollowTemplateRename(ctx, bunDB, "c1", "b"))
	execAll(ctx, t, bunDB, `ALTER TABLE organizations_gone RENAME TO organizations`)

	// Moving onto the existing `acme/b` label fails on check_labels...
	execAll(ctx, t, bunDB,
		`CREATE TRIGGER no_move BEFORE UPDATE ON check_labels BEGIN SELECT RAISE(ABORT, 'refused'); END`)
	r.Error(db.FollowTemplateRename(ctx, bunDB, "c1", "b"))
	execAll(ctx, t, bunDB, `DROP TRIGGER no_move`)

	// ...then on retiring the old label, and a plain value rewrite fails too.
	execAll(ctx, t, bunDB,
		`CREATE TRIGGER no_label_update BEFORE UPDATE ON labels BEGIN SELECT RAISE(ABORT, 'refused'); END`)
	r.Error(db.FollowTemplateRename(ctx, bunDB, "c1", "b"))
	r.Error(db.FollowOrganizationRename(ctx, bunDB, "o1", "acme2"))
	execAll(ctx, t, bunDB, `DROP TRIGGER no_label_update`)

	// With nothing in the way the rename lands: c2 moves onto `acme/b`.
	r.NoError(db.FollowTemplateRename(ctx, bunDB, "c1", "b"))

	var labelUID string
	r.NoError(bunDB.NewSelect().Table("check_labels").Column("label_uid").
		Where("check_uid = ?", "c2").Scan(ctx, &labelUID))
	r.Equal("l3", labelUID)
}
