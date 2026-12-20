package auditstream

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/defaults"
	"github.com/fclairamb/solidping/server/internal/opsnotify"
)

// SystemStreamsTabPath is the dashboard path of the "Audit streams" tab of
// the server section, under an organization.
const SystemStreamsTabPath = "/server/audit-streams"

// SystemNotifier tells the operator that a server-wide audit stream stays
// down, that it is back, or that events were deleted before it could deliver
// them (spec 2026-12-16-07 §5). The recipients are the super admins
// subscribed to opsnotify.EventAuditStreamFailing; with none, each notice is
// a WARN log line.
type SystemNotifier struct {
	// DB reads the streams and the subscriptions. Required.
	DB db.Service
	// BaseURL builds the link to the "Audit streams" tab. Empty omits it.
	BaseURL string
	// RetentionDays resolves the audit retention (0 keeps forever). Nil
	// reads 0.
	RetentionDays func(ctx context.Context) int
	// Notify raises the notice; opsnotify.Notify when nil.
	Notify func(ctx context.Context, notice *opsnotify.Notice)
	// Logger defaults to slog.Default.
	Logger *slog.Logger
}

func (n *SystemNotifier) logger() *slog.Logger {
	if n.Logger != nil {
		return n.Logger
	}

	return slog.Default()
}

func (n *SystemNotifier) retentionDays(ctx context.Context) int {
	if n.RetentionDays == nil {
		return 0
	}

	return n.RetentionDays(ctx)
}

// Notices sends the failing notices of the server-wide streams that are due,
// on the schedule of the org streams. It returns how many were sent.
func (n *SystemNotifier) Notices(ctx context.Context, now time.Time) (int, error) {
	streams, err := n.DB.ListSystemAuditStreams(ctx)
	if err != nil {
		return 0, fmt.Errorf("list system audit streams: %w", err)
	}

	sent := 0

	for _, stream := range streams {
		if !stream.Enabled || stream.ConsecutiveFailures == 0 {
			continue
		}

		due, reminder := noticeDue(stream, now)
		if !due {
			continue
		}

		claimed, claimErr := n.DB.ClaimAuditStreamNotice(ctx, stream.UID, stream.NoticeCount, now)
		if claimErr != nil {
			n.logger().WarnContext(ctx, "Audit stream: claiming the failing notice failed",
				"sink", *stream.SystemSink, "error", claimErr)

			continue
		}

		if !claimed {
			continue // another replica sent it, or the stream recovered
		}

		pending, more := n.pendingCount(ctx, stream)

		notice := &opsnotify.AuditStreamFailing{
			Kind: opsnotify.AuditStreamNoticeFailing, Sink: *stream.SystemSink, Since: *stream.FailingSince,
			Pending: pending, PendingMore: more, RetentionDays: n.retentionDays(ctx), Reminder: reminder,
		}
		if stream.LastError != nil {
			notice.LastError = *stream.LastError
		}

		n.send(ctx, notice)

		sent++
	}

	return sent, nil
}

// Recovered sends the recovery notice of a server-wide stream that was told
// failing. stream is the state read before the delivery.
func (n *SystemNotifier) Recovered(ctx context.Context, stream *models.AuditStream, recoveredAt time.Time) {
	cleared, err := n.DB.ClearAuditStreamNotice(ctx, stream.UID)
	if err != nil {
		n.logger().WarnContext(ctx, "Audit stream: clearing the notice failed", "streamUid", stream.UID, "error", err)

		return
	}

	if !cleared {
		return // nobody was told it was failing
	}

	since := recoveredAt
	if stream.FailingSince != nil {
		since = *stream.FailingSince
	} else if stream.FirstNoticeAt != nil {
		since = *stream.FirstNoticeAt
	}

	n.send(ctx, &opsnotify.AuditStreamFailing{
		Kind: opsnotify.AuditStreamNoticeRecovered, Sink: *stream.SystemSink, Since: since, RecoveredAt: recoveredAt,
	})
}

// RetentionGap tells the operator that the events from..to were deleted by
// the audit retention before the stream could deliver them.
func (n *SystemNotifier) RetentionGap(ctx context.Context, stream *models.AuditStream, from, to time.Time) {
	n.send(ctx, &opsnotify.AuditStreamFailing{
		Kind: opsnotify.AuditStreamNoticeRetentionGap, Sink: *stream.SystemSink,
		RetentionDays: n.retentionDays(ctx), From: from, To: to,
	})
}

// pendingCount counts the events waiting for the stream, capped.
func (n *SystemNotifier) pendingCount(ctx context.Context, stream *models.AuditStream) (int, bool) {
	rows, err := ReadEvents(ctx, n.DB, stream, EventFilter(stream, MaxPendingCount+1))
	if err != nil {
		return 0, false
	}

	return min(len(rows), MaxPendingCount), len(rows) > MaxPendingCount
}

// send raises the notice, or logs it at WARN when no operator subscribed.
func (n *SystemNotifier) send(ctx context.Context, payload *opsnotify.AuditStreamFailing) {
	notice := opsnotify.NewAuditStreamNotice(payload, n.tabURL(ctx))

	cfg, err := opsnotify.LoadConfig(ctx, n.DB)
	if err != nil || len(cfg.RecipientsFor(opsnotify.EventAuditStreamFailing)) == 0 {
		n.logger().WarnContext(ctx, "Audit stream notice with no operator subscribed to "+
			opsnotify.EventAuditStreamFailing,
			"sink", payload.Sink, "kind", payload.Kind, "subject", notice.Subject, "body", notice.Body)

		return
	}

	notify := n.Notify
	if notify == nil {
		notify = opsnotify.Notify
	}

	notify(ctx, notice)
}

// tabURL links the "Audit streams" tab under the default organization, ""
// when there is no base URL or no such organization.
func (n *SystemNotifier) tabURL(ctx context.Context) string {
	if n.BaseURL == "" {
		return ""
	}

	org, err := n.DB.GetOrganizationBySlug(ctx, defaults.Organization)
	if err != nil || org == nil {
		return ""
	}

	return n.BaseURL + config.DashboardBasePath + "/orgs/" + org.Slug + SystemStreamsTabPath
}
