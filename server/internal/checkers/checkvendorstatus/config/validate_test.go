package config_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkers/checkvendorstatus/config"
)

func validate(raw map[string]any) (*checkerdef.CheckSpec, error) {
	spec := &checkerdef.CheckSpec{Config: raw}

	return spec, config.ValidateSpec(spec)
}

func TestHTTPIsRejected(t *testing.T) {
	t.Parallel()

	_, err := validate(map[string]any{"url": "http://www.githubstatus.com"})
	require.Error(t, err)
}

func TestURLRequired(t *testing.T) {
	t.Parallel()

	_, err := validate(map[string]any{})
	require.Error(t, err)
}

func TestURLIsNormalized(t *testing.T) {
	t.Parallel()

	for _, raw := range []string{
		"https://www.githubstatus.com/",
		"https://www.githubstatus.com/api/v2/summary.json",
		"https://www.githubstatus.com/api/v2/components.json",
	} {
		spec, err := validate(map[string]any{"url": raw})
		require.NoError(t, err, raw)
		require.Equal(t, "https://www.githubstatus.com", spec.Config["url"], raw)
	}
}

func TestDefaultNameAndSlug(t *testing.T) {
	t.Parallel()

	spec, err := validate(map[string]any{"url": "https://www.githubstatus.com"})
	require.NoError(t, err)
	require.Equal(t, "www.githubstatus.com status", spec.Name)
	require.Equal(t, "vendor-www-githubstatus-com", spec.Slug)

	spec, err = validate(map[string]any{"url": "https://www.githubstatus.com", "provider": "github"})
	require.NoError(t, err)
	require.Equal(t, "GitHub status", spec.Name)
}

func TestComponentsValidation(t *testing.T) {
	t.Parallel()

	_, err := validate(map[string]any{"url": "https://x.acme.com", "components": []any{"a", ""}})
	require.Error(t, err)

	_, err = validate(map[string]any{"url": "https://x.acme.com", "components": "a"})
	require.Error(t, err)
}

func TestRoundTrip(t *testing.T) {
	t.Parallel()

	cfg := &config.VendorStatusConfig{}
	require.NoError(t, cfg.FromMap(map[string]any{
		"url": "https://x.acme.com", "components": []any{"a", "b"}, "provider": "acme",
	}))

	again := &config.VendorStatusConfig{}
	require.NoError(t, again.FromMap(cfg.GetConfig()))
	require.Equal(t, cfg, again)
}

func TestFormatValues(t *testing.T) {
	t.Parallel()

	for _, format := range []string{
		"", "statuspage", "uptime-com", "instatus", "better-stack", "gatus", "cachet", "uptime-kuma",
	} {
		_, err := validate(map[string]any{"url": "https://status.acme.com", "format": format})
		require.NoError(t, err, format)
	}

	_, err := validate(map[string]any{"url": "https://status.acme.com", "format": "rss"})
	require.Error(t, err)

	_, err = validate(map[string]any{"url": "https://status.acme.com", "format": 3})
	require.Error(t, err)
}

func TestUptimeComSuffixIsStripped(t *testing.T) {
	t.Parallel()

	for _, raw := range []string{
		"https://status.acme.com/statuspage/acme",
		"https://status.acme.com/statuspage/acme/",
		"https://status.acme.com/statuspage/acme/ajax",
	} {
		spec, err := validate(map[string]any{"url": raw})
		require.NoError(t, err, raw)
		require.Equal(t, "https://status.acme.com", spec.Config["url"], raw)
		require.Equal(t, "acme", spec.Config["pageSlug"], raw)
	}

	spec, err := validate(map[string]any{"url": "https://uptime.com/statuspage/acme"})
	require.NoError(t, err)
	require.Equal(t, "https://uptime.com", spec.Config["url"])

	spec, err = validate(map[string]any{"url": "https://status.acme.com/api/v2/summary.json"})
	require.NoError(t, err)
	require.Equal(t, "https://status.acme.com", spec.Config["url"])
	require.NotContains(t, spec.Config, "pageSlug")
}

func TestBadSlugIsRejected(t *testing.T) {
	t.Parallel()

	_, err := validate(map[string]any{"url": "https://status.acme.com", "pageSlug": "../x"})
	require.Error(t, err)
}

func TestProviderMustBeInCatalog(t *testing.T) {
	t.Parallel()

	_, err := validate(map[string]any{"url": "https://status.acme.com", "provider": "uptime.com"})
	require.Error(t, err)

	var cfgErr *checkerdef.ConfigError
	require.ErrorAs(t, err, &cfgErr)
	require.Equal(t, "provider", cfgErr.Parameter)

	_, err = validate(map[string]any{"url": "https://www.githubstatus.com", "provider": "github"})
	require.NoError(t, err)

	_, err = validate(map[string]any{"url": "https://status.acme.com", "provider": ""})
	require.NoError(t, err)
}

