package exporters_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/handlers/checks"
	"github.com/fclairamb/solidping/server/internal/handlers/checks/exporters"
)

func assertion(path, operator, value string) map[string]any {
	return map[string]any{"type": "assertion", "path": path, "operator": operator, "value": value}
}

// TestGatusExportCases covers one check per case: the endpoint it becomes, or
// the warning it raises.
func TestGatusExportCases(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		check      checks.ExportCheck
		conditions []string
		url        string
		warning    string
	}{
		{
			name: "json path assertions",
			check: checks.ExportCheck{Type: "http", Config: map[string]any{
				"url": "https://acme.com", "expected_status": json.Number("201"),
				"json_path_assertions": map[string]any{"type": "and", "children": []any{
					assertion("$.a", "neq", "1"), assertion("$.b", "gt", "1"), assertion("$.c", "gte", "1"),
					assertion("$.d", "lt", "1"), assertion("$.e", "lte", "1"), assertion("$.f", "exists", ""),
					assertion("$.g", "contains", "x"), assertion("$.h", "not_contains", "y"),
					assertion("$.i", "regex", "^a.*b$"), assertion("$.j", "regex", "a|b"),
					assertion("$..k", "eq", "1"), assertion("$.l", "bogus", "1"),
					map[string]any{"type": "assertion", "path": "$.m", "operator": "eq", "ignoreCase": true},
				}},
			}},
			conditions: []string{
				"[STATUS] == 201", "[BODY].a != 1", "[BODY].b > 1", "[BODY].c >= 1", "[BODY].d < 1",
				"[BODY].e <= 1", "has([BODY].f) == true", "[BODY].g == pat(*x*)", "[BODY].h != pat(*y*)",
				"[BODY].i == pat(a*b)",
			},
			warning: `JSONPath assertion on "$.j" ("regex") dropped`,
		},
		{
			name: "or assertion and bad status",
			check: checks.ExportCheck{Type: "http", Config: map[string]any{
				"url": "https://acme.com", "expected_status_codes": []any{"200", "abc"},
				"json_path_assertions": map[string]any{"type": "or", "children": []any{assertion("$.a", "eq", "1")}},
				"body_expect":          "ok", "method": "post", "verifySsl": true,
			}},
			conditions: []string{"[STATUS] == any(200)", "[BODY] == pat(*ok*)"},
			warning:    `expected status "abc" dropped`,
		},
		{
			name: "unreadable assertions",
			check: checks.ExportCheck{Type: "http", Config: map[string]any{
				"url": "https://acme.com", "json_path_assertions": "x",
			}},
			warning: "json_path_assertions dropped: unreadable",
		},
		{
			name: "single exact code",
			check: checks.ExportCheck{Type: "http", Config: map[string]any{
				"url": "https://acme.com", "expected_status_codes": []any{float64(204)},
			}},
			conditions: []string{"[STATUS] == 204"},
		},
		{
			name:    "http without url",
			check:   checks.ExportCheck{Type: "http", Config: map[string]any{}},
			warning: "skipped: the http check has no url",
		},
		{
			name:    "tcp without port",
			check:   checks.ExportCheck{Type: "tcp", Config: map[string]any{"host": "db"}},
			warning: "skipped: the tcp check has no host and port",
		},
		{
			name: "tcp with unmapped settings",
			check: checks.ExportCheck{Type: "tcp", Config: map[string]any{
				"host": "db", "port": "5432", "send_data": "PING", "tls_verify": false, "count": 0,
				"extra": []any{}, "more": map[string]any{}, "nil": nil, "n": 3, "list": []any{"a"},
			}},
			url:     "tcp://db:5432",
			warning: `settings with no Gatus equivalent were dropped: "list", "n", "send_data"`,
		},
		{
			name:       "icmp with timeout",
			check:      checks.ExportCheck{Type: "icmp", Config: map[string]any{"host": "gw", "timeout": "1m30s"}},
			url:        "icmp://gw",
			conditions: []string{"[CONNECTED] == true"},
		},
		{
			name:    "icmp without host",
			check:   checks.ExportCheck{Type: "icmp"},
			warning: "skipped: the icmp check has no host",
		},
		{
			name: "dns on the system resolver",
			check: checks.ExportCheck{Type: "dns", Config: map[string]any{
				"host": "acme.com", "expected_ips": []string{"1.2.3.4", "5.6.7.8"},
			}},
			url:     "8.8.8.8",
			warning: "Gatus compares the answer to a single value",
		},
		{
			name:    "dns without host",
			check:   checks.ExportCheck{Type: "dns", Config: map[string]any{}},
			warning: "skipped: the dns check has no host",
		},
		{
			name:    "ssh with a username",
			check:   checks.ExportCheck{Type: "ssh", Config: map[string]any{"host": "bastion", "username": "ops"}},
			url:     "ssh://bastion:22",
			warning: "SSH credentials are never exported",
		},
		{
			name:    "ssh without host",
			check:   checks.ExportCheck{Type: "ssh", Config: map[string]any{}},
			warning: "skipped: the ssh check has no host",
		},
		{
			name: "websocket",
			check: checks.ExportCheck{Type: "websocket", Config: map[string]any{
				"url": "wss://acme.com/ws", "send": "ping", "expect": "pong",
			}},
			url:        "wss://acme.com/ws",
			conditions: []string{"[CONNECTED] == true", "[BODY] == pat(*pong*)"},
		},
		{
			name:    "websocket without url",
			check:   checks.ExportCheck{Type: "websocket", Config: map[string]any{}},
			warning: "skipped: the websocket check has no url",
		},
		{
			name:       "ssl with defaults",
			check:      checks.ExportCheck{Type: "ssl", Config: map[string]any{"host": "acme.com", "port": 8443}},
			url:        "tls://acme.com:8443",
			conditions: []string{"[CONNECTED] == true", "[CERTIFICATE_EXPIRATION] > 720h"},
		},
		{
			name:    "ssl without host",
			check:   checks.ExportCheck{Type: "ssl", Config: map[string]any{}},
			warning: "skipped: the ssl check has no host",
		},
		{
			name:       "domain with defaults",
			check:      checks.ExportCheck{Type: "domain", Period: "06:00:00", Config: map[string]any{"domain": "acme.com"}},
			conditions: []string{"[DOMAIN_EXPIRATION] > 720h"},
		},
		{
			name:    "domain without domain",
			check:   checks.ExportCheck{Type: "domain", Config: map[string]any{}},
			warning: "skipped: the domain check has no domain",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)

			check := tc.check
			check.Name, check.Slug, check.Enabled = tc.name, "slug", true

			doc := &checks.ExportDocument{Checks: []checks.ExportCheck{
				check,
				{Name: "anchor", Slug: "anchor", Type: "icmp", Config: map[string]any{"host": "h"}},
			}}

			res, err := exporters.ToGatus(doc)
			r.NoError(err)

			if tc.warning != "" {
				r.Contains(strings.Join(res.Warnings, "\n"), tc.warning)
			}

			if tc.url == "" && tc.conditions == nil {
				return
			}

			endpoint := res.Config.Endpoints[0]
			if tc.url != "" {
				r.Equal(tc.url, endpoint.URL)
			}

			if tc.conditions != nil {
				r.Equal(tc.conditions, endpoint.Conditions)
			}
		})
	}
}

