package statuspages

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
)

// --- Section columns (spec 2026-12-03-04, issue #1220) ---

func columnsPtr(n int) *SectionSettingsRequest { return &SectionSettingsRequest{Columns: &n} }

func TestSections_Columns_CreateUpdateRead(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc, org := setupStatusPagesTest(t)
	page, _ := seedPageWithSection(ctx, t, svc, org.Slug, "")

	plain, err := svc.CreateSection(ctx, org.Slug, page.UID, CreateSectionRequest{Name: "Plain", Slug: "plain"})
	r.NoError(err)
	r.Equal(1, plain.Settings.Columns, "absent settings means one column")

	wide, err := svc.CreateSection(ctx, org.Slug, page.UID,
		CreateSectionRequest{Name: "Wide", Slug: "wide", Settings: columnsPtr(3)})
	r.NoError(err)
	r.Equal(3, wide.Settings.Columns)

	updated, err := svc.UpdateSection(ctx, org.Slug, page.UID, plain.UID, UpdateSectionRequest{Settings: columnsPtr(2)})
	r.NoError(err)
	r.Equal(2, updated.Settings.Columns)

	name := "Wide 2"
	updated, err = svc.UpdateSection(ctx, org.Slug, page.UID, wide.UID, UpdateSectionRequest{Name: &name})
	r.NoError(err)
	r.Equal(3, updated.Settings.Columns, "update without settings leaves columns alone")

	updated, err = svc.UpdateSection(ctx, org.Slug, page.UID, wide.UID,
		UpdateSectionRequest{Settings: &SectionSettingsRequest{}})
	r.NoError(err)
	r.Equal(3, updated.Settings.Columns, "update with settings but no columns leaves it alone")

	got, err := svc.GetSection(ctx, org.Slug, page.UID, wide.UID)
	r.NoError(err)
	r.Equal(3, got.Settings.Columns)

	view, err := svc.ViewStatusPage(ctx, org.Slug, page.Slug, AllViewOptions())
	r.NoError(err)

	byUID := map[string]int{}
	for i := range view.Sections {
		byUID[view.Sections[i].UID] = view.Sections[i].Settings.Columns
	}
	r.Equal(3, byUID[wide.UID], "the public payload carries settings.columns")
	r.Equal(2, byUID[plain.UID])
}

func TestSections_Columns_Invalid(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc, org := setupStatusPagesTest(t)
	page, section := seedPageWithSection(ctx, t, svc, org.Slug, "")
	handler := NewHandler(svc, &config.Config{})

	for _, n := range []int{0, 4, -1} {
		_, err := svc.CreateSection(ctx, org.Slug, page.UID,
			CreateSectionRequest{Name: "Bad", Slug: "bad", Settings: columnsPtr(n)})
		r.ErrorIs(err, ErrInvalidSectionColumns)

		_, err = svc.UpdateSection(ctx, org.Slug, page.UID, section.UID, UpdateSectionRequest{Settings: columnsPtr(n)})
		r.ErrorIs(err, ErrInvalidSectionColumns)
	}

	base := "/api/v1/orgs/" + org.Slug + "/status-pages/" + page.UID + "/sections"
	request := func(method, url, body, sectionUID string) (*http.Request, *httptest.ResponseRecorder) {
		req := httptest.NewRequestWithContext(context.Background(), method, url, strings.NewReader(body))
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("org", org.Slug)
		rctx.URLParams.Add("statusPageUid", page.UID)
		rctx.URLParams.Add("sectionUid", sectionUID)

		return req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx)), httptest.NewRecorder()
	}

	req, rec := request(http.MethodPost, base, `{"name":"Bad","slug":"bad","settings":{"columns":4}}`, "")
	r.NoError(handler.CreateSection(rec, req))
	r.Equal(http.StatusUnprocessableEntity, rec.Code)
	r.Contains(rec.Body.String(), "VALIDATION_ERROR")

	req, rec = request(http.MethodPatch, base+"/"+section.UID, `{"settings":{"columns":0}}`, section.UID)
	r.NoError(handler.UpdateSection(rec, req))
	r.Equal(http.StatusUnprocessableEntity, rec.Code)
	r.Contains(rec.Body.String(), "VALIDATION_ERROR")

	req, rec = request(http.MethodPatch, base+"/"+section.UID, `{"settings":{"columns":2}}`, section.UID)
	r.NoError(handler.UpdateSection(rec, req))
	r.Equal(http.StatusOK, rec.Code)
	r.Contains(rec.Body.String(), `"columns":2`)
}
