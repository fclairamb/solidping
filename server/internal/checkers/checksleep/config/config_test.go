package config

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
)

func TestSleepConfigFromMap(t *testing.T) {
	t.Parallel()

	cfg := &SleepConfig{}
	require.NoError(t, cfg.FromMap(map[string]any{
		"sleep_ms": float64(10), "jitter_ms": 2, "status": "up",
		"discoverCount": float64(3), "discoverLabelSuffix": "-x",
	}))
	require.Equal(t, 10, cfg.SleepMs)
	require.Equal(t, 3, cfg.DiscoverCount)
	require.Equal(t, "-x", cfg.DiscoverLabelSuffix)

	got := cfg.GetConfig()
	require.Equal(t, 3, got["discoverCount"])
	require.Equal(t, "-x", got["discoverLabelSuffix"])

	for _, key := range []string{"sleep_ms", "jitter_ms", "status", "discoverCount", "discoverLabelSuffix"} {
		err := (&SleepConfig{}).FromMap(map[string]any{key: []int{1}})
		require.Error(t, err, key)
	}
}

func TestSleepValidateDiscoverCount(t *testing.T) {
	t.Parallel()

	spec := &checkerdef.CheckSpec{Config: map[string]any{"sleep_ms": 10, "discoverCount": MaxDiscoverCount + 1}}
	require.Error(t, ValidateSpec(spec))
}
