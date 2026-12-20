package importers

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// headerCase builds one importer's HTTP config from a source monitor carrying
// the given headers.
type headerCase struct {
	name  string
	build func(t *testing.T, headers map[string]string, warn *warnings) map[string]any
}

func headerCases() []headerCase {
	return []headerCase{
		{"uptime kuma", func(t *testing.T, headers map[string]string, warn *warnings) map[string]any {
			t.Helper()
			raw, err := json.Marshal(headers)
			require.NoError(t, err)

			monitor := &kumaMonitor{Name: "api", URL: "https://acme.example/api", Headers: string(raw)}

			return (&UptimeKumaConverter{}).httpConfig(monitor, "", warn)
		}},
		{"gatus", func(t *testing.T, headers map[string]string, warn *warnings) map[string]any {
			t.Helper()
			endpoint := &gatusEndpoint{Name: "api", URL: "https://acme.example/api", Headers: headers}

			return gatusHTTPConfig(endpoint, "", "api", warn)
		}},
		{"better stack", func(t *testing.T, headers map[string]string, warn *warnings) map[string]any {
			t.Helper()
			list := make([]map[string]string, 0, len(headers))
			for name, value := range headers {
				list = append(list, map[string]string{"name": name, "value": value})
			}

			raw, err := json.Marshal(map[string]any{"url": "https://acme.example/api", "request_headers": list})
			require.NoError(t, err)

			var monitor betterStackMonitor
			require.NoError(t, json.Unmarshal(raw, &monitor))

			return betterStackHTTPConfig(&monitor, "", "api", warn)
		}},
		{"pingdom", func(t *testing.T, headers map[string]string, warn *warnings) map[string]any {
			t.Helper()

			return pingdomHTTPConfig("acme.example", &pingdomSettings{RequestHeaders: headers}, "api", warn)
		}},
	}
}

func secretHeaderWarnings(warn *warnings) []string {
	var out []string

	for _, w := range warn.list {
		if strings.Contains(w.Message, "stored as a secret header") {
			out = append(out, w.Message)
		}
	}

	return out
}

// TestImportersKeepCredentialHeadersSecret covers GHSA-jccr-gw48-wq9m §2: an
// Authorization header never lands in the plain config any member can read.
func TestImportersKeepCredentialHeadersSecret(t *testing.T) {
	t.Parallel()

	for _, tc := range headerCases() {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)

			warn := &warnings{}
			cfg := tc.build(t, map[string]string{
				"Authorization": "Bearer x",
				"Accept":        "application/json",
			}, warn)

			r.Equal(map[string]any{"Authorization": "Bearer x"}, cfg["secretHeaders"])
			r.Equal(map[string]any{"Accept": "application/json"}, cfg["headers"])
			r.Equal([]string{"header Authorization was stored as a secret header"}, secretHeaderWarnings(warn))
		})
	}
}

// TestImportersLeavePlainHeadersPlain is the positive control.
func TestImportersLeavePlainHeadersPlain(t *testing.T) {
	t.Parallel()

	for _, tc := range headerCases() {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)

			warn := &warnings{}
			cfg := tc.build(t, map[string]string{"Accept": "application/json", "User-Agent": "acme"}, warn)

			r.NotContains(cfg, "secretHeaders")
			r.Equal(map[string]any{"Accept": "application/json", "User-Agent": "acme"}, cfg["headers"])
			r.Empty(secretHeaderWarnings(warn))
		})
	}
}

func TestIsSecretHeader(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	for _, name := range []string{
		"Authorization", "proxy-authorization", "Cookie", "X-Api-Key", "apikey", "Api_Key",
		"X-Auth-Token", "X-Client-Secret", "X-Password",
	} {
		r.True(isSecretHeader(name), name)
	}

	for _, name := range []string{"Accept", "Content-Type", "User-Agent", "X-Request-Id"} {
		r.False(isSecretHeader(name), name)
	}
}

func TestApplyImportedHeaders(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	// Empty names are dropped, non-string secret values are stringified, and
	// an empty source writes nothing.
	warn := &warnings{}
	cfg := map[string]any{}
	applyImportedHeaders(cfg, map[string]any{"": "x", "X-Api-Key": 42.0}, "api", "headers", warn)
	r.Equal(map[string]any{"secretHeaders": map[string]any{"X-Api-Key": "42"}}, cfg)

	empty := map[string]any{}
	applyImportedHeaders(empty, nil, "api", "headers", warn)
	r.Empty(empty)
}
