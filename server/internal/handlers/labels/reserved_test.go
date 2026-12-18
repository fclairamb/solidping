package labels_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/handlers/labels"
)

// TestReservedTemplateLabelsAreNoSuggestion (spec 2026-12-17-30): the
// reserved template label keys are neither key nor value suggestions.
func TestReservedTemplateLabelsAreNoSuggestion(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	org := models.NewOrganization("acme", "Acme")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	check := models.NewCheck(org.UID, "acme-check", "http")
	r.NoError(dbSvc.CreateCheck(ctx, check))

	env, err := dbSvc.GetOrCreateLabel(ctx, org.UID, "env", "prod")
	r.NoError(err)
	hash, err := dbSvc.GetOrCreateLabel(ctx, org.UID, models.TemplateHashLabelKey, "abc")
	r.NoError(err)
	r.NoError(dbSvc.SetCheckLabels(ctx, check.UID, []string{env.UID, hash.UID}))

	svc := labels.NewService(dbSvc)

	keys, err := svc.ListLabels(ctx, org.Slug, "", "", 50, nil)
	r.NoError(err)
	r.Len(keys, 1, "the positive control: env is suggested")
	r.Equal("env", keys[0].Value)

	values, err := svc.ListLabels(ctx, org.Slug, models.TemplateHashLabelKey, "", 50, nil)
	r.NoError(err)
	r.Empty(values)

	values, err = svc.ListLabels(ctx, org.Slug, "env", "", 50, nil)
	r.NoError(err)
	r.Len(values, 1)
}
