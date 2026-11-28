package checkvendorstatus

import (
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkers/checkvendorstatus/config"
)

const (
	statusIOTestID  = "aaaaaaaaaaaaaaaaaaaaaa01"
	statusIOTestURL = "/1.0/status/" + statusIOTestID
	robotTestKey    = "AbCd1234"
	robotTestPath   = "/api/getMonitorList/" + robotTestKey
	statuspalPath   = "/api/v2/status_pages/acme/summary"
)

// These tests replace the API hosts constants of the products, so they do not
// run in parallel with each other.
func useStatusIOServer(t *testing.T, base string) {
	t.Helper()

	previous := statusIOBase
	statusIOBase = base

	t.Cleanup(func() { statusIOBase = previous })
}

func useStatuspalServer(t *testing.T, base string) {
	t.Helper()

	previous := statuspalHosts
	statuspalHosts = map[string]string{"eu": base, "io": base}

	t.Cleanup(func() { statuspalHosts = previous })
}

func statusIOWith(t *testing.T, replace ...string) string {
	t.Helper()

	return strings.NewReplacer(replace...).Replace(readFixture(t, "statusio-acme.json"))
}

func TestStatusIOStatuses(t *testing.T) { //nolint:paralleltest // replaces an API host global
	tests := []struct {
		code string
		want checkerdef.Status
	}{
		{"100", checkerdef.StatusUp},
		{"200", checkerdef.StatusUp},
		{"300", checkerdef.StatusWarning},
		{"400", checkerdef.StatusDown},
		{"500", checkerdef.StatusDown},
		{"600", checkerdef.StatusDown},
		{"999", checkerdef.StatusError},
	}

	for _, tt := range tests { //nolint:paralleltest // replaces an API host global
		t.Run(tt.code, func(t *testing.T) {
			body := statusIOWith(t, `"name": "Acme API", "status": "Operational", "status_code": 100`,
				`"name": "Acme API", "status": "x", "status_code": `+tt.code)
			server, _ := serveRoutes(t, map[string]route{statusIOTestURL: {http.StatusOK, "application/json", body}})
			useStatusIOServer(t, server.URL)

			cfg := &VendorStatusConfig{URL: "https://status.acme.test", Format: config.FormatStatusIO, Slug: statusIOTestID}
			require.Equal(t, tt.want, run(t, cfg).Status)

			cfg.Components = []string{"aaaaaaaaaaaaaaaaaaaaaa02"}
			require.Equal(t, tt.want, run(t, cfg).Status)
		})
	}
}

func TestStatusIOWorstContainerWins(t *testing.T) { //nolint:paralleltest // replaces an API host global
	body := statusIOWith(t, `"id": "c2", "name": "Ireland", "status": "Operational", "status_code": 100`,
		`"id": "c2", "name": "Ireland", "status": "x", "status_code": 500`)
	server, _ := serveRoutes(t, map[string]route{statusIOTestURL: {http.StatusOK, "application/json", body}})
	useStatusIOServer(t, server.URL)

	cfg := &VendorStatusConfig{
		URL: "https://status.acme.test", Format: config.FormatStatusIO, Slug: statusIOTestID,
		Components: []string{"aaaaaaaaaaaaaaaaaaaaaa01"},
	}
	require.Equal(t, checkerdef.StatusDown, run(t, cfg).Status)

	cfg.Components = []string{"aaaaaaaaaaaaaaaaaaaaaa02"}
	require.Equal(t, checkerdef.StatusUp, run(t, cfg).Status)

	cfg.Components = []string{"missing"}
	result := run(t, cfg)
	require.Equal(t, checkerdef.StatusError, result.Status)
	require.Contains(t, outputError(result), "not found")
}

func TestStatusIOBadDocumentsAreErrors(t *testing.T) { //nolint:paralleltest // replaces an API host global
	for name, r := range map[string]route{
		"not json":   {http.StatusOK, "text/html", "<html></html>"},
		"wrong json": {http.StatusOK, "application/json", `{"result": {}}`},
		"http 500":   {http.StatusInternalServerError, "text/plain", "boom"},
	} {
		server, _ := serveRoutes(t, map[string]route{statusIOTestURL: r})
		useStatusIOServer(t, server.URL)

		cfg := &VendorStatusConfig{URL: "https://status.acme.test", Format: config.FormatStatusIO, Slug: statusIOTestID}
		require.Equal(t, checkerdef.StatusError, run(t, cfg).Status, name)
	}
}

