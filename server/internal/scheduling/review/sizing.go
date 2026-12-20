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

// AdviceCode names the advice of a region, so a client can word it in its own
// language. Advice keeps the English sentence for logs and API users.
type AdviceCode string

// Advice codes.
const (
	// AdviceNoWorker: no live worker serves the region.
	AdviceNoWorker AdviceCode = "no_worker"
	// AdvicePoolUnreported: a worker of the region did not report its pool.
	AdvicePoolUnreported AdviceCode = "pool_unreported"
	// AdviceRaisePool: raise the pool to PoolPerWorker on each worker.
	AdviceRaisePool AdviceCode = "raise_pool"
	// AdviceAddWorker: add a worker, for RecommendedCapacity runners in total.
	AdviceAddWorker AdviceCode = "add_worker"
	// AdviceRemoveWorker: one worker can go, leaving CapacityWithoutLargest
	// runners for a need of NeededWithoutLargest.
	AdviceRemoveWorker AdviceCode = "remove_worker"
	// AdviceLowerPool: the verdict is OK, but the pool is more than
	// OversizeFactor times the need and could go down to PoolPerWorker on each
	// worker. A hint only: an idle runner costs next to nothing.
	AdviceLowerPool AdviceCode = "lower_pool"
	// AdviceOK: nothing to do.
	AdviceOK AdviceCode = "ok"
)

// OversizeFactor is how many times the recommended capacity a region's pool
// must exceed for AdviceLowerPool.
const OversizeFactor = 2

// BusiestSecondsCount is how many of the busiest seconds a region reports.
const BusiestSecondsCount = 5

// Sizing thresholds (spec 2026-12-08-01, Part 2).
const (
	// HeadroomFactor is how many times its peak load a region is advised to
	// have: the recommended runners leave room for the load to double.
	HeadroomFactor = 2
	// WarnUtilization is the share of the runners the peak may use before
	// "add" is advised. The fast-check reserve only caps slow checks (a fast
	// check may use any free runner), so the whole load is judged against all
	// the runners, and the slow-lane load against the runners left once the
	// reserve is set aside.
	WarnUtilization = 0.7
	// LowUtilization is the share below which a region is oversized.
	LowUtilization = 0.2
	// LowDelayMs is the p95 start delay a region must stay under to shrink.
	LowDelayMs = 500
)

// WorkerCapacity is one live worker as it reported itself.
type WorkerCapacity struct {
	// Region is the region the worker serves, as a RegionKey: an org agent's
	// private region carries its organization.
	Region           string
	PoolSize         *int
	FastLaneReserved *int
	MaxPoolHint      *int
}

// orgKeySep joins a private region to its organization in a region key. A
// private region slug is org-relative ("@site"): two orgs may both have one,
// served by different agents, so the review keys them apart.
const orgKeySep = "#"

// RegionKey is the key the review sizes a job region under: the region
// itself for a shared region, the region and its organization for a private
// one. It keys the spread profiles and Plan.Before / Plan.After too.
func RegionKey(orgUID, region string) string {
	if orgUID == "" || !strings.HasPrefix(region, "@") {
		return region
	}

	return region + orgKeySep + orgUID
}

// splitRegionKey is the inverse of RegionKey: the region and its
// organization ("" for a shared region).
func splitRegionKey(key string) (string, string) {
	if !strings.HasPrefix(key, "@") {
		return key, ""
	}

	region, orgUID, _ := strings.Cut(key, orgKeySep)

	return region, orgUID
}

