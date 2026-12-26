package main

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func benchRun(stackName string, monitors, repetition int, cores float64) runResult {
	return runResult{
		Stack: stackName, Monitors: monitors, Repetition: repetition, WindowSeconds: 60,
		App:          usage{Cores: cores, AnonMiB: 50},
		Schedule:     scheduleStats{Probes: monitors, Expected: float64(monitors)},
		ProbesServed: monitors, ResultsStored: monitors,
	}
}

func testReport() *report {
	rep := &report{Settings: settings{Interval: time.Minute, Window: time.Minute, Repetitions: 3}}

	for repetition, noise := range []float64{0, 0.001, 0.002} {
		rep.Runs = append(rep.Runs,
			benchRun("solidping-sqlite", 0, repetition, 0.010),
			benchRun("solidping-sqlite", 600, repetition, 0.060+noise),
			benchRun("uptime-kuma-sqlite", 600, repetition, 0.040+noise),
			benchRun("solidping-postgres", 600, repetition, 0.080+noise),
			benchRun("uptime-kuma-mariadb", 600, repetition, 0.0815+noise),
		)
	}

	return rep
}

func TestReportMarkdown(t *testing.T) {
	t.Parallel()

	text := testReport().markdown()

	require.Contains(t, text, "| solidping-sqlite | 61.0 (60.0 to 62.0) |")
	require.Contains(t, text, "- CPU, solidping-sqlite and uptime-kuma-sqlite: uptime-kuma-sqlite uses 33% less.")
	// The ranges touch: no winner, whatever the medians say.
	require.Contains(t, text,
		"- CPU, solidping-postgres and uptime-kuma-mariadb: no difference shown, the ranges overlap.")
	require.NotContains(t, text, "solidping-sqlite and solidping-postgres")
	// (0.061 - 0.010) cores x 60 s / 600 probes = 5.1 ms.
	require.Contains(t, text, "| solidping-sqlite | 5.10 (5.00 to 5.20) |")
	require.Contains(t, text, "| uptime-kuma-sqlite | not measured |")
}

func TestReportPeakLoad(t *testing.T) {
	t.Parallel()

	rep := testReport()
	require.NotContains(t, rep.markdown(), "load of the machine", "unknown is not zero")

	for index := range rep.Runs {
		rep.Runs[index].PeakLoad = 0.5
	}

	rep.Runs[1].PeakLoad = 57.91
	require.Contains(t, rep.markdown(),
		"Highest 1-minute load of the machine during a window: 0.50 (0.50 to 57.91).")
}

func TestOneMinuteLoad(t *testing.T) {
	t.Parallel()

	require.InDelta(t, 0.52, oneMinuteLoad("0.52 0.58 0.59 1/389 12345"), 1e-9)
	require.InDelta(t, 2.59, oneMinuteLoad("{ 2.59 2.79 2.99 }"), 1e-9)
	require.Zero(t, oneMinuteLoad(""))
	require.Zero(t, oneMinuteLoad("unknown"))
}

func TestVerdictNeedsRepetitions(t *testing.T) {
	t.Parallel()

	require.Contains(t, verdict("a", "b", []float64{1, 1}, []float64{2, 2, 2}), "no verdict")
	require.Contains(t, verdict("a", "b", []float64{1, 1, 1}, []float64{1.01, 1.01, 1.01}), "under 5%")
	require.Equal(t, "a uses 50% less.", verdict("a", "b", []float64{1, 1, 1}, []float64{2, 2, 2}))
}

func TestMergeReports(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	first, second := testReport(), testReport()

	require.NoError(t, first.save(filepath.Join(dir, "first")))
	require.NoError(t, second.save(filepath.Join(dir, "second")))

	paths := []string{filepath.Join(dir, "first.json"), filepath.Join(dir, "second.json")}
	require.NoError(t, mergeReports(paths, filepath.Join(dir, "all")))
	require.FileExists(t, filepath.Join(dir, "all.md"))

	second.Settings.Limits.CPUs = "1"
	require.NoError(t, second.save(filepath.Join(dir, "second")))
	require.ErrorIs(t, mergeReports(paths, filepath.Join(dir, "all")), errUsage)
}
