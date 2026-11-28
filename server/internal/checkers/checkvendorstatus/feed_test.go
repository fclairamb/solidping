package checkvendorstatus

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkers/checkhttp"
	"github.com/fclairamb/solidping/server/internal/checkers/checkvendorstatus/config"
)

const feedRoute = "/feed.xml"

type feedKind struct {
	name, fixture, layout string
}

func feedKinds() []feedKind {
	return []feedKind{
		{"rss", "feed-rss-acme.xml", time.RFC1123Z},
		{"atom", "feed-atom-acme.xml", time.RFC3339},
	}
}

// feedBody renders a fixture with an entry dated age ago.
func feedBody(t *testing.T, kind feedKind, age time.Duration, replace ...string) string {
	t.Helper()

	body := strings.ReplaceAll(readFixture(t, kind.fixture), "@DATE@", time.Now().Add(-age).Format(kind.layout))

	return strings.NewReplacer(replace...).Replace(body)
}

func feedConfig(server string) *VendorStatusConfig {
	return &VendorStatusConfig{URL: server + feedRoute, Format: config.FormatFeed}
}

func feedServer(t *testing.T, r route) string {
	t.Helper()

	server, _ := serveRoutes(t, map[string]route{feedRoute: r})

	return server.URL
}

func TestFeedOpenEntryIsAWarning(t *testing.T) {
	t.Parallel()

	for _, kind := range feedKinds() {
		url := feedServer(t, route{http.StatusOK, "application/xml", feedBody(t, kind, time.Hour)})
		result := run(t, feedConfig(url))
		require.Equal(t, checkerdef.StatusWarning, result.Status, kind.name)
		require.Contains(t, outputError(result), "Acme API errors", kind.name)
		require.Contains(t, outputError(result), "https://status.acme.test/incidents/42", kind.name)
		require.Contains(t, outputError(result), "Acme Status", kind.name)
	}
}

func TestFeedUpCases(t *testing.T) {
	t.Parallel()

	for _, kind := range feedKinds() {
		for name, body := range map[string]string{
			"old entry":      feedBody(t, kind, 48*time.Hour),
			"resolved title": feedBody(t, kind, time.Hour, "Acme API errors", "Resolved: Acme API errors"),
			"restored text":  feedBody(t, kind, time.Hour, "elevated error rates", "service was RESTORED"),
		} {
			url := feedServer(t, route{http.StatusOK, "application/xml", body})
			require.Equal(t, checkerdef.StatusUp, run(t, feedConfig(url)).Status, kind.name+" "+name)
		}
	}

	empty := `<?xml version="1.0"?><rss version="2.0"><channel><title>Acme</title></channel></rss>`
	require.Equal(t, checkerdef.StatusUp,
		run(t, feedConfig(feedServer(t, route{http.StatusOK, "text/xml", empty}))).Status)

	emptyAtom := `<feed xmlns="http://www.w3.org/2005/Atom"><title>Acme</title></feed>`
	require.Equal(t, checkerdef.StatusUp,
		run(t, feedConfig(feedServer(t, route{http.StatusOK, "text/xml", emptyAtom}))).Status)
}

func TestFeedAzureDateAndCharset(t *testing.T) {
	t.Parallel()

	date := time.Now().UTC().Add(-time.Hour).Format("Mon, 02 Jan 2006 15:04:05") + " Z"
	body := `<?xml version="1.0" encoding="iso-8859-1"?><rss version="2.0"><channel><title>Azure</title>` +
		`<item><title>Acme outage</title><pubDate>` + date + `</pubDate></item></channel></rss>`

	require.Equal(t, checkerdef.StatusWarning,
		run(t, feedConfig(feedServer(t, route{http.StatusOK, "text/xml", body}))).Status)
}

