package exporters_test

import (
	"os"
	"regexp"
	"strings"
	"testing"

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
	r.Contains(joined, `body_pattern "a(b|c)" dropped`)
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
