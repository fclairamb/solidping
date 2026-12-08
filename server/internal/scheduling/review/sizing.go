package review

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
)

// Verdict of a region's sizing.
type Verdict string

// Verdicts. VerdictUnknown is given whenever a live worker of the region did
// not report its pool, or the region has no live worker: a wrong "remove" is
// worse than no answer.
const (
	VerdictAdd     Verdict = "add"
	VerdictRemove  Verdict = "remove"
	VerdictOK      Verdict = "ok"
	VerdictUnknown Verdict = "unknown"
)

// Sizing thresholds (spec 2026-12-08-01, Part 2).
const (
	// TargetUtilization is the share of the usable runners the peak may use.
	TargetUtilization = 0.7
	// LowUtilization is the share below which a region is oversized.
	LowUtilization = 0.2
	// HighDelayMs is the p95 start delay above which a region needs runners.
	HighDelayMs = 2000
	// LowDelayMs is the p95 start delay a region must stay under to shrink.
	LowDelayMs = 500
)

// WorkerCapacity is one live worker as it reported itself.
type WorkerCapacity struct {
	Region           string
	PoolSize         *int
	FastLaneReserved *int
	MaxPoolHint      *int
}

// RegionSizing is the sizing report of one job region.
type RegionSizing struct {
	Region string `json:"region"`
	// Workers is the count of live workers serving the region.
	Workers int `json:"workers"`
	// Capacity is the sum of their runner slots, FastLaneReserved the slots
	// reserved for fast checks among them.
	Capacity         int `json:"capacity"`
	FastLaneReserved int `json:"fastLaneReserved"`
	// AvgBusy is the average count of busy runners (sum of cost / period).
	AvgBusy float64 `json:"avgBusy"`
	// PeakBusy is the busiest second of the load profile, after spreading.
	PeakBusy float64 `json:"peakBusy"`
	// DelayP95Ms is the p95 of the jobs' start-delay EWMA.
	DelayP95Ms float64 `json:"delayP95Ms"`
	Verdict    Verdict `json:"verdict"`
	// RecommendedCapacity is the runner total that keeps the peak at
	// TargetUtilization (0 with VerdictUnknown).
	RecommendedCapacity int `json:"recommendedCapacity"`
	// Advice says what to do, in a sentence an operator can act on.
	Advice string `json:"advice"`
}

// Size computes the sizing report of every job region (spec 2026-12-08-01,
// Part 2). profiles are the load profiles after spreading. A job region is
// served by the live workers whose region starts with it (the claim's prefix
// match), "" by every shared worker; a private region ("@…") only by workers
// of that private region.
func Size(checks []CheckInput, profiles map[string]Profile, workers []WorkerCapacity) []RegionSizing {
	avg := map[string]float64{}
	delays := map[string][]float64{}

	for ci := range checks {
		check := &checks[ci]
		if check.PeriodSeconds <= 0 {
			continue
		}

		for ji := range check.Jobs {
			job := &check.Jobs[ji]
			avg[job.Region] += job.CostMs / 1000 / float64(check.PeriodSeconds)
			delays[job.Region] = append(delays[job.Region], job.DelayMs)
		}
	}

	regions := make([]string, 0, len(profiles))
	for region := range profiles {
		regions = append(regions, region)
	}

	sort.Strings(regions)

	out := make([]RegionSizing, 0, len(regions))

	for _, region := range regions {
		sizing := RegionSizing{
			Region:     region,
			AvgBusy:    round2(avg[region]),
			PeakBusy:   round2(profiles[region].Stats(DefaultPeakRatio).Peak),
			DelayP95Ms: round2(percentile(delays[region], 0.95)),
		}

		decide(&sizing, serving(region, workers))
		out = append(out, sizing)
	}

	return out
}

// serving lists the workers that claim jobs of the region.
func serving(region string, workers []WorkerCapacity) []WorkerCapacity {
	var out []WorkerCapacity

	private := strings.HasPrefix(region, "@")

	for wi := range workers {
		worker := &workers[wi]
		if strings.HasPrefix(worker.Region, "@") != private {
			continue
		}

		if strings.HasPrefix(worker.Region, region) {
			out = append(out, *worker)
		}
	}

	return out
}

