package review

import "time"

// MoveRecord is one move as stored in the review result.
type MoveRecord struct {
	CheckUID string `json:"checkUid"`
	Delta    int    `json:"deltaSeconds"`
	NewBase  int    `json:"phaseOffset"`
}

// RegionResult is the review of one region.
type RegionResult struct {
	Region string `json:"region"`
	Jobs   int    `json:"jobs"`
	// PeakRatioBefore / PeakRatioAfter are peak / mean of the load profile
	// before and after the moves.
	PeakRatioBefore float64      `json:"peakRatioBefore"`
	PeakRatioAfter  float64      `json:"peakRatioAfter"`
	SecondsAbove    int          `json:"secondsAboveTarget"`
	Moves           []MoveRecord `json:"moves"`
	// QuietSeconds are the least loaded seconds of the window, where a new
	// check is best placed.
	QuietSeconds []int  `json:"quietSeconds,omitempty"`
	Sizing       Sizing `json:"sizing"`
}

// Result is the whole review, stored as the job output and served by
// GET /api/mgmt/scheduling-review.
type Result struct {
	RanAt time.Time `json:"ranAt"`
	// ApplySpread is false for a dry run: Moves were computed, not written.
	ApplySpread bool           `json:"applySpread"`
	Regions     []RegionResult `json:"regions"`
}

// QuietSeconds returns the n least loaded seconds of the profile, lightest
// first, ties broken by second.
func QuietSeconds(prof *Profile, n int) []int {
	idx := make([]int, WindowSeconds)
	for i := range idx {
		idx[i] = i
	}

	sortByLoad(idx, prof)

	if n > len(idx) {
		n = len(idx)
	}

	return idx[:n]
}

// PickQuiet chooses one of the quiet seconds for a new check and folds it into
// the check's period: (second mod period). key spreads successive new checks
// over the list instead of stacking them on the lightest second. ok is false
// when there is no hint or the period cannot hold a phase.
func PickQuiet(quiet []int, key uint64, period time.Duration) (int, bool) {
	secs := int(period / time.Second)
	if len(quiet) == 0 || secs < int(MinMovablePeriod/time.Second) {
		return 0, false
	}

	return quiet[int(key%uint64(len(quiet)))] % secs, true
}

// ShouldReschedule decides whether a moved job's scheduled_at follows its new
// phase now. current is the job's pending scheduled_at; the new tick is
// accepted only when it is in the future and within +/-window of current: the
// interval from the previous run then changes by at most the window, once, and
// no run is skipped. Otherwise the job keeps current for this cycle and the new
// phase starts from the run after.
func ShouldReschedule(current *time.Time, tick, now time.Time, window time.Duration) bool {
	if current == nil || !tick.After(now) {
		return false
	}

	diff := tick.Sub(*current)

	return diff >= -window && diff <= window
}
