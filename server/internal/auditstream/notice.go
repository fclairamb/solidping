package auditstream

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	neturl "net/url"
	"strings"
	"time"

	"github.com/fclairamb/solidping/server/internal/audit"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/email"
	"github.com/fclairamb/solidping/server/internal/i18n/recipient"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
	"github.com/fclairamb/solidping/server/internal/jobs/jobsvc"
)

// The failing-notice schedule (spec 2026-12-16-04 §1).
const (
	// NoticeAfter is how long a stream fails before its admins are told: the
	// seventh attempt of the backoff, so a receiver restart never triggers it.
	NoticeAfter = time.Hour
	// FirstReminderAfter is the wait between the first notice and the reminder.
	FirstReminderAfter = 24 * time.Hour
	// ReminderEvery is the wait between the later reminders.
	ReminderEvery = 7 * 24 * time.Hour
	// MaxPendingCount caps pending_count and the late-event count of a mail.
	MaxPendingCount = 1000
	// noticeLimit bounds how many failing streams one sweep looks at.
	noticeLimit = 500
	// retentionLossScan bounds the skipped events read to tell whether an
	// outage lost events to retention.
	retentionLossScan = 100
)

// Notifier tells an org's admins that one of its audit streams stays down,
// and when it is back (spec 2026-12-16-04). Like customdomain.AlertDemoted:
// an audit event plus one email per owner and admin, never an incident.
type Notifier struct {
	// DB reads the streams and writes the audit events. Required.
	DB db.Service
	// Jobs queues the emails. Nil records the events without mail.
	Jobs jobsvc.Service
	// Config gates the paused streams (operator policy). May be nil.
	Config *config.Config
	// BaseURL builds the integration link. Empty omits it.
	BaseURL string
	// RetentionDays resolves the audit retention of the integration's
	// organization (0 keeps forever) when a failing mail is written. Nil
	// reads 0.
	RetentionDays func(ctx context.Context, orgUID string) int
	// Logger defaults to slog.Default.
	Logger *slog.Logger
}

func (n *Notifier) logger() *slog.Logger {
	if n.Logger != nil {
		return n.Logger
	}

	return slog.Default()
}

// noticeDue reports whether a failing notice is due for a stream at now, and
// its reminder number (0 for the first notice).
func noticeDue(stream *models.AuditStream, now time.Time) (bool, int) {
	if stream.FailingSince == nil {
		return false, 0
	}

	switch {
	case stream.NoticeCount == 0 || stream.LastNoticeAt == nil:
		return !now.Before(stream.FailingSince.Add(NoticeAfter)), 0
	case stream.NoticeCount == 1:
		return !now.Before(stream.LastNoticeAt.Add(FirstReminderAfter)), 1
	default:
		return !now.Before(stream.LastNoticeAt.Add(ReminderEvery)), stream.NoticeCount
	}
}

// Notices sends the failing notices that are due. It returns how many were
// sent. Run by the audit_stream_sweep job.
func (n *Notifier) Notices(ctx context.Context, now time.Time) (int, error) {
	streams, err := n.DB.ListFailingAuditStreams(ctx, noticeLimit)
	if err != nil {
		return 0, fmt.Errorf("list failing audit streams: %w", err)
	}

	sent := 0

	for _, stream := range streams {
		due, reminder := noticeDue(stream, now)
		if !due {
			continue
		}

		integration, getErr := n.DB.GetChannelIncludingDeleted(ctx, *stream.IntegrationUID)
		if getErr != nil || !Usable(integration, n.Config) {
			continue // paused or gone: nobody is told
		}

		claimed, claimErr := n.DB.ClaimAuditStreamNotice(ctx, stream.UID, stream.NoticeCount, now)
		if claimErr != nil {
			n.logger().WarnContext(ctx, "Audit stream: claiming the failing notice failed",
				"streamUid", stream.UID, "error", claimErr)

			continue
		}

		if !claimed {
			continue // another replica sent it, or the stream recovered
		}

		n.sendFailing(ctx, stream, integration, now, reminder)

		sent++
	}

	return sent, nil
}

