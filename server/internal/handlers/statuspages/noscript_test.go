package statuspages

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/analytics"
)

func (r *eventRecorder) count(name string) int {
	n := 0

	for _, got := range r.names() {
		if got == name {
			n++
		}
	}

	return n
}

// TestRecordNoScriptView counts a view of a readable page and nothing for a
// gated or unknown one (issue #1296).
func TestRecordNoScriptView(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	ctx, svc, org := setupStatusPagesTest(t)

	_, err := svc.CreateStatusPage(ctx, org.Slug, &CreateStatusPageRequest{Name: "Public", Slug: "public-page"})
	r.NoError(err)

	_, err = svc.CreateStatusPage(ctx, org.Slug, &CreateStatusPageRequest{
		Name: "Private", Slug: "private-page", Visibility: strPtr("private"),
	})
	r.NoError(err)

	rec := attachRecorder(t, svc)

	r.NoError(svc.RecordNoScriptView(ctx, org.Slug, "public-page"))
	r.Error(svc.RecordNoScriptView(ctx, org.Slug, "private-page"))
	r.Error(svc.RecordNoScriptView(ctx, org.Slug, "missing"))

	r.Equal(1, rec.count(analytics.EventStatusPageViewedWithoutJS))
	r.Equal(org.UID, rec.events[len(rec.events)-1].OrgUID)
}

// TestNoScriptPixel answers the same GIF whatever the page, so the pixel
// tells a visitor nothing the page did not.
func TestNoScriptPixel(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	ctx, svc, _ := setupStatusPagesTest(t)
	handler := &Handler{svc: svc}

	req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/v1/status-pages/ghost/none/nojs.gif", nil)
	rec := httptest.NewRecorder()

	r.NoError(handler.NoScriptPixel(rec, req))
	r.Equal(http.StatusOK, rec.Code)
	r.Equal("image/gif", rec.Header().Get("Content-Type"))
	r.Equal(noScriptPixelCacheControl, rec.Header().Get("Cache-Control"))
	r.Equal(noScriptPixel, rec.Body.String())
}
