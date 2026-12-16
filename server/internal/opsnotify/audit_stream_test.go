package opsnotify_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/i18n"
	"github.com/fclairamb/solidping/server/internal/opsnotify"
)

func TestAuditStreamNoticeIsSubscribable(t *testing.T) {
	t.Parallel()

	require.Equal(t, "audit_stream.failing", opsnotify.EventAuditStreamFailing)
	require.True(t, opsnotify.IsSubscribableEvent(opsnotify.EventAuditStreamFailing))
}

func TestAuditStreamNoticeCopy(t *testing.T) {
	t.Parallel()

	since := time.Date(2026, 12, 16, 8, 0, 0, 0, time.UTC)

	failing := opsnotify.NewAuditStreamNotice(&opsnotify.AuditStreamFailing{
		Kind: opsnotify.AuditStreamNoticeFailing, Sink: "syslog", Since: since,
		LastError: "connection refused", Pending: 1000, PendingMore: true, RetentionDays: 365,
	}, "https://ping.acme.com/d/orgs/default/server/audit-streams")

	r := require.New(t)
	r.Equal(opsnotify.EventAuditStreamFailing, failing.Event)
	r.Equal("[SolidPing] The server-wide syslog audit stream is failing", failing.Subject)
	r.Contains(failing.Body, "Failing since: 2026-12-16 08:00 UTC")
	r.Contains(failing.Body, "Last error:    connection refused")
	r.Contains(failing.Body, "Waiting:       1000+ event(s)")
	r.Contains(failing.Body, "deleted after 365 days")
	r.Equal("https://ping.acme.com/d/orgs/default/server/audit-streams", failing.URL)

	reminder := opsnotify.NewAuditStreamNotice(&opsnotify.AuditStreamFailing{
		Kind: opsnotify.AuditStreamNoticeFailing, Sink: "otlp", Since: since, Pending: 3, Reminder: 1,
	}, "")
	r.Equal("[SolidPing] Reminder: the server-wide otlp audit stream is still failing", reminder.Subject)
	r.NotContains(reminder.Body, "deleted after")

	recovered := opsnotify.NewAuditStreamNotice(&opsnotify.AuditStreamFailing{
		Kind: opsnotify.AuditStreamNoticeRecovered, Sink: "otlp", Since: since, RecoveredAt: since.Add(2 * time.Hour),
	}, "")
	r.Equal("[SolidPing] The server-wide otlp audit stream is delivering again", recovered.Subject)
	r.Contains(recovered.Body, "Failing from 2026-12-16 08:00 UTC to 2026-12-16 10:00 UTC.")

	gap := opsnotify.NewAuditStreamNotice(&opsnotify.AuditStreamFailing{
		Kind: opsnotify.AuditStreamNoticeRetentionGap, Sink: "syslog", RetentionDays: 30,
		From: since.Add(-48 * time.Hour), To: since,
	}, "")
	r.Contains(gap.Subject, "deleted before the server-wide syslog audit stream")
	r.Contains(gap.Body, "(30 days)")
	r.Contains(gap.Body, "between 2026-12-14 08:00 UTC and 2026-12-16 08:00 UTC")

	// Every locale has every key: no raw key leaks into a mail.
	for _, lang := range i18n.Supported() {
		loc := i18n.New(lang, "UTC")

		for _, notice := range []*opsnotify.Notice{failing, reminder, recovered, gap} {
			subject, body := notice.Localized.Localize(loc)
			r.NotContains(subject, "notices.", lang)
			r.False(strings.Contains(body, "notices."), "%s: %s", lang, body)
		}
	}
}
