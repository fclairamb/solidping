package review

import (
	"math"
	"sort"
	"time"
)

// Mover defaults (spec 2026-12-08-01, Decisions).
const (
	DefaultTargetFactor = 1.5
	DefaultBudgetShare  = 0.02
	DefaultCooldown     = 7 * 24 * time.Hour
	// MaxWindow caps the move window; the window is min(10 % of period, MaxWindow).
	MaxWindow = 30 * time.Second
	// MinGain is the share by which a move must lower the load of the peak
	// second it relieves.
	MinGain = 0.05
)

// MoverConfig tunes the greedy mover.
type MoverConfig struct {
	// TargetFactor: a second is "too loaded" above mean x TargetFactor.
	TargetFactor float64
	// BudgetShare is the share of a region's checks that may move per run.
	BudgetShare float64
	Cooldown    time.Duration
	Now         time.Time
}

func (c MoverConfig) withDefaults() MoverConfig {
	if c.TargetFactor <= 0 {
		c.TargetFactor = DefaultTargetFactor
	}

	if c.BudgetShare <= 0 {
		c.BudgetShare = DefaultBudgetShare
	}

	if c.Cooldown <= 0 {
		c.Cooldown = DefaultCooldown
	}

	return c
}

// Move is one check moved by Delta seconds.
type Move struct {
	CheckUID string
	Period   time.Duration
	// Delta is the shift in seconds, in [-window, +window].
	Delta int
	// NewBase is the check's new stored phase in seconds, in [0, period).
	NewBase int
}

// Window is the largest shift allowed for a period: min(10 % of period, 30 s).
func Window(period time.Duration) int {
	w := period / 10
	if w > MaxWindow {
		w = MaxWindow
	}

	return int(w / time.Second)
}

// Budget is the number of checks one region may move per run: BudgetShare of
// its distinct checks, rounded up (so a small region can still move one).
func Budget(checks int, share float64) int {
	if checks <= 0 {
		return 0
	}

	return int(math.Ceil(float64(checks) * share))
}

// SpreadRegion runs the greedy mover on the entries of ONE region and returns
// the moves it would make, most loaded second first. entries are the region's
// jobs; others are the jobs of the other regions, only used to apply a move
// consistently to every job of the same check. moved holds the checks already
// moved by this run (in a previous region): they are neither moved again nor
// counted against the budget here.
//
// The entries' Base is updated in place, so the caller can recompute the
// profile after the run and the next region sees the moved phases.
func SpreadRegion(
	cfg MoverConfig, entries, others []*Entry, moved map[string]bool,
) []Move {
	cfg = cfg.withDefaults()

	checks := map[string]bool{}
	for _, e := range entries {
		checks[e.CheckUID] = true
	}

	budget := Budget(len(checks), cfg.BudgetShare)
	prof := BuildProfile(entries)
	target := prof.Mean() * cfg.TargetFactor
	skip := map[int]bool{}

	var moves []Move

	for len(moves) < budget {
		sec, load := hottestSecond(prof, skip, target)
		if sec < 0 {
			break
		}

		move, ok := tryRelieve(cfg, entries, prof, sec, load, moved)
		if !ok {
			skip[sec] = true

			continue
		}

		applyMove(move, entries, others, prof)
		moved[move.CheckUID] = true
		moves = append(moves, move)
	}

	return moves
}

func hottestSecond(prof *Profile, skip map[int]bool, target float64) (int, float64) {
	best, load := -1, target

	for i, v := range prof {
		if v > load && !skip[i] {
			best, load = i, v
		}
	}

	return best, load
}

// occupies reports whether the entry runs during second sec.
func occupies(e *Entry, sec int) bool {
	hit := false

	e.forEachSecond(e.Phase(), func(s int, _ float64) {
		if s == sec {
			hit = true
		}
	})

	return hit
}

// tryRelieve picks the cheapest movable check running in sec and the best
// shift for it. ok is false when no candidate can bring the peak down.
func tryRelieve(
	cfg MoverConfig, entries []*Entry, prof *Profile, sec int, load float64, moved map[string]bool,
) (Move, bool) {
	var cands []*Entry

	for _, e := range entries {
		if !e.Movable || moved[e.CheckUID] || inCooldown(e, cfg) || !occupies(e, sec) {
			continue
		}

		cands = append(cands, e)
	}

	// Cheapest first, then the one moved longest ago (never moved first).
	sort.SliceStable(cands, func(i, j int) bool {
		if cands[i].CostMs != cands[j].CostMs {
			return cands[i].CostMs < cands[j].CostMs
		}

		return movedBefore(cands[i], cands[j])
	})

	for _, cand := range cands {
		if delta, ok := bestShift(cand, prof, load); ok {
			period := cand.PeriodSeconds()

			return Move{
				CheckUID: cand.CheckUID, Period: cand.Period, Delta: delta,
				NewBase: (((cand.Base + delta) % period) + period) % period,
			}, true
		}
	}

	return Move{}, false
}

func inCooldown(e *Entry, cfg MoverConfig) bool {
	return e.MovedAt != nil && cfg.Now.Sub(*e.MovedAt) < cfg.Cooldown
}

func movedBefore(first, second *Entry) bool {
	if first.MovedAt == nil {
		return second.MovedAt != nil
	}

	if second.MovedAt == nil {
		return false
	}

	return first.MovedAt.Before(*second.MovedAt)
}

// bestShift finds the shift within the window that puts the entry on the least
// loaded seconds. It is kept only when the loudest second it would then occupy
// is at least MinGain below the second it leaves (hysteresis: the layout
// converges instead of shuffling).
func bestShift(entry *Entry, prof *Profile, load float64) (int, bool) {
	win := Window(entry.Period)
	if win < 1 {
		return 0, false
	}

	// Load without the entry itself.
	rest := *prof
	entry.forEachSecond(entry.Phase(), func(s int, w float64) { rest[s] -= w })

	bestDelta, bestMax := 0, math.Inf(1)

	for _, shift := range shiftOrder(win) {
		high := 0.0

		entry.forEachSecond(shiftedPhase(entry, shift), func(s int, w float64) {
			if v := rest[s] + w; v > high {
				high = v
			}
		})

		if high < bestMax {
			bestDelta, bestMax = shift, high
		}
	}

	if bestMax > load*(1-MinGain) {
		return 0, false
	}

	return bestDelta, true
}

func shiftedPhase(e *Entry, d int) int {
	p := e.PeriodSeconds()

	return (((e.Phase() + d) % p) + p) % p
}

// shiftOrder lists the shifts to try, closest to the current phase first.
func shiftOrder(win int) []int {
	out := make([]int, 0, 2*win)

	for d := 1; d <= win; d++ {
		out = append(out, d, -d)
	}

	return out
}

// applyMove shifts every job of the moved check (all regions) and updates the
// region's profile.
func applyMove(move Move, entries, others []*Entry, prof *Profile) {
	for _, entry := range entries {
		if entry.CheckUID != move.CheckUID {
			continue
		}

		entry.forEachSecond(entry.Phase(), func(s int, w float64) { prof[s] -= w })

		entry.Base = move.NewBase
		entry.forEachSecond(entry.Phase(), func(s int, w float64) { prof[s] += w })
	}

	for _, entry := range others {
		if entry.CheckUID == move.CheckUID {
			entry.Base = move.NewBase
		}
	}
}
