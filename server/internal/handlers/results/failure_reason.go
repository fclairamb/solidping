package results

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/failurereason"
)

// maxFailureReasonRunes caps the derived failure reason. Runes, not bytes
// (repo precedent: truncateRunes in notifications/markup_escape.go,
// truncateErrorToFit in handlers/incidents/failure_details.go), so
// target-controlled multi-byte text stays valid UTF-8.
const maxFailureReasonRunes = 300

// Status-derived fallbacks when the result carries no output message/status
// code to explain the failure.
const (
	fallbackTimedOut = "Timed out"
	fallbackError    = "Error"
	fallbackDown     = "Down"
)

// failureReasonFor derives the one-line reason a raw result failed: the
// output error, else its message, else "HTTP <status_code>", else a
// status-derived fallback (Timed out / Error / Down). The second return is
// false for rollup rows (their output is only what their probes had in common,
// not the cause of one failure), non-failure statuses, and results with
// nothing to say — the field is then omitted from the response.
func failureReasonFor(result *models.Result) (string, bool) {
	if result.PeriodType != models.PeriodTypeRaw || result.Status == nil {
		return "", false
	}

	switch models.ResultStatus(*result.Status) {
	case models.ResultStatusDown, models.ResultStatusTimeout, models.ResultStatusError:
		// a failure: derive a reason below
	case models.ResultStatusCreated, models.ResultStatusRunning, models.ResultStatusUp,
		models.ResultStatusDegraded, models.ResultStatusWarning, models.ResultStatusAbandoned:
		return "", false
	default:
		return "", false
	}

	if s := failurereason.OutputError(result.Output); s != "" {
		return normalizeFailureReason(s), true
	}

	if s := failurereason.OutputMessage(result.Output); s != "" {
		return normalizeFailureReason(s), true
	}

	if code, ok := failurereason.StatusCode(result.Output); ok {
		return fmt.Sprintf("HTTP %d", code), true
	}

	switch models.ResultStatus(*result.Status) {
	case models.ResultStatusTimeout:
		return fallbackTimedOut, true
	case models.ResultStatusError:
		return fallbackError, true
	case models.ResultStatusDown:
		return fallbackDown, true
	case models.ResultStatusCreated, models.ResultStatusRunning, models.ResultStatusUp,
		models.ResultStatusDegraded, models.ResultStatusWarning, models.ResultStatusAbandoned:
		return fallbackDown, true
	default:
		return fallbackDown, true
	}
}

// normalizeFailureReason collapses every whitespace run (newlines, tabs,
// indentation) to one space, trims, and caps at 300 runes — rune boundaries,
// never bytes, so target-controlled multi-byte text stays valid UTF-8.
func normalizeFailureReason(s string) string {
	normalized := strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(normalized) <= maxFailureReasonRunes {
		return normalized
	}

	return string([]rune(normalized)[:maxFailureReasonRunes]) + "…"
}
