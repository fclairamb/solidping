// Package resultinvert applies an inverted check's flip to a result right
// before it is saved, and recovers the raw status of an already-inverted row.
//
// The rule (issue #1732): one helper, applied once, at every result save
// site, to the in-memory models.Result. No inversion in the checkers, in
// executeJob, in agents, or in SaveResultWithStatusTracking itself —
// everything downstream consumes the stored (inverted) status, so rollups and
// derived statuses can never double-invert.
//
// This is a leaf package on purpose (same layering as internal/failurereason):
// it imports only db/models (which itself sits under checkerdef).
package resultinvert

import (
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// Output keys written on every inverted row, and read back by RawStatus.
const (
	// OutputKeyInverted marks the row as having been flipped at save time.
	OutputKeyInverted = "inverted"
	// OutputKeyOriginalStatus holds the raw verdict as a wire word
	// ("up", "down", "timeout", "warning") — the passive evaluators read it
	// through RawStatus so a stored inverted beat is not double-inverted.
	OutputKeyOriginalStatus = "original_status"
	// OutputKeyOriginalMessage holds the message the row had before an
	// up→down flip rewrote it.
	OutputKeyOriginalMessage = "original_message"
	// OutputKeyOriginalError holds the error the row had before an up→down
	// flip rewrote it.
	OutputKeyOriginalError = "original_error"
)

// ExpectedFailureWording is what an inverted check's failure reads like: the
// probe succeeded, and that is precisely the problem. Set on BOTH output
// "error" and output "message" on an up→down flip, so every failure-reason
// reader (notifications, incident details, with=failureReason) shows it
// without reader changes.
const ExpectedFailureWording = "Expected the check to fail, but it succeeded"

// wireStatusWords are the wire words written into output["original_status"]
// and accepted by RawStatus. Lowercase, matching what API consumers read;
// deliberately not models.StatusToString, which is display-cased.
var wireStatusWords = map[models.ResultStatus]string{
	models.ResultStatusUp:      "up",
	models.ResultStatusDown:    "down",
	models.ResultStatusTimeout: "timeout",
	models.ResultStatusWarning: "warning",
}

var statusFromWireWord = func() map[string]models.ResultStatus {
	m := make(map[string]models.ResultStatus, len(wireStatusWords))
	for status, word := range wireStatusWords {
		m[word] = status
	}
	return m
}()

// invertedStatus maps a raw verdict to its inverted one. The second return
// says whether the status changes at all: error and the lifecycle / rollup
// statuses (created, running, degraded, abandoned) pass through unchanged —
// a broken probe must never look healthy, and non-terminal rows are not
// verdicts.
func invertedStatus(raw models.ResultStatus) (models.ResultStatus, bool) {
	switch raw {
	case models.ResultStatusUp:
		return models.ResultStatusDown, true // condition met = something is wrong
	case models.ResultStatusDown:
		return models.ResultStatusUp, true // condition not met = healthy
	case models.ResultStatusTimeout:
		return models.ResultStatusUp, true // a firewalled/refused target usually times out
	case models.ResultStatusWarning:
		return models.ResultStatusDown, true // warning counts as up today, so it flips with it
	default:
		return raw, false
	}
}

// ApplyInverted flips result's status and stamps its output when check is
// inverted. A no-op otherwise: a non-inverted check's result is left
// byte-identical, no output key is added.
//
// Semantics per status:
//   - up→down (the inverted failure): any existing output "error"/"message"
//     move to "original_error"/"original_message", and both "error" and
//     "message" are set to ExpectedFailureWording.
//   - down/timeout→up and warning→down (inverted pass / inverted warning):
//     the original error/message is kept as-is — it explains why the
//     condition was not met (or what the warning was).
//   - error and every unchanged status: nothing stamped, nothing rewritten.
func ApplyInverted(check *models.Check, result *models.Result) {
	if check == nil || !check.Inverted || result == nil || result.Status == nil {
		return
	}

	raw := models.ResultStatus(*result.Status)
	inverted, changed := invertedStatus(raw)
	if !changed {
		return
	}

	*result.Status = int(inverted)

	if result.Output == nil {
		result.Output = models.JSONMap{}
	}

	result.Output[OutputKeyInverted] = true
	if word, ok := wireStatusWords[raw]; ok {
		result.Output[OutputKeyOriginalStatus] = word
	}

	if raw != models.ResultStatusUp {
		// Inverted pass or inverted warning: keep the original detail where it
		// is — it is exactly what a reader of the inverted check wants.
		return
	}

	if err, ok := result.Output["error"]; ok {
		result.Output[OutputKeyOriginalError] = err
	}
	if msg, ok := result.Output["message"]; ok {
		result.Output[OutputKeyOriginalMessage] = msg
	}
	result.Output["error"] = ExpectedFailureWording
	result.Output["message"] = ExpectedFailureWording
}

// RawStatus returns the status a result carried BEFORE inversion: when the
// row is stamped as inverted and its original_status is a known word, the
// original verdict; otherwise the stored numeric status (0 when unset).
//
// The passive evaluators (passiveEvaluation, mqttListenEvaluation) read the
// last signal through this helper so a stored inverted beat is evaluated on
// its raw verdict and not double-inverted by the next evaluation.
func RawStatus(result *models.Result) models.ResultStatus {
	if result == nil || result.Status == nil {
		return 0
	}

	if inverted, ok := result.Output[OutputKeyInverted]; ok {
		if flag, ok := inverted.(bool); ok && flag {
			if word, ok := result.Output[OutputKeyOriginalStatus].(string); ok {
				if status, ok := statusFromWireWord[word]; ok {
					return status
				}
			}
		}
	}

	return models.ResultStatus(*result.Status)
}
