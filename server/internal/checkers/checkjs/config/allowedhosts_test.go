package config_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	jsconfig "github.com/fclairamb/solidping/server/internal/checkers/checkjs/config"
)

func TestAllowedHostsParsingAndValidation(t *testing.T) {
	t.Parallel()

	valid := []string{"login.acme.com", "*.acme.com", "env:BASE_URL", "127.0.0.1", "::1", "[::1]", "ACME.com", "acme.com."}
	for _, entry := range valid {
		r := require.New(t)
		cfg := &jsconfig.JSConfig{}
		r.NoError(cfg.FromMap(map[string]any{"script": "return {status:'up'}", "allowedHosts": []any{entry}}), entry)
		r.NoError(cfg.Validate(), entry)
		r.Equal([]any{entry}, cfg.GetConfig()[jsconfig.FieldAllowedHosts])
	}

	invalid := map[string]string{
		"*":                "a bare *",
		"*.com":            "at least two labels",
		"*.10.0.0.1":       "at least two labels",
		"https://acme.com": "without a scheme",
		"acme.com/login":   "without a scheme",
		"acme.com:443":     "must not carry a port",
		"10.0.0.0/8":       "IP ranges",
		"a*.acme.com":      "leading *.",
		"env:":             "does not name an env key",
		"env:1BAD":         "does not name an env key",
		"":                 "is empty",
		" acme.com":        "surrounding spaces",
		"-acme.com":        "is not a host name",
	}
	for entry, message := range invalid {
		cfg := &jsconfig.JSConfig{Script: "return {status:'up'}", AllowedHosts: []string{entry}}
		err := cfg.Validate()
		require.Error(t, err, entry)
		require.Contains(t, err.Error(), message, entry)
	}

	tooMany := make([]string, jsconfig.MaxAllowedHosts+1)
	for i := range tooMany {
		tooMany[i] = fmt.Sprintf("h%d.acme.com", i)
	}

	err := (&jsconfig.JSConfig{Script: "return {status:'up'}", AllowedHosts: tooMany}).Validate()
	require.ErrorContains(t, err, "at most 50 entries")
	require.NoError(t, (&jsconfig.JSConfig{Script: "return {status:'up'}", AllowedHosts: tooMany[:50]}).Validate())

	// Shapes.
	cfg := &jsconfig.JSConfig{}
	require.NoError(t, cfg.FromMap(map[string]any{"script": "x", "allowedHosts": []string{"acme.com"}}))
	require.Equal(t, []string{"acme.com"}, cfg.AllowedHosts)
	require.Error(t, (&jsconfig.JSConfig{}).FromMap(map[string]any{"script": "x", "allowedHosts": "acme.com"}))
	require.Error(t, (&jsconfig.JSConfig{}).FromMap(map[string]any{"script": "x", "allowedHosts": []any{1}}))
	require.NoError(t, cfg.FromMap(map[string]any{"script": "x", "allowedHosts": nil}))
	require.Nil(t, cfg.AllowedHosts)
	require.NotContains(t, cfg.GetConfig(), jsconfig.FieldAllowedHosts, "absent stays absent")
}

func TestResolveAllowedHosts(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	env := map[string]string{
		"URL":     "https://SSO.acme.com:8443/realms/x",
		"BARE":    "api.acme.com",
		"PORTED":  "db.acme.com:5432",
		"SECRET":  "${param:base_url}",
		"ENVREF":  "https://${env:HOST}/",
		"EMPTY":   "",
		"NOTHOST": "not a host",
	}

	hold := jsconfig.ResolveAllowedHosts([]string{
		"env:URL", "env:BARE", "env:PORTED", "*.acme.com", "Login.acme.com",
		"env:SECRET", "env:ENVREF", "env:MISSING", "env:EMPTY", "env:NOTHOST",
	}, env)

	r.True(hold.Held)
	r.Equal([]string{"sso.acme.com", "api.acme.com", "db.acme.com", "*.acme.com", "login.acme.com"}, hold.Hosts)
	r.Equal([]string{
		"allowedHosts: env:SECRET has no host",
		"allowedHosts: env:ENVREF has no host",
		"allowedHosts: env:MISSING has no host",
		"allowedHosts: env:EMPTY has no host",
		"allowedHosts: env:NOTHOST has no host",
	}, hold.Problems)

	none := jsconfig.ResolveAllowedHosts(nil, env)
	r.False(none.Held)

	r.Equal("acme.com", jsconfig.EnvValueHost("acme.com"))
	r.Equal("::1", jsconfig.EnvValueHost("http://[::1]:80/"))
	r.Empty(jsconfig.EnvValueHost("http://%zz"))

	// The stored-config decision.
	stored := jsconfig.StoredAllowedHostsHold(map[string]any{
		"allowedHosts": []any{"env:BASE"}, "env": map[string]any{"BASE": "https://acme.com"},
	})
	r.Equal([]string{"acme.com"}, stored.Hosts)
	r.Empty(stored.Problems)

	broken := jsconfig.StoredAllowedHostsHold(map[string]any{"allowedHosts": "acme.com"})
	r.True(broken.Held)
	r.Empty(broken.Hosts)
	r.NotEmpty(broken.Problems)

	badEnv := jsconfig.StoredAllowedHostsHold(map[string]any{"allowedHosts": []any{"env:BASE"}, "env": "x"})
	r.Equal([]string{"allowedHosts: env:BASE has no host"}, badEnv.Problems)

	r.Equal([]string{"acme.com"}, (&jsconfig.JSConfig{AllowedHosts: []string{"acme.com"}}).AllowedHostsHold().Hosts)

	r.True(jsconfig.HasAllowedHosts(map[string]any{"allowedHosts": []any{"a"}}))
	r.True(jsconfig.HasAllowedHosts(map[string]any{"allowedHosts": []string{"a"}}))
	r.True(jsconfig.HasAllowedHosts(map[string]any{"allowedHosts": "a"}))
	r.False(jsconfig.HasAllowedHosts(map[string]any{"allowedHosts": []any{}}))
	r.False(jsconfig.HasAllowedHosts(map[string]any{}))
}

// allowedHosts binds browser-sealed secrets, like the script and env.
func TestAllowedHostsIsATargetField(t *testing.T) {
	t.Parallel()

	require.Contains(t, (&jsconfig.JSConfig{}).TargetFields(), jsconfig.FieldAllowedHosts)
}