func TestUptimeRobotStatuses(t *testing.T) {
	t.Parallel()

	tests := []struct {
		class string
		want  checkerdef.Status
	}{
		{"success", checkerdef.StatusUp},
		{"black", checkerdef.StatusUp},
		{"warning", checkerdef.StatusWarning},
		{"danger", checkerdef.StatusDown},
		{"surprise", checkerdef.StatusError},
	}

	for _, tt := range tests {
		t.Run(tt.class, func(t *testing.T) {
			t.Parallel()

			body := strings.Replace(readFixture(t, "uptimerobot-acme.json"),
				`"monitorId": 1002, "name": "Acme API", "statusClass": "success"`,
				`"monitorId": 1002, "name": "Acme API", "statusClass": "`+tt.class+`"`, 1)
			server, _ := serveRoutes(t, map[string]route{robotTestPath: {http.StatusOK, "application/json", body}})

			cfg := &VendorStatusConfig{URL: server.URL, Format: config.FormatUptimeRobot, Slug: robotTestKey}
			require.Equal(t, tt.want, run(t, cfg).Status)

			cfg.Components = []string{"1002"}
			require.Equal(t, tt.want, run(t, cfg).Status)

			cfg.Components = []string{"1001"}
			require.Equal(t, checkerdef.StatusUp, run(t, cfg).Status)

			cfg.Components = []string{"nope"}
			require.Equal(t, checkerdef.StatusError, run(t, cfg).Status)
		})
	}
}

func TestUptimeRobotBadDocumentsAreErrors(t *testing.T) {
	t.Parallel()

	for name, r := range map[string]route{
		"not json":   {http.StatusOK, "text/html", "<html></html>"},
		"wrong json": {http.StatusOK, "application/json", `{"status": "fail"}`},
		"http 500":   {http.StatusInternalServerError, "text/plain", "boom"},
	} {
		server, _ := serveRoutes(t, map[string]route{robotTestPath: r})
		cfg := &VendorStatusConfig{URL: server.URL, Format: config.FormatUptimeRobot, Slug: robotTestKey}
		require.Equal(t, checkerdef.StatusError, run(t, cfg).Status, name)
	}
}

func statuspalWith(t *testing.T, kind string) string {
	t.Helper()

	return strings.Replace(readFixture(t, "statuspal-acme.json"),
		`"id": 3, "name": "Acme API [EU]", "children": [], "current_incident_type": null`,
		`"id": 3, "name": "Acme API [EU]", "children": [], "current_incident_type": `+kind, 1)
}

func TestStatuspalStatuses(t *testing.T) { //nolint:paralleltest // replaces an API host global
	tests := []struct {
		kind string
		want checkerdef.Status
	}{
		{"null", checkerdef.StatusUp},
		{`"scheduled"`, checkerdef.StatusUp},
		{`"minor"`, checkerdef.StatusWarning},
		{`"major"`, checkerdef.StatusDown},
		{`"surprise"`, checkerdef.StatusError},
	}

	for _, tt := range tests { //nolint:paralleltest // replaces an API host global
		t.Run(tt.kind, func(t *testing.T) {
			server, _ := serveRoutes(t, map[string]route{
				statuspalPath: {http.StatusOK, "application/json", statuspalWith(t, tt.kind)},
			})
			useStatuspalServer(t, server.URL)

			cfg := &VendorStatusConfig{URL: "https://status.acme.test", Format: config.FormatStatuspal, Slug: "acme@eu"}
			require.Equal(t, tt.want, run(t, cfg).Status)

			cfg.Components = []string{"3"}
			require.Equal(t, tt.want, run(t, cfg).Status)

			cfg.Components = []string{"1"}
			require.Equal(t, checkerdef.StatusUp, run(t, cfg).Status)
		})
	}
}