// RegionSizing is the sizing report of one job region.
type RegionSizing struct {
	// Key is the region's key in the review (RegionKey), unique in a report.
	Key    string `json:"key"`
	Region string `json:"region"`
	// OrganizationUID and Organization (its slug) name the organization of a
	// private region. Both are empty for a shared region.
	OrganizationUID string `json:"organizationUid,omitempty"`
	Organization    string `json:"organization,omitempty"`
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
	// SlowPeakBusy is the same for the slow-lane checks alone: they may only
	// use Capacity − FastLaneReserved runners.
	SlowPeakBusy float64 `json:"slowPeakBusy"`
	// DelayP95Ms is the p95 of the jobs' start-delay EWMA.
	DelayP95Ms float64 `json:"delayP95Ms"`
	Verdict    Verdict `json:"verdict"`
	// RecommendedCapacity is the runner total that holds HeadroomFactor times
	// the peak load, slow-lane included (0 with VerdictUnknown).
	RecommendedCapacity int `json:"recommendedCapacity"`
	// Advice says what to do, in a sentence an operator can act on.
	Advice string `json:"advice"`
	// AdviceCode is Advice as a code, with the numbers it needs below.
	AdviceCode AdviceCode `json:"adviceCode"`
	// PoolPerWorker is the pool each worker should get (AdviceRaisePool).
	PoolPerWorker int `json:"poolPerWorker,omitempty"`
	// CapacityWithoutLargest and NeededWithoutLargest are the runners left and
	// needed once the largest worker is gone (AdviceRemoveWorker).
	CapacityWithoutLargest int `json:"capacityWithoutLargest,omitempty"`
	NeededWithoutLargest   int `json:"neededWithoutLargest,omitempty"`
	// BusiestSeconds are the most loaded seconds of the hour, busiest first.
	BusiestSeconds []SecondLoad `json:"busiestSeconds"`
	// MinutePeaks is the busiest second of each minute of the hour (60 values),
	// enough to draw the load over the hour.
	MinutePeaks []float64 `json:"minutePeaks"`
}

