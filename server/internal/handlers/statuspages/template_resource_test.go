package statuspages

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// TestCreateResource_TemplateIsNotFound (spec 2026-12-17-30): a check
// template never runs, so a status page cannot show it. The same check
// without the template label is accepted (positive control).
func TestCreateResource_TemplateIsNotFound(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc, org := setupStatusPagesTest(t)
	page, section := seedPageWithSection(ctx, t, svc, org.Slug, "")

	plain := models.NewCheck(org.UID, "api", "http")
	r.NoError(svc.db.CreateCheck(ctx, plain))

	template := models.NewCheck(org.UID, "api-template", "http")
	template.Enabled = false
	r.NoError(svc.db.CreateCheck(ctx, template))

	label, err := svc.db.GetOrCreateLabel(ctx, org.UID, models.TemplateLabelKey, models.TemplateVisibilityPrivate)
	r.NoError(err)
	r.NoError(svc.db.SetCheckLabels(ctx, template.UID, []string{label.UID}))

	_, err = svc.CreateResource(ctx, org.Slug, page.UID, section.UID, CreateResourceRequest{CheckUID: template.UID})
	r.ErrorIs(err, ErrCheckNotFound)

	created, err := svc.CreateResource(ctx, org.Slug, page.UID, section.UID, CreateResourceRequest{CheckUID: plain.UID})
	r.NoError(err)
	r.Equal(plain.UID, *created.CheckUID)
}
