package checkvendorstatus

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkers/checkvendorstatus/config"
)

const (
	idWebsite = "337693"
	idAPIEU   = "337727"
	ajaxPath  = "/statuspage/acme/ajax"
)

// uptimeFixture loads the Uptime.com page fixture and lets a test derive
// variants from it.
func uptimeFixture(t *testing.T, mutate func(data map[string]any)) string {
	t.Helper()

	raw, err := os.ReadFile(filepath.Join("testdata", "uptimecom-acme.json"))
	require.NoError(t, err)

	var doc map[string]any
	require.NoError(t, json.Unmarshal(raw, &doc))

	if mutate != nil {
		data, _ := doc["data"].(map[string]any)
		mutate(data)
	}

	out, err := json.Marshal(doc)
	require.NoError(t, err)

	return string(out)
}

// setLeafStatuses sets the status of leaf components by numeric id.
func setLeafStatuses(statuses map[string]string) func(map[string]any) {
	return func(data map[string]any) {
		var visit func(list []any)

		visit = func(list []any) {
			for _, item := range list {
				comp, _ := item.(map[string]any)
				if sub, ok := comp["subcomponents"].([]any); ok {
					visit(sub)
				}

				id := json.Number("")
				if number, isNumber := comp["id"].(float64); isNumber {
					id = json.Number(formatID(number))
				}

				if status, found := statuses[string(id)]; found {
					comp["status"] = status
				}
			}
		}

		components, _ := data["components"].([]any)
		visit(components)
	}
}

func formatID(number float64) string {
	return strconv.FormatInt(int64(number), 10)
}

type route struct {
	status      int
	contentType string
	body        string
}

// serveRoutes serves fixed routes and counts the requests it gets.
func serveRoutes(t *testing.T, routes map[string]route) (*httptest.Server, *atomic.Int32) {
	t.Helper()

	var count atomic.Int32

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count.Add(1)

		found, ok := routes[r.URL.Path]
		if !ok {
			http.NotFound(w, r)

			return
		}

		w.Header().Set("Content-Type", found.contentType)
		w.WriteHeader(found.status)
		_, _ = w.Write([]byte(found.body))
	}))
	t.Cleanup(server.Close)

	return server, &count
}

func uptimeServer(t *testing.T, status int, body string) *httptest.Server {
	t.Helper()

	server, _ := serveRoutes(t, map[string]route{ajaxPath: {status, "application/json", body}})

	return server
}

func uptimeConfig(server *httptest.Server, components ...string) *VendorStatusConfig {
	return &VendorStatusConfig{
		URL: server.URL, Format: config.FormatUptimeCom, Slug: "acme", Components: components,
	}
}

func TestUptimeComLeafStatuses(t *testing.T) {
	t.Parallel()

	tests := []struct {
		status string
		want   checkerdef.Status
	}{
		{"operational", checkerdef.StatusUp},
		{"under-maintenance", checkerdef.StatusUp},
		{"notification", checkerdef.StatusUp},
		{"degraded-performance", checkerdef.StatusWarning},
		{"partial-outage", checkerdef.StatusDown},
		{"major-outage", checkerdef.StatusDown},
		{"surprise", checkerdef.StatusError},
	}

	for _, tt := range tests {
		t.Run(tt.status, func(t *testing.T) {
			t.Parallel()

			body := uptimeFixture(t, setLeafStatuses(map[string]string{idAPIEU: tt.status}))
			server := uptimeServer(t, http.StatusOK, body)

			whole := run(t, uptimeConfig(server))
			require.Equal(t, tt.want, whole.Status, outputError(whole))

			selected := run(t, uptimeConfig(server, idAPIEU))
			require.Equal(t, tt.want, selected.Status, outputError(selected))
		})
	}
}

func TestUptimeComGroupsAreFlattened(t *testing.T) {
	t.Parallel()

	result := run(t, uptimeConfig(uptimeServer(t, http.StatusOK, uptimeFixture(t, nil))))

	require.Equal(t, checkerdef.StatusUp, result.Status)

	components, _ := result.Output[outputKeyComponents].([]map[string]any)
	require.Len(t, components, 2, "the group header is not listed")
	require.Equal(t, idWebsite, components[0]["id"])
	require.Equal(t, idAPIEU, components[1]["id"])
}

