// Package evidencepack streams the evidence pack of a period (spec
// 2026-12-13-12): one zip an auditor can read offline, with the availability
// report, the incidents and their post-mortems, the audit log, the changes,
// the inventory and the access review of an organization.
package evidencepack

import (
	"errors"
	"fmt"
	"time"

	"github.com/fclairamb/solidping/server/internal/slo"
)

// MaxPeriod is the longest period one pack may cover.
const MaxPeriod = 366 * 24 * time.Hour

var (
	errFromRequired = errors.New("from is required")
	errToRequired   = errors.New("to is required")
	errBadTimezone  = errors.New("timezone must be an IANA time zone name")
	errBadRange     = errors.New("from must be before to")
	errTooLong      = errors.New("the period must not exceed 366 days")
)

// Params is a validated pack request.
type Params struct {
	// From is inclusive, To exclusive.
	From time.Time
	To   time.Time
	// Timezone is the IANA name the period is labeled in.
	Timezone string
	Location *time.Location
}

// ParseParams validates the raw query parameters. from and to are RFC 3339
// timestamps or plain dates (read in the timezone); to is clamped to now.
func ParseParams(fromRaw, toRaw, timezoneRaw string, now time.Time) (*Params, error) {
	if fromRaw == "" {
		return nil, errFromRequired
	}

	if toRaw == "" {
		return nil, errToRequired
	}

	return parseParams(fromRaw, toRaw, timezoneRaw, now, 0)
}

// ParseParamsWithDefault is ParseParams where both bounds are optional: an
// empty to is now, an empty from is period before to.
func ParseParamsWithDefault(
	fromRaw, toRaw, timezoneRaw string, now time.Time, period time.Duration,
) (*Params, error) {
	return parseParams(fromRaw, toRaw, timezoneRaw, now, period)
}

func parseParams(fromRaw, toRaw, timezoneRaw string, now time.Time, period time.Duration) (*Params, error) {
	timezone := timezoneRaw
	if timezone == "" {
		timezone = "UTC"
	}

	loc, err := slo.LoadLocation(timezone)
	if err != nil {
		return nil, errBadTimezone
	}

	until := now
	if toRaw != "" {
		if until, err = parseInstant(toRaw, loc); err != nil {
			return nil, fmt.Errorf("to: %w", err)
		}
	}

	if !until.Before(now) {
		// Whole seconds: the manifest and the filenames carry RFC 3339 seconds,
		// and the data must be filtered on exactly what they say.
		until = now.Truncate(time.Second)
	}

	from := until.Add(-period)
	if fromRaw != "" {
		if from, err = parseInstant(fromRaw, loc); err != nil {
			return nil, fmt.Errorf("from: %w", err)
		}
	}

	if !from.Before(until) {
		return nil, errBadRange
	}

	if until.Sub(from) > MaxPeriod {
		return nil, errTooLong
	}

	return &Params{From: from.UTC(), To: until.UTC(), Timezone: timezone, Location: loc}, nil
}

func parseInstant(raw string, loc *time.Location) (time.Time, error) {
	if parsed, err := time.Parse(time.RFC3339, raw); err == nil {
		return parsed, nil
	}

	parsed, err := time.ParseInLocation(time.DateOnly, raw, loc)
	if err != nil {
		return time.Time{}, fmt.Errorf("%q is not an RFC 3339 date: %w", raw, err)
	}

	return parsed, nil
}
