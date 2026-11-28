package checkvendorstatus

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkers/checkvendorstatus/config"
)

const (
	gatusTestPath      = "/api/v1/endpoints/statuses"
	cachetTestPath     = "/api/v1/components"
	cachetIncidentPath = "/api/v1/incidents"
	kumaPagePath       = "/api/status-page/acme"
	kumaBeatPath       = "/api/status-page/heartbeat/acme"
	jsonType           = "application/json"
)

func kumaRoutes(t *testing.T, status string) map[string]route {
	t.Helper()

	beats := strings.Replace(readFixture(t, "uptimekuma-heartbeat-acme.json"),
		`"12": [{"status": 1,`, `"12": [{"status": `+status+`,`, 1)

	return map[string]route{
		kumaPagePath: {http.StatusOK, jsonType, readFixture(t, "uptimekuma-page-acme.json")},
		kumaBeatPath: {http.StatusOK, jsonType, beats},
	}
}

func TestGatusStatuses(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		results string
		want    checkerdef.Status
	}{
		{`[{"success": true}]`, checkerdef.StatusUp},
		{`[{"success": false}, {"success": true}]`, checkerdef.StatusUp},
		{`[{"success": true}, {"success": false}]`, checkerdef.StatusDown},
		{`[]`, checkerdef.StatusError},
	} {
		t.Run(tt.results, func(t *testing.T) {
			t.Parallel()

			body := `[{"name":"web","group":"core","key":"core_web","results":[{"success":true}]},` +
				`{"name":"api","group":"core","key":"core_api","results":` + tt.results + `}]`
			server, _ := serveRoutes(t, map[string]route{gatusTestPath: {http.StatusOK, jsonType, body}})
			cfg := &VendorStatusConfig{URL: server.URL, Format: config.FormatGatus}

			require.Equal(t, tt.want, run(t, cfg).Status)

			cfg.Components = []string{"core_api"}
			require.Equal(t, tt.want, run(t, cfg).Status)

			cfg.Components = []string{"core_web"}
			require.Equal(t, checkerdef.StatusUp, run(t, cfg).Status)

			cfg.Components = []string{"nope"}
			result := run(t, cfg)
			require.Equal(t, checkerdef.StatusError, result.Status)
			require.Contains(t, outputError(result), "not found")
		})
	}
}

func TestGatusFixtureAndBadDocuments(t *testing.T) {
	t.Parallel()

	server, _ := serveRoutes(t, map[string]route{
		gatusTestPath: {http.StatusOK, jsonType, readFixture(t, "gatus-acme.json")},
	})
	require.Equal(t, checkerdef.StatusUp, run(t, &VendorStatusConfig{URL: server.URL, Format: config.FormatGatus}).Status)

	for name, r := range map[string]route{
		"not json":   {http.StatusOK, "text/html", "<html></html>"},
		"wrong json": {http.StatusOK, jsonType, `{"a": 1}`},
		"no key":     {http.StatusOK, jsonType, `[{"name": "x", "results": []}]`},
		"http 500":   {http.StatusInternalServerError, "text/plain", "boom"},
	} {
		server, _ := serveRoutes(t, map[string]route{gatusTestPath: r})
		require.Equal(t, checkerdef.StatusError,
			run(t, &VendorStatusConfig{URL: server.URL, Format: config.FormatGatus}).Status, name)
	}
}

func TestCachetStatuses(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		code string
		want checkerdef.Status
	}{
		{"1", checkerdef.StatusUp},
		{"2", checkerdef.StatusWarning},
		{"3", checkerdef.StatusDown},
		{"4", checkerdef.StatusDown},
		{"0", checkerdef.StatusError},
		{"9", checkerdef.StatusError},
	} {
		t.Run(tt.code, func(t *testing.T) {
			t.Parallel()

			body := strings.Replace(readFixture(t, "cachet-acme.json"),
				`"name": "API", "status": 1`, `"name": "API", "status": `+tt.code, 1)
			server, _ := serveRoutes(t, map[string]route{cachetTestPath: {http.StatusOK, jsonType, body}})
			cfg := &VendorStatusConfig{URL: server.URL, Format: config.FormatCachet}

			require.Equal(t, tt.want, run(t, cfg).Status)

			cfg.Components = []string{"2"}
			require.Equal(t, tt.want, run(t, cfg).Status)

			cfg.Components = []string{"1"}
			require.Equal(t, checkerdef.StatusUp, run(t, cfg).Status)

			cfg.Components = []string{"99"}
			result := run(t, cfg)
			require.Equal(t, checkerdef.StatusError, result.Status)
			require.Contains(t, outputError(result), "not found")
		})
	}
}

func TestCachetBadDocumentsAreErrors(t *testing.T) {
	t.Parallel()

	for name, r := range map[string]route{
		"not json":   {http.StatusOK, "text/html", "<html></html>"},
		"wrong json": {http.StatusOK, jsonType, `{"meta": {}}`},
		"http 500":   {http.StatusInternalServerError, "text/plain", "boom"},
	} {
		server, _ := serveRoutes(t, map[string]route{cachetTestPath: r})
		require.Equal(t, checkerdef.StatusError,
			run(t, &VendorStatusConfig{URL: server.URL, Format: config.FormatCachet}).Status, name)
	}
}

