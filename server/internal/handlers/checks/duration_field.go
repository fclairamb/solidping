package checks

import (
	"errors"
	"fmt"

	"github.com/fclairamb/solidping/server/internal/utils/timeutils"
)

// durationFormatHint lists the duration forms every duration field of a check
// accepts, for the message of a value that parses as none of them.
const durationFormatHint = `expected a duration such as "5m", "1h30m", "PT5M" or "00:05:00"`

// invalidDurationFieldError is a duration field of a check request (period,
// regionSpread) whose value is not a duration at all. It is the caller's to
// fix, so it surfaces as a 400 VALIDATION_ERROR naming the field
// (issue #1440), never as a 500.
type invalidDurationFieldError struct {
	Field string
	Value string
	Err   error
}

func (e *invalidDurationFieldError) Error() string {
	return fmt.Sprintf("invalid %s %q: %s", e.Field, e.Value, durationFormatHint)
}

func (e *invalidDurationFieldError) Unwrap() error { return e.Err }

// asInvalidDurationField returns the invalidDurationFieldError in err's chain,
// or nil.
func asInvalidDurationField(err error) *invalidDurationFieldError {
	var fieldErr *invalidDurationFieldError
	if errors.As(err, &fieldErr) {
		return fieldErr
	}

	return nil
}

// scanDurationField parses raw as the duration of the named request field,
// wrapping a parse failure in an invalidDurationFieldError.
func scanDurationField(field, raw string) (timeutils.Duration, error) {
	var duration timeutils.Duration
	if err := duration.Scan(raw); err != nil {
		return 0, &invalidDurationFieldError{Field: field, Value: raw, Err: err}
	}

	return duration, nil
}
