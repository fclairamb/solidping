package checkvendorstatus

import (
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkers/checkvendorstatus/config"
)

func betterStackConfig(url string, components ...string) *VendorStatusConfig {
	return &VendorStatusConfig{URL: url, Format: config.FormatBetterStack, Components: components}
}

// betterStackServer serves the fixture as text/html, as Better Stack does.
func betterStackServer(t *testing.T, body string) string {
	t.Helper()

	server, _ := serveRoutes(t, map[string]route{betterStackPath: {http.StatusOK, "text/html", body}})

	return server.URL
}

const openReport = `{"id":"31","type":"status_report","attributes":{"title":"API is slow","report_type":"manual",` +
	`"starts_at":"2026-11-28T10:00:00Z","ends_at":null,` +
	`"affected_resources":[{"status_page_resource_id":"21","status":"degraded"}]}},`

func TestBetterStackStatuses(t *testing.T) {
	t.Parallel()

	tests := []struct {
		status string
		want   checkerdef.Status
	}{
		{"operational", checkerdef.StatusUp},
		{"maintenance", checkerdef.StatusUp},
		{"degraded", checkerdef.StatusWarning},
		{"downtime", checkerdef.StatusDown},
		{"mystery", checkerdef.StatusError},
	}

	for _, tt := range tests {
		t.Run(tt.status, func(t *testing.T) {
			t.Parallel()

			body := strings.Replace(readFixture(t, "betterstack-acme.json"),
				`"public_name":"Acme API [EU]","status":"operational"`, `"public_name":"Acme API [EU]","status":"`+tt.status+`"`, 1)
			url := betterStackServer(t, body)

			result := run(t, betterStackConfig(url))
			require.Equal(t, tt.want, result.Status, outputError(result))

			result = run(t, betterStackConfig(url, "21"))
			require.Equal(t, tt.want, result.Status, outputError(result))

			result = run(t, betterStackConfig(url, "20"))
			require.Equal(t, checkerdef.StatusUp, result.Status, outputError(result))
		})
	}
}

func TestBetterStackIncidents(t *testing.T) {
	t.Parallel()

	body := readFixture(t, "betterstack-acme.json")
	body = strings.Replace(body,
		`"status":"operational","status_page_section_id":10`, `"status":"degraded","status_page_section_id":10`, 1)
	body = strings.Replace(body, `"included":[`, `"included":[`+openReport, 1)
	url := betterStackServer(t, body)

	// The open report is quoted, the closed one is not.
	result := run(t, betterStackConfig(url))
	require.Equal(t, checkerdef.StatusWarning, result.Status)
	require.Contains(t, outputError(result), `Acme: "API is slow"`)
	require.NotContains(t, outputError(result), "Old problem")

	// Restricted to the watched resources through affected_resources.
	result = run(t, betterStackConfig(url, "21"))
	require.Contains(t, outputError(result), "API is slow")

	// Maintenance reports are not incidents.
	maint := strings.Replace(body,
		`"report_type":"manual","starts_at":"2026-11-28`, `"report_type":"maintenance","starts_at":"2026-11-28`, 1)
	result = run(t, betterStackConfig(betterStackServer(t, maint)))
	require.NotContains(t, outputError(result), "API is slow")
}

func TestBetterStackMissingComponentAndBadDocuments(t *testing.T) {
	t.Parallel()

	result := run(t, betterStackConfig(betterStackServer(t, readFixture(t, "betterstack-acme.json")), "nope"))
	require.Equal(t, checkerdef.StatusError, result.Status)
	require.Contains(t, outputError(result), `"nope"`)

	for name, r := range map[string]route{
		"not json":   {http.StatusOK, "text/html", "<html></html>"},
		"wrong json": {http.StatusOK, "application/json", `{"data":{"type":"other"}}`},
		"http 500":   {http.StatusInternalServerError, "text/plain", "boom"},
	} {
		server, _ := serveRoutes(t, map[string]route{betterStackPath: r})
		result := run(t, betterStackConfig(server.URL))
		require.Equal(t, checkerdef.StatusError, result.Status, name)
	}
}

func TestBetterStackListComponents(t *testing.T) {
	t.Parallel()

	listing, err := ListComponents(t.Context(), betterStackServer(t, readFixture(t, "betterstack-acme.json")))
	require.NoError(t, err)
	require.Equal(t, "better-stack", listing.Format)
	require.Equal(t, []Component{
		{ID: "20", Name: "Acme Website"},
		{ID: "21", Name: "Acme API [EU]", Group: "Europe"},
	}, listing.Components)
}

func TestDetectsInstatusAndBetterStack(t *testing.T) {
	t.Parallel()

	server, count := serveRoutes(t, map[string]route{
		instatusComponentsPath: {http.StatusOK, "application/json", readFixture(t, "instatus-components-acme.json")},
	})
	result := run(t, &VendorStatusConfig{URL: server.URL})
	require.Equal(t, checkerdef.StatusUp, result.Status, outputError(result))
	require.Equal(t, map[string]any{"url": server.URL, "format": "instatus"}, result.ConfigPatch)
	require.EqualValues(t, 2, count.Load()) // summary.json miss + components

	server, count = serveRoutes(t, map[string]route{
		betterStackPath: {http.StatusOK, "text/html", readFixture(t, "betterstack-acme.json")},
	})
	result = run(t, &VendorStatusConfig{URL: server.URL})
	require.Equal(t, checkerdef.StatusUp, result.Status, outputError(result))
	require.Equal(t, map[string]any{"url": server.URL, "format": "better-stack"}, result.ConfigPatch)
	require.EqualValues(t, 3, count.Load())

	// A saved format makes one request and no patch.
	result = run(t, betterStackConfig(server.URL))
	require.Nil(t, result.ConfigPatch)
	require.EqualValues(t, 4, count.Load())
}
