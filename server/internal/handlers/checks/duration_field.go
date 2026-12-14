package checks

import (
	"fmt"

	"github.com/fclairamb/solidping/server/internal/utils/timeutils"
)

// durationFieldError reports a request duration field (period, regionSpread)
// that does not parse (issue #1440). It is a caller mistake, so the handlers
// answer a 400 VALIDATION_ERROR naming Field instead of the 500 a bare
// timeutils parse error used to produce.
type durationFieldError struct {
	Field string
	Code  string
	Value string
	Err   error
}

func (e *durationFieldError) Error() string {
	return fmt.Sprintf("invalid %s %q: expected a duration such as \"30s\", \"5m\", \"PT1M\" or \"00:01:00\"",
		e.Field, e.Value)
}

func (e *durationFieldError) Unwrap() error { return e.Err }

// scanDurationField parses a request duration field, wrapping a parse failure
// in a durationFieldError for field.
func scanDurationField(field, code, raw string) (timeutils.Duration, error) {
	var duration timeutils.Duration
	if err := duration.Scan(raw); err != nil {
		return 0, &durationFieldError{Field: field, Code: code, Value: raw, Err: err}
	}

	return duration, nil
}

// scanPeriod parses a request's period.
func scanPeriod(raw string) (timeutils.Duration, error) {
	return scanDurationField(fieldPeriod, CodeInvalidPeriod, raw)
}

// scanRegionSpread parses a request's regionSpread.
func scanRegionSpread(raw string) (timeutils.Duration, error) {
	return scanDurationField(fieldRegionSpread, CodeInvalidRegionSpread, raw)
}
