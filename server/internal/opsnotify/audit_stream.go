package opsnotify

import (
	"strconv"
	"strings"
	"time"

	"github.com/fclairamb/solidping/server/internal/i18n"
)

// Kinds of an AuditStreamFailing notice. They all travel under
// EventAuditStreamFailing: one subscription covers the failure, its
// reminders, the recovery and a retention gap.
const (
	AuditStreamNoticeFailing      = "failing"
	AuditStreamNoticeRecovered    = "recovered"
	AuditStreamNoticeRetentionGap = "retention_gap"
)

// noticeTimeLayout writes the times of an audit stream notice.
const noticeTimeLayout = "2006-01-02 15:04 UTC"

// AuditStreamFailing is a notice about a server-wide audit stream (spec
// 2026-12-16-07 §5): it stays down, it is back, or events were deleted
// before it could deliver them. It travels the job queue, so its JSON tags
// are a compatibility contract with queued rows.
type AuditStreamFailing struct {
	// Kind is AuditStreamNoticeFailing, AuditStreamNoticeRecovered or
	// AuditStreamNoticeRetentionGap.
	Kind string `json:"kind"`
	// Sink is the server-wide sink: otlp or syslog.
	Sink string `json:"sink"`
	// Since is when the failures started (failing, recovered).
	Since time.Time `json:"since,omitzero"`
	// LastError is the error of the last attempt (failing).
	LastError string `json:"lastError,omitempty"`
	// Pending is how many events wait (failing), capped; PendingMore is set
	// when the cap was reached.
	Pending     int  `json:"pending"`
	PendingMore bool `json:"pendingMore,omitempty"`
	// RetentionDays is the audit retention (0 keeps forever).
	RetentionDays int `json:"retentionDays"`
	// Reminder is 0 for the first failing notice, then 1, 2...
	Reminder int `json:"reminder,omitempty"`
	// RecoveredAt is when delivery succeeded again (recovered).
	RecoveredAt time.Time `json:"recoveredAt,omitzero"`
	// From and To bound the deleted events (retention_gap).
	From time.Time `json:"from,omitzero"`
	To   time.Time `json:"to,omitzero"`
}

// NewAuditStreamNotice is the operator notice of a server-wide audit stream.
func NewAuditStreamNotice(notice *AuditStreamFailing, url string) *Notice {
	subject, body := notice.Localize(i18n.English)

	return &Notice{Event: EventAuditStreamFailing, Subject: subject, Body: body, URL: url, Localized: notice}
}

// Localize implements Localizer.
func (a *AuditStreamFailing) Localize(loc i18n.Locale) (string, string) {
	stamp := func(t time.Time) string { return t.UTC().Format(noticeTimeLayout) }

	var lines []string

	switch a.Kind {
	case AuditStreamNoticeRecovered:
		lines = []string{
			loc.T("notices.auditStream.recovered.intro", "sink", a.Sink),
			"",
			loc.T("notices.auditStream.recovered.outage", "since", stamp(a.Since), "recoveredAt", stamp(a.RecoveredAt)),
		}

		return tagInstance + loc.T("notices.auditStream.recovered.subject", "sink", a.Sink), strings.Join(lines, "\n")
	case AuditStreamNoticeRetentionGap:
		lines = []string{
			loc.T("notices.auditStream.retentionGap.intro", "sink", a.Sink, "days", a.RetentionDays),
			"",
			loc.T("notices.auditStream.retentionGap.range", "from", stamp(a.From), "to", stamp(a.To)),
		}

		return tagInstance + loc.T("notices.auditStream.retentionGap.subject", "sink", a.Sink),
			strings.Join(lines, "\n")
	}

	pending := strconv.Itoa(a.Pending)
	if a.PendingMore {
		pending += "+"
	}

	lines = []string{
		loc.T("notices.auditStream.failing.intro", "sink", a.Sink),
		"",
		loc.T("notices.auditStream.failing.since", "since", stamp(a.Since)),
		loc.T("notices.auditStream.failing.lastError", "error", a.LastError),
		loc.T("notices.auditStream.failing.pending", "count", pending),
	}

	if a.RetentionDays > 0 {
		lines = append(lines, "", loc.T("notices.auditStream.failing.retention", "days", a.RetentionDays))
	}

	subjectKey := "notices.auditStream.failing.subject"
	if a.Reminder > 0 {
		subjectKey = "notices.auditStream.failing.reminderSubject"
	}

	return tagInstance + loc.T(subjectKey, "sink", a.Sink), strings.Join(lines, "\n")
}
