package exporters_test

import (
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"unicode"

	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"github.com/fclairamb/solidping/server/internal/handlers/checks"
	"github.com/fclairamb/solidping/server/internal/handlers/checks/exporters"
	"github.com/fclairamb/solidping/server/internal/handlers/checks/importers"
)

func exportYAML(t *testing.T, doc *checks.ExportDocument) (string, *exporters.GatusResult) {
	t.Helper()

	r := require.New(t)

	res, err := exporters.ToGatus(doc)
	r.NoError(err)

	out, err := exporters.RenderGatusYAML(res, doc.Organization)
	r.NoError(err)

	return string(out), res
}

// TestGatusRoundTrip imports the Gatus fixture, exports it back to Gatus and
// imports that again: every endpoint must come back with the same settings.
func TestGatusRoundTrip(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	input, err := os.ReadFile("../importers/testdata/gatus-config.yaml")
	r.NoError(err)

	converter := &importers.GatusConverter{}

	first, err := converter.Convert(input)
	r.NoError(err)

	out, _ := exportYAML(t, first.Document)

	second, err := converter.Convert([]byte(out))
	r.NoError(err, out)

	byName := map[string]checks.ExportCheck{}
	for _, check := range second.Document.Checks {
		byName[check.Name] = check
	}

	for _, want := range first.Document.Checks {
		if want.Type == "ssl" || want.Type == "domain" {
			continue // re-imported as a tcp/http endpoint plus a dedicated check
		}

		got, ok := byName[want.Name]
		r.True(ok, "missing %q after the round trip:\n%s", want.Name, out)
		r.Equal(want.Type, got.Type, want.Name)
		r.Equal(want.Group, got.Group, want.Name)
		r.Equal(want.Enabled, got.Enabled, want.Name)
		r.Equal(want.Period, got.Period, want.Name)
		r.Equal(equivalentConfig(want.Config), got.Config, want.Name)
	}

	r.Contains(byName, "back-end-ssl-ssl")
	r.Equal("ssl", byName["back-end-ssl-ssl"].Type)
	r.Equal("domain", byName["marketing site-domain-domain"].Type)
}

// equivalentConfig rewrites a config into the form the exported conditions
// re-import as. Gatus has no "2XX" status pattern (the export writes a range,
// which is SolidPing's default) and no "contains" (the export writes a
// pat(*value*) glob, which re-imports as a regex).
func equivalentConfig(cfg map[string]any) map[string]any {
	out := make(map[string]any, len(cfg))
	for k, v := range cfg {
		out[k] = v
	}

	if codes, ok := out["expected_status_codes"].([]any); ok && len(codes) == 1 && codes[0] == "2XX" {
		delete(out, "expected_status_codes")
	}

	for from, to := range map[string]string{"body_expect": "body_pattern", "body_reject": "body_pattern_reject"} {
		if v, ok := out[from].(string); ok {
			delete(out, from)
			out[to] = "^.*" + regexp.QuoteMeta(v) + ".*$"
		}
	}

	return out
}

func TestGatusExportMapping(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	doc := &checks.ExportDocument{
		Organization: "acme",
		Checks: []checks.ExportCheck{
			{
				Name: "API", Slug: "api", Type: "http", Enabled: true, Period: "00:00:30", Group: "core",
				Config: map[string]any{
					"url": "https://api.acme.com/health", "method": "GET", "timeout": "10s",
					"expected_status_codes": []any{"200", "3XX"},
					"body_pattern":          "a(b|c)",
					"headers_pattern":       map[string]any{"X": "y"},
				},
			},
			{
				Name: "Default status", Slug: "default", Type: "http", Enabled: true, Period: "00:01:00",
				Config: map[string]any{"url": "https://acme.com"},
			},
			{
				Name: "Cert", Slug: "cert", Type: "ssl", Enabled: false, Period: "06:00:00",
				Config: map[string]any{"host": "acme.com", "criticalDays": float64(7), "warningDays": float64(14)},
			},
			{
				Name: "Domain", Slug: "domain", Type: "domain", Enabled: true, Period: "00:01:00",
				Config: map[string]any{"domain": "acme.com", "thresholdDays": float64(30)},
			},
			{
				Name: "Cron", Slug: "cron", Type: "heartbeat", Enabled: true, Period: "01:00:00",
			},
			{
				Name: "Login flow", Slug: "login", Type: "browser", Enabled: true, Period: "00:05:00",
			},
		},
		Channels: []checks.ExportChannel{{}},
	}

	out, res := exportYAML(t, doc)

	var cfg exporters.GatusConfig
	r.NoError(yaml.Unmarshal([]byte(out), &cfg))
	r.Len(cfg.Endpoints, 4)
	r.Len(cfg.ExternalEndpoints, 1)

	api := cfg.Endpoints[0]
	r.Equal("API", api.Name)
	r.Equal("core", api.Group)
	r.Equal("30s", api.Interval)
	r.Empty(api.Method)
	r.Equal("10s", api.Client.Timeout)
	r.Len(api.Conditions, 1)
	r.Contains(api.Conditions[0], "[STATUS] == any(200, 300, 301,")

	r.Equal([]string{"[STATUS] >= 200", "[STATUS] < 300"}, cfg.Endpoints[1].Conditions)

	cert := cfg.Endpoints[2]
	r.Equal("tls://acme.com:443", cert.URL)
	r.NotNil(cert.Enabled)
	r.False(*cert.Enabled)
	r.Equal([]string{"[CONNECTED] == true", "[CERTIFICATE_EXPIRATION] > 168h"}, cert.Conditions)

	domain := cfg.Endpoints[3]
	r.Equal("5m", domain.Interval)
	r.Equal([]string{"[DOMAIN_EXPIRATION] > 720h"}, domain.Conditions)

	r.Equal("CHANGE-ME", cfg.ExternalEndpoints[0].Token)

	r.Contains(out, "# Gatus configuration written by `sp checks export --format gatus`")
	joined := strings.Join(res.Warnings, "\n")

	r.Contains(joined, `"login": skipped: browser checks have no Gatus equivalent`)
	r.Contains(joined, `"body_pattern" "a(b|c)" dropped`)
	r.Contains(joined, "headers_pattern")
	r.Contains(joined, "1 notification channel(s)")
}

