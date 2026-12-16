package models

import "time"

// Values of checks.sample_state (spec 2026-12-16-21).
const (
	// SampleStatePending is a sample seeded at first boot that has not had a
	// successful run yet. Its failures never open an incident.
	SampleStatePending = "pending"
	// SampleStateOK is a sample that has had at least one successful run: an
	// ordinary check from then on, that only carries the label.
	SampleStateOK = "ok"
	// SampleStateUnavailable is a sample that never succeeded and that the
	// server paused (enabled = false).
	SampleStateUnavailable = "unavailable"
)

// SampleGracePeriod is how long a pending sample may fail, from its first
// failure, before the server pauses it. One success in the window makes it ok.
const SampleGracePeriod = 10 * time.Minute

// SampleErrorMaxLen caps the error text kept in a check.sample_unavailable event.
const SampleErrorMaxLen = 500

// IsSample reports whether the check was seeded as a sample at first boot.
func (c *Check) IsSample() bool {
	return c.SampleState != nil
}

// IsPendingSample reports whether the check is a sample that never worked yet.
func (c *Check) IsPendingSample() bool {
	return c.SampleState != nil && *c.SampleState == SampleStatePending
}

// IsSampleState reports whether s is one of the three sample_state values.
func IsSampleState(s string) bool {
	switch s {
	case SampleStatePending, SampleStateOK, SampleStateUnavailable:
		return true
	}

	return false
}
