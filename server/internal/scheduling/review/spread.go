package review

import (
	"slices"
	"sort"
)

// Move is one check the plan moves: its base phase goes From → To seconds.
type Move struct {
	CheckUID string `json:"checkUid"`
	From     int    `json:"from"`
	To       int    `json:"to"`
	// Delta is the shift in seconds, signed, |Delta| <= MaxShift(period).
	Delta int `json:"delta"`
}

// Plan is the outcome of Spread.
type Plan struct {
	// Moves are the checks to move. Empty when nothing is crowded, or when the
	// moves found would not lower the crowding at all.
	Moves []Move `json:"moves"`
	// Before and After are the per-region stats with and without the moves.
	// After is the profile Moves produce (Before again when Moves is empty).
	Before map[string]Stats `json:"before"`
	After  map[string]Stats `json:"after"`
	// Dropped is true when moves were found but did not lower the crowding.
	Dropped bool `json:"dropped"`
	// Profiles are the per-region load profiles after the plan, for sizing.
	Profiles map[string]Profile `json:"-"`
	// SlowProfiles are the same, counting the slow-lane jobs only.
	SlowProfiles map[string]Profile `json:"-"`
}

type spreader struct {
	checks    []CheckInput
	params    Params
	profiles  map[string]Profile
	occupants map[string][][]int // region → second → indexes of checks there
	stuck     map[string][]bool  // region → second → nothing could leave it
	moved     []bool
}

// Spread plans the moves that take the crowded seconds of every region down
// to the threshold (spec 2026-12-08-01, Part 1). Greedy and bounded:
//
//  1. take the most crowded second, relative to its region's threshold;
//  2. among the movable checks occupying it, cheapest first (then the one
//     moved longest ago), find the shift within ±MaxShift that leaves the
//     check's new seconds least loaded;
//  3. keep the move only if the new seconds end up strictly below what the
//     crowded second carried, so a move never just relocates the peak;
//  4. repeat until nothing is crowded or MaxMoves moves were made.
//
// Only seconds above the threshold (PeakRatio × the mean, and at least
// MinPeakLoad) are worked on, every move strictly lowers a peak, and a moved
// check then sits out the cooldown: an even layout is left alone, and a
// crowded one converges instead of being reshuffled every night. As a last
// guard the plan is dropped if the total excess load did not go down.
// Spread does not modify checks.
func Spread(checks []CheckInput, params Params) Plan {
	planner := newSpreader(checks, params)
	before := planner.stats()

	var moves []Move

	for len(moves) < params.MaxMoves {
		region, second, ok := planner.hottest()
		if !ok {
			break
		}

		if move, done := planner.relieve(region, second); done {
			moves = append(moves, move)
		} else {
			planner.stuck[region][second] = true
		}
	}

	after := planner.stats()

	plan := Plan{
		Before: before, After: after, Moves: moves,
		Profiles: planner.profiles, SlowProfiles: BuildSlowProfiles(planner.checks),
	}

	if len(moves) > 0 && !enoughGain(before, after) {
		// Recompute the untouched layout for sizing.
		plan = Plan{
			Before: before, After: before, Dropped: true,
			Profiles: BuildProfiles(checks), SlowProfiles: BuildSlowProfiles(checks),
		}
	}

	if plan.Moves == nil {
		plan.Moves = []Move{}
	}

	return plan
}

// BuildProfiles is the per-region load of the checks as they are.
func BuildProfiles(checks []CheckInput) map[string]Profile {
	return buildProfiles(checks, false)
}

// BuildSlowProfiles is BuildProfiles counting the slow-lane jobs only: the
// load that may not use the runners reserved for fast checks.
func BuildSlowProfiles(checks []CheckInput) map[string]Profile {
	return buildProfiles(checks, true)
}

