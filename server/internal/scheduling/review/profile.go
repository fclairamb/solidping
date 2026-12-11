package review

import (
	"cmp"
	"math"
	"slices"
)

// Profile is the load of one region over WindowSeconds, one bucket per
// second, in runner-seconds: how many runners are busy, or parked waiting for
// a run due that second.
type Profile []float64

// NewProfile returns an empty profile.
func NewProfile() Profile {
	return make(Profile, WindowSeconds)
}

// RunWeight is the runner-seconds one run of a job occupies: its execution
// time, and never less than one second. A run is claimed ahead and parked on
// a runner until its second comes, so ten 50 ms pings due the same second do
// hold about ten runners in that second.
func RunWeight(costMs float64) float64 {
	return max(1, costMs/1000)
}

// fires calls visit with each second of the window at which a job with this
// period and phase starts a run, and the share of a run that start stands for.
// A period longer than the window fires once, with the expected share
// window/period, so an hourly-plus check still weighs in proportion.
func fires(periodSeconds, phase int, visit func(second int, share float64)) {
	if periodSeconds <= 0 {
		return
	}

	phase = mod(phase, periodSeconds)

	if periodSeconds >= WindowSeconds {
		visit(phase%WindowSeconds, float64(WindowSeconds)/float64(periodSeconds))

		return
	}

	for t := phase; t < WindowSeconds; t += periodSeconds {
		visit(t, 1)
	}
}

// occupy calls visit with each second a run starting at start occupies and the
// load it puts there: one per full second, the remainder on the last one.
// The profile is circular: a run near the end of the window wraps around.
func occupy(start int, weight float64, visit func(second int, load float64)) {
	full := int(math.Floor(weight))
	for i := range full {
		visit((start+i)%WindowSeconds, 1)
	}

	if rest := weight - float64(full); rest > 1e-9 {
		visit((start+full)%WindowSeconds, rest)
	}
}

// AddJob adds (sign = 1) or removes (sign = -1) a job firing at phase.
func (p Profile) AddJob(periodSeconds, phase int, costMs float64, sign float64) {
	weight := RunWeight(costMs)

	fires(periodSeconds, phase, func(start int, share float64) {
		occupy(start, weight, func(second int, load float64) {
			p[second] += sign * load * share
		})
	})
}

// Stats summarizes a profile.
type Stats struct {
	// Mean is the average load, in runner-seconds.
	Mean float64 `json:"mean"`
	// Peak is the busiest second's load.
	Peak float64 `json:"peak"`
	// PeakRatio is Peak / Mean (0 on an empty profile).
	PeakRatio float64 `json:"peakRatio"`
	// Excess is the load above the crowded threshold, summed over the window:
	// what spreading tries to drive to zero.
	Excess float64 `json:"excess"`
	// CrowdedSeconds counts the seconds above the threshold.
	CrowdedSeconds int `json:"crowdedSeconds"`
}

// Threshold is the crowded threshold of a profile with this mean.
func Threshold(mean, peakRatio float64) float64 {
	if peakRatio <= 1 {
		peakRatio = DefaultPeakRatio
	}

	return max(mean*peakRatio, MinPeakLoad)
}

// Stats computes the summary of p against the crowded threshold.
func (p Profile) Stats(peakRatio float64) Stats {
	var summary Stats

	sum := 0.0
	for _, v := range p {
		sum += v
		summary.Peak = max(summary.Peak, v)
	}

	summary.Mean = sum / float64(len(p))
	if summary.Mean > 0 {
		summary.PeakRatio = summary.Peak / summary.Mean
	}

	threshold := Threshold(summary.Mean, peakRatio)

	for _, v := range p {
		if v > threshold+1e-9 {
			summary.Excess += v - threshold
			summary.CrowdedSeconds++
		}
	}

	return summary
}

// SecondLoad is the load of one second of the hour.
type SecondLoad struct {
	// Second is the second of the hour, in [0, WindowSeconds).
	Second int `json:"second"`
	// Load is its load, in busy runners.
	Load float64 `json:"load"`
}

// Busiest returns the n most loaded seconds of p, busiest first (earliest
// first on a tie). Seconds carrying no load are left out.
func (p Profile) Busiest(n int) []SecondLoad {
	out := make([]SecondLoad, 0, len(p))

	for second, load := range p {
		if load > 1e-9 {
			out = append(out, SecondLoad{Second: second, Load: load})
		}
	}

	slices.SortStableFunc(out, func(a, b SecondLoad) int { return cmp.Compare(b.Load, a.Load) })
	out = out[:min(n, len(out))]

	for i := range out {
		out[i].Load = round2(out[i].Load)
	}

	return out
}

// MinutePeaks returns the busiest second of each minute of p.
func (p Profile) MinutePeaks() []float64 {
	minutes := (len(p) + 59) / 60
	out := make([]float64, minutes)

	for second, load := range p {
		out[second/60] = max(out[second/60], load)
	}

	for i := range out {
		out[i] = round2(out[i])
	}

	return out
}

func mod(a, m int) int {
	r := a % m
	if r < 0 {
		r += m
	}

	return r
}
