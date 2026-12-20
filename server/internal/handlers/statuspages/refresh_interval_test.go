package statuspages

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/statuspagelock"
)

func TestRefreshInterval_Validation(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc, org := setupStatusPagesTest(t)

	// Default on create.
	created, err := svc.CreateStatusPage(ctx, org.Slug, &CreateStatusPageRequest{Name: "A", Slug: "page-a"})
	r.NoError(err)
	r.Equal(models.DefaultRefreshIntervalSeconds, created.RefreshIntervalSeconds)

	for _, bad := range []int{10, 45, -1, 600} {
		_, err = svc.UpdateStatusPage(ctx, org.Slug, created.UID, &UpdateStatusPageRequest{RefreshIntervalSeconds: &bad})
		r.ErrorIs(err, ErrInvalidRefreshInterval, "%d", bad)

		_, err = svc.CreateStatusPage(ctx, org.Slug, &CreateStatusPageRequest{
			Name: "B", Slug: "page-b", RefreshIntervalSeconds: &bad,
		})
		r.ErrorIs(err, ErrInvalidRefreshInterval, "%d", bad)
	}

	// Round trip, including 0 (off) on create and on update.
	for _, good := range models.StatusPageRefreshIntervals {
		got, updErr := svc.UpdateStatusPage(ctx, org.Slug, created.UID,
			&UpdateStatusPageRequest{RefreshIntervalSeconds: &good})
		r.NoError(updErr)
		r.Equal(good, got.RefreshIntervalSeconds)

		read, readErr := svc.GetStatusPage(ctx, org.Slug, created.UID, GetStatusPageOptions{})
		r.NoError(readErr)
		r.Equal(good, read.RefreshIntervalSeconds)
	}

	off := 0
	off1, err := svc.CreateStatusPage(ctx, org.Slug, &CreateStatusPageRequest{
		Name: "Off", Slug: "page-off", RefreshIntervalSeconds: &off,
	})
	r.NoError(err)
	r.Zero(off1.RefreshIntervalSeconds)
}

func TestRefreshInterval_HTTPValidationError(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc, org := setupStatusPagesTest(t)
	h := NewHandler(svc, &config.Config{})

	bad := 10
	_, createErr := svc.CreateStatusPage(ctx, org.Slug, &CreateStatusPageRequest{
		Name: "B", Slug: "page-b", RefreshIntervalSeconds: &bad,
	})
	r.Error(createErr)

	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/", nil)
	rec := httptest.NewRecorder()
	r.NoError(h.handleCreatePageError(rec, req, createErr))

	updErr := ErrInvalidRefreshInterval
	rec2 := httptest.NewRecorder()
	r.NoError(h.handleUpdatePageError(rec2, req, updErr))
	r.Equal(http.StatusUnprocessableEntity, rec2.Code)
	r.Contains(rec2.Body.String(), "refreshIntervalSeconds")

	r.Equal(http.StatusUnprocessableEntity, rec.Code)
	r.Contains(rec.Body.String(), "refreshIntervalSeconds")
}

// The public reads' max-age follows the page's interval.
func TestRefreshInterval_CacheControl(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name       string
		interval   int
		visibility string
		want       string
	}{
		{"15s page", 15, models.StatusPageVisibilityPublic, "public, max-age=15, stale-while-revalidate=7"},
		{"30s page", 30, models.StatusPageVisibilityPublic, "public, max-age=30, stale-while-revalidate=15"},
		{"5 min page is clamped", 300, models.StatusPageVisibilityPublic, "public, max-age=60, stale-while-revalidate=30"},
		{"off page", 0, models.StatusPageVisibilityPublic, "public, max-age=60, stale-while-revalidate=30"},
		{"gated page is unchanged", 15, models.StatusPageVisibilityPassword, "private, no-store"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			ctx, dbService, svc, org := passwordSetup(t)
			page := seedPageAtPublicSlug(ctx, t, dbService, svc, org.UID, testCase.visibility)

			interval := testCase.interval
			_, err := svc.UpdateStatusPage(ctx, "acme", page.UID, &UpdateStatusPageRequest{RefreshIntervalSeconds: &interval})
			r.NoError(err)

			h := NewHandler(svc, &config.Config{})

			for _, endpoint := range publicEndpoints() {
				req, rec := endpoint.request("acme", testPublicSlug)
				req = statuspagelock.WithRequestGrant(req)
				r.NoError(endpoint.call(h, rec, req), endpoint.name)

				want := testCase.want
				if endpoint.name == "badge" && testCase.visibility == models.StatusPageVisibilityPublic {
					want = "public, max-age=60, stale-while-revalidate=30" // the badge keeps 60 s
				}

				r.Equal(want, rec.Header().Get("Cache-Control"), endpoint.name)
			}
		})
	}
}

func TestRefreshInterval_MaintenanceDaysErrorAndDefaultView(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, dbService, svc, org := passwordSetup(t)
	h := NewHandler(svc, &config.Config{})

	// A rejected maintenance horizon is rendered as a 422 on its own field.
	req := httptest.NewRequestWithContext(ctx, http.MethodPatch, "/", nil)
	rec := httptest.NewRecorder()
	r.NoError(h.handleUpdatePageError(rec, req, ErrInvalidMaintenanceDays))
	r.Equal(http.StatusUnprocessableEntity, rec.Code)
	r.Contains(rec.Body.String(), "maintenanceUpcomingDays")

	// The default page's public read follows its refresh interval too.
	page := seedPageAtPublicSlug(ctx, t, dbService, svc, org.UID, models.StatusPageVisibilityPublic)
	interval := 15
	_, err := svc.UpdateStatusPage(ctx, "acme", page.UID, &UpdateStatusPageRequest{RefreshIntervalSeconds: &interval})
	r.NoError(err)

	isDefault := true
	_, err = svc.UpdateStatusPage(ctx, "acme", page.UID, &UpdateStatusPageRequest{IsDefault: &isDefault})
	r.NoError(err)

	getReq := httptest.NewRequestWithContext(ctx, http.MethodGet, "/public/acme/default", nil)
	getRec := httptest.NewRecorder()
	newCoverRouter(h).ServeHTTP(getRec, getReq)
	r.Equal(http.StatusOK, getRec.Code, getRec.Body.String())
	r.Equal("public, max-age=15, stale-while-revalidate=7", getRec.Header().Get("Cache-Control"))
}