func TestGatusExportNothing(t *testing.T) {
	t.Parallel()

	_, err := exporters.ToGatus(&checks.ExportDocument{
		Checks: []checks.ExportCheck{{Name: "x", Slug: "x", Type: "browser"}},
	})
	require.ErrorIs(t, err, exporters.ErrNothingToExport)
}

// TestGatusExportLineBreakInjection checks that a config key carrying a YAML
// line break cannot end the header comment and inject a root key.
func TestGatusExportLineBreakInjection(t *testing.T) {
	t.Parallel()

	for _, brk := range []string{"\r", "\u0085", "\u2028", "\u2029"} {
		t.Run(strconv.QuoteToASCII(brk), func(t *testing.T) {
			t.Parallel()

			r := require.New(t)

			doc := &checks.ExportDocument{
				Organization: "acme" + brk + "org: x",
				Checks: []checks.ExportCheck{{
					Name: "API", Slug: "api", Type: "http", Enabled: true, Period: "00:00:30",
					Config: map[string]any{
						"url":                        "https://api.acme.com/health",
						"x" + brk + "injected: true": "v",
					},
				}},
			}

			out, _ := exportYAML(t, doc)

			var root map[string]any
			r.NoError(yaml.Unmarshal([]byte(out), &root))
			r.NotContains(root, "injected")
			r.Len(root, 1)
			r.Contains(root, "endpoints")
			assertCommentHeaderClean(t, out)
		})
	}
}

// TestGatusRenderSanitizesWarnings feeds raw warnings straight to the renderer:
// the comment sanitizer is the guard, whatever the warning holds.
func TestGatusRenderSanitizesWarnings(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	res := &exporters.GatusResult{
		Config: exporters.GatusConfig{Endpoints: []exporters.GatusEndpoint{{Name: "a", URL: "https://acme.com"}}},
		Warnings: []string{
			"cr\rmaintenance: {enabled: true}",
			"nel\u0085a: 1", "ls\u2028b: 2", "ps\u2029c: 3", "lf\nd: 4", "bom\ufeffe", "bell\af",
		},
	}

	out, err := exporters.RenderGatusYAML(res, "acme")
	r.NoError(err)

	var root map[string]any
	r.NoError(yaml.Unmarshal(out, &root))
	r.Equal([]string{"endpoints"}, mapKeys(root))
	r.Contains(string(out), "#   - cr maintenance: {enabled: true}\n")
	assertCommentHeaderClean(t, string(out))
}

func TestGatusExportUnknownKeyWarning(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	doc := &checks.ExportDocument{
		Checks: []checks.ExportCheck{{
			Name: "API", Slug: "api", Type: "http", Enabled: true, Period: "00:00:30",
			Config: map[string]any{"url": "https://api.acme.com/health", "fooBar": "v"},
		}},
	}

	out, res := exportYAML(t, doc)

	r.Contains(strings.Join(res.Warnings, "\n"),
		`"api": settings with no Gatus equivalent were dropped: "fooBar"`)

	var cfg exporters.GatusConfig
	r.NoError(yaml.Unmarshal([]byte(out), &cfg))
	r.Len(cfg.Endpoints, 1)
	r.Equal("https://api.acme.com/health", cfg.Endpoints[0].URL)
}

func mapKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}

	return keys
}

// assertCommentHeaderClean checks that the lines before the first YAML line
// hold no line-break, control or format rune.
func assertCommentHeaderClean(t *testing.T, out string) {
	t.Helper()

	for _, line := range strings.Split(out, "\n") {
		if line != "" && !strings.HasPrefix(line, "#") {
			return
		}

		for _, r := range line {
			require.False(t, unicode.IsControl(r) || unicode.Is(unicode.Cf, r) ||
				r == '\u0085' || r == '\u2028' || r == '\u2029', "header rune %U in %q", r, line)
		}
	}
}