func TestUptimeComMaintenanceIsNotAnOutage(t *testing.T) {
	t.Parallel()

	body := uptimeFixture(t, func(data map[string]any) {
		data["global_is_operational"] = false
		setLeafStatuses(map[string]string{idWebsite: "under-maintenance"})(data)
	})

	result := run(t, uptimeConfig(uptimeServer(t, http.StatusOK, body)))
	require.Equal(t, checkerdef.StatusUp, result.Status, outputError(result))
}

func TestUptimeComWholePageIsWorstLeaf(t *testing.T) {
	t.Parallel()

	body := uptimeFixture(t, setLeafStatuses(map[string]string{
		idWebsite: "degraded-performance", idAPIEU: "major-outage",
	}))

	result := run(t, uptimeConfig(uptimeServer(t, http.StatusOK, body)))
	require.Equal(t, checkerdef.StatusDown, result.Status)
	require.Contains(t, outputError(result), "Acme Status")

	// An unselected outage does not count.
	selected := run(t, uptimeConfig(uptimeServer(t, http.StatusOK, body), idWebsite))
	require.Equal(t, checkerdef.StatusWarning, selected.Status)
}

func TestUptimeComSelectedComponentMissing(t *testing.T) {
	t.Parallel()

	result := run(t, uptimeConfig(uptimeServer(t, http.StatusOK, uptimeFixture(t, nil)), "999"))

	require.Equal(t, checkerdef.StatusError, result.Status)
	require.Contains(t, outputError(result), "not found")
}

func TestUptimeComUnreadableIsErrorNotDown(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		status int
		body   string
	}{
		"not json":              {http.StatusOK, "<html>hello</html>"},
		"no components":         {http.StatusOK, `{"data": {"name": "Acme"}}`},
		"no data":               {http.StatusOK, `{"error": "boom"}`},
		"server error":          {http.StatusInternalServerError, uptimeFixture(t, nil)},
		"statuspage summary":    {http.StatusOK, summaryFixture(t, nil)},
		"not found with a body": {http.StatusNotFound, `{"error": "nope"}`},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			result := run(t, uptimeConfig(uptimeServer(t, tt.status, tt.body)))
			require.Equal(t, checkerdef.StatusError, result.Status)
			require.NotEmpty(t, outputError(result))
		})
	}
}

func TestUptimeComIncidents(t *testing.T) {
	t.Parallel()

	down := setLeafStatuses(map[string]string{idAPIEU: "partial-outage"})

	t.Run("name is quoted", func(t *testing.T) {
		t.Parallel()

		body := uptimeFixture(t, func(data map[string]any) {
			down(data)
			data["active_incidents"] = []any{map[string]any{"name": "API latency", "id": 7}}
		})

		result := run(t, uptimeConfig(uptimeServer(t, http.StatusOK, body)))
		require.Equal(t, checkerdef.StatusDown, result.Status)
		require.Equal(t, `Acme Status: "API latency"`, outputError(result))
	})

	t.Run("title is a fallback", func(t *testing.T) {
		t.Parallel()

		body := uptimeFixture(t, func(data map[string]any) {
			down(data)
			data["active_incidents"] = []any{map[string]any{"title": "Maintenance overrun"}}
		})

		result := run(t, uptimeConfig(uptimeServer(t, http.StatusOK, body)))
		require.Contains(t, outputError(result), "Maintenance overrun")
	})

	t.Run("unexpected shape is ignored", func(t *testing.T) {
		t.Parallel()

		body := uptimeFixture(t, func(data map[string]any) {
			down(data)
			data["active_incidents"] = []any{"just a string", 42, map[string]any{"name": 12}, nil}
		})

		result := run(t, uptimeConfig(uptimeServer(t, http.StatusOK, body)))
		require.Equal(t, checkerdef.StatusDown, result.Status)
		require.Equal(t, "Acme Status: Service disruption", outputError(result))
	})
}
