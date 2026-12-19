package badges

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// seedBadgePublicPage creates an enabled public status page with one section
// listing the given checks directly, so the checks qualify for public badges.
func seedBadgePublicPage(
	ctx context.Context, t *testing.T, dbSvc db.Service, orgUID, slug string, checkUIDs ...string,
) *models.StatusPage {
	t.Helper()

	r := require.New(t)

	page := models.NewStatusPage(orgUID, "Public", slug)
	r.NoError(dbSvc.CreateStatusPage(ctx, page))

	section := models.NewStatusPageSection(page.UID, "Services", "services", 0)
	r.NoError(dbSvc.CreateStatusPageSection(ctx, section))

	for i, checkUID := range checkUIDs {
		resource := models.NewStatusPageResource(section.UID, checkUID, i+1)
		r.NoError(dbSvc.CreateStatusPageResource(ctx, resource))
	}

	return page
}

// seedBadgePageWithCheck creates a page with one direct check resource and
// optional page settings tweaks.
func seedBadgePageWithCheck(
	ctx context.Context, t *testing.T, dbSvc db.Service, orgUID, slug string, checkUID string,
	publicName string, mutate func(*models.StatusPage),
) (*models.StatusPage, *models.StatusPageResource) {
	t.Helper()

	r := require.New(t)

	page := models.NewStatusPage(orgUID, "Page "+slug, slug)
	if mutate != nil {
		mutate(page)
	}
	r.NoError(dbSvc.CreateStatusPage(ctx, page))

	section := models.NewStatusPageSection(page.UID, "Services", "services", 0)
	r.NoError(dbSvc.CreateStatusPageSection(ctx, section))

	resource := models.NewStatusPageResource(section.UID, checkUID, 1)
	if publicName != "" {
		resource.PublicName = &publicName
	}
	r.NoError(dbSvc.CreateStatusPageResource(ctx, resource))

	return page, resource
}

// TestGenerateBadgeRequiresPublicStatusPageListing pins issue 1639: the public
// per-check badge answers 200 only for a check directly listed on an enabled
// public status page; unlisted, private-page, password-page, disabled-page and
// group/aggregate-only checks are all indistinguishable from an unknown check.
func TestGenerateBadgeRequiresPublicStatusPageListing(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc, org, listed := setupBadgeResultsTest(t)

	// Positive control: the fixture check is directly listed on a public page.
	_, err := svc.GenerateBadge(ctx, org.Slug, listed.UID, "status", BadgeOptions{})
	r.NoError(err)

	var seq atomic.Int32

	newCheck := func(t *testing.T) *models.Check {
		t.Helper()
		rr := require.New(t)
		check := models.NewCheck(org.UID, fmt.Sprintf("check-%d", seq.Add(1)), "http")
		rr.NoError(svc.dbSvc.CreateCheck(ctx, check))
		return check
	}

	t.Run("unlisted check 404", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)
		check := newCheck(t)
		_, err := svc.GenerateBadge(ctx, org.Slug, check.UID, "status", BadgeOptions{})
		r.ErrorIs(err, ErrCheckNotFound)
	})

	t.Run("private page check 404", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)
		check := newCheck(t)
		seedBadgePageWithCheck(ctx, t, svc.dbSvc, org.UID, "private-page", check.UID, "", func(p *models.StatusPage) {
			p.Visibility = models.StatusPageVisibilityPrivate
		})
		_, err := svc.GenerateBadge(ctx, org.Slug, check.UID, "status", BadgeOptions{})
		r.ErrorIs(err, ErrCheckNotFound)
	})

	t.Run("password page check 404", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)
		check := newCheck(t)
		seedBadgePageWithCheck(ctx, t, svc.dbSvc, org.UID, "password-page", check.UID, "", func(p *models.StatusPage) {
			p.Visibility = models.StatusPageVisibilityPassword
		})
		_, err := svc.GenerateBadge(ctx, org.Slug, check.UID, "status", BadgeOptions{})
		r.ErrorIs(err, ErrCheckNotFound)
	})

	t.Run("disabled public page check 404", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)
		check := newCheck(t)
		seedBadgePageWithCheck(ctx, t, svc.dbSvc, org.UID, "disabled-page", check.UID, "", func(p *models.StatusPage) {
			p.Enabled = false
		})
		_, err := svc.GenerateBadge(ctx, org.Slug, check.UID, "status", BadgeOptions{})
		r.ErrorIs(err, ErrCheckNotFound)
	})

	t.Run("group-only public check 404", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)
		check := newCheck(t)
		group := models.NewCheckGroup(org.UID, "Group", "badge-group")
		r.NoError(svc.dbSvc.CreateCheckGroup(ctx, group))
		r.NoError(svc.dbSvc.UpdateCheck(ctx, check.UID, &models.CheckUpdate{CheckGroupUID: &group.UID}))

		page := models.NewStatusPage(org.UID, "Group Page", "group-page")
		r.NoError(svc.dbSvc.CreateStatusPage(ctx, page))
		section := models.NewStatusPageSection(page.UID, "Services", "services", 0)
		r.NoError(svc.dbSvc.CreateStatusPageSection(ctx, section))
		resource := models.NewStatusPageGroupResource(section.UID, group.UID, 1)
		r.NoError(svc.dbSvc.CreateStatusPageResource(ctx, resource))

		_, err := svc.GenerateBadge(ctx, org.Slug, check.UID, "status", BadgeOptions{})
		r.ErrorIs(err, ErrCheckNotFound)
	})

	t.Run("aggregate-only public check 404", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)
		check := newCheck(t)

		page := models.NewStatusPage(org.UID, "Agg Page", "agg-page")
		r.NoError(svc.dbSvc.CreateStatusPage(ctx, page))
		section := models.NewStatusPageSection(page.UID, "Services", "services", 0)
		r.NoError(svc.dbSvc.CreateStatusPageSection(ctx, section))
		name := "Aggregate"
		resource := models.NewStatusPageAggregateResource(section.UID,
			&models.ResourceSelector{CheckUIDs: []string{check.UID}}, 1)
		resource.PublicName = &name
		r.NoError(svc.dbSvc.CreateStatusPageResource(ctx, resource))
		r.NoError(svc.dbSvc.UpdateStatusPageResourceMembers(ctx, resource.UID, []string{check.UID}, nil))

		_, err := svc.GenerateBadge(ctx, org.Slug, check.UID, "status", BadgeOptions{})
		r.ErrorIs(err, ErrCheckNotFound)
	})
}

