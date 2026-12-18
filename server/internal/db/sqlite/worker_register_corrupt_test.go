package sqlite

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// TestRegisterOrUpdateWorkerCorruptRowPropagates is the scan-error half of
// issue #1582. The old implementation treated ANY error from the SELECT as
// "worker absent" and blindly INSERTed — so a corrupt row (broken JSON in
// workers.parameters, which only SQLite can hold; the Postgres column is
// typed) got misclassified into a duplicate-key INSERT failure. The upsert
// must propagate the scan failure as itself and never write a second row.
//
// Postgres columns are typed and cannot hold corrupt JSON, so this repro is
// SQLite-only by construction.
func TestRegisterOrUpdateWorkerCorruptRowPropagates(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	svc := newCapDB(t)

	slug := "corrupt-params-slug"
	first, err := svc.RegisterOrUpdateWorker(ctx, &models.Worker{
		UID:  uuid.New().String(),
		Slug: slug,
		Name: slug,
	})
	require.NoError(t, err)

	// Corrupt the parameters JSON directly, bypassing the model encoding.
	_, err = svc.DB().Exec("UPDATE workers SET parameters = ? WHERE uid = ?",
		`{"broken`, first.UID)
	require.NoError(t, err)

	second, err := svc.RegisterOrUpdateWorker(ctx, &models.Worker{
		UID:  uuid.New().String(),
		Slug: slug,
		Name: slug,
	})

	require.Error(t, err, "the RETURNING scan failure must propagate as an error")
	// It must be the scan error itself, not the old misclassified path's
	// workers_slug_idx duplicate-key error.
	assert.Contains(t, err.Error(), "Scan error")
	assert.NotContains(t, err.Error(), "UNIQUE constraint failed")
	assert.Nil(t, second)

	// No doomed duplicate insert: the live row count is still one and the
	// surviving row is the original.
	var n int
	require.NoError(t, svc.DB().NewSelect().
		Table("workers").
		ColumnExpr("count(*)").
		Where("slug = ?", slug).
		Where("deleted_at IS NULL").
		Scan(ctx, &n))
	assert.Equal(t, 1, n, "a scan error must never produce a second row")

	var uid string
	require.NoError(t, svc.DB().NewSelect().
		Table("workers").
		Column("uid").
		Where("slug = ?", slug).
		Where("deleted_at IS NULL").
		Scan(ctx, &uid))
	assert.Equal(t, first.UID, uid, "the original row must be untouched")
}

// TestRegisterOrUpdateWorkerIgnoresUnknownColumns: the upsert returns only the
// model's columns, so a binary older than the schema (a rolling deploy, a
// downgrade) still registers its worker when a later migration added a column.
// `RETURNING *` would fail the scan on the column the model does not know.
func TestRegisterOrUpdateWorkerIgnoresUnknownColumns(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	svc := newCapDB(t)

	_, err := svc.DB().Exec("ALTER TABLE workers ADD COLUMN column_from_the_future TEXT")
	require.NoError(t, err)

	slug := "future-schema-slug"
	first, err := svc.RegisterOrUpdateWorker(ctx, &models.Worker{
		UID: uuid.New().String(), Slug: slug, Name: slug,
	})
	require.NoError(t, err, "insert path")

	second, err := svc.RegisterOrUpdateWorker(ctx, &models.Worker{
		UID: uuid.New().String(), Slug: slug, Name: slug,
	})
	require.NoError(t, err, "conflict path")
	assert.Equal(t, first.UID, second.UID)
}