// sendFailing records integration.audit_stream.failing and mails the admins.
func (n *Notifier) sendFailing(
	ctx context.Context, stream *models.AuditStream, integration *models.Integration, now time.Time, reminder int,
) {
	pending, more := n.pendingCount(ctx, stream)

	payload := models.JSONMap{
		"integration_type":     string(integration.Type),
		"failing_since":        stream.FailingSince.UTC().Format(time.RFC3339Nano),
		"consecutive_failures": stream.ConsecutiveFailures,
		"pending_count":        pending,
		"reminder":             reminder,
	}

	lastError := ""
	if stream.LastError != nil {
		lastError = *stream.LastError
		payload["last_error"] = lastError
	}

	status := 0
	if stream.LastErrorStatus != nil {
		status = *stream.LastErrorStatus
		payload["last_error_status"] = status
	}

	recordStreamEvent(ctx, n.DB, integration, models.EventTypeIntegrationAuditStreamFailing, payload)

	retention := 0
	if n.RetentionDays != nil {
		retention = n.RetentionDays(ctx, integration.OrganizationUID)
	}

	data := FailingEmailData(integration.Name, string(integration.Type), receiverURL(integration),
		*stream.FailingSince, lastError, status, pending, more, retention, reminder,
		now.Sub(*stream.FailingSince), "")

	n.mail(ctx, integration, email.TemplateAuditStreamFailing, data)
}

// pendingCount counts the events waiting for the stream, capped. more is
// true when the cap was reached.
func (n *Notifier) pendingCount(ctx context.Context, stream *models.AuditStream) (int, bool) {
	rows, err := n.DB.ListEvents(ctx, EventFilter(stream, MaxPendingCount+1))
	if err != nil {
		return 0, false
	}

	return min(len(rows), MaxPendingCount), len(rows) > MaxPendingCount
}

// Recovered sends the recovery notice of a stream whose first delivery after
// a run of failures just succeeded, when its admins were told it was failing.
// stream is the state read before the delivery (failing_since still set).
func (n *Notifier) Recovered(
	ctx context.Context, stream *models.AuditStream, integration *models.Integration, recoveredAt time.Time,
) {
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

	outage := recoveredAt.Sub(since)

	recordStreamEvent(ctx, n.DB, integration, models.EventTypeIntegrationAuditStreamRecovered, models.JSONMap{
		"integration_type": string(integration.Type),
		"failing_since":    since.UTC().Format(time.RFC3339Nano),
		"recovered_at":     recoveredAt.UTC().Format(time.RFC3339Nano),
		"outage_seconds":   int64(outage / time.Second),
	})

	late, more := n.pendingCount(ctx, stream)
	data := RecoveredEmailData(integration.Name, string(integration.Type), receiverURL(integration),
		since, recoveredAt, late, more, n.lostToRetention(ctx, integration, since), "")

	n.mail(ctx, integration, email.TemplateAuditStreamRecovered, data)
}

// lostToRetention reports whether the outage lost events to the retention
// horizon: a retention skip of this integration recorded since it started.
func (n *Notifier) lostToRetention(ctx context.Context, integration *models.Integration, since time.Time) bool {
	target := integration.UID

	rows, err := n.DB.ListEvents(ctx, &models.ListEventsFilter{
		OrganizationUID: integration.OrganizationUID,
		EventTypes:      []models.EventType{models.EventTypeIntegrationAuditStreamSkipped},
		TargetUID:       &target,
		Since:           &since,
		Limit:           retentionLossScan,
	})
	if err != nil {
		return false
	}

	for _, row := range rows {
		if row.Payload["reason"] == SkipReasonRetention {
			return true
		}
	}

	return false
}

func recordStreamEvent(
	ctx context.Context, store audit.EventStore, integration *models.Integration,
	eventType models.EventType, payload models.JSONMap,
) {
	audit.Record(ctx, store, integration.OrganizationUID, eventType,
		audit.Target{Type: targetTypeIntegration, UID: integration.UID, Name: integration.Name}, payload)
}

// noticeEmailJob is the subset of jobtypes.EmailJobConfig this package
// writes (jobtypes imports this package).
type noticeEmailJob struct {
	To           []string       `json:"to"`
	Template     string         `json:"template,omitempty"`
	TemplateData map[string]any `json:"templateData,omitempty"`
	Locale       string         `json:"locale,omitempty"`
	Timezone     string         `json:"timezone,omitempty"`
}

