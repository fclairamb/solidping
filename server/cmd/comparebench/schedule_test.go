package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestAnalyzeSchedule(t *testing.T) {
	t.Parallel()

	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	at := func(seconds ...float64) []time.Time {
		out := make([]time.Time, len(seconds))
		for index, value := range seconds {
			out[index] = start.Add(time.Duration(value * float64(time.Second)))
		}

		return out
	}

	hits := map[int][]time.Time{
		0: at(5, 15, 25, 35), // on time, the last probe is after the window
		1: at(5, 15.2, 31),   // the probe due at 25 comes late, outside
		2: at(2, 27),         // skipped a tick
		// 3 never probed.
	}

	stats := analyzeSchedule(hits, 4, 10*time.Second, start.Add(10*time.Second), start.Add(30*time.Second))

	require.Equal(t, 4, stats.Probes)
	require.InDelta(t, 8, stats.Expected, 1e-9)
	require.InDelta(t, 0.5, stats.completeness(), 1e-9)
	require.Equal(t, 1, stats.SilentMonitors)
	require.Equal(t, 1, stats.MissedTicks)
	require.Equal(t, 2, stats.BusiestSecond)
	require.InDelta(t, 0, stats.GapErrorP50Ms, 200)
	require.InDelta(t, 15_000, stats.GapErrorMaxMs, 1e-6)
}

func TestPercentileAndMedian(t *testing.T) {
	t.Parallel()

	require.Zero(t, percentile(nil, 0.5))
	require.InDelta(t, 2, percentile([]float64{1, 2, 3, 4}, 0.5), 1e-9)
	require.InDelta(t, 4, percentile([]float64{1, 2, 3, 4}, 0.99), 1e-9)
	require.InDelta(t, 2, median([]float64{3, 1, 2}), 1e-9)
	require.InDelta(t, 2.5, median([]float64{4, 1, 2, 3}), 1e-9)
}
