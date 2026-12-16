package models

import (
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// Stop reasons of an audit stream (spec 2026-12-16-02 §7): why it is being
// turned off after its last word.
const (
	// AuditStreamStopDisabled: the admin turned the stream off.
	AuditStreamStopDisabled = "disabled"
	// AuditStreamStopIntegrationDisabled: the integration was disabled; the
	// stream pauses with its cursor on the last word.
	AuditStreamStopIntegrationDisabled = "integration_disabled"
	// AuditStreamStopIntegrationDeleted: the integration was deleted; the
	// stream row is removed once the last word is delivered.
	AuditStreamStopIntegrationDeleted = "integration_deleted"
)

// Sinks of the server-wide audit streams (spec 2026-12-16-07): the values of
// audit_streams.system_sink.
const (
	SystemSinkOTLP   = "otlp"
	SystemSinkSyslog = "syslog"
)

// SystemSinks returns the server-wide sinks, in display order.
func SystemSinks() []string {
	return []string{SystemSinkOTLP, SystemSinkSyslog}
}

// AuditStreamFoldEntry is what a stream remembers of an auth.login_failed row
// it delivered while the row may still fold (spec 2026-12-16-02 §6).
type AuditStreamFoldEntry struct {
	Count     int       `json:"count"`
	CreatedAt time.Time `json:"createdAt"`
}

// AuditStream is the audit delivery of one integration: a cursor on the events
// table and the delivery state (spec 2026-12-16-02).
type AuditStream struct {
	bun.BaseModel `bun:"table:audit_streams,alias:ast"`

	UID             string  `bun:"uid,pk,type:varchar(36)"`
	OrganizationUID *string `bun:"organization_uid"`
	IntegrationUID  *string `bun:"integration_uid"`
	// SystemSink names the sink of a server-wide stream (SystemSinkOTLP,
	// SystemSinkSyslog), which has no organization and no integration
	// (spec 2026-12-16-07).
	SystemSink *string  `bun:"system_sink"`
	Enabled    bool     `bun:"enabled,notnull"`
	Categories []string `bun:"categories,type:jsonb,notnull"`
	// CursorAt / CursorUID is the sort key of the last delivered event;
	// delivery resumes strictly after it. CursorUID is "" at the enable time.
	CursorAt  time.Time                       `bun:"cursor_at,notnull"`
	CursorUID string                          `bun:"cursor_uid,notnull"`
	FoldState map[string]AuditStreamFoldEntry `bun:"fold_state,type:jsonb,notnull"`
	// StopAfterAt / StopReason are set while the stream is being turned off.
	StopAfterAt         *time.Time `bun:"stop_after_at"`
	StopReason          *string    `bun:"stop_reason"`
	ConsecutiveFailures int        `bun:"consecutive_failures,notnull"`
	FailingSince        *time.Time `bun:"failing_since"`
	LastError           *string    `bun:"last_error"`
	LastErrorAt         *time.Time `bun:"last_error_at"`
	LastErrorStatus     *int       `bun:"last_error_status"`
	LastErrorEventUID   *string    `bun:"last_error_event_uid"`
	LastErrorEventType  *string    `bun:"last_error_event_type"`
	LastSuccessAt       *time.Time `bun:"last_success_at"`
	NextAttemptAt       time.Time  `bun:"next_attempt_at,notnull"`
	LeaseOwner          *string    `bun:"lease_owner"`
	LeaseUntil          *time.Time `bun:"lease_until"`
	// FirstNoticeAt / LastNoticeAt / NoticeCount track the failing notices
	// sent to the org's admins in the current run of failures (spec
	// 2026-12-16-04). Cleared by the recovery notice and by a disable.
	FirstNoticeAt *time.Time `bun:"first_notice_at"`
	LastNoticeAt  *time.Time `bun:"last_notice_at"`
	NoticeCount   int        `bun:"notice_count,notnull"`
	CreatedAt     time.Time  `bun:"created_at,notnull"`
	UpdatedAt     time.Time  `bun:"updated_at,notnull"`
}

// NewAuditStream builds the stream of an integration, enabled from cursorAt.
func NewAuditStream(orgUID, integrationUID string, categories []string, cursorAt time.Time) *AuditStream {
	now := time.Now()

	return &AuditStream{
		UID:             uuid.New().String(),
		OrganizationUID: &orgUID,
		IntegrationUID:  &integrationUID,
		Enabled:         true,
		Categories:      categories,
		CursorAt:        cursorAt,
		FoldState:       map[string]AuditStreamFoldEntry{},
		NextAttemptAt:   now,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
}

// NewSystemAuditStream builds a server-wide stream, enabled from cursorAt.
func NewSystemAuditStream(sink string, categories []string, cursorAt time.Time) *AuditStream {
	now := time.Now()

	return &AuditStream{
		UID:           uuid.New().String(),
		SystemSink:    &sink,
		Enabled:       true,
		Categories:    categories,
		CursorAt:      cursorAt,
		FoldState:     map[string]AuditStreamFoldEntry{},
		NextAttemptAt: now,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
}

// AuditStreamConfigUpdate is an admin-side change of a stream. Nil fields are
// left untouched. It never writes the delivery state a job holds (cursor
// progress, lease), except where a field below says so.
type AuditStreamConfigUpdate struct {
	Enabled    *bool
	Categories []string
	// Restart moves the cursor to (CursorAt, "") and clears the fold state
	// and the failure fields: the stream starts afresh.
	Restart  bool
	CursorAt time.Time
	// SetStop sets StopAfterAt / StopReason; ClearStop removes them.
	SetStop     bool
	StopAfterAt time.Time
	StopReason  string
	ClearStop   bool
	// NextAttemptAt, when set, makes the stream due at that time.
	NextAttemptAt *time.Time
}

// AuditStreamProgress is what a delivery job persists after a slice the
// receiver accepted (or when it moves the cursor on its own, e.g. retention).
type AuditStreamProgress struct {
	UID        string
	LeaseOwner string
	CursorAt   time.Time
	CursorUID  string
	FoldState  map[string]AuditStreamFoldEntry
	LeaseUntil time.Time
	// Delivered marks a success: failure fields reset, last_success_at set.
	Delivered bool
	At        time.Time
}

// AuditStreamFailure is what a delivery job persists after a failed attempt.
type AuditStreamFailure struct {
	UID                 string
	LeaseOwner          string
	ConsecutiveFailures int
	FailingSince        time.Time
	Error               string
	At                  time.Time
	Status              *int
	EventUID            string
	EventType           string
	NextAttemptAt       time.Time
}
