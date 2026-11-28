package checktypes

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
)

const uptimeAjax = `{"error":null,"data":{"name":"Acme Status","components":[
 {"id":1,"is_group":false,"name":"Acme Website","status":"operational","subcomponents":[]},
 {"id":2,"is_group":true,"name":"Europe","status":"operational","subcomponents":[
  {"id":3,"is_group":false,"name":"Acme API [EU]","group":2,"status":"operational"}]}]}}`

// The components lookup detects an Uptime.com page, lists its leaf components
// and returns the format and slug for the form to store.
func TestVendorComponentsOnUptimeComPage(t *testing.T) {
	t.Parallel()

	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			_, _ = w.Write([]byte(`<script>{"public_url": "/statuspage/acme"}</script>`))
		case "/statuspage/acme/ajax":
			_, _ = w.Write([]byte(uptimeAjax))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(page.Close)

	handler := NewHandler(nil, &config.Config{})
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(`{"url":"`+page.URL+`"}`))
	rec := httptest.NewRecorder()

	require.NoError(t, handler.ListVendorStatusComponents(rec, req))
	require.Equal(t, http.StatusOK, rec.Code)
	require.JSONEq(t, `{"format":"uptime-com","pageSlug":"acme","data":[
		{"id":"1","name":"Acme Website"},{"id":"3","name":"Acme API [EU]","group":"Europe"}]}`, rec.Body.String())

	notAPage := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(notAPage.Close)

	rec = httptest.NewRecorder()
	body := strings.NewReader(`{"url":"` + notAPage.URL + `"}`)
	req = httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", body)

	require.NoError(t, handler.ListVendorStatusComponents(rec, req))
	require.Equal(t, http.StatusBadRequest, rec.Code)
	require.Contains(t, rec.Body.String(), "VALIDATION_ERROR")
	require.Contains(t,
		rec.Body.String(),
		"not a supported status page (Statuspage v2, Uptime.com, Instatus, Better Stack, "+
			"Status.io, UptimeRobot, Statuspal, Gatus, Cachet, Uptime Kuma, Google Cloud, AWS, Slack or an RSS/Atom feed)",
	)

	// An unreachable page stays a gateway error.
	gone := httptest.NewServer(http.NotFoundHandler())
	goneURL := gone.URL
	gone.Close()

	rec = httptest.NewRecorder()
	req = httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(`{"url":"`+goneURL+`"}`))

	require.NoError(t, handler.ListVendorStatusComponents(rec, req))
	require.Equal(t, http.StatusBadGateway, rec.Code)
}

// The components lookup detects Instatus and Better Stack pages.
func TestVendorComponentsOnInstatusAndBetterStackPages(t *testing.T) {
	t.Parallel()

	tests := map[string]struct{ path, body, want string }{
		"instatus": {
			"/v2/components.json",
			`{"components":[{"id":"c1","name":"Acme API","status":"OPERATIONAL","group":{"id":"g1","name":"Core"}}]}`,
			`{"format":"instatus","data":[{"id":"c1","name":"Acme API","group":"Core"}]}`,
		},
		"better-stack": {
			"/index.json",
			`{"data":{"type":"status_page","attributes":{"company_name":"Acme"}},"included":[` +
				`{"id":"7","type":"status_page_resource","attributes":{"public_name":"Acme API","status":"operational"}}]}`,
			`{"format":"better-stack","data":[{"id":"7","name":"Acme API"}]}`,
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != tt.path {
					http.NotFound(w, r)

					return
				}

				_, _ = w.Write([]byte(tt.body))
			}))
			t.Cleanup(page.Close)

			handler := NewHandler(nil, &config.Config{})
			req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(`{"url":"`+page.URL+`"}`))
			rec := httptest.NewRecorder()

			require.NoError(t, handler.ListVendorStatusComponents(rec, req))
			require.Equal(t, http.StatusOK, rec.Code)
			require.JSONEq(t, tt.want, rec.Body.String())
		})
	}
}
