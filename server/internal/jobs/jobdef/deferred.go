package jobdef

import (
	"errors"
	"math/rand/v2"
	"time"
)

// Deferral delay bounds: a deferred job comes back 10 to 30 s later.
const (
	MinDeferDelay = 10 * time.Second
	MaxDeferDelay = 30 * time.Second
)

// RandomDeferDelay returns a random delay within [MinDeferDelay, MaxDeferDelay].
func RandomDeferDelay() time.Duration {
	return MinDeferDelay + rand.N(MaxDeferDelay-MinDeferDelay+1)
}

// DeferredError tells the worker the job could not run yet (a local rate
// limit, not a failure): it is rescheduled After later without consuming a
// retry, however many times it is deferred.
type DeferredError struct {
	Err error
	// After is the delay before the job runs again. Zero or less picks a
	// random delay within [MinDeferDelay, MaxDeferDelay].
	After time.Duration
}

func (e *DeferredError) Error() string {
	return e.Err.Error()
}

func (e *DeferredError) Unwrap() error {
	return e.Err
}

// NewDeferredError creates a deferral; after <= 0 picks a random 10-30 s delay.
func NewDeferredError(err error, after time.Duration) *DeferredError {
	return &DeferredError{Err: err, After: after}
}

// DeferDelay reports whether err is a deferral and the delay to apply.
func DeferDelay(err error) (time.Duration, bool) {
	var deferred *DeferredError
	if !errors.As(err, &deferred) {
		return 0, false
	}

	if deferred.After <= 0 {
		return RandomDeferDelay(), true
	}

	return deferred.After, true
}
