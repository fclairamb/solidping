package statuspages

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

func TestBulkCreateResources_OrderSkipAndValidation(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc, org := setupStatusPagesTest(t)
	page, section := seedPageWithSection(ctx, t, svc, org.Slug, "")

	uids := make([]string, 0, 3)

	for _, slug := range []string{"alpha", "beta", "gamma"} {
		check := models.NewCheck(org.UID, slug, "http")
		r.NoError(svc.db.CreateCheck(ctx, check))

		uids = append(uids, check.UID)
	}

	// One check is already on the page.
	_, err := svc.CreateResource(ctx, org.Slug, page.UID, section.UID, CreateResourceRequest{CheckUID: uids[1]})
	r.NoError(err)

	res, err := svc.BulkCreateResources(ctx, org.Slug, page.UID, section.UID,
		BulkCreateResourcesRequest{CheckUIDs: []string{uids[2], uids[1], uids[0], uids[2]}})
	r.NoError(err)
	r.Len(res.Created, 2)
	r.Equal(uids[2], *res.Created[0].CheckUID)
	r.Equal(uids[0], *res.Created[1].CheckUID)
	r.Equal([]string{uids[1]}, res.Skipped)
	r.Less(res.Created[0].Position, res.Created[1].Position)

	listed, err := svc.db.ListStatusPageResources(ctx, section.UID)
	r.NoError(err)
	r.Len(listed, 3)

	// Another org's check is refused and nothing is added.
	other := models.NewOrganization("acme-other", "Acme Other")
	r.NoError(svc.db.CreateOrganization(ctx, other))

	foreign := models.NewCheck(other.UID, "foreign", "http")
	r.NoError(svc.db.CreateCheck(ctx, foreign))

	fresh := models.NewCheck(org.UID, "delta", "http")
	r.NoError(svc.db.CreateCheck(ctx, fresh))

	_, err = svc.BulkCreateResources(ctx, org.Slug, page.UID, section.UID,
		BulkCreateResourcesRequest{CheckUIDs: []string{fresh.UID, foreign.UID}})
	r.ErrorIs(err, ErrCheckNotFound)

	listed, err = svc.db.ListStatusPageResources(ctx, section.UID)
	r.NoError(err)
	r.Len(listed, 3)

	// Empty list.
	_, err = svc.BulkCreateResources(ctx, org.Slug, page.UID, section.UID, BulkCreateResourcesRequest{})
	r.ErrorIs(err, ErrBulkResourcesInvalid)
}

func TestBulkCreateResources_Cap(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc, org := setupStatusPagesTest(t)
	page, section := seedPageWithSection(ctx, t, svc, org.Slug, "")

	tooMany := make([]string, MaxBulkResources+1)
	for i := range tooMany {
		tooMany[i] = "check-" + strconv.Itoa(i)
	}

	_, err := svc.BulkCreateResources(ctx, org.Slug, page.UID, section.UID,
		BulkCreateResourcesRequest{CheckUIDs: tooMany})
	r.ErrorIs(err, ErrBulkResourcesTooMany)
}

func TestBulkCreateResources_ReplacesSelectorManagedRows(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc, org := setupStatusPagesTest(t)

	page, section := seedSelectorPage(ctx, t, svc, org, models.SectionSelector{All: true})

	check := seedLabeledCheck(ctx, t, svc, org.UID, "Checkout", nil)
	r.NoError(svc.ReconcilePage(ctx, org.UID, page.UID))

	managed, err := svc.db.ListStatusPageResources(ctx, section.UID)
	r.NoError(err)
	r.Len(managed, 1)
	r.True(managed[0].ManagedBySelector)

	res, err := svc.BulkCreateResources(ctx, org.Slug, page.UID, section.UID,
		BulkCreateResourcesRequest{CheckUIDs: []string{check.UID}})
	r.NoError(err)
	r.Len(res.Created, 1)
	r.Empty(res.Skipped)

	rows, err := svc.db.ListStatusPageResources(ctx, section.UID)
	r.NoError(err)
	r.Len(rows, 1)
	r.False(rows[0].ManagedBySelector)
	r.NotEqual(managed[0].UID, rows[0].UID)
}

func TestBulkCreateResources_NotFound(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc, org := setupStatusPagesTest(t)
	page, section := seedPageWithSection(ctx, t, svc, org.Slug, "")

	req := BulkCreateResourcesRequest{CheckUIDs: []string{"whatever"}}

	_, err := svc.BulkCreateResources(ctx, "no-such-org", page.UID, section.UID, req)
	r.ErrorIs(err, ErrOrganizationNotFound)

	_, err = svc.BulkCreateResources(ctx, org.Slug, "no-such-page", section.UID, req)
	r.ErrorIs(err, ErrStatusPageNotFound)

	_, err = svc.BulkCreateResources(ctx, org.Slug, page.UID, "no-such-section", req)
	r.Error(err)

	_, err = svc.BulkCreateResources(ctx, org.Slug, page.UID, section.UID, req)
	r.ErrorIs(err, ErrCheckNotFound)
}

func bulkRequest(orgSlug, pageUID, sectionUID, body string) (*http.Request, *httptest.ResponseRecorder) {
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost,
		"/api/v1/orgs/"+orgSlug+"/status-pages/"+pageUID+"/sections/"+sectionUID+"/resources/bulk",
		strings.NewReader(body))

	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("org", orgSlug)
	rctx.URLParams.Add("statusPageUid", pageUID)
	rctx.URLParams.Add("sectionUid", sectionUID)

	return req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx)), httptest.NewRecorder()
}

func TestBulkCreateResources_Handler(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc, org := setupStatusPagesTest(t)
	page, section := seedPageWithSection(ctx, t, svc, org.Slug, "")
	handler := NewHandler(svc, &config.Config{})

	check := models.NewCheck(org.UID, "bulk-api", "http")
	r.NoError(svc.db.CreateCheck(ctx, check))

	tests := []struct {
		name   string
		body   string
		status int
	}{
		{"invalid json", "{", http.StatusUnprocessableEntity},
		{"empty list", `{"checkUids":[]}`, http.StatusUnprocessableEntity},
		{"too many", `{"checkUids":["` + strings.Repeat(`a","`, MaxBulkResources) + `a"]}`, http.StatusUnprocessableEntity},
		{"ok", `{"checkUids":["` + check.UID + `"]}`, http.StatusCreated},
		{"unknown check", `{"checkUids":["nope"]}`, http.StatusNotFound},
	}

	for _, tc := range tests {
		req, rec := bulkRequest(org.Slug, page.UID, section.UID, tc.body)
		r.NoError(handler.BulkCreateResources(rec, req), tc.name)
		r.Equal(tc.status, rec.Code, tc.name)
	}
}
