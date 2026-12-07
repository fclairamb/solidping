// Package notifications provides sender interfaces and implementations for
// sending incident notifications through various channels (email, Slack, webhooks).
package notifications

import (
	"context"
	"errors"
	"net"
	"strings"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
)

// Payload contains all data needed to send a notification.
type Payload struct {
	EventType               string              // "incident.created", "incident.resolved", "incident.escalated"
	Incident                *models.Incident    // The incident
	Check                   *models.Check       // The check
	Integration             *models.Integration // The integration to send via
	CheckConnectionSettings *models.JSONMap     // Optional check-level override settings
	// OrgSlug is the organization slug used to build user-facing URLs (e.g.
	// magic-link ack URLs). Populated by the notification job runner.
	OrgSlug string
	// OrgName is the organization's display name, used to brand the email
	// footer ("<org> — sent by SolidPing"). Populated alongside OrgSlug — the
	// job runner already loads the org row for the slug.
	OrgName string
	// OrgLogoURL is the organization's logo as stored on the org row: either an
	// external https:// URL or a site-relative "/pub/assets/<uid>" path. The
	// email formatter makes it absolute; other senders ignore it. Empty means
	// "no org logo", and the email header then wears the SolidPing logo.
	OrgLogoURL string
	// AppBaseURL is the application base URL used to build user-facing dashboard
	// links (e.g. Slack hyperlinks to the check and incident pages). Populated
	// by the notification job runner from jctx.AppConfig.Server.BaseURL.
	AppBaseURL string
	// CheckGroupName and CheckGroupSlug name the check group the failing check
	// belongs to, so a chat alert can say where the failure sits. Both empty for
	// an ungrouped check, when the lookup fails (best effort), and when the
	// sender does not implement CheckContextSender: senders must treat them as
	// optional.
	CheckGroupName string
	CheckGroupSlug string
	// CheckLabels are the failing check's key/value labels, for chat alerts that
	// show them. Nil when the check carries none. Render them in sorted key
	// order so a retried delivery does not reorder the text.
	CheckLabels map[string]string
	// MessageID is set by a sender after delivery to surface a provider-side
	// message identifier for the audit row (e.g. the Standard Webhooks
	// `webhook-id`). Empty for senders that have no such concept.
	MessageID string
	// DeliveryDetails is set by a sender after a delivery attempt (success or
	// failure) to surface structured artifacts — HTTP status code, the request
	// URL with secrets stripped, capped request/response bodies, duration — for
	// the audit row. Nil for senders/attempts that produce no artifacts.
	// Senders MUST never place secrets (signing secret, auth header) here.
	DeliveryDetails *models.DeliveryDetails
	// DeliveredRecipients lists the targets that need no (more) delivery: the
	// ones served by earlier attempts of this notification's retry chain on
	// input, and that set plus the ones this attempt served (or gave up on,
	// after a permanent refusal) on output. A multi-target sender skips the
	// listed targets, so a retry only addresses the others. Addresses are
	// stored lower-cased.
	DeliveredRecipients []string
	// AbandonedRecipients is the subset of DeliveredRecipients given up on after
	// a permanent refusal (never served). It is kept apart so that a chain
	// where nobody was actually served still ends with the permanent error.
	AbandonedRecipients []string
	// PriorTranscript is the delivery transcript of the earlier attempts of the
	// retry chain; a sender that keeps a transcript prepends it to its own so
	// the audit row lists every attempt.
	PriorTranscript string
	// OnCallMentions names the humans the incident's escalation policy would
	// page first, so a channel message can tell them it is theirs. Populated by
	// the notification job runner only for `incident.created` and
	// `incident.escalated` on integrations whose settings enable it; always nil
	// otherwise, which is what makes "mentions off" and "resolved/reopened are
	// mention-free" true by construction rather than by sender discipline.
	OnCallMentions []MentionTarget
	// Comment carries the body and author of an `incident.comment` event.
	// Non-nil only for that event type; senders that render comments must
	// tolerate a nil here rather than assuming the fan-out filled it in.
	Comment *CommentInfo
	// Acknowledgment carries who took the incident and from where, for
	// `incident.acknowledged`. Non-nil only for that event type; senders must
	// tolerate a nil rather than assuming the fan-out filled it in.
	Acknowledgment *AckInfo
	// Regions says which regions saw the failure (spec 2026-10-12-15), with
	// display labels resolved at send time. Nil when no region is known. Senders
	// render it through RegionLine / RegionLabelFor, which also decide the
	// events and incident kinds that show it.
	Regions *RegionInfo
	// Targets are the checks and check groups a declared incident covers
	// (spec 2026-12-07-01), named at send time. Nil for every other incident.
	// Senders render them through TargetsLine; the webhook carries them all.
	Targets []IncidentTarget
	// ReminderSeq is the 1-based number of an `incident.reminder` (spec
	// 2026-10-12-16), printed as "reminder 3". Zero for every other event.
	ReminderSeq int
	// EventKey identifies the incident event this delivery is for, and stays
	// the same when the notification job is retried (it is the UID of the
	// first job of the retry chain). Two events of one incident have two
	// keys. The A2A sender derives its idempotent messageId from it. Empty
	// for a payload built outside the notification job (the test button).
	EventKey string
}

