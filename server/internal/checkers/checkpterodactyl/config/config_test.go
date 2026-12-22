package config

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
)

func TestFromMapAndGetConfig(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	cfg := &PterodactylConfig{}
	r.NoError(cfg.FromMap(map[string]any{
		"url": " https://panel.acme.com/ ", "apiKey": "ptlc_x", "server": "1a2b3c4d",
		"maxCpuPercent": float64(80), "maxMemoryPercent": 90, "timeout": "5s",
	}))
	r.Equal("https://panel.acme.com/", cfg.URL)
	r.Equal("https://panel.acme.com", cfg.BaseURL())
	r.Equal("panel.acme.com", cfg.PanelHost())
	r.Equal(80, cfg.MaxCPUPercent)
	r.Equal(90, cfg.MaxMemoryPercent)
	r.Equal(5*time.Second, cfg.ResolveTimeout())
	r.NoError(cfg.Validate())

	r.Equal(map[string]any{
		"url": "https://panel.acme.com/", "apiKey": "ptlc_x", "server": "1a2b3c4d",
		"maxCpuPercent": 80, "maxMemoryPercent": 90, "timeout": "5s",
	}, cfg.GetConfig())

	r.Equal([]string{"apiKey"}, cfg.SecretFields())
	r.Equal([]string{"url"}, cfg.TargetFields())

	empty := &PterodactylConfig{}
	r.Equal(defaultTimeout, empty.ResolveTimeout())
	r.Equal(map[string]any{"url": ""}, empty.GetConfig())
	r.Empty((&PterodactylConfig{URL: "://bad"}).PanelHost())
}

func TestFromMapErrors(t *testing.T) {
	t.Parallel()

	for name, input := range map[string]map[string]any{
		"url not a string":    {"url": 1},
		"fractional percent":  {"maxCpuPercent": 1.5},
		"percent not number":  {"maxDiskPercent": "10"},
		"bad timeout":         {"timeout": "soon"},
		"timeout not string":  {"timeout": 5},
		"server not a string": {"server": true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			require.Error(t, (&PterodactylConfig{}).FromMap(input))
		})
	}
}

func TestValidate(t *testing.T) {
	t.Parallel()

	valid := func() *PterodactylConfig {
		return &PterodactylConfig{URL: "https://panel.acme.com", APIKey: "ptlc_x"}
	}

	cases := map[string]struct {
		mutate func(c *PterodactylConfig)
		key    string
	}{
		"missing url":     {func(c *PterodactylConfig) { c.URL = "" }, KeyURL},
		"ftp url":         {func(c *PterodactylConfig) { c.URL = "ftp://panel.acme.com" }, KeyURL},
		"no host":         {func(c *PterodactylConfig) { c.URL = "https://" }, KeyURL},
		"credentials":     {func(c *PterodactylConfig) { c.URL = "https://a:b@panel.acme.com" }, KeyURL},
		"query":           {func(c *PterodactylConfig) { c.URL = "https://panel.acme.com/?x=1" }, KeyURL},
		"missing key":     {func(c *PterodactylConfig) { c.APIKey = "" }, KeyAPIKey},
		"bad server":      {func(c *PterodactylConfig) { c.Server = "../etc" }, KeyServer},
		"percent too big": {func(c *PterodactylConfig) { c.MaxDiskPercent = 101 }, KeyMaxDiskPercent},
		"negative":        {func(c *PterodactylConfig) { c.MaxCPUPercent = -1 }, KeyMaxCPUPercent},
		"timeout too big": {func(c *PterodactylConfig) { c.Timeout = time.Minute }, keyTimeout},
		"timeout <0":      {func(c *PterodactylConfig) { c.Timeout = -time.Second }, keyTimeout},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			cfg := valid()
			tc.mutate(cfg)
			err := cfg.Validate()
			require.Error(t, err)
			require.Contains(t, err.Error(), tc.key)
		})
	}
}

func TestValidateSpec(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	spec := &checkerdef.CheckSpec{Config: map[string]any{"url": "https://panel.acme.com:8443", "apiKey": "ptlc_x"}}
	r.NoError(ValidateSpec(spec))
	r.Equal("Pterodactyl panel.acme.com", spec.Name)
	r.Equal("pterodactyl-panel-acme-com", spec.Slug)

	spec = &checkerdef.CheckSpec{Config: map[string]any{
		"url": "https://panel.acme.com", "apiKey": "ptlc_x", "server": "1A2B3C4D",
	}}
	r.NoError(ValidateSpec(spec))
	r.Equal("Pterodactyl panel.acme.com · 1A2B3C4D", spec.Name)
	r.Equal("pterodactyl-panel-acme-com-1a2b3c4d", spec.Slug)

	spec = &checkerdef.CheckSpec{Name: "Mine", Slug: "mine", Config: map[string]any{
		"url": "https://panel.acme.com", "apiKey": "ptlc_x",
	}}
	r.NoError(ValidateSpec(spec))
	r.Equal("Mine", spec.Name)
	r.Equal("mine", spec.Slug)

	long := "https://" + strings.Repeat("a", 60) + ".acme.com"
	spec = &checkerdef.CheckSpec{Config: map[string]any{"url": long, "apiKey": "ptlc_x"}}
	r.NoError(ValidateSpec(spec))
	r.LessOrEqual(len(spec.Slug), 50)
	r.False(strings.HasSuffix(spec.Slug, "-"))

	r.Error(ValidateSpec(&checkerdef.CheckSpec{Config: map[string]any{"url": 1}}))
	r.Error(ValidateSpec(&checkerdef.CheckSpec{Config: map[string]any{"url": "https://panel.acme.com"}}))
	r.Equal("pterodactyl", defaultSlug("", ""))
}

func TestValidServerIdentifier(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	r.True(ValidServerIdentifier("1a2b3c4d"))
	r.True(ValidServerIdentifier("1a2b3c4d-0000-0000-0000-000000000001"))
	r.False(ValidServerIdentifier(""))
	r.False(ValidServerIdentifier("a/b"))
	r.False(ValidServerIdentifier(strings.Repeat("a", 65)))
}
