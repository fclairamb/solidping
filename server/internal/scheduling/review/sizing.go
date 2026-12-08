package review

import (
	"math"
	"sort"
)

// Sizing thresholds (spec 2026-12-08-01, Part 2).
const (
	addUtilisation    = 0.7
	removeUtilisation = 0.2
	addDelayMs        = 2000
	removeDelayMs     = 500
)

// Verdict is the sizing recommendation for a region.
type Verdict string

// Verdicts. Gauge values: add 1, ok 0, remove -1; unknown has none.
const (
	VerdictAdd     Verdict = "add"
	VerdictOK      Verdict = "ok"
	VerdictRemove  Verdict = "remove"
	VerdictUnknown Verdict = "unknown"
)

// Gauge is the verdict's Prometheus value; ok is false for unknown.
func (v Verdict) Gauge() (float64, bool) {
	switch v {
	case VerdictAdd:
		return 1, true
	case VerdictRemove:
		return -1, true
	case VerdictOK:
		return 0, true
	case VerdictUnknown:
		return 0, false
	}

	return 0, false
}

// WorkerCapacity is what one live worker reported; nil is unknown.
type WorkerCapacity struct {
	PoolSize         *int
	FastLaneReserved *int
	MaxPoolHint      *int
}

// Sizing is the sizing of one region.
type Sizing struct {
	Region  string  `json:"region"`
	Verdict Verdict `json:"verdict"`
	Reason  string  `json:"reason"`
	// Workers is the number of live workers.
	Workers          int     `json:"workers"`
	Capacity         int     `json:"capacity"`
	FastLaneReserved int     `json:"fastLaneReserved"`
	AvgBusy          float64 `json:"avgBusy"`
	PeakBusy         float64 `json:"peakBusy"`
	DelayP95Ms       float64 `json:"delayP95Ms"`
	// PeakRatio is the profile's peak / mean after spreading.
	PeakRatio float64 `json:"peakRatio"`
	// RecommendedPool is the recommended total runner pool of the region
	// (add and remove verdicts only).
	RecommendedPool int `json:"recommendedPool,omitempty"`
	// RecommendedWorkers is the worker count for a remove verdict.
	RecommendedWorkers int `json:"recommendedWorkers,omitempty"`
	// Action is "raise_pool" (the hosts have room: raise
	// SP_SERVER_CHECK_WORKER_NB to PoolPerWorker), "add_worker" or
	// "remove_worker".
	Action        string `json:"action,omitempty"`
	PoolPerWorker int    `json:"poolPerWorker,omitempty"`
}

// SizingInput is the measured load of a region.
type SizingInput struct {
	Region     string
	Workers    []WorkerCapacity
	AvgBusy    float64
	PeakBusy   float64
	DelayP95Ms float64
	PeakRatio  float64
}

// AvgBusy is sum(cost / period) over entries (Little's law).
func AvgBusy(entries []*Entry) float64 {
	var sum float64

	for _, e := range entries {
		if e.Period > 0 {
			sum += e.CostMs / float64(e.Period.Milliseconds())
		}
	}

	return sum
}

// Percentile returns the p-quantile (0..1, nearest rank) of values.
func Percentile(values []float64, quantile float64) float64 {
	if len(values) == 0 {
		return 0
	}

	sorted := append([]float64(nil), values...)
	sort.Float64s(sorted)

	idx := int(math.Ceil(quantile*float64(len(sorted)))) - 1
	if idx < 0 {
		idx = 0
	}

	return sorted[idx]
}

