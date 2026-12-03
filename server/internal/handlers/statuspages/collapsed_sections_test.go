package statuspages

import (
	"net/http"
	"net/http/httptest"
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
	r.False(plain.Settings.CollapsedByDefault, "absent on create means false")

	collapsed, err := svc.CreateSection(ctx, org.Slug, page.UID,
		CreateSectionRequest{
			Name: "Folded", Slug: "folded", Settings: &SectionSettingsRequest{CollapsedByDefault: boolPtr(true)},
		})
	r.NoError(err)
	r.True(collapsed.Settings.CollapsedByDefault)

	// Absent on update leaves it unchanged.
	newName := "Folded 2"
	updated, err := svc.UpdateSection(ctx, org.Slug, page.UID, collapsed.UID, UpdateSectionRequest{Name: &newName})
	r.NoError(err)
	r.True(updated.Settings.CollapsedByDefault)

	updated, err = svc.UpdateSection(ctx, org.Slug, page.UID, collapsed.UID,
		UpdateSectionRequest{Settings: &SectionSettingsRequest{CollapsedByDefault: boolPtr(false)}})
	r.NoError(err)
	r.False(updated.Settings.CollapsedByDefault)

	updated, err = svc.UpdateSection(ctx, org.Slug, page.UID, plain.UID,
		UpdateSectionRequest{Settings: &SectionSettingsRequest{CollapsedByDefault: boolPtr(true)}})
	r.NoError(err)
	r.True(updated.Settings.CollapsedByDefault)

	listed, err := svc.ListSections(ctx, org.Slug, page.UID)
	r.NoError(err)
	found := false
	for i := range listed {
		if listed[i].UID == plain.UID {
			found = true
			r.True(listed[i].Settings.CollapsedByDefault)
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
			CreateSectionRequest{Name: name, Slug: name, Settings: &SectionSettingsRequest{CollapsedByDefault: boolPtr(true)}})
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
	r.True(bySlug["down"].Settings.CollapsedByDefault)

	// The page-level rollup is unchanged by the per-section split.
	r.Equal("down", view.OverallStatus)
	r.Equal(StatusCountsResponse{Operational: 3, Down: 1, Maintenance: 1}, *view.StatusCounts)
	_ = empty
}

// --- Section columns (spec 2026-12-03-04, issue #1220) ---

func TestSections_Columns_CreateUpdateRead(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc, org := setupStatusPagesTest(t)
	page, _ := seedPageWithSection(ctx, t, svc, org.Slug, "")

	plain, err := svc.CreateSection(ctx, org.Slug, page.UID, CreateSectionRequest{Name: "Plain", Slug: "plain"})
	r.NoError(err)
	r.Equal(1, plain.Settings.Columns, "absent on create means one column")

	wide, err := svc.CreateSection(ctx, org.Slug, page.UID, CreateSectionRequest{
		Name: "Wide", Slug: "wide", Settings: &SectionSettingsRequest{Columns: intPtr(3)},
	})
	r.NoError(err)
	r.Equal(3, wide.Settings.Columns)

	updated, err := svc.UpdateSection(ctx, org.Slug, page.UID, plain.UID,
		UpdateSectionRequest{Settings: &SectionSettingsRequest{Columns: intPtr(2)}})
	r.NoError(err)
	r.Equal(2, updated.Settings.Columns)

	// Absent settings, and settings without columns, leave the value alone.
	newName := "Wide 2"
	updated, err = svc.UpdateSection(ctx, org.Slug, page.UID, wide.UID, UpdateSectionRequest{Name: &newName})
	r.NoError(err)
	r.Equal(3, updated.Settings.Columns)

	updated, err = svc.UpdateSection(ctx, org.Slug, page.UID, wide.UID,
		UpdateSectionRequest{Settings: &SectionSettingsRequest{}})
	r.NoError(err)
	r.Equal(3, updated.Settings.Columns)

	// Out of range is a validation error, on both writes, and nothing is stored.
	for _, bad := range []int{0, 4, -1} {
		_, err = svc.UpdateSection(ctx, org.Slug, page.UID, wide.UID,
			UpdateSectionRequest{Settings: &SectionSettingsRequest{Columns: intPtr(bad)}})
		r.ErrorIs(err, models.ErrSectionColumnsOutOfRange, "update %d", bad)

		_, err = svc.CreateSection(ctx, org.Slug, page.UID, CreateSectionRequest{
			Name: "Bad", Slug: "bad", Settings: &SectionSettingsRequest{Columns: intPtr(bad)},
		})
		r.ErrorIs(err, models.ErrSectionColumnsOutOfRange, "create %d", bad)
	}

	got, err := svc.GetSection(ctx, org.Slug, page.UID, wide.UID)
	r.NoError(err)
	r.Equal(3, got.Settings.Columns)

	// The public payload carries it too.
	view, err := svc.ViewStatusPage(ctx, org.Slug, page.Slug, AllViewOptions())
	r.NoError(err)

	cols := map[string]int{}
	for i := range view.Sections {
		cols[view.Sections[i].Slug] = view.Sections[i].Settings.Columns
	}
	r.Equal(2, cols["plain"])
	r.Equal(3, cols["wide"])
}

func TestSectionColumns_ErrorsAnswerValidationError(t *testing.T) {
	t.Parallel()

	handler := &Handler{}
	handlers := map[string]func(http.ResponseWriter, *http.Request, error) error{
		"create": handler.handleCreateSectionError,
		"update": handler.handleUpdateSectionError,
	}

	for name, handle := range handlers {
		rec := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", nil)

		require.NoError(t, handle(rec, req, models.ErrSectionColumnsOutOfRange), name)
		require.Equal(t, http.StatusUnprocessableEntity, rec.Code, name)
		require.Contains(t, rec.Body.String(), "VALIDATION_ERROR", name)
		require.Contains(t, rec.Body.String(), "settings.columns", name)
	}
}

// --- Collapsed state in the section settings (spec 2026-12-03-05) ---

func TestSections_SettingsCollapsedByDefault(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc, org := setupStatusPagesTest(t)
	page, _ := seedPageWithSection(ctx, t, svc, org.Slug, "")

	plain, err := svc.CreateSection(ctx, org.Slug, page.UID, CreateSectionRequest{Name: "Plain", Slug: "plain"})
	r.NoError(err)
	r.False(plain.Settings.CollapsedByDefault, "absent on create means false")

	folded, err := svc.CreateSection(ctx, org.Slug, page.UID, CreateSectionRequest{
		Name: "Folded", Slug: "folded", Settings: &SectionSettingsRequest{CollapsedByDefault: boolPtr(true)},
	})
	r.NoError(err)
	r.True(folded.Settings.CollapsedByDefault)

	// Absent on update, and a settings object without the key, leave it alone.
	newName := "Folded 2"
	updated, err := svc.UpdateSection(ctx, org.Slug, page.UID, folded.UID, UpdateSectionRequest{Name: &newName})
	r.NoError(err)
	r.True(updated.Settings.CollapsedByDefault)

	updated, err = svc.UpdateSection(ctx, org.Slug, page.UID, folded.UID,
		UpdateSectionRequest{Settings: &SectionSettingsRequest{Columns: intPtr(2)}})
	r.NoError(err)
	r.True(updated.Settings.CollapsedByDefault)
	r.Equal(2, updated.Settings.Columns)

	updated, err = svc.UpdateSection(ctx, org.Slug, page.UID, folded.UID,
		UpdateSectionRequest{Settings: &SectionSettingsRequest{CollapsedByDefault: boolPtr(false)}})
	r.NoError(err)
	r.False(updated.Settings.CollapsedByDefault)
	r.Equal(2, updated.Settings.Columns, "the other key is untouched")

	// Dual write: the legacy column follows, for a previous-release pod.
	updated, err = svc.UpdateSection(ctx, org.Slug, page.UID, plain.UID,
		UpdateSectionRequest{Settings: &SectionSettingsRequest{CollapsedByDefault: boolPtr(true)}})
	r.NoError(err)
	r.True(updated.Settings.CollapsedByDefault)

	stored, err := svc.db.GetStatusPageSection(ctx, page.UID, plain.UID)
	r.NoError(err)
	r.True(stored.CollapsedByDefault, "legacy column written")
	r.NotNil(stored.Settings.CollapsedByDefault)
	r.True(*stored.Settings.CollapsedByDefault, "settings key written")
}

func TestSections_CollapsedLegacyColumnFallback(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc, org := setupStatusPagesTest(t)
	page, _ := seedPageWithSection(ctx, t, svc, org.Slug, "")

	// A row written by a previous-release pod: only the column, settings {}.
	legacy := models.NewStatusPageSection(page.UID, "Legacy", "legacy", 5)
	legacy.CollapsedByDefault = true
	r.NoError(svc.db.CreateStatusPageSection(ctx, legacy))

	got, err := svc.GetSection(ctx, org.Slug, page.UID, legacy.UID)
	r.NoError(err)
	r.True(got.Settings.CollapsedByDefault)
}
