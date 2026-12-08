package statuspages

import (
	"context"
	"net/http"

	"github.com/fclairamb/solidping/server/internal/analytics"
	"github.com/fclairamb/solidping/server/internal/httpx"
)

// noScriptPixel is a 1x1 transparent GIF. The no-JS snapshot of a status page
// (issue #1296) loads it from inside its <noscript> block, so it is fetched
// only by a browser that renders the page with JavaScript off.
const noScriptPixel = "GIF89a\x01\x00\x01\x00\x80\x00\x00\x00\x00\x00\xff\xff\xff" +
	"!\xf9\x04\x01\x00\x00\x00\x00,\x00\x00\x00\x00\x01\x00\x01\x00\x00\x02\x02D\x01\x00;"

// noScriptPixelCacheControl lets the browser keep the pixel for an hour, so
// the snapshot's once-a-minute refresh does not count one visitor sixty
// times. Private: a shared cache would swallow the hits of every visitor.
const noScriptPixelCacheControl = "private, max-age=3600"

// RecordNoScriptView captures the status_page_viewed_without_js event for a
// page that passes the public access gate. Usage data decides whether the
// no-JS snapshot stays, so the event is the whole point of the pixel.
func (s *Service) RecordNoScriptView(ctx context.Context, orgSlug, slug string) error {
	org, _, err := s.resolveAndGate(ctx, orgSlug, slug)
	if err != nil {
		return err
	}

	s.analyticsClient().Capture(ctx, analytics.Event{
		Name:   analytics.EventStatusPageViewedWithoutJS,
		OrgUID: org.UID,
	})

	return nil
}

// NoScriptPixel answers the tracking pixel of the no-JS snapshot. It always
// returns the image, even for an unknown or gated page, so it never tells a
// visitor more than the page itself did; only a readable page is counted.
func (h *Handler) NoScriptPixel(writer http.ResponseWriter, req *http.Request) error {
	_ = h.svc.RecordNoScriptView(req.Context(), httpx.Param(req, "org"), httpx.Param(req, "slug"))

	writer.Header().Set("Content-Type", "image/gif")
	writer.Header().Set("Cache-Control", noScriptPixelCacheControl)
	writer.WriteHeader(http.StatusOK)
	_, _ = writer.Write([]byte(noScriptPixel))

	return nil
}