// Size computes the sizing report of every job region (spec 2026-12-08-01,
// Part 2). profiles are the load profiles after spreading. A job region is
// served by the live workers whose region starts with it (the claim's prefix
// match), "" by every shared worker; a private region ("@…") only by the
// agents of that region and organization (RegionKey).
// slowProfiles are the same for the slow-lane jobs alone.
func Size(checks []CheckInput, profiles, slowProfiles map[string]Profile, workers []WorkerCapacity) []RegionSizing {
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
		name, orgUID := splitRegionKey(region)
		sizing := RegionSizing{
			Key:             region,
			Region:          name,
			OrganizationUID: orgUID,
			AvgBusy:         round2(avg[region]),
			PeakBusy:        round2(profiles[region].Stats(DefaultPeakRatio).Peak),
			SlowPeakBusy:    round2(peakOf(slowProfiles[region])),
			DelayP95Ms:      round2(percentile(delays[region], 0.95)),
			BusiestSeconds:  profiles[region].Busiest(BusiestSecondsCount),
			MinutePeaks:     profiles[region].MinutePeaks(),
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

		// A private region is served by its own agents only: same region,
		// same organization. A shared one keeps the claim's prefix match.
		if (private && worker.Region == region) || (!private && strings.HasPrefix(worker.Region, region)) {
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
		sizing.AdviceCode = AdviceNoWorker
		sizing.Advice = "No live worker serves this region."

		return
	}

	largest, largestReserved := 0, 0
	hints := make([]int, 0, len(workers))

	for wi := range workers {
		worker := &workers[wi]
		if worker.PoolSize == nil {
			sizing.Verdict = VerdictUnknown
			sizing.AdviceCode = AdvicePoolUnreported
			sizing.Advice = "A worker of this region did not report its pool size (a worker or agent of an older version)."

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

	needed := neededRunners(sizing.PeakBusy, sizing.SlowPeakBusy, sizing.FastLaneReserved)
	sizing.RecommendedCapacity = needed
	usableSlow := float64(sizing.Capacity - sizing.FastLaneReserved)
	// N+1: what the region would still have, and need, with its largest
	// worker gone.
	remaining := sizing.Capacity - largest
	neededWithout := neededRunners(sizing.PeakBusy, sizing.SlowPeakBusy, sizing.FastLaneReserved-largestReserved)

	switch {
	// Only the peak calls for runners. A high start delay with an idle pool
	// is not a capacity problem (more runners would sit idle too), and it used
	// to advise a worker for one runner more than the region already had.
	// The recommendation leaves room for the load to double, but the warning
	// only comes once the peak uses WarnUtilization of the runners.
	case sizing.PeakBusy > WarnUtilization*float64(sizing.Capacity),
		sizing.SlowPeakBusy > WarnUtilization*usableSlow:
		sizing.Verdict = VerdictAdd
		sizing.RecommendedCapacity = max(sizing.RecommendedCapacity, sizing.Capacity+1)
		sizing.Advice = addAdvice(sizing, hints)
	case sizing.PeakBusy < LowUtilization*float64(sizing.Capacity) && sizing.DelayP95Ms < LowDelayMs &&
		sizing.Workers > 1 && remaining >= neededWithout:
		removeAdvice(sizing, remaining, neededWithout)
	default:
		okAdvice(sizing, workers)
	}
}

// neededRunners is the runner total that holds HeadroomFactor times the peak
// load, and HeadroomFactor times the slow-lane peak outside the reserve.
func neededRunners(peak, slowPeak float64, reserved int) int {
	return max(
		int(math.Ceil(HeadroomFactor*peak)),
		int(math.Ceil(HeadroomFactor*slowPeak))+reserved,
	)
}

// peakOf is the busiest second of a profile, 0 for a region with none.
func peakOf(profile Profile) float64 {
	if profile == nil {
		return 0
	}

	return profile.Stats(DefaultPeakRatio).Peak
}

// removeAdvice fills the verdict and advice of a region that can lose its
// largest worker and still have remaining runners for a need of needed.
func removeAdvice(sizing *RegionSizing, remaining, needed int) {
	sizing.Verdict = VerdictRemove
	sizing.AdviceCode = AdviceRemoveWorker
	sizing.CapacityWithoutLargest = remaining
	sizing.NeededWithoutLargest = needed
	sizing.Advice = fmt.Sprintf(
		"Peak load is %.1f runners out of %d: one worker can go, the others keep %d runners for a need of %d.",
		sizing.PeakBusy, sizing.Capacity, remaining, needed)
}

// okAdvice fills the verdict and advice of a region that needs no change,
// with a hint when its pool is far above the need.
func okAdvice(sizing *RegionSizing, workers []WorkerCapacity) {
	sizing.Verdict = VerdictOK
	sizing.AdviceCode = AdviceOK
	sizing.Advice = fmt.Sprintf("Peak load is %.1f runners out of %d.", sizing.PeakBusy, sizing.Capacity)

	if sizing.Capacity <= OversizeFactor*sizing.RecommendedCapacity {
		return
	}

	// Each worker keeps one runner above its own fast-lane reserve.
	perWorker := int(math.Ceil(float64(sizing.RecommendedCapacity) / float64(len(workers))))
	for wi := range workers {
		if reserved := workers[wi].FastLaneReserved; reserved != nil {
			perWorker = max(perWorker, *reserved+1)
		}
	}

	if perWorker*len(workers) >= sizing.Capacity {
		return
	}

	sizing.AdviceCode = AdviceLowerPool
	sizing.PoolPerWorker = perWorker
	sizing.Advice = fmt.Sprintf(
		"Peak load is %.1f runners out of %d: SP_SERVER_CHECK_WORKER_NB could go down to %d on each worker.",
		sizing.PeakBusy, sizing.Capacity, perWorker)
}

// addAdvice says whether raising the pool on the existing workers is enough,
// or a worker must be added: the memory hints of the workers decide.
func addAdvice(sizing *RegionSizing, hints []int) string {
	perWorker := int(math.Ceil(float64(sizing.RecommendedCapacity) / float64(sizing.Workers)))

	if len(hints) == sizing.Workers && slices.Min(hints) >= perWorker {
		sizing.AdviceCode = AdviceRaisePool
		sizing.PoolPerWorker = perWorker

		return fmt.Sprintf(
			"Peak load is %.1f runners out of %d (p95 start delay %.0f ms): "+
				"raise SP_SERVER_CHECK_WORKER_NB to %d on each of the %d workers.",
			sizing.PeakBusy, sizing.Capacity, sizing.DelayP95Ms, perWorker, sizing.Workers)
	}

	sizing.AdviceCode = AdviceAddWorker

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