// TestGenerateBadgeLabelUsesPublicName: the default label is the publicName of
// the public status-page component, so an aliased internal check name does not
// leak through the SVG; an explicit label still wins.
func TestGenerateBadgeLabelUsesPublicName(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc, org, _ := setupBadgeResultsTest(t)

	check := models.NewCheck(org.UID, "internal-check", "http")
	internalName := "Canary Secret Check"
	check.Name = &internalName
	r.NoError(svc.dbSvc.CreateCheck(ctx, check))

	seedBadgePageWithCheck(ctx, t, svc.dbSvc, org.UID, "alias-page", check.UID, "Public Canary", nil)

	svg, err := svc.GenerateBadge(ctx, org.Slug, check.UID, "status", BadgeOptions{})
	r.NoError(err)
	r.Contains(svg, "Public Canary")
	r.NotContains(svg, internalName)

	explicit, err := svc.GenerateBadge(ctx, org.Slug, check.UID, "status", BadgeOptions{Label: "My Label"})
	r.NoError(err)
	r.Contains(explicit, "My Label")
}

// TestGetBadge_CacheControlOnErrors: a success badge keeps the public 60s
// cache, while a 404 for an unlisted check is not cacheable so listing the
// check later takes effect immediately.
func TestGetBadge_CacheControlOnErrors(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc, org, listed := setupBadgeResultsTest(t)
	h := NewHandler(svc, &config.Config{})

	do := func(identifier string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(ctx, http.MethodGet,
			"/api/v1/orgs/"+org.Slug+"/checks/"+identifier+"/badges/status", nil)

		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("org", org.Slug)
		rctx.URLParams.Add("check", identifier)
		rctx.URLParams.Add("components", "status")
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

		rec := httptest.NewRecorder()
		r.NoError(h.GetBadge(rec, req))

		return rec
	}

	okRec := do(listed.UID)
	r.Equal(http.StatusOK, okRec.Code)
	r.Equal("public, max-age=60", okRec.Header().Get("Cache-Control"))

	unlisted := models.NewCheck(org.UID, "unlisted-handler", "http")
	r.NoError(svc.dbSvc.CreateCheck(ctx, unlisted))
	notFound := do(unlisted.UID)
	r.Equal(http.StatusNotFound, notFound.Code)
	r.Equal("no-store", notFound.Header().Get("Cache-Control"))
}