func TestStatuspalUnknownSubdomainIsAnError(t *testing.T) { //nolint:paralleltest // replaces an API host global
	server, _ := serveRoutes(t, map[string]route{
		statuspalPath: {http.StatusNotFound, "application/json", `{"error":"Resource not found"}`},
	})
	useStatuspalServer(t, server.URL)

	cfg := &VendorStatusConfig{URL: "https://status.acme.test", Format: config.FormatStatuspal, Slug: "acme@eu"}
	result := run(t, cfg)
	require.Equal(t, checkerdef.StatusError, result.Status)
	require.NotEmpty(t, outputError(result))

	server, _ = serveRoutes(t, map[string]route{statuspalPath: {http.StatusOK, "application/json", `{"x":1}`}})
	useStatuspalServer(t, server.URL)
	require.Equal(t, checkerdef.StatusError, run(t, cfg).Status)
}

func TestStatuspalListComponentsFlattensChildren(t *testing.T) { //nolint:paralleltest // replaces an API host global
	server, _ := serveRoutes(t, map[string]route{
		statuspalPath: {http.StatusOK, "application/json", readFixture(t, "statuspal-acme.json")},
		"/":           {http.StatusOK, "text/html", `<a href="https://statuspal.eu/api/v2/status_pages/acme/x">`},
	})
	useStatuspalServer(t, server.URL)

	listing, err := ListComponents(t.Context(), server.URL)
	require.NoError(t, err)
	require.Equal(t, "statuspal", listing.Format)
	require.Equal(t, "acme@eu", listing.Slug)
	require.Equal(t, []Component{
		{ID: "1", Name: "Acme Website"},
		{ID: "3", Name: "Acme API [EU]", Group: "Europe"},
	}, listing.Components)
}

func TestDetectsHostedFormatsFromOneHTMLFetch(t *testing.T) { //nolint:paralleltest // replaces an API host global
	// statuspage + instatus + better stack misses (3), the HTML (1), the document (1).
	const wantRequests = 5

	t.Run("status-io", func(t *testing.T) { //nolint:paralleltest // replaces an API host global
		server, count := serveRoutes(t, map[string]route{
			"/":             {http.StatusOK, "text/html", `statuspage_id: "` + statusIOTestID + `",`},
			statusIOTestURL: {http.StatusOK, "application/json", readFixture(t, "statusio-acme.json")},
		})
		useStatusIOServer(t, server.URL)

		result := run(t, &VendorStatusConfig{URL: server.URL})
		require.Equal(t, checkerdef.StatusUp, result.Status, outputError(result))
		require.Equal(t, map[string]any{
			"url": server.URL, "format": "status-io", "pageSlug": statusIOTestID,
		}, result.ConfigPatch)
		require.EqualValues(t, wantRequests, count.Load())

		// Saved: one request, no patch.
		result = run(t, &VendorStatusConfig{URL: server.URL, Format: "status-io", Slug: statusIOTestID})
		require.Nil(t, result.ConfigPatch)
		require.EqualValues(t, wantRequests+1, count.Load())
	})

	t.Run("uptimerobot", func(t *testing.T) { //nolint:paralleltest // replaces an API host global
		server, count := serveRoutes(t, map[string]route{
			"/": {
				http.StatusOK, "text/html",
				`<script>pspApiPath = 'https://elsewhere.test` + robotTestPath + `';</script>`,
			},
			robotTestPath: {http.StatusOK, "application/json", readFixture(t, "uptimerobot-acme.json")},
		})

		result := run(t, &VendorStatusConfig{URL: server.URL})
		require.Equal(t, checkerdef.StatusUp, result.Status, outputError(result))
		require.Equal(t, map[string]any{
			"url": server.URL, "format": "uptimerobot", "pageSlug": robotTestKey,
		}, result.ConfigPatch)
		require.EqualValues(t, wantRequests, count.Load())
	})

	t.Run("statuspal", func(t *testing.T) { //nolint:paralleltest // replaces an API host global
		server, count := serveRoutes(t, map[string]route{
			"/":           {http.StatusOK, "text/html", `<a href="https://statuspal.io/api/v2/status_pages/acme/x">`},
			statuspalPath: {http.StatusOK, "application/json", readFixture(t, "statuspal-acme.json")},
		})
		useStatuspalServer(t, server.URL)

		result := run(t, &VendorStatusConfig{URL: server.URL})
		require.Equal(t, checkerdef.StatusUp, result.Status, outputError(result))
		require.Equal(t, map[string]any{
			"url": server.URL, "format": "statuspal", "pageSlug": "acme@io",
		}, result.ConfigPatch)
		require.EqualValues(t, wantRequests, count.Load())
	})
}

