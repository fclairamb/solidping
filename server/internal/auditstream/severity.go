package auditstream

import "github.com/fclairamb/solidping/server/internal/db/models"

// Level is the severity of an audit event in a log pipeline. It is shared
// by the sinks that carry one (OTLP logs, syslog): each maps it to its own
// scale.
type Level string

// Severity levels of audit events.
const (
	// LevelWarning flags what a security team watches: failed sign-ins,
	// misused tokens and a stream that stopped carrying the trail.
	LevelWarning Level = "warning"
	// LevelNotice is every other audit event.
	LevelNotice Level = "notice"
)

// Severity returns the level of an event type (spec 2026-12-16-05 §3).
func Severity(eventType string) Level {
	switch models.EventType(eventType) { //nolint:exhaustive // every other type is a notice.
	case models.EventTypeAuthLoginFailed,
		models.EventTypeAuthTokenMisuse,
		models.EventTypeIntegrationAuditStreamDisabled,
		models.EventTypeIntegrationAuditStreamSkipped,
		models.EventTypeIntegrationAuditStreamFailing:
		return LevelWarning
	default:
		return LevelNotice
	}
}
