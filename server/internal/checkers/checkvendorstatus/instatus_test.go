package checkvendorstatus

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkers/checkvendorstatus/config"
)

func readFixture(t *testing.T, name string) string {
	t.Helper()

	raw, err := os.ReadFile(filepath.Join("testdata", name))
	require.NoError(t, err)

	return string(raw)
}

func instatusConfig(url string, components ...string) *VendorStatusConfig {
	return &VendorStatusConfig{URL: url, Format: config.FormatInstatus, Components: components}
}

func instatusServer(t *testing.T, components string) (string, *atomic.Int32) {
	t.Helper()

	server, count := serveRoutes(t, map[string]route{
		instatusComponentsPath: {http.StatusOK, "application/json", components},
		instatusSummaryPath:    {http.StatusOK, "application/json", readFixture(t, "instatus-summary-acme.json")},
	})

	return server.URL, count
}

func TestInstatusStatuses(t *testing.T) {
	t.Parallel()

	tests := []struct {
		status string
		want   checkerdef.Status
	}{
		{"OPERATIONAL", checkerdef.StatusUp},
		{"UNDERMAINTENANCE", checkerdef.StatusUp},
		{"DEGRADEDPERFORMANCE", checkerdef.StatusWarning},
		{"PARTIALOUTAGE", checkerdef.StatusDown},
		{"MAJOROUTAGE", checkerdef.StatusDown},
		{"SOMETHINGNEW", checkerdef.StatusError},
	}

	for _, tt := range tests {
		t.Run(tt.status, func(t *testing.T) {
			t.Parallel()

			body := strings.Replace(readFixture(t, "instatus-components-acme.json"),
				`"id":"ck2","name":"Acme API [EU]","status":"OPERATIONAL"`,
				`"id":"ck2","name":"Acme API [EU]","status":"`+tt.status+`"`, 1)
			url, _ := instatusServer(t, body)

			// Whole page: the worst component.
			result := run(t, instatusConfig(url))
			require.Equal(t, tt.want, result.Status, outputError(result))

			// Selected component.
			result = run(t, instatusConfig(url, "ck2"))
			require.Equal(t, tt.want, result.Status, outputError(result))

			// The other component stays up.
			result = run(t, instatusConfig(url, "ck1"))
			require.Equal(t, checkerdef.StatusUp, result.Status, outputError(result))
		})
	}
}

func TestInstatusIncidentIsQuotedOnlyWhenNotUp(t *testing.T) {
	t.Parallel()

	down := strings.Replace(readFixture(t, "instatus-components-acme.json"),
		`"OPERATIONAL","group":{`, `"MAJOROUTAGE","group":{`, 1)
	url, count := instatusServer(t, down)

	result := run(t, instatusConfig(url))
	require.Equal(t, checkerdef.StatusDown, result.Status)
	require.Contains(t, outputError(result), `Acme: "Elevated API errors"`)
	require.EqualValues(t, 2, count.Load())

	// All up: one request, the summary is not read, no incident.
	url, count = instatusServer(t, readFixture(t, "instatus-components-acme.json"))
	result = run(t, instatusConfig(url))
	require.Equal(t, checkerdef.StatusUp, result.Status)
	require.EqualValues(t, 1, count.Load())
}

func TestInstatusWithoutSummaryUsesHostName(t *testing.T) {
	t.Parallel()

	down := strings.Replace(readFixture(t, "instatus-components-acme.json"),
		`"OPERATIONAL","group":{`, `"PARTIALOUTAGE","group":{`, 1)
	server, _ := serveRoutes(t, map[string]route{instatusComponentsPath: {http.StatusOK, "application/json", down}})

	result := run(t, instatusConfig(server.URL))
	require.Equal(t, checkerdef.StatusDown, result.Status)
	require.Contains(t, outputError(result), "127.0.0.1")
}

func TestInstatusMissingComponentAndBadDocuments(t *testing.T) {
	t.Parallel()

	url, _ := instatusServer(t, readFixture(t, "instatus-components-acme.json"))
	result := run(t, instatusConfig(url, "nope"))
	require.Equal(t, checkerdef.StatusError, result.Status)
	require.Contains(t, outputError(result), `"nope"`)

	for name, r := range map[string]route{
		"not json":   {http.StatusOK, "text/html", "<html></html>"},
		"wrong json": {http.StatusOK, "application/json", `{"page":{"status":"UP"}}`},
		"http 500":   {http.StatusInternalServerError, "text/plain", "boom"},
	} {
		server, _ := serveRoutes(t, map[string]route{instatusComponentsPath: r})
		result := run(t, instatusConfig(server.URL))
		require.Equal(t, checkerdef.StatusError, result.Status, name)
	}
}

func TestInstatusListComponents(t *testing.T) {
	t.Parallel()

	url, _ := instatusServer(t, readFixture(t, "instatus-components-acme.json"))
	listing, err := ListComponents(t.Context(), url)
	require.NoError(t, err)
	require.Equal(t, "instatus", listing.Format)
	require.Equal(t, []Component{
		{ID: "ck1", Name: "Acme Website"},
		{ID: "ck2", Name: "Acme API [EU]", Group: "Europe"},
	}, listing.Components)
}
