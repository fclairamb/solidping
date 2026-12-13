// Package review is the daily scheduling review (spec 2026-12-08-01). It does
// two things, in this order:
//
//  1. Spread: it builds a per-second load profile of each region and moves a
//     bounded number of checks out of crowded seconds, by pinning their phase
//     (checks.phase_offset_seconds).
//  2. Size: it compares the region's peak load and start delay with the runner
//     slots its workers reported, and says whether workers should be added or
//     removed. It never changes a pool or a replica count itself.
//
// Spreading runs first because a successful spread lowers the peak the sizing
// is judged on. The planning and the verdict are pure functions over plain
// inputs (this file, profile.go, spread.go, sizing.go); store.go reads them
// from and writes the moves to the database.
package review

import (
	"time"
)

// WindowSeconds is the span of the load profile: one hour, one bucket per
// second. Periods that divide it (every minute-based period) fold in exactly;
// the others are close enough for a daily estimate.
const WindowSeconds = 3600

// Defaults of the review parameters (spec 2026-12-08-01, "Decisions").
const (
	// DefaultPeakRatio: a second is crowded above 1.5 × the region's mean load.
	DefaultPeakRatio = 1.5
	// DefaultMaxMovesPercent: at most 2 % of a run's movable checks move.
	DefaultMaxMovesPercent = 2.0
	// DefaultCooldown: a check moved less than 7 days ago is not moved again.
	DefaultCooldown = 7 * 24 * time.Hour
	// MinMovablePeriodSeconds: checks faster than every 10 s are never moved.
	MinMovablePeriodSeconds = 10
	// MaxShiftSeconds caps how far a check moves, whatever its period.
	MaxShiftSeconds = 30
	// MinPeakLoad is the floor of the crowded threshold, in runner-seconds: a
	// lightly loaded region does not chase a second holding two pings.
	MinPeakLoad = 2.0
)

// JobInput is one check job of a check, as the review sees it.
type JobInput struct {
	// Region is the job's region; "" for a region-less job.
	Region string
	// Shift is the job's offset from the check's base phase, in seconds: its
	// region index × the inter-region spread.
	Shift int
	// CostMs is the job's execution-time EWMA.
	CostMs float64
	// DelayMs is the job's start-delay EWMA.
	DelayMs float64
	// Slow is true for a slow-lane job: it may not use the runners reserved
	// for fast checks.
	Slow bool
}

// CheckInput is one check and its jobs. The jobs of a check move together:
// moving the check shifts every region by the same amount, so the regions stay
// evenly staggered.
type CheckInput struct {
	UID string
	// PeriodSeconds is the check period.
	PeriodSeconds int
	// Jitter is the check's base phase in seconds, in [0, PeriodSeconds): its
	// pinned offset, or the hash jitter.
	Jitter int
	// Movable is false for the checks the review never moves (passive, too
	// fast, crawl, moved during the cooldown).
	Movable bool
	// MovedAt is when the review last moved the check, nil if never.
	MovedAt *time.Time
	Jobs    []JobInput
}

// Params tunes a spread plan.
type Params struct {
	// PeakRatio is the crowded threshold, as a multiple of the region's mean.
	PeakRatio float64
	// MaxMoves caps the moves of the plan.
	MaxMoves int
}

// MaxShift is how far a check of the given period may move, in seconds:
// min(10 % of the period, MaxShiftSeconds). 0 means it cannot move.
func MaxShift(periodSeconds int) int {
	return min(periodSeconds/10, MaxShiftSeconds)
}

// MaxMovesFor turns a percentage of the movable checks into a move budget, at
// least one move when anything is movable.
func MaxMovesFor(movable int, percent float64) int {
	if movable <= 0 {
		return 0
	}

	if percent <= 0 {
		percent = DefaultMaxMovesPercent
	}

	return max(1, int(float64(movable)*percent/100))
}

// Approximate memory one runner can cost at its worst (a large HTTP body, a
// TLS handshake, a JS check), and the memory the rest of the process needs.
// Deliberately rough: the hint only tells "raise the pool" from "add a host".
const (
	runnerMemoryBytes   = 8 << 20
	processReserveBytes = 256 << 20
	maxPoolHintCap      = 1000
)

// MaxPoolHint is the largest runner pool the given memory limit leaves room
// for, or nil when the limit is unknown. It takes memlimit.EffectiveMemoryBytes
// as is.
func MaxPoolHint(memoryBytes int64, known bool) *int {
	if !known || memoryBytes <= 0 {
		return nil
	}

	n := int((memoryBytes - processReserveBytes) / runnerMemoryBytes)
	n = max(1, min(n, maxPoolHintCap))

	return &n
}
