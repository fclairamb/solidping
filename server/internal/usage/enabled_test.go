package usage_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/usage"
)

//nolint:paralleltest // sets the process-wide version
func TestEnabled(t *testing.T) {
	setVersion(t, "1.2.3")

	t.Run("enabled", func(t *testing.T) {
		ok, reason := usage.Enabled(testConfig())
		require.True(t, ok)
		require.Empty(t, reason)
	})

	t.Run("opt out", func(t *testing.T) {
		cfg := testConfig()
		cfg.Usage.Disabled = true
		ok, reason := usage.Enabled(cfg)
		require.False(t, ok)
		require.Equal(t, usage.ReasonOptOut, reason)
	})

	for _, mode := range []string{"test", "demo"} {
		t.Run("run mode "+mode, func(t *testing.T) {
			cfg := testConfig()
			cfg.RunMode = mode
			ok, reason := usage.Enabled(cfg)
			require.False(t, ok)
			require.Equal(t, usage.ReasonRunMode, reason)
		})
	}

	t.Run("dev build", func(t *testing.T) {
		setVersion(t, "dev")
		ok, reason := usage.Enabled(testConfig())
		require.False(t, ok)
		require.Equal(t, usage.ReasonDevBuild, reason)
	})
}
