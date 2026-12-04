package config

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestUsageOptOutEnv(t *testing.T) {
	cases := map[string]bool{
		"true":    true,
		"1":       true,
		"false":   false,
		"0":       false,
		"":        false,
		"banana":  true,
		"  TRUE ": true,
	}

	for value, wantDisabled := range cases {
		t.Run("value="+value, func(t *testing.T) {
			t.Setenv(EnvUsageOptOut, value)

			cfg, err := Load()
			require.NoError(t, err)
			require.Equal(t, wantDisabled, cfg.Usage.Disabled)
			require.Equal(t, DefaultUsageURL, cfg.Usage.URL)
		})
	}
}

//nolint:paralleltest // shares the env tests
func TestUsageEnvVarsRecognized(t *testing.T) {
	recognized := RecognizedEnvVars()
	require.Contains(t, recognized, "SP_I_USE_BUT_DONT_WANT_TO_HELP")
	require.Contains(t, recognized, "SP_USAGE_URL")
}

func TestUsageURLOverride(t *testing.T) {
	t.Setenv("SP_USAGE_URL", "http://localhost:1/x")

	cfg, err := Load()
	require.NoError(t, err)
	require.Equal(t, "http://localhost:1/x", cfg.Usage.URL)
}