func TestFeedEntryCap(t *testing.T) {
	t.Parallel()

	var items strings.Builder

	// Old entries first: the open one sits past the cap, so it is never read.
	date := time.Now().Add(-72 * time.Hour).Format(time.RFC1123Z)
	for range maxFeedEntries {
		items.WriteString("<item><title>old</title><pubDate>" + date + "</pubDate></item>")
	}

	items.WriteString("<item><title>late</title><pubDate>" + time.Now().Format(time.RFC1123Z) + "</pubDate></item>")

	parsed, err := parseFeed([]byte(`<rss version="2.0"><channel><title>x</title>` + items.String() + `</channel></rss>`))
	require.NoError(t, err)
	require.Empty(t, parsed.Problems)
}

func TestFeedBadDocumentsAreErrors(t *testing.T) {
	t.Parallel()

	for name, r := range map[string]route{
		"html page": {http.StatusOK, "text/html", "<!DOCTYPE html><html><body>Status</body></html>"},
		"plain":     {http.StatusOK, "text/plain", "boom"},
		"json":      {http.StatusOK, jsonType, `{"a": 1}`},
		"truncated": {http.StatusOK, "text/xml", `<rss version="2.0"><channel><item><title>x`},
		"http 500":  {http.StatusInternalServerError, "text/plain", "boom"},
	} {
		result := run(t, feedConfig(feedServer(t, r)))
		require.Equal(t, checkerdef.StatusError, result.Status, name)
	}
}

func TestFeedWithComponentsIsAnError(t *testing.T) {
	t.Parallel()

	url := feedServer(t, route{http.StatusOK, "application/xml", feedBody(t, feedKinds()[0], time.Hour)})

	cfg := feedConfig(url)
	cfg.Components = []string{"x"}
	require.Error(t, cfg.Validate())

	// Detected, not set: running it with components is an error, not a verdict.
	result := run(t, &VendorStatusConfig{URL: url + feedRoute, Components: []string{"x"}})
	require.Equal(t, checkerdef.StatusError, result.Status)
	require.Contains(t, outputError(result), "no components")
}

func TestFeedDetectedLastAndOnlyOnFeeds(t *testing.T) {
	t.Parallel()

	// A feed answered at the page URL is detected, and the format is stored.
	feed := feedBody(t, feedKinds()[0], time.Hour)
	server, _ := serveRoutes(t, map[string]route{feedRoute: {http.StatusOK, "application/xml", feed}})

	result := run(t, &VendorStatusConfig{URL: server.URL + feedRoute})
	require.Equal(t, checkerdef.StatusWarning, result.Status)
	require.Equal(t, config.FormatFeed, result.ConfigPatch["format"])
	require.Equal(t, server.URL+feedRoute, result.ConfigPatch["url"])

	// A Statuspage page that also links a feed is still a Statuspage one.
	routes := map[string]route{
		summaryPath: {http.StatusOK, jsonType, summaryFixture(t, nil)},
		"/":         {http.StatusOK, "text/html", `<link rel="alternate" type="application/rss+xml" href="/feed.xml">`},
		feedRoute:   {http.StatusOK, "application/xml", feed},
	}
	server, _ = serveRoutes(t, routes)

	result = run(t, &VendorStatusConfig{URL: server.URL})
	require.Equal(t, config.FormatStatuspage, result.ConfigPatch["format"])

	// A page that is neither stays unsupported.
	server, _ = serveRoutes(t, map[string]route{"/": {http.StatusOK, "text/html", "<html></html>"}})
	result = run(t, &VendorStatusConfig{URL: server.URL})
	require.Equal(t, checkerdef.StatusError, result.Status)
	require.Contains(t, outputError(result), "RSS/Atom feed")
}

func TestFeedListing(t *testing.T) {
	t.Parallel()

	feed := feedBody(t, feedKinds()[1], time.Hour)
	server, _ := serveRoutes(t, map[string]route{feedRoute: {http.StatusOK, "application/xml", feed}})

	outcome, err := fetchFeed(t.Context(), &checkhttp.HTTPChecker{}, server.URL+feedRoute)
	require.NoError(t, err)
	require.NotNil(t, outcome.summary)
	require.Empty(t, outcome.summary.Components)

	require.True(t, config.KeepsPath("https://azure.status.microsoft/en-us/status/feed/", ""))
	require.False(t, config.KeepsPath("https://www.githubstatus.com", ""))
}
