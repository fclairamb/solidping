package postgres

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// TestResultsArchivedColumnPG: migration 044 adds a nullable results.archived,
// and a row written without it reads back null (spec 2026-11-28-02).
func TestResultsArchivedColumnPG(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	s := newCompactionServicePG(t)

	org := models.NewOrganization("archived-col-org", "Archived Col Org")
	r.NoError(s.CreateOrganization(ctx, org))
	check := models.NewCheck(org.UID, "archived-col-check", "http")
	r.NoError(s.CreateCheck(ctx, check))

	var nullable string

	r.NoError(s.db.NewRaw(
		"select is_nullable from information_schema.columns "+
			"where table_name = 'results' and column_name = 'archived'",
	).Scan(ctx, &nullable), "the archived column must exist")
	r.Equal("YES", nullable)

	res := models.NewResult(org.UID, check.UID, models.ResultStatusUp, 10)
	r.NoError(s.CreateResult(ctx, res))

	got, err := s.GetResult(ctx, res.UID)
	r.NoError(err)
	r.Nil(got.Archived)
}
