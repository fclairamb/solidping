// Package review is the pure logic of the daily scheduling_review job (spec
// 2026-12-08-01): the per-second load profile of a region, the greedy mover
// that spreads colliding checks, and the check-worker sizing verdict. It has no
// database access: the job loads the inputs and applies the outputs.
package review

import (
	"math"
	"sort"
	"time"
)

// WindowSeconds is the length of the profile: one hour, one bucket per second.
const WindowSeconds = 3600

// MinMovablePeriod is the shortest period the review moves: faster checks keep
// their hash phase.
const MinMovablePeriod = 10 * time.Second

// Entry is one check job as the review sees it.
type Entry struct {
	CheckUID string
	// Region is the job's region, "" for a region-less job.
	Region string
	Period time.Duration
	// CostMs is the job's cost_ewma_ms; DelayMs its delay_ewma_ms.
	CostMs  float64
	DelayMs float64
	// Base is the check's region-independent phase in whole seconds (stored
	// offset, else the uid hash); Shift the region's index x spread, in whole
	// seconds. The job fires at (Base+Shift) mod period.
	Base  int
	Shift int
	// Movable is true when the check may be moved at all: not passive, enabled,
	// period >= MinMovablePeriod, and no hand-set offset.
	Movable bool
	// MovedAt is when the review last moved the check, nil if never.
	MovedAt *time.Time
}

// PeriodSeconds is the period in whole seconds.
func (e *Entry) PeriodSeconds() int {
	return int(e.Period / time.Second)
}

// Phase is the second of the period the job fires at.
func (e *Entry) Phase() int {
	p := e.PeriodSeconds()
	if p <= 0 {
		return 0
	}

	return ((e.Base+e.Shift)%p + p) % p
}

// RunSeconds is how many seconds one run occupies a runner (at least 1).
func (e *Entry) RunSeconds() int {
	d := int(math.Ceil(e.CostMs / 1000))
	if d < 1 {
		return 1
	}

	return d
}

// Weight is the runner-seconds one run costs: max(1, cost in seconds).
func (e *Entry) Weight() float64 {
	return math.Max(1, e.CostMs/1000)
}

// forEachSecond calls fn for every profile second the entry occupies, with the
// per-second weight, for a given phase.
func (e *Entry) forEachSecond(phase int, visit func(sec int, w float64)) {
	period := e.PeriodSeconds()
	if period <= 0 {
		return
	}

	run := e.RunSeconds()
	per := e.Weight() / float64(run)

	for t := phase; t < WindowSeconds; t += period {
		for k := range run {
			visit((t+k)%WindowSeconds, per)
		}
	}
}

// Profile is the per-second occupancy (runner count) over the window.
type Profile [WindowSeconds]float64

// BuildProfile sums the occupancy of entries over the window.
func BuildProfile(entries []*Entry) *Profile {
	var prof Profile

	for _, e := range entries {
		e.forEachSecond(e.Phase(), func(sec int, w float64) { prof[sec] += w })
	}

	return &prof
}

// Peak is the highest second and its load.
func (p *Profile) Peak() (int, float64) {
	best, load := 0, p[0]

	for i, v := range p {
		if v > load {
			best, load = i, v
		}
	}

	return best, load
}

// Mean is the average load over the window.
func (p *Profile) Mean() float64 {
	var sum float64

	for _, v := range p {
		sum += v
	}

	return sum / WindowSeconds
}

// PeakRatio is peak / mean (0 for an empty profile).
func (p *Profile) PeakRatio() float64 {
	mean := p.Mean()
	if mean == 0 {
		return 0
	}

	_, peak := p.Peak()

	return peak / mean
}

// SecondsAbove counts the seconds whose load exceeds target.
func (p *Profile) SecondsAbove(target float64) int {
	n := 0

	for _, v := range p {
		if v > target {
			n++
		}
	}

	return n
}

func sortByLoad(idx []int, prof *Profile) {
	sort.SliceStable(idx, func(i, j int) bool { return prof[idx[i]] < prof[idx[j]] })
}
