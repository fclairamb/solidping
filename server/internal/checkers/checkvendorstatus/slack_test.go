package checkvendorstatus

import (
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkers/checkhttp"
	"github.com/fclairamb/solidping/server/internal/checkers/checkvendorstatus/config"
)

const slackRoute = "/api/v2.0.0/current"

func slackConfig(url string, components ...string) *VendorStatusConfig {
	return &VendorStatusConfig{URL: url, Format: config.FormatSlack, Components: components}
}

func slackServer(t *testing.T, body string) string {
	t.Helper()

	server, _ := serveRoutes(t, map[string]route{slackRoute: {http.StatusOK, jsonType, body}})

	return server.URL
}

func slackWith(t *testing.T, kind, status string) string {
	t.Helper()

	return strings.NewReplacer(`"type": "incident"`, `"type": "`+kind+`"`,
		`"status": "active",
      "url"`, `"status": "`+status+`",
      "url"`).Replace(readFixture(t, "slack-acme.json"))
}

func TestSlackTypes(t *testing.T) {
	t.Parallel()

	tests := []struct {
		kind string
		want checkerdef.Status
	}{
		{"outage", checkerdef.StatusDown},
		{"incident", checkerdef.StatusWarning},
		{"notice", checkerdef.StatusUp},
		{"mystery", checkerdef.StatusError},
	}

	for _, tt := range tests {
		url := slackServer(t, slackWith(t, tt.kind, "active"))
		require.Equal(t, tt.want, run(t, slackConfig(url)).Status, tt.kind)
		require.Equal(t, tt.want, run(t, slackConfig(url, "Messaging")).Status, tt.kind)
		// A service that no incident lists is up.
		require.Equal(t, checkerdef.StatusUp, run(t, slackConfig(url, "Files")).Status, tt.kind)
	}
}

func TestSlackResolvedIsIgnored(t *testing.T) {
	t.Parallel()

	// Positive control: the same incident, active, is a warning.
	active := run(t, slackConfig(slackServer(t, slackWith(t, "incident", "active"))))
	require.Equal(t, checkerdef.StatusWarning, active.Status)
	require.Contains(t, outputError(active), "Acme messages are delayed")
	require.Contains(t, outputError(active), "https://slack-status.com/2026-11/abc123")

	resolved := run(t, slackConfig(slackServer(t, slackWith(t, "outage", "resolved")), "Messaging"))
	require.Equal(t, checkerdef.StatusUp, resolved.Status)

	unknown := run(t, slackConfig(slackServer(t, slackWith(t, "outage", "paused"))))
	require.Equal(t, checkerdef.StatusError, unknown.Status)
}

func TestSlackNoIncident(t *testing.T) {
	t.Parallel()

	url := slackServer(t, `{"status":"ok","active_incidents":[]}`)
	require.Equal(t, checkerdef.StatusUp, run(t, slackConfig(url)).Status)
	// A watched service is never "missing": nothing lists it.
	require.Equal(t, checkerdef.StatusUp, run(t, slackConfig(url, "Messaging")).Status)
}

func TestSlackBadDocumentsAreErrors(t *testing.T) {
	t.Parallel()

	for name, r := range map[string]route{
		"not json":   {http.StatusOK, "text/html", "<html></html>"},
		"wrong json": {http.StatusOK, jsonType, `{"result": {}}`},
		"no list":    {http.StatusOK, jsonType, `{"status":"ok"}`},
		"http 500":   {http.StatusInternalServerError, "text/plain", "boom"},
	} {
		server, _ := serveRoutes(t, map[string]route{slackRoute: r})
		require.Equal(t, checkerdef.StatusError, run(t, slackConfig(server.URL)).Status, name)
	}
}

func TestSlackHostAndListing(t *testing.T) {
	t.Parallel()

	for _, rawURL := range []string{"https://slack-status.com", "https://status.slack.com/"} {
		require.Equal(t, config.FormatSlack, config.HostFormat(rawURL), rawURL)
	}

	require.Equal(t, "https://slack-status.com", slackBase("https://status.slack.com"))
	require.Equal(t, "http://127.0.0.1:1", slackBase("http://127.0.0.1:1"))

	outcome, err := fetchListing(t.Context(), &checkhttp.HTTPChecker{}, "https://slack-status.com", "")
	require.NoError(t, err)
	require.NotNil(t, outcome.summary)
	require.Equal(t, config.FormatSlack, outcome.format)

	ids := make([]string, 0, len(outcome.summary.Components))
	for _, component := range outcome.summary.Components {
		ids = append(ids, component.ID)
	}

	require.Contains(t, ids, "Messaging")
	require.True(t, config.SlackComponentPattern.MatchString("Login/SSO"))
	require.False(t, config.SlackComponentPattern.MatchString("../x"))
}
