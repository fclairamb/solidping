package sqlite

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// TestResultsArchivedColumn: migration 044 adds a nullable results.archived,
// and a row written without it reads back null (spec 2026-11-28-02).
func TestResultsArchivedColumn(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	s, org, check := newCompactionEnv(t)

	var notNull int

	r.NoError(s.db.NewRaw(
		"select \"notnull\" from pragma_table_info('results') where name = 'archived'",
	).Scan(t.Context(), &notNull), "the archived column must exist")
	r.Zero(notNull, "the column must be nullable")

	res := models.NewResult(org.UID, check.UID, models.ResultStatusUp, 10)
	r.NoError(s.CreateResult(t.Context(), res))

	got, err := s.GetResult(t.Context(), res.UID)
	r.NoError(err)
	r.Nil(got.Archived)
}