// Size computes the sizing verdict. A region without workers, or with a worker
// that never reported its pool, is "unknown": never a wrong verdict.
func Size(input *SizingInput) Sizing {
	out := Sizing{
		Region: input.Region, Workers: len(input.Workers), AvgBusy: input.AvgBusy,
		PeakBusy: input.PeakBusy, DelayP95Ms: input.DelayP95Ms, PeakRatio: input.PeakRatio,
	}

	pools, reserved, hints, known := summarize(input.Workers)
	out.Capacity, out.FastLaneReserved = pools.sum, reserved

	if len(input.Workers) == 0 || !known {
		out.Verdict = VerdictUnknown
		out.Reason = "capacity unknown: no live worker, or a worker has not reported its pool size"

		return out
	}

	needed := int(math.Ceil(input.PeakBusy/addUtilisation)) + reserved
	usable := float64(pools.sum - reserved)

	switch {
	case input.PeakBusy > addUtilisation*usable || input.DelayP95Ms > addDelayMs:
		out.Verdict = VerdictAdd
		out.Reason = "peak load or scheduling delay is too high for the current capacity"
		out.RecommendedPool = max(needed, pools.sum+1)
		out.Action, out.PoolPerWorker = addAction(out.RecommendedPool, len(input.Workers), hints)
	case input.PeakBusy < removeUtilisation*float64(pools.sum) &&
		input.DelayP95Ms < removeDelayMs && len(input.Workers) > 1:
		removeOrOK(&out, input, pools.sum, needed)
	default:
		out.Verdict = VerdictOK
		out.Reason = "capacity matches the load"
	}

	return out
}

type poolSummary struct{ sum, largest int }

// summarize totals the reported capacities. known is false when any worker's
// pool size is unknown. hints holds the per-worker max pool hints (0 unknown).
func summarize(workers []WorkerCapacity) (poolSummary, int, []int, bool) {
	var (
		pools    poolSummary
		reserved int
		hints    []int
	)

	known := true

	for _, worker := range workers {
		if worker.PoolSize == nil {
			known = false

			continue
		}

		pools.sum += *worker.PoolSize
		pools.largest = max(pools.largest, *worker.PoolSize)

		if worker.FastLaneReserved != nil {
			reserved += *worker.FastLaneReserved
		}

		hint := 0
		if worker.MaxPoolHint != nil {
			hint = *worker.MaxPoolHint
		}

		hints = append(hints, hint)
	}

	return pools, reserved, hints, known
}

// addAction says whether raising each worker's pool is enough: it is when every
// worker has a host hint that allows the per-worker pool the total needs.
func addAction(recommended, workers int, hints []int) (string, int) {
	perWorker := int(math.Ceil(float64(recommended) / float64(workers)))

	for _, h := range hints {
		if h < perWorker {
			return "add_worker", 0
		}
	}

	return "raise_pool", perWorker
}

// removeOrOK applies the N+1 floor: the worker count recommended is the one
// that still covers the need with the largest worker lost, never below 2 (one
// worker plus the spare) and only when it is lower than the current count.
func removeOrOK(out *Sizing, in *SizingInput, capacity, needed int) {
	avg := float64(capacity) / float64(len(in.Workers))
	workers := int(math.Ceil(float64(needed)/avg)) + 1
	workers = max(workers, 2)

	if workers >= len(in.Workers) {
		out.Verdict = VerdictOK
		out.Reason = "load is low but the N+1 floor keeps every worker"

		return
	}

	out.Verdict = VerdictRemove
	out.Reason = "load and delay are low; fewer workers still survive the loss of one"
	out.RecommendedPool = needed
	out.RecommendedWorkers = workers
	out.Action = "remove_worker"
}

// Per-runner memory estimates behind max_pool_hint: a runner is a goroutine
// plus its probe buffers; a browser check drives a Chrome tab.
const (
	runnerMemoryBytes        = 16 << 20
	browserRunnerMemoryBytes = 128 << 20
	// hostMemoryShare is the part of the memory budget runners may use; the
	// rest is the server, the database driver and the Go runtime.
	hostMemoryShare = 0.6
)

// MaxPoolHint is the largest runner pool a host with memBytes of memory
// suggests, higher per-runner cost when the worker runs browser checks. It is a
// hint only, reported with the worker's capacity (0 when the memory is unknown).
func MaxPoolHint(memBytes int64, browser bool) int {
	if memBytes <= 0 {
		return 0
	}

	per := int64(runnerMemoryBytes)
	if browser {
		per = browserRunnerMemoryBytes
	}

	return max(1, int(float64(memBytes)*hostMemoryShare/float64(per)))
}