func buildProfiles(checks []CheckInput, slowOnly bool) map[string]Profile {
	profiles := map[string]Profile{}

	for ci := range checks {
		check := &checks[ci]

		for ji := range check.Jobs {
			job := &check.Jobs[ji]
			if slowOnly && !job.Slow {
				continue
			}

			profile, ok := profiles[job.Region]
			if !ok {
				profile = NewProfile()
				profiles[job.Region] = profile
			}

			profile.AddJob(check.PeriodSeconds, check.Jitter+job.Shift, job.CostMs, 1)
		}
	}

	return profiles
}

func newSpreader(checks []CheckInput, params Params) *spreader {
	planner := &spreader{
		checks:    slices.Clone(checks),
		params:    params,
		profiles:  BuildProfiles(checks),
		occupants: map[string][][]int{},
		stuck:     map[string][]bool{},
		moved:     make([]bool, len(checks)),
	}

	for region := range planner.profiles {
		planner.occupants[region] = make([][]int, WindowSeconds)
		planner.stuck[region] = make([]bool, WindowSeconds)
	}

	for i := range planner.checks {
		planner.index(i, 1)
	}

	return planner
}

// index adds (sign 1) or removes (sign -1) check i from the occupants index.
func (sp *spreader) index(i int, sign int) {
	check := sp.checks[i]
	if !check.Movable {
		return
	}

	for ji := range check.Jobs {
		job := &check.Jobs[ji]
		occ := sp.occupants[job.Region]

		for _, s := range seconds(check.PeriodSeconds, check.Jitter+job.Shift, job.CostMs) {
			if sign > 0 {
				occ[s] = append(occ[s], i)
			} else {
				occ[s] = slices.DeleteFunc(occ[s], func(x int) bool { return x == i })
			}
		}
	}
}

// seconds lists, once each, the seconds a job firing at phase occupies.
func seconds(periodSeconds, phase int, costMs float64) []int {
	var out []int

	weight := RunWeight(costMs)

	fires(periodSeconds, phase, func(start int, _ float64) {
		occupy(start, weight, func(s int, _ float64) {
			out = append(out, s)
		})
	})

	slices.Sort(out)

	return slices.Compact(out)
}

func (sp *spreader) stats() map[string]Stats {
	out := make(map[string]Stats, len(sp.profiles))
	for region, p := range sp.profiles {
		out[region] = p.Stats(sp.params.PeakRatio)
	}

	return out
}

// thresholds is each region's crowded threshold. It is fixed by the mean,
// which moves never change.
func (sp *spreader) threshold(region string) float64 {
	profile := sp.profiles[region]

	sum := 0.0
	for _, v := range profile {
		sum += v
	}

	return Threshold(sum/float64(len(profile)), sp.params.PeakRatio)
}

// hottest is the most crowded second not yet found stuck, relative to its
// region's threshold. Regions are visited in name order so a plan is
// deterministic.
func (sp *spreader) hottest() (string, int, bool) {
	regions := make([]string, 0, len(sp.profiles))
	for r := range sp.profiles {
		regions = append(regions, r)
	}

	sort.Strings(regions)

	bestRegion, bestSecond, bestRatio := "", -1, 1.0

	for _, region := range regions {
		threshold := sp.threshold(region)
		profile := sp.profiles[region]
		stuck := sp.stuck[region]

		for second, load := range profile {
			if stuck[second] || load <= threshold+1e-9 {
				continue
			}

			if ratio := load / threshold; ratio > bestRatio {
				bestRegion, bestSecond, bestRatio = region, second, ratio
			}
		}
	}

	return bestRegion, bestSecond, bestSecond >= 0
}