func TestCachetReadsAllPagesAndSkipsDisabled(t *testing.T) {
	t.Parallel()

	var requests atomic.Int32

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)

		var body string

		switch {
		case r.URL.Path == cachetIncidentPath:
			body = `{"data": [{"name": "Disk full", "status": 2, "component_id": 3, "permalink": "https://x.test/i/1"},` +
				`{"name": "Old", "status": 4, "component_id": 3}]}`
		case r.URL.Query().Get("page") == "2":
			body = `{"meta": {"pagination": {"total_pages": 2}}, "data": [` +
				`{"id": 3, "name": "DB", "status": 4, "enabled": true}]}`
		default:
			body = `{"meta": {"pagination": {"total_pages": 2}}, "data": [` +
				`{"id": 1, "name": "Website", "status": 1, "enabled": true},` +
				`{"id": 2, "name": "Old", "status": 4, "enabled": false}]}`
		}

		w.Header().Set("Content-Type", jsonType)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)

	cfg := &VendorStatusConfig{URL: server.URL, Format: config.FormatCachet}
	result := run(t, cfg)
	require.Equal(t, checkerdef.StatusDown, result.Status)
	require.Contains(t, outputError(result), "Disk full")
	require.EqualValues(t, 3, requests.Load(), "two pages and the incidents")

	// The disabled component is ignored: selecting it is an error, not down.
	cfg.Components = []string{"2"}
	require.Equal(t, checkerdef.StatusError, run(t, cfg).Status)

	// Up on the selected component, but the page is not: incidents are read.
	cfg.Components = []string{"1"}
	require.Equal(t, checkerdef.StatusUp, run(t, cfg).Status)

	// A page that is up reads the pages only.
	up, count := serveRoutes(t, map[string]route{
		cachetTestPath: {http.StatusOK, jsonType, readFixture(t, "cachet-acme.json")},
	})
	require.Equal(t, checkerdef.StatusUp, run(t, &VendorStatusConfig{URL: up.URL, Format: config.FormatCachet}).Status)
	require.EqualValues(t, 1, count.Load())
}

func TestUptimeKumaStatuses(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		code string
		want checkerdef.Status
	}{
		{"1", checkerdef.StatusUp},
		{"3", checkerdef.StatusUp},
		{"2", checkerdef.StatusWarning},
		{"0", checkerdef.StatusDown},
		{"7", checkerdef.StatusError},
	} {
		t.Run(tt.code, func(t *testing.T) {
			t.Parallel()

			server, count := serveRoutes(t, kumaRoutes(t, tt.code))
			cfg := &VendorStatusConfig{URL: server.URL, Format: config.FormatUptimeKuma, Slug: "acme"}

			require.Equal(t, tt.want, run(t, cfg).Status)
			require.EqualValues(t, 2, count.Load(), "two requests per run")

			cfg.Components = []string{"12"}
			require.Equal(t, tt.want, run(t, cfg).Status)

			cfg.Components = []string{"11"}
			require.Equal(t, checkerdef.StatusUp, run(t, cfg).Status)

			cfg.Components = []string{"99"}
			result := run(t, cfg)
			require.Equal(t, checkerdef.StatusError, result.Status)
			require.Contains(t, outputError(result), "not found")
		})
	}
}

func TestUptimeKumaMonitorWithoutHeartbeatIsAnError(t *testing.T) {
	t.Parallel()

	routes := kumaRoutes(t, "1")
	routes[kumaBeatPath] = route{http.StatusOK, jsonType, `{"heartbeatList": {"11": []}}`}
	server, _ := serveRoutes(t, routes)

	cfg := &VendorStatusConfig{URL: server.URL, Format: config.FormatUptimeKuma, Slug: "acme", Components: []string{"12"}}
	require.Equal(t, checkerdef.StatusError, run(t, cfg).Status)
}

func TestUptimeKumaIncidentAndDefaultSlug(t *testing.T) {
	t.Parallel()

	page := strings.Replace(readFixture(t, "uptimekuma-page-acme.json"),
		`"incident": null`, `"incident": {"title": "DB migration"}`, 1)
	beats := strings.Replace(readFixture(t, "uptimekuma-heartbeat-acme.json"),
		`"12": [{"status": 1,`, `"12": [{"status": 0,`, 1)
	routes := map[string]route{
		"/api/status-page/default":           {http.StatusOK, jsonType, page},
		"/api/status-page/heartbeat/default": {http.StatusOK, jsonType, beats},
	}
	server, _ := serveRoutes(t, routes)

	result := run(t, &VendorStatusConfig{URL: server.URL, Format: config.FormatUptimeKuma})
	require.Equal(t, checkerdef.StatusDown, result.Status)
	require.Contains(t, outputError(result), "DB migration")
}

