package main

import (
	"math"
	"slices"
	"time"
)

// scheduleStats says how well a tool kept the schedule it was asked for, seen
// from the target.
type scheduleStats struct {
	// Probes received during the measured window, and how many the schedule
	// calls for (monitors x window / interval).
	Probes   int     `json:"probes"`
	Expected float64 `json:"expected"`
	// SilentMonitors never probed during the window.
	SilentMonitors int `json:"silentMonitors"`
	// The gap between two consecutive probes of one monitor, compared with the
	// interval: absolute error, in milliseconds.
	GapErrorP50Ms float64 `json:"gapErrorP50Ms"`
	GapErrorP99Ms float64 `json:"gapErrorP99Ms"`
	GapErrorMaxMs float64 `json:"gapErrorMaxMs"`
	// MissedTicks counts the gaps over 1.5 intervals.
	MissedTicks int `json:"missedTicks"`
	// BusiestSecond is the most probes received within one second: a tool that
	// starts all its monitors together sends its load in bursts.
	BusiestSecond int `json:"busiestSecond"`
}

// completeness is the share of the expected probes that arrived.
func (s *scheduleStats) completeness() float64 {
	if s.Expected == 0 {
		return math.NaN()
	}

	return float64(s.Probes) / s.Expected
}

// analyzeSchedule compares the probes received in [start, end) with the schedule.
// A gap belongs to the window when the probe that ends it does, so the first
// probe of the window is measured against the one before the window.
func analyzeSchedule(
	hits map[int][]time.Time, monitors int, interval time.Duration, start, end time.Time,
) scheduleStats {
	stats := scheduleStats{
		Expected: float64(monitors) * float64(end.Sub(start)) / float64(interval),
	}

	var (
		gapErrors []float64
		perSecond = map[int64]int{}
	)

	for monitor := range monitors {
		inWindow := 0

		for index, arrival := range hits[monitor] {
			if arrival.Before(start) || !arrival.Before(end) {
				continue
			}

			inWindow++
			perSecond[int64(arrival.Sub(start)/time.Second)]++

			if index == 0 {
				continue
			}

			gap := arrival.Sub(hits[monitor][index-1])
			gapErrors = append(gapErrors, math.Abs(float64(gap-interval))/float64(time.Millisecond))

			if gap > interval+interval/2 {
				stats.MissedTicks++
			}
		}

		if inWindow == 0 {
			stats.SilentMonitors++
		}

		stats.Probes += inWindow
	}

	for _, count := range perSecond {
		stats.BusiestSecond = max(stats.BusiestSecond, count)
	}

	slices.Sort(gapErrors)
	stats.GapErrorP50Ms = percentile(gapErrors, 0.50)
	stats.GapErrorP99Ms = percentile(gapErrors, 0.99)
	stats.GapErrorMaxMs = percentile(gapErrors, 1)

	return stats
}

// percentile reads a quantile of sorted values, by nearest rank. No value
// reads as zero.
func percentile(sorted []float64, quantile float64) float64 {
	if len(sorted) == 0 {
		return 0
	}

	rank := int(math.Ceil(quantile*float64(len(sorted)))) - 1

	return sorted[min(max(rank, 0), len(sorted)-1)]
}

func median(values []float64) float64 {
	if len(values) == 0 {
		return math.NaN()
	}

	sorted := slices.Clone(values)
	slices.Sort(sorted)

	mid := len(sorted) / 2
	if len(sorted)%2 == 1 {
		return sorted[mid]
	}

	return (sorted[mid-1] + sorted[mid]) / 2
}