func TestPageSlugPatternPerFormat(t *testing.T) {
	t.Parallel()

	tests := []struct {
		format, slug string
		ok           bool
	}{
		{"status-io", "51f6f2088643809b7200000d", true},
		{"status-io", "51F6F2088643809B7200000D", false},
		{"status-io", "../x", false},
		{"uptimerobot", "MQWpGhqM", true},
		{"uptimerobot", "a/b", false},
		{"statuspal", "acme@eu", true},
		{"statuspal", "acme@io", true},
		{"statuspal", "acme", false},
		{"statuspal", "acme@us", false},
		{"statuspal", "../x@eu", false},
		{"uptime-com", "acme", true},
		{"uptime-com", "a b", false},
	}

	for _, tt := range tests {
		_, err := validate(map[string]any{"url": "https://status.acme.test", "format": tt.format, "pageSlug": tt.slug})
		require.Equal(t, tt.ok, err == nil, tt.format+" "+tt.slug)
	}

	for _, format := range []string{"status-io", "uptimerobot", "statuspal"} {
		_, err := validate(map[string]any{"url": "https://status.acme.test", "format": format})
		require.NoError(t, err, format)
	}
}

func TestUptimeKumaSuffixIsStripped(t *testing.T) {
	t.Parallel()

	for _, raw := range []string{"https://status.acme.com/status/acme", "https://status.acme.com/status/acme/"} {
		spec, err := validate(map[string]any{"url": raw})
		require.NoError(t, err, raw)
		require.Equal(t, "https://status.acme.com", spec.Config["url"], raw)
		require.Equal(t, "acme", spec.Config["pageSlug"], raw)
	}

	spec, err := validate(map[string]any{"url": "https://status.acme.com"})
	require.NoError(t, err)
	require.NotContains(t, spec.Config, "pageSlug")
	require.Equal(t, "https://status.acme.com", config.NormalizeURL("https://status.acme.com/status/acme"))
}

func TestComponentIDShapePerHostFormat(t *testing.T) {
	t.Parallel()

	tests := []struct {
		url, format, id string
		ok              bool
	}{
		{"https://status.cloud.google.com", "", "9CcrhHUcFevXPSVaSxkf", true},
		{"https://status.cloud.google.com", "", "9CcrhHUcFevXPSVaSxkf@europe-west1", true},
		{"https://status.cloud.google.com", "", "9CcrhHUcFevXPSVaSxkf@global", true},
		{"https://status.cloud.google.com", "", "Cloud Run", false},
		{"https://status.cloud.google.com", "", "9CcrhHUcFevXPSVaSxkf@", false},
		{"https://status.cloud.google.com", "", "../x", false},
		{"https://status.acme.test", "google-cloud", "Cloud Run", false},
		{"https://health.aws.amazon.com", "", "ec2-us-east-1", true},
		{"https://health.aws.amazon.com", "", "us-east-1", true},
		{"https://status.aws.amazon.com", "", "EC2", false},
		{"https://status.acme.test", "aws", "a b", false},
		{"https://status.acme.test", "", "any id at all", true},
	}

	for _, tt := range tests {
		cfg := map[string]any{"url": tt.url, "components": []any{tt.id}}
		if tt.format != "" {
			cfg["format"] = tt.format
		}

		_, err := validate(cfg)
		require.Equal(t, tt.ok, err == nil, tt.url+" "+tt.id)
	}
}

func TestNormalizeURLKeepsFeedPath(t *testing.T) {
	t.Parallel()

	feed := "https://azure.status.microsoft/en-us/status/feed/"
	require.Equal(t, feed, config.NormalizeURLFor(feed, config.FormatFeed))
	require.Equal(t, "https://acme.test/atom.xml",
		config.NormalizeURLFor(" https://acme.test/atom.xml ", config.FormatFeed))
	// A catalog feed keeps its path before the format is stored.
	require.Equal(t, feed, config.NormalizeURLFor(feed, ""))
	// Any other format still strips it.
	require.Equal(t, "https://www.githubstatus.com",
		config.NormalizeURLFor("https://www.githubstatus.com/api/v2/summary.json", ""))
	require.Equal(t, "https://acme.test/feed", config.NormalizeURLFor("https://acme.test/feed/", ""))

	spec, err := validate(map[string]any{"url": "https://acme.test/status/feed.xml", "format": "feed"})
	require.NoError(t, err)
	require.Equal(t, "https://acme.test/status/feed.xml", spec.Config["url"])
	require.Empty(t, spec.Config["pageSlug"])

	_, err = validate(map[string]any{"url": "https://acme.test/feed.xml", "format": "feed", "components": []any{"x"}})
	require.Error(t, err)
}

func TestSlackComponents(t *testing.T) {
	t.Parallel()

	_, err := validate(map[string]any{"url": "https://slack-status.com", "components": []any{"Messaging", "Login/SSO"}})
	require.NoError(t, err)

	_, err = validate(map[string]any{"url": "https://slack-status.com", "components": []any{"../etc"}})
	require.Error(t, err)
}