func TestUptimeKumaBadDocumentsAreErrors(t *testing.T) {
	t.Parallel()

	good := kumaRoutes(t, "1")

	for name, routes := range map[string]map[string]route{
		"page not json":   {kumaPagePath: {http.StatusOK, "text/html", "<html></html>"}},
		"page wrong json": {kumaPagePath: {http.StatusOK, jsonType, `{"config": {}}`}},
		"page 500":        {kumaPagePath: {http.StatusInternalServerError, "text/plain", "boom"}},
		"beat wrong json": {kumaPagePath: good[kumaPagePath], kumaBeatPath: {http.StatusOK, jsonType, `{"x": 1}`}},
		"beat http 500": {
			kumaPagePath: good[kumaPagePath], kumaBeatPath: {http.StatusInternalServerError, "text/plain", "x"},
		},
		"beat not json": {kumaPagePath: good[kumaPagePath], kumaBeatPath: {http.StatusOK, "text/html", "<html>"}},
	} {
		server, _ := serveRoutes(t, routes)
		require.Equal(t, checkerdef.StatusError,
			run(t, &VendorStatusConfig{URL: server.URL, Format: config.FormatUptimeKuma, Slug: "acme"}).Status, name)
	}
}

func TestDetectsSelfHostedFormats(t *testing.T) {
	t.Parallel()

	// statuspage, instatus, better stack misses (3), the HTML (1, uptime.com).
	const before = 4

	t.Run("gatus", func(t *testing.T) {
		t.Parallel()

		server, count := serveRoutes(t, map[string]route{
			gatusTestPath: {http.StatusOK, jsonType, readFixture(t, "gatus-acme.json")},
		})

		result := run(t, &VendorStatusConfig{URL: server.URL})
		require.Equal(t, checkerdef.StatusUp, result.Status, outputError(result))
		require.Equal(t, map[string]any{"url": server.URL, "format": "gatus"}, result.ConfigPatch)
		require.EqualValues(t, before+1, count.Load())

		result = run(t, &VendorStatusConfig{URL: server.URL, Format: "gatus"})
		require.Nil(t, result.ConfigPatch)
		require.EqualValues(t, before+2, count.Load(), "one request with a saved format")
	})

	t.Run("cachet", func(t *testing.T) {
		t.Parallel()

		server, count := serveRoutes(t, map[string]route{
			cachetTestPath: {http.StatusOK, jsonType, readFixture(t, "cachet-acme.json")},
		})

		result := run(t, &VendorStatusConfig{URL: server.URL})
		require.Equal(t, checkerdef.StatusUp, result.Status, outputError(result))
		require.Equal(t, map[string]any{"url": server.URL, "format": "cachet"}, result.ConfigPatch)
		require.EqualValues(t, before+2, count.Load(), "gatus miss then the document")

		result = run(t, &VendorStatusConfig{URL: server.URL, Format: "cachet"})
		require.Nil(t, result.ConfigPatch)
		require.EqualValues(t, before+3, count.Load())
	})

	t.Run("uptime-kuma", func(t *testing.T) {
		t.Parallel()

		server, count := serveRoutes(t, kumaRoutes(t, "1"))

		result := run(t, &VendorStatusConfig{URL: server.URL, Slug: "acme"})
		require.Equal(t, checkerdef.StatusUp, result.Status, outputError(result))
		require.Equal(t, map[string]any{
			"url": server.URL, "format": "uptime-kuma", "pageSlug": "acme",
		}, result.ConfigPatch)
		// The slug sends an Uptime.com probe (1) in place of the HTML fetch.
		require.EqualValues(t, before+3+2, count.Load())

		result = run(t, &VendorStatusConfig{URL: server.URL, Format: "uptime-kuma", Slug: "acme"})
		require.Nil(t, result.ConfigPatch)
		require.EqualValues(t, before+3+2+2, count.Load(), "two requests with a saved format")
	})
}

func TestListComponentsOfSelfHostedPages(t *testing.T) {
	t.Parallel()

	server, _ := serveRoutes(t, map[string]route{
		gatusTestPath: {http.StatusOK, jsonType, readFixture(t, "gatus-acme.json")},
	})
	listing, err := ListComponents(t.Context(), server.URL)
	require.NoError(t, err)
	require.Equal(t, "gatus", listing.Format)
	require.Equal(t, []Component{
		{ID: "core_web", Name: "web", Group: "core"}, {ID: "core_api", Name: "api", Group: "core"},
	}, listing.Components)

	server, _ = serveRoutes(t, kumaRoutes(t, "1"))
	listing, err = ListComponents(t.Context(), server.URL+"/status/acme")
	require.NoError(t, err)
	require.Equal(t, "uptime-kuma", listing.Format)
	require.Equal(t, "acme", listing.Slug)
	require.Equal(t, []Component{
		{ID: "11", Name: "Website", Group: "Services"}, {ID: "12", Name: "API", Group: "Services"},
	}, listing.Components)
}