func TestDetectionRejectsBadIdentifiers(t *testing.T) { //nolint:paralleltest // replaces an API host global
	// Identifiers that fail their pattern never reach a request URL.
	server, count := serveRoutes(t, map[string]route{
		"/": {http.StatusOK, "text/html", `statuspage_id: "../../etc" pspApiPath = 'x/api/getMonitorList/a b' ` +
			`statuspal.eu/api/v2/status_pages/ACME_X/summary`},
	})
	useStatusIOServer(t, server.URL)
	useStatuspalServer(t, server.URL)

	result := run(t, &VendorStatusConfig{URL: server.URL})
	require.Equal(t, checkerdef.StatusError, result.Status)
	require.Contains(t, outputError(result), "not a supported status page")
	require.EqualValues(t, 8, count.Load(), "6 document misses, one HTML fetch for every format and the feed probe")
}

func TestFindStatuspalSlugFromHost(t *testing.T) {
	t.Parallel()

	require.Equal(t, "acme@eu", findStatuspalSlug("https://acme.statuspal.eu", nil))
	require.Equal(t, "acme@io", findStatuspalSlug("https://acme.statuspal.io", nil))
	require.Empty(t, findStatuspalSlug("https://status.acme.test", nil))
}

func TestUptimeRobotMissingComponentIsAnError(t *testing.T) {
	t.Parallel()

	server, _ := serveRoutes(t, map[string]route{
		robotTestPath: {http.StatusOK, "application/json", readFixture(t, "uptimerobot-acme.json")},
	})
	cfg := &VendorStatusConfig{
		URL: server.URL, Format: config.FormatUptimeRobot, Slug: robotTestKey, Components: []string{"9999"},
	}

	result := run(t, cfg)
	require.Equal(t, checkerdef.StatusError, result.Status)
	require.NotEmpty(t, outputError(result))
}

func TestUptimeRobotUnknownStatusClassIsAnError(t *testing.T) {
	t.Parallel()

	body := strings.Replace(readFixture(t, "uptimerobot-acme.json"),
		`"monitorId": 1002, "name": "Acme API", "statusClass": "success"`,
		`"monitorId": 1002, "name": "Acme API", "statusClass": "mystery"`, 1)
	server, _ := serveRoutes(t, map[string]route{robotTestPath: {http.StatusOK, "application/json", body}})
	cfg := &VendorStatusConfig{
		URL: server.URL, Format: config.FormatUptimeRobot, Slug: robotTestKey, Components: []string{"1002"},
	}

	require.Equal(t, checkerdef.StatusError, run(t, cfg).Status)
}

func TestStatuspalMissingComponentIsAnError(t *testing.T) { //nolint:paralleltest // replaces an API host global
	server, _ := serveRoutes(t, map[string]route{
		statuspalPath: {http.StatusOK, "application/json", readFixture(t, "statuspal-acme.json")},
	})
	useStatuspalServer(t, server.URL)

	cfg := &VendorStatusConfig{
		URL: "https://status.acme.test", Format: config.FormatStatuspal, Slug: "acme@eu", Components: []string{"9999"},
	}

	result := run(t, cfg)
	require.Equal(t, checkerdef.StatusError, result.Status)
	require.NotEmpty(t, outputError(result))
}

func TestStatuspalUnknownIncidentTypeIsAnError(t *testing.T) { //nolint:paralleltest // replaces an API host global
	server, _ := serveRoutes(t, map[string]route{
		statuspalPath: {http.StatusOK, "application/json", statuspalWith(t, `"mystery"`)},
	})
	useStatuspalServer(t, server.URL)

	cfg := &VendorStatusConfig{
		URL: "https://status.acme.test", Format: config.FormatStatuspal, Slug: "acme@eu", Components: []string{"3"},
	}

	require.Equal(t, checkerdef.StatusError, run(t, cfg).Status)
}
