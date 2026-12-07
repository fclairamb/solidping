package sqlite

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/sqlitedriver"
)

// TestMigration051AggregatesRebuildKeepsResourcesAndImpacts pins the SQLite
// half of migration 051 (spec 2026-12-06-02). status_page_resources is rebuilt
// to widen its target constraint to three kinds; the table is referenced with
// on delete cascade by incident_publication_impacts (049), so a rebuild with
// foreign keys on would wipe every declared impact. The test seeds a check
// resource, a group resource and an impact with migrations up to 050, runs
// 051, and asserts every row survived, foreign keys are back on, and the new
// constraint accepts exactly one target. The down migration then restores the
// old two-target table, still without touching the impacts.
func TestMigration051AggregatesRebuildKeepsResourcesAndImpacts(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := context.Background()

	db, err := sql.Open(sqlitedriver.Name, ":memory:")
	r.NoError(err)
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(1)

	_, err = db.ExecContext(ctx, "PRAGMA foreign_keys = ON")
	r.NoError(err)

	for _, name := range upMigrationsBefore(t, "051") {
		execMigrationFile(ctx, t, db, name)
	}

	for _, stmt := range []string{
		`insert into organizations (uid, slug, name) values ('org-1','acme','Acme')`,
		`insert into checks (uid, organization_uid, name, slug, type, config)
		 values ('chk-1','org-1','API','api','http','{}')`,
		`insert into check_groups (uid, organization_uid, name, slug) values ('cg-1','org-1','Core','core')`,
		`insert into status_pages (uid, organization_uid, name, slug) values ('sp-1','org-1','Status','status')`,
		`insert into status_page_sections (uid, status_page_uid, name, slug, position)
		 values ('sec-1','sp-1','Main','main', 1)`,
		`insert into status_page_resources (uid, section_uid, check_uid, public_name, explanation, position,
		  created_at, updated_at, auto_publish, managed_by_selector)
		 values ('res-check','sec-1','chk-1','Public API','why', 3,
		  '2020-01-01T00:00:00Z','2020-01-02T00:00:00Z', 1, 1)`,
		`insert into status_page_resources (uid, section_uid, check_group_uid, position)
		 values ('res-group','sec-1','cg-1', 4)`,
		`insert into incident_publications (uid, organization_uid, status_page_uid, public_title)
		 values ('pub-1','org-1','sp-1','Outage')`,
		`insert into incident_publication_impacts (uid, organization_uid, incident_publication_uid,
		  status_page_resource_uid, impact) values ('imp-1','org-1','pub-1','res-check','major_outage')`,
	} {
		_, err = db.ExecContext(ctx, stmt)
		r.NoError(err, stmt)
	}

	execMigrationFile(ctx, t, db, "051_v0_66_0.up.sql")

	assertResourceRows(ctx, t, db)
	assertForeignKeysOn(ctx, t, db)

	// Exactly one target: zero or two are refused, an aggregate alone is fine.
	_, err = db.ExecContext(ctx, `insert into status_page_resources (uid, section_uid, position)
		values ('none','sec-1',5)`)
	r.Error(err)
	_, err = db.ExecContext(ctx, `insert into status_page_resources (uid, section_uid, check_uid, selector, position)
		values ('two','sec-1','chk-1','{"checkUids":["chk-1"]}',5)`)
	r.Error(err)
	_, err = db.ExecContext(ctx, `insert into status_page_resources (uid, section_uid, selector, position)
		values ('agg','sec-1','{"checkUids":["chk-1"]}',5)`)
	r.NoError(err)
	_, err = db.ExecContext(ctx, `insert into status_page_resource_members (resource_uid, check_uid)
		values ('agg','chk-1')`)
	r.NoError(err)

	execMigrationFile(ctx, t, db, "051_v0_66_0.down.sql")

	assertResourceRows(ctx, t, db)
	assertForeignKeysOn(ctx, t, db)

	var aggregates int
	r.NoError(db.QueryRowContext(ctx, `select count(*) from status_page_resources where uid = 'agg'`).Scan(&aggregates))
	r.Zero(aggregates, "the down migration drops the aggregate rows")

	// The old constraint is back: no selector column, a row needs a check or a group.
	_, err = db.ExecContext(ctx, `insert into status_page_resources (uid, section_uid, selector, position)
		values ('agg2','sec-1','{}',6)`)
	r.Error(err)
	_, err = db.ExecContext(ctx, `insert into status_page_resources
		(uid, section_uid, check_uid, check_group_uid, position) values ('two2','sec-1','chk-1','cg-1',6)`)
	r.Error(err)
}

// upMigrationsBefore lists the up migration files whose number sorts before
// the given prefix, in order.
func upMigrationsBefore(t *testing.T, prefix string) []string {
	t.Helper()

	entries, err := os.ReadDir("migrations")
	require.NoError(t, err)

	var names []string

	for _, entry := range entries {
		name := entry.Name()
		if strings.HasSuffix(name, ".up.sql") && name < prefix {
			names = append(names, name)
		}
	}

	sort.Strings(names)

	require.NotEmpty(t, names)
	require.Equal(t, "001_v0_1_0.up.sql", filepath.Base(names[0]))

	return names
}

func assertResourceRows(ctx context.Context, t *testing.T, db *sql.DB) {
	t.Helper()

	r := require.New(t)

	var (
		checkUID, publicName, explanation, createdAt, updatedAt string
		position, autoPublish, managed                          int
	)

	r.NoError(db.QueryRowContext(ctx, `select check_uid, public_name, explanation, position, created_at,
		updated_at, auto_publish, managed_by_selector from status_page_resources where uid = 'res-check'`).
		Scan(&checkUID, &publicName, &explanation, &position, &createdAt, &updatedAt, &autoPublish, &managed))
	r.Equal("chk-1", checkUID)
	r.Equal("Public API", publicName)
	r.Equal("why", explanation)
	r.Equal(3, position)
	r.Equal("2020-01-01T00:00:00Z", createdAt)
	r.Equal("2020-01-02T00:00:00Z", updatedAt)
	r.Equal(1, autoPublish)
	r.Equal(1, managed)

	var groupUID string
	r.NoError(db.QueryRowContext(ctx,
		`select check_group_uid from status_page_resources where uid = 'res-group'`).Scan(&groupUID))
	r.Equal("cg-1", groupUID)

	var impactResource, impact string
	r.NoError(db.QueryRowContext(ctx,
		`select status_page_resource_uid, impact from incident_publication_impacts where uid = 'imp-1'`).
		Scan(&impactResource, &impact))
	r.Equal("res-check", impactResource)
	r.Equal("major_outage", impact)

	var indexes int
	r.NoError(db.QueryRowContext(ctx, `select count(*) from sqlite_master
		where type = 'index' and tbl_name = 'status_page_resources' and name like 'status_page_resources_%'`).
		Scan(&indexes))
	r.Equal(4, indexes)
}

func assertForeignKeysOn(ctx context.Context, t *testing.T, db *sql.DB) {
	t.Helper()

	r := require.New(t)

	var foreignKeys int
	r.NoError(db.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&foreignKeys))
	r.Equal(1, foreignKeys)

	rows, err := db.QueryContext(ctx, "PRAGMA foreign_key_check")
	r.NoError(err)

	defer func() { _ = rows.Close() }()

	r.False(rows.Next(), "foreign_key_check must report nothing")
	r.NoError(rows.Err())
}