func TestGatusExportNamesAndHeartbeat(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	res, err := exporters.ToGatus(&checks.ExportDocument{
		MaintenanceWindows: []checks.ExportMaintenanceWindow{{}},
		Checks: []checks.ExportCheck{
			{Name: "Web", Slug: "web-1", Type: "icmp", Enabled: true, Config: map[string]any{"host": "a"}},
			{Name: "Web", Slug: "web-2", Type: "icmp", Enabled: true, Config: map[string]any{"host": "b"}},
			{Slug: "cron", Type: "heartbeat"},
			{Slug: "bad-period", Type: "icmp", Enabled: true, Period: "never", Config: map[string]any{"host": "c"}},
		},
	})
	r.NoError(err)

	r.Equal("Web", res.Config.Endpoints[0].Name)
	r.Equal("Web (web-2)", res.Config.Endpoints[1].Name)
	r.Equal("bad-period", res.Config.Endpoints[2].Name)
	r.Empty(res.Config.Endpoints[2].Interval)
	r.Equal("cron", res.Config.ExternalEndpoints[0].Name)
	r.NotNil(res.Config.ExternalEndpoints[0].Enabled)
	r.False(*res.Config.ExternalEndpoints[0].Enabled)
	r.Contains(strings.Join(res.Warnings, "\n"), "status pages and maintenance windows were not exported")

	out, err := exporters.RenderGatusYAML(res, "")
	r.NoError(err)
	r.True(strings.HasPrefix(string(out), "# Gatus configuration written by `sp checks export --format gatus`.\n"))
}