// MentionTarget is one human an alert should ping. ExternalID is the
// provider-side id (a Slack user id); it is empty when the person has no
// identity mapped on this integration, in which case the sender renders their
// plain-text name and nobody gets pinged.
type MentionTarget struct {
	UserUID     string
	DisplayName string
	ExternalID  string
}

// Sender is the interface for sending notifications via different channels.
type Sender interface {
	// Send sends a notification for the given payload.
	// Returns nil on success, error on failure.
	// Should return a retryable error for transient failures.
	Send(ctx context.Context, jctx *jobdef.JobContext, payload *Payload) error
}

// CheckContextSender is implemented by the senders that render the check's
// group and labels (Payload.CheckGroupName, CheckGroupSlug, CheckLabels).
// Resolving them costs two queries per delivery, so the notification job only
// runs them when the sender asks, for this connection: every other sender gets
// the fields empty and pays nothing.
type CheckContextSender interface {
	WantsCheckContext(conn *models.Integration) bool
}

// WantsCheckContext reports whether a delivery through sender to conn needs
// the check's group and labels resolved.
func WantsCheckContext(sender Sender, conn *models.Integration) bool {
	ccs, ok := sender.(CheckContextSender)

	return ok && ccs.WantsCheckContext(conn)
}

// legacyWebhookURLSettingsKey is the camelCase settings key some pre-existing
// Google Chat / Mattermost integration rows still use (e.g. created via raw
// API calls following outdated docs, or from before the struct tags were
// aligned to "webhook_url" to match the dashboard form and Discord).
const legacyWebhookURLSettingsKey = "webhookUrl"

// webhookURLWithLegacyFallback returns url if non-empty, otherwise falls back
// to reading the legacy camelCase "webhookUrl" key out of the raw settings
// map. Shared by GoogleChatSender and MattermostSender so both senders keep
// accepting rows written before the "webhook_url" key alignment, without a
// data migration.
func webhookURLWithLegacyFallback(url string, settings models.JSONMap) string {
	if url != "" {
		return url
	}

	if v, ok := settings[legacyWebhookURLSettingsKey].(string); ok {
		return v
	}

	return ""
}

// IsNetworkError checks if an error is network-related (retryable).
func IsNetworkError(err error) bool {
	if err == nil {
		return false
	}

	var netErr net.Error
	if errors.As(err, &netErr) {
		return true
	}

	errStr := strings.ToLower(err.Error())
	networkIndicators := []string{
		"connection refused",
		"connection reset",
		"connection timed out",
		"no such host",
		"network is unreachable",
		"i/o timeout",
		"dial tcp",
		"dial failed",
	}

	for _, indicator := range networkIndicators {
		if strings.Contains(errStr, indicator) {
			return true
		}
	}

	return false
}
