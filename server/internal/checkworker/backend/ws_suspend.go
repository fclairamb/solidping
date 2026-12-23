package backend

import "time"

// minSuspended is the smallest gap reported as a suspension: below it, the
// gap is more likely a clock adjustment than a sleeping host.
const minSuspended = 5 * time.Second

// moment is one instant on two clocks: the wall clock, and Go's monotonic
// clock, which stops while the host is suspended (Linux, Android, macOS; on
// Windows it keeps counting, so no suspension is ever measured there).
type moment struct {
	wall time.Time // no monotonic reading
	mono time.Time
}

func currentMoment() moment {
	now := time.Now()

	return moment{wall: now.Round(0), mono: now}
}

func (m moment) isZero() bool { return m.mono.IsZero() }

// elapsedBetween is the time from start to end, sleep included, and how much
// of it the host spent suspended (0 below minSuspended). A wall clock stepped
// forward in between reads as a suspension: the clocks cannot tell them apart.
func elapsedBetween(start, end moment) (time.Duration, time.Duration) {
	awake := end.mono.Sub(start.mono)

	suspended := end.wall.Sub(start.wall) - awake
	if suspended < minSuspended {
		return awake, 0
	}

	return awake + suspended, suspended
}

// elapsedAttrs are the log attributes of the time spent since start: its
// duration under key, plus "suspended" when the host slept through part of
// it. A timer that fires minutes late, or a link that dies with nothing sent,
// is then explained by the log itself. None when start is not set.
func (b *WSBackend) elapsedAttrs(key string, start moment) []any {
	if start.isZero() {
		return nil
	}

	elapsed, suspended := elapsedBetween(start, b.now())
	attrs := []any{key, elapsed.Round(time.Millisecond).String()}

	if suspended > 0 {
		attrs = append(attrs, "suspended", suspended.Round(time.Millisecond).String())
	}

	return attrs
}

// disconnectedSince is when the current outage began, zero while connected or
// before the first connection.
func (b *WSBackend) disconnectedSince() moment {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.downSince
}