// decide fills the capacity, verdict and advice of sizing.
func decide(sizing *RegionSizing, workers []WorkerCapacity) {
	sizing.Workers = len(workers)

	if len(workers) == 0 {
		sizing.Verdict = VerdictUnknown
		sizing.Advice = "No live worker serves this region."

		return
	}

	largest, largestReserved := 0, 0
	hints := make([]int, 0, len(workers))

	for wi := range workers {
		worker := &workers[wi]
		if worker.PoolSize == nil {
			sizing.Verdict = VerdictUnknown
			sizing.Advice = "A worker of this region did not report its pool size (a deported agent or an older version)."

			return
		}

		reserved := 0
		if worker.FastLaneReserved != nil {
			reserved = *worker.FastLaneReserved
		}

		sizing.Capacity += *worker.PoolSize
		sizing.FastLaneReserved += reserved

		if *worker.PoolSize > largest {
			largest, largestReserved = *worker.PoolSize, reserved
		}

		if worker.MaxPoolHint != nil {
			hints = append(hints, *worker.MaxPoolHint)
		}
	}

	needed := int(math.Ceil(sizing.PeakBusy / TargetUtilization))
	sizing.RecommendedCapacity = needed + sizing.FastLaneReserved
	usable := float64(sizing.Capacity - sizing.FastLaneReserved)
	// N+1: what the region would still have, and need, with its largest
	// worker gone.
	remaining := sizing.Capacity - largest
	neededWithout := needed + sizing.FastLaneReserved - largestReserved

	switch {
	case sizing.PeakBusy > TargetUtilization*usable || sizing.DelayP95Ms > HighDelayMs:
		sizing.Verdict = VerdictAdd
		sizing.RecommendedCapacity = max(sizing.RecommendedCapacity, sizing.Capacity+1)
		sizing.Advice = addAdvice(sizing, hints)
	case sizing.PeakBusy < LowUtilization*float64(sizing.Capacity) && sizing.DelayP95Ms < LowDelayMs &&
		sizing.Workers > 1 && remaining >= neededWithout:
		sizing.Verdict = VerdictRemove
		sizing.Advice = fmt.Sprintf(
			"Peak load is %.1f runners out of %d: one worker can go, the others keep %d runners for a need of %d.",
			sizing.PeakBusy, sizing.Capacity, remaining, neededWithout)
	default:
		sizing.Verdict = VerdictOK
		sizing.Advice = fmt.Sprintf("Peak load is %.1f runners out of %d.", sizing.PeakBusy, sizing.Capacity)
	}
}

// addAdvice says whether raising the pool on the existing workers is enough,
// or a worker must be added: the memory hints of the workers decide.
func addAdvice(sizing *RegionSizing, hints []int) string {
	perWorker := int(math.Ceil(float64(sizing.RecommendedCapacity) / float64(sizing.Workers)))

	if len(hints) == sizing.Workers && slices.Min(hints) >= perWorker {
		return fmt.Sprintf(
			"Peak load is %.1f runners out of %d (p95 start delay %.0f ms): "+
				"raise SP_SERVER_CHECK_WORKER_NB to %d on each of the %d workers.",
			sizing.PeakBusy, sizing.Capacity, sizing.DelayP95Ms, perWorker, sizing.Workers)
	}

	return fmt.Sprintf(
		"Peak load is %.1f runners out of %d (p95 start delay %.0f ms): add a worker, for about %d runners in total.",
		sizing.PeakBusy, sizing.Capacity, sizing.DelayP95Ms, sizing.RecommendedCapacity)
}

func percentile(values []float64, quantile float64) float64 {
	if len(values) == 0 {
		return 0
	}

	sorted := slices.Clone(values)
	slices.Sort(sorted)

	idx := int(math.Ceil(quantile*float64(len(sorted)))) - 1

	return sorted[max(0, min(idx, len(sorted)-1))]
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}
