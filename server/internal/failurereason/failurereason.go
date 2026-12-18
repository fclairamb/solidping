// Package failurereason derives the one-line reason a result failed. Single
// home of the derivation so the incident snapshot (incident.details
// failure_reason, read by the Slack formatters) and the results API
// (with=failureReason) cannot drift.
//
// NOTE: this cannot live in checkerdef — db/models already imports
// checkerdef, so a helper needing models.JSONMap/ResultStatus there would
// create an import cycle. It is a leaf package on purpose: only checkerdef
// and db/models below it.
package failurereason

import (
	"encoding/json"
	"math"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// Canonical status-fallback keys, as written into incident.details and read
// back by getFailureReason. Never change these strings casually.
const (
	ReasonDown    = "down"
	ReasonTimeout = "timeout"
	ReasonError   = "error"
)

// OutputError returns output[checkerdef.OutputKeyError] when it is a
// non-empty string, else "". RAW and UNTRIMMED on purpose: the incidents path
// must stay byte-identical; normalization is the results caller's business.
func OutputError(output models.JSONMap) string {
	return outputString(output, checkerdef.OutputKeyError)
}

// OutputMessage returns output[checkerdef.OutputKeyMessage] (passive checks
// and plugins) when it is a non-empty string, else "".
func OutputMessage(output models.JSONMap) string {
	return outputString(output, checkerdef.OutputKeyMessage)
}

// outputString reads a non-empty string field from the output map.
func outputString(output models.JSONMap, key string) string {
	if output == nil {
		return ""
	}

	s, ok := output[key].(string)
	if !ok || s == "" {
		return ""
	}

	return s
}

// StatusCode returns output[checkerdef.OutputKeyStatusCode] as an int.
// After a jsonb roundtrip the value can surface as int, int64, float64 or
// json.Number — same switch as aichecks.payloadInt. ok is false when the key
// is absent, not numeric, or not a whole number.
func StatusCode(output models.JSONMap) (int, bool) {
	if output == nil {
		return 0, false
	}

	switch v := output[checkerdef.OutputKeyStatusCode].(type) {
	case int:
		return v, true
	case int64:
		return int(v), true
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) || v != math.Trunc(v) {
			return 0, false
		}

		return int(v), true
	case json.Number:
		n, err := v.Int64()
		if err != nil {
			return 0, false
		}

		return int(n), true
	default:
		return 0, false
	}
}

// StatusFallback returns the status-derived key: timeout, error, else down.
// Exhaustive over models.ResultStatus so the exhaustive linter stays a real
// check (mirrors the switch in incidents.failure_details.go).
func StatusFallback(status *int) string {
	if status == nil {
		return ReasonDown
	}

	switch models.ResultStatus(*status) {
	case models.ResultStatusTimeout:
		return ReasonTimeout
	case models.ResultStatusError:
		return ReasonError
	// ResultStatusAbandoned sits here rather than beside Error on purpose: a
	// reaped attempt is not a failure the monitored service produced, and it
	// can never reach this path anyway (the reaper writes the row directly and
	// incident processing skips statuses that are neither success, failure nor
	// warning). Listed explicitly so the exhaustive linter stays a real check.
	case models.ResultStatusCreated, models.ResultStatusRunning, models.ResultStatusUp,
		models.ResultStatusDown, models.ResultStatusDegraded, models.ResultStatusWarning,
		models.ResultStatusAbandoned:
		return ReasonDown
	default:
		return ReasonDown
	}
}
