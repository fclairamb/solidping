package statuspages

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// --- Collapsible sections (spec 2026-12-03-03, issue #1212) ---

func TestSections_CollapsedByDefault_CreateUpdateRead(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc, org := setupStatusPagesTest(t)
	page, _ := seedPageWithSection(ctx, t, svc, org.Slug, "")

	plain, err := svc.CreateSection(ctx, org.Slug, page.UID, CreateSectionRequest{Name: "Plain", Slug: "plain"})
	r.NoError(err)
	r.False(plain.CollapsedByDefault, "absent on create means false")

	collapsed, err := svc.CreateSection(ctx, org.Slug, page.UID,
		CreateSectionRequest{Name: "Folded", Slug: "folded", CollapsedByDefault: boolPtr(true)})
	r.NoError(err)
	r.True(collapsed.CollapsedByDefault)

	// Absent on update leaves it unchanged.
	newName := "Folded 2"
	updated, err := svc.UpdateSection(ctx, org.Slug, page.UID, collapsed.UID, UpdateSectionRequest{Name: &newName})
	r.NoError(err)
	r.True(updated.CollapsedByDefault)

	updated, err = svc.UpdateSection(ctx, org.Slug, page.UID, collapsed.UID,
		UpdateSectionRequest{CollapsedByDefault: boolPtr(false)})
	r.NoError(err)
	r.False(updated.CollapsedByDefault)

	updated, err = svc.UpdateSection(ctx, org.Slug, page.UID, plain.UID,
		UpdateSectionRequest{CollapsedByDefault: boolPtr(true)})
	r.NoError(err)
	r.True(updated.CollapsedByDefault)

	listed, err := svc.ListSections(ctx, org.Slug, page.UID)
	r.NoError(err)
	found := false
	for i := range listed {
		if listed[i].UID == plain.UID {
			found = true
			r.True(listed[i].CollapsedByDefault)
			r.Empty(listed[i].Status, "no live rollup on admin payloads")
			r.Nil(listed[i].StatusCounts)
		}
	}
	r.True(found)

	adminPage, err := svc.GetStatusPage(ctx, org.Slug, page.UID, GetStatusPageOptions{})
	r.NoError(err)
	for i := range adminPage.Sections {
		r.Empty(adminPage.Sections[i].Status)
		r.Nil(adminPage.Sections[i].StatusCounts)
	}
}

func TestViewStatusPage_SectionRollups(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc, org := setupStatusPagesTest(t)
	page, up := seedPageWithSection(ctx, t, svc, org.Slug, "")

	mk := func(name string) StatusPageSectionResponse {
		section, err := svc.CreateSection(ctx, org.Slug, page.UID,
			CreateSectionRequest{Name: name, Slug: name, CollapsedByDefault: boolPtr(true)})
		r.NoError(err)

		return section
	}
	down, maint, empty, disabled := mk("down"), mk("maint"), mk("empty"), mk("disabled")

	seed := func(section StatusPageSectionResponse, spec resourceSpec) {
		seedResourceWithStatus(ctx, t, svc, org.UID, org.Slug, page, section, spec)
	}
	seed(up, resourceSpec{slug: "up-a", status: models.CheckStatusUp})
	seed(up, resourceSpec{slug: "up-b", status: models.CheckStatusUp})
	seed(down, resourceSpec{slug: "dn-a", status: models.CheckStatusUp})
	seed(down, resourceSpec{slug: "dn-b", status: models.CheckStatusDown})
	seed(maint, resourceSpec{slug: "mt-a", status: models.CheckStatusUp, inMaintenance: true})
	seed(disabled, resourceSpec{slug: "ds-a", status: models.CheckStatusDown, disabled: true})

	view, err := svc.ViewStatusPage(ctx, org.Slug, page.Slug, AllViewOptions())
	r.NoError(err)

	bySlug := map[string]StatusPageSectionResponse{}
	for i := range view.Sections {
		bySlug[view.Sections[i].Slug] = view.Sections[i]
	}

	check := func(slug, status string, counts StatusCountsResponse) {
		t.Helper()
		section, ok := bySlug[slug]
		r.True(ok, slug)
		r.Equal(status, section.Status, slug)
		r.NotNil(section.StatusCounts, slug)
		r.Equal(counts, *section.StatusCounts, slug)
	}
	check(up.Slug, "operational", StatusCountsResponse{Operational: 2})
	check("down", "down", StatusCountsResponse{Operational: 1, Down: 1})
	check("maint", "maintenance", StatusCountsResponse{Maintenance: 1})
	check("empty", "operational", StatusCountsResponse{})
	check("disabled", "operational", StatusCountsResponse{})
	r.True(bySlug["down"].CollapsedByDefault)

	// The page-level rollup is unchanged by the per-section split.
	r.Equal("down", view.OverallStatus)
	r.Equal(StatusCountsResponse{Operational: 3, Down: 1, Maintenance: 1}, *view.StatusCounts)
	_ = empty
}
