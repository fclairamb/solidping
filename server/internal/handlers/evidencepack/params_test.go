package evidencepack

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestParseParams(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 13, 10, 30, 45, 500, time.UTC)

	t.Run("plain dates are read in the timezone", func(t *testing.T) {
		t.Parallel()

		params, err := ParseParams("2026-01-01", "2026-02-01", "Europe/Paris", now)
		require.NoError(t, err)
		require.Equal(t, time.Date(2025, 12, 31, 23, 0, 0, 0, time.UTC), params.From)
		require.Equal(t, time.Date(2026, 1, 31, 23, 0, 0, 0, time.UTC), params.To)
		require.Equal(t, "Europe/Paris", params.Timezone)
	})

	t.Run("RFC 3339 and a default UTC timezone", func(t *testing.T) {
		t.Parallel()

		params, err := ParseParams("2026-01-01T00:00:00Z", "2026-01-02T12:00:00+02:00", "", now)
		require.NoError(t, err)
		require.Equal(t, "UTC", params.Timezone)
		require.Equal(t, time.Date(2026, 1, 2, 10, 0, 0, 0, time.UTC), params.To)
	})

	t.Run("to is clamped to now, in whole seconds", func(t *testing.T) {
		t.Parallel()

		params, err := ParseParams("2026-12-01", "2999-01-01", "", now)
		require.NoError(t, err)
		require.Equal(t, now.Truncate(time.Second), params.To)
	})

	for name, args := range map[string][3]string{
		"no from":        {"", "2026-02-01", ""},
		"no to":          {"2026-01-01", "", ""},
		"bad zone":       {"2026-01-01", "2026-02-01", "Mars/Base"},
		"bad from":       {"nope", "2026-02-01", ""},
		"bad to":         {"2026-01-01", "nope", ""},
		"from after to":  {"2026-02-01", "2026-01-01", ""},
		"from equals to": {"2026-02-01", "2026-02-01", ""},
		"from in future": {"2999-01-01", "2999-02-01", ""},
		"over 366 days":  {"2025-01-01", "2026-12-01", ""},
	} {
		_, err := ParseParams(args[0], args[1], args[2], now)
		require.Error(t, err, name)
	}

	_, err := ParseParams("2025-12-13", "2026-12-13", "", now)
	require.NoError(t, err, "exactly 365 days is accepted")
}

func TestParseParamsWithDefault(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 13, 10, 30, 45, 500, time.UTC)
	period := 90 * 24 * time.Hour

	params, err := ParseParamsWithDefault("", "", "", now, period)
	require.NoError(t, err)
	require.Equal(t, now.Truncate(time.Second), params.To)
	require.Equal(t, params.To.Add(-period), params.From)

	params, err = ParseParamsWithDefault("", "2026-02-01", "", now, period)
	require.NoError(t, err)
	require.Equal(t, time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC), params.To)
	require.Equal(t, params.To.Add(-period), params.From)

	params, err = ParseParamsWithDefault("2026-12-01", "", "", now, period)
	require.NoError(t, err)
	require.Equal(t, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), params.From)

	_, err = ParseParamsWithDefault("", "tomorrow", "", now, period)
	require.Error(t, err)
}