// relieve moves one check out of the crowded second, if one can go.
func (sp *spreader) relieve(region string, second int) (Move, bool) {
	hot := sp.profiles[region][second]

	candidates := make([]int, 0, len(sp.occupants[region][second]))
	for _, i := range sp.occupants[region][second] {
		if !sp.moved[i] && MaxShift(sp.checks[i].PeriodSeconds) > 0 {
			candidates = append(candidates, i)
		}
	}

	sort.SliceStable(candidates, func(a, b int) bool {
		left, right := sp.checks[candidates[a]], sp.checks[candidates[b]]
		if wa, wb := checkWeight(left), checkWeight(right); wa != wb {
			return wa < wb
		}

		if (left.MovedAt == nil) != (right.MovedAt == nil) {
			return left.MovedAt == nil
		}

		if left.MovedAt != nil && !left.MovedAt.Equal(*right.MovedAt) {
			return left.MovedAt.Before(*right.MovedAt)
		}

		return left.UID < right.UID
	})

	for _, i := range candidates {
		if move, ok := sp.tryMove(i, hot); ok {
			return move, true
		}
	}

	return Move{}, false
}

func checkWeight(c CheckInput) float64 {
	w := 0.0
	for ji := range c.Jobs {
		w += RunWeight(c.Jobs[ji].CostMs)
	}

	return w
}

// tryMove finds check i's best shift and applies it when it lands strictly
// below hot. On failure check i is left where it was.
func (sp *spreader) tryMove(i int, hot float64) (Move, bool) {
	check := sp.checks[i]
	limit := MaxShift(check.PeriodSeconds)

	sp.place(i, check.Jitter, -1)

	bestDelta, bestLoad := 0, hot

	for d := 1; d <= limit; d++ {
		for _, delta := range [2]int{-d, d} {
			load := sp.loadAt(check, mod(check.Jitter+delta, check.PeriodSeconds))
			if load < bestLoad-1e-9 {
				bestDelta, bestLoad = delta, load
			}
		}
	}

	if bestDelta == 0 {
		sp.place(i, check.Jitter, 1)

		return Move{}, false
	}

	to := mod(check.Jitter+bestDelta, check.PeriodSeconds)
	move := Move{CheckUID: check.UID, From: check.Jitter, To: to, Delta: bestDelta}

	sp.checks[i].Jitter = to
	sp.place(i, to, 1)
	sp.moved[i] = true

	return move, true
}

// loadAt is the highest load the check's jobs would see after landing at
// jitter: the load already there plus their own. The check's own load is
// summed first, so two regions or two runs of the check sharing a second
// count together.
func (sp *spreader) loadAt(check CheckInput, jitter int) float64 {
	own := map[string]map[int]float64{}

	for ji := range check.Jobs {
		job := &check.Jobs[ji]

		loads, ok := own[job.Region]
		if !ok {
			loads = map[int]float64{}
			own[job.Region] = loads
		}

		weight := RunWeight(job.CostMs)

		fires(check.PeriodSeconds, jitter+job.Shift, func(start int, share float64) {
			occupy(start, weight, func(second int, load float64) {
				loads[second] += load * share
			})
		})
	}

	worst := 0.0

	for region, loads := range own {
		profile := sp.profiles[region]
		for second, load := range loads {
			worst = max(worst, profile[second]+load)
		}
	}

	return worst
}

// place adds (sign 1) or removes (sign -1) check i at jitter in both the
// profiles and the occupants index.
func (sp *spreader) place(i, jitter int, sign int) {
	check := sp.checks[i]
	check.Jitter = jitter

	if sign < 0 {
		sp.index(i, -1)
	}

	for ji := range check.Jobs {
		job := &check.Jobs[ji]
		sp.profiles[job.Region].AddJob(check.PeriodSeconds, jitter+job.Shift, job.CostMs, float64(sign))
	}

	if sign > 0 {
		sp.checks[i].Jitter = jitter
		sp.index(i, 1)
	}
}

// enoughGain reports whether the plan lowered the excess load, summed over
// the regions.
func enoughGain(before, after map[string]Stats) bool {
	var beforeSum, afterSum float64
	for region := range before {
		beforeSum += before[region].Excess
		afterSum += after[region].Excess
	}

	return afterSum < beforeSum-1e-9
}