// mail queues one email per owner and admin of the integration's org, in
// each reader's language and zone, with the org's branding.
func (n *Notifier) mail(ctx context.Context, integration *models.Integration, template string, data map[string]any) {
	if n.Jobs == nil {
		return
	}

	org, err := n.DB.GetOrganization(ctx, integration.OrganizationUID)
	if err != nil || org == nil {
		n.logger().WarnContext(ctx, "Audit stream notice: cannot load the organization",
			"integrationUid", integration.UID, "error", err)

		return
	}

	members, err := n.DB.ListMembersByOrg(ctx, integration.OrganizationUID)
	if err != nil {
		n.logger().WarnContext(ctx, "Audit stream notice: cannot list the organization's admins",
			"integrationUid", integration.UID, "error", err)

		return
	}

	if n.BaseURL != "" {
		data["IntegrationURL"] = fmt.Sprintf("%s%s/orgs/%s/integrations/%s",
			n.BaseURL, config.DashboardBasePath, org.Slug, integration.UID)
	}

	email.ApplyOrgBranding(data, org.Name, org.Slug, org.LogoURL)

	for _, member := range members {
		if !member.Role.AtLeast(models.MemberRoleAdmin) || member.User == nil ||
			!email.CanReceive(ctx, n.logger(), member.User.Email,
				"template", template, "integrationUid", integration.UID) {
			continue
		}

		loc := recipient.ForUser(member.User)

		raw, marshalErr := json.Marshal(noticeEmailJob{
			To: []string{member.User.Email}, Template: template, TemplateData: data,
			Locale: loc.Lang(), Timezone: loc.Timezone(),
		})
		if marshalErr != nil {
			continue
		}

		_, jobErr := n.Jobs.CreateJob(ctx, integration.OrganizationUID, string(jobdef.JobTypeEmail), raw, nil)
		if jobErr != nil {
			n.logger().ErrorContext(ctx, "Failed to enqueue the audit stream notice email", "error", jobErr)
		}
	}
}

// FailingEmailData is the audit-stream-failing.html view model, without the
// org branding. The email preview builds its fixture through it too.
func FailingEmailData(
	name, integrationType, receiver string, since time.Time, lastError string, status, pending int, more bool,
	retentionDays, reminder int, failingFor time.Duration, integrationURL string,
) map[string]any {
	return map[string]any{
		"IntegrationName": name,
		"IntegrationType": integrationType,
		"ReceiverURL":     receiver,
		"Since":           since,
		"LastError":       lastError,
		"LastErrorStatus": status,
		"PendingCount":    pending,
		"PendingMore":     more,
		"RetentionDays":   retentionDays,
		"Reminder":        reminder,
		"FailingFor":      failingFor,
		"IntegrationURL":  integrationURL,
	}
}

// RecoveredEmailData is the audit-stream-recovered.html view model, without
// the org branding.
func RecoveredEmailData(
	name, integrationType, receiver string, since, recoveredAt time.Time, late int, more, lost bool,
	integrationURL string,
) map[string]any {
	return map[string]any{
		"IntegrationName": name,
		"IntegrationType": integrationType,
		"ReceiverURL":     receiver,
		"Since":           since,
		"RecoveredAt":     recoveredAt,
		"Duration":        recoveredAt.Sub(since),
		"LateCount":       late,
		"LateMore":        more,
		"LostToRetention": lost,
		"IntegrationURL":  integrationURL,
	}
}

// receiverURL is the integration's receiver URL as an email may show it:
// scheme, host and path, never the query string or credentials.
func receiverURL(integration *models.Integration) string {
	raw, _ := integration.Settings["url"].(string)
	if raw == "" {
		return ""
	}

	return RedactURL(raw)
}

// RedactURL strips the query string, fragment and userinfo of a URL. A URL
// that does not parse falls back to what precedes its query, without
// userinfo, never the raw string.
func RedactURL(raw string) string {
	parsed, err := neturl.Parse(raw)
	if err != nil || parsed.Host == "" {
		if i := strings.IndexAny(raw, "?#"); i >= 0 {
			raw = raw[:i]
		}

		if at := strings.LastIndex(raw, "@"); at >= 0 {
			raw = raw[at+1:]
		}

		return raw
	}

	redacted := neturl.URL{Scheme: parsed.Scheme, Host: parsed.Host, Path: parsed.Path}

	return redacted.String()
}
