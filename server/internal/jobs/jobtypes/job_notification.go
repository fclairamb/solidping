package jobtypes

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/fclairamb/solidping/server/internal/activation"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
	"github.com/fclairamb/solidping/server/internal/jobs/jobsvc"
	"github.com/fclairamb/solidping/server/internal/notifications"
	"github.com/fclairamb/solidping/server/internal/regions"
)

var (
	// ErrConnectionNotFound is returned when the connection is not found.
	ErrConnectionNotFound = errors.New("connection not found")
	// ErrIncidentNotFound is returned when the incident is not found.
	ErrIncidentNotFound = errors.New("incident not found")
	// ErrCheckNotFound is returned when the check is not found.
	ErrCheckNotFound = errors.New("check not found")
	// ErrSenderNotFound is returned when no sender is found for the connection type.
	ErrSenderNotFound = errors.New("sender not found for connection type")
	// ErrMissingConnectionUID is returned when connectionUid is not provided.
	ErrMissingConnectionUID = errors.New("connectionUid is required")
	// ErrMissingIncidentUID is returned when incidentUid is not provided.
	ErrMissingIncidentUID = errors.New("incidentUid is required")
	// ErrMissingEventType is returned when eventType is not provided.
	ErrMissingEventType = errors.New("eventType is required")
	// ErrEncryptionDisabled is returned when a connection has encrypted
	// settings but the credentials service is not available (no master key).
	ErrEncryptionDisabled = errors.New("connection has encrypted settings but encryption is disabled")
)

// NotificationJobConfig configures notification parameters.
type NotificationJobConfig struct {
	ConnectionUID string `json:"connectionUid"`
	IncidentUID   string `json:"incidentUid"`
	EventType     string `json:"eventType"` // "incident.created", "incident.resolved", "incident.escalated"
	// Comment carries the body and author of an `incident.comment` event.
	// Embedded in the job rather than re-read from the event row at send time:
	// the job then renders exactly the text that was commented, even if the
	// event is aggregated away or the incident is deleted before delivery.
	Comment *notifications.CommentInfo `json:"comment,omitempty"`
	// Acknowledgment carries who acknowledged an incident and from where, for
	// `incident.acknowledged`. Embedded for the same reason as Comment: the
	// notice must name the person who actually acked even if the incident is
	// unacked — or re-acked by somebody else — between enqueue and delivery.
	Acknowledgment *notifications.AckInfo `json:"acknowledgment,omitempty"`
	// JobUID is the UID of the job row itself. Populated at Sites 1+2 so that
	// NotificationJobRun.Run can update the matching audit row by job_uid.
	JobUID string `json:"jobUid,omitempty"`
	// StepUID names the escalation step that caused this notification, for
	// `incident.escalated`. Empty for every other event — an `incident.created`
	// message is not posted by any particular step.
	//
	// It exists so the on-call mention names the humans THIS step is paging.
	// Resolving step 1 on an escalation would confidently name somebody who is
	// not being paged, which is worse than saying nothing.
	StepUID string `json:"stepUid,omitempty"`
	// RepeatIndex is the escalation cycle this notification belongs to (0 for
	// the first pass). Carried alongside StepUID so the pair in the job config
	// matches the pair on the audit row, and so a future "repeat N of M" line
	// needs no new plumbing.
	RepeatIndex int `json:"repeatIndex,omitempty"`
	// ReminderSeq is the 1-based number of an `incident.reminder` (spec
	// 2026-10-12-16). Distinct per reminder, so CreateJob never folds a
	// reminder into an earlier one still pending, and senders can say
	// "reminder 3". Zero for every other event.
	ReminderSeq int `json:"reminderSeq,omitempty"`
	// ChannelType is the type of the connection ("email", "slack"...), set at
	// enqueue time. The retry policy reads it from the job row alone (it has
	// no connection at hand): an email alert gets the long retry budget.
	ChannelType string `json:"channelType,omitempty"`
	// DeliveredRecipients are the targets already served by earlier attempts of
	// this notification (see notifications.Payload.DeliveredRecipients). The
	// failed attempt writes them into the config of its retry clone.
	DeliveredRecipients []string `json:"deliveredRecipients,omitempty"`
	// AbandonedRecipients are the targets given up on after a permanent refusal
	// (see notifications.Payload.AbandonedRecipients).
	AbandonedRecipients []string `json:"abandonedRecipients,omitempty"`
	// DeliveryTranscript is the capped transcript of the earlier attempts,
	// carried so the audit row lists every attempt.
	DeliveryTranscript string `json:"deliveryTranscript,omitempty"`
}

// NotificationJobDefinition is the factory for notification jobs.
type NotificationJobDefinition struct{}

// Type returns the job type identifier.
func (d *NotificationJobDefinition) Type() jobdef.JobType {
	return jobdef.JobTypeNotification
}

// CreateJobRun creates a new notification job run instance.
//
//nolint:ireturn // Factory pattern requires interface return
func (d *NotificationJobDefinition) CreateJobRun(config json.RawMessage) (jobdef.JobRunner, error) {
	var cfg NotificationJobConfig
	if err := json.Unmarshal(config, &cfg); err != nil {
		return nil, fmt.Errorf("parsing notification config: %w", err)
	}

	if cfg.ConnectionUID == "" {
		return nil, ErrMissingConnectionUID
	}
	if cfg.IncidentUID == "" {
		return nil, ErrMissingIncidentUID
	}
	if cfg.EventType == "" {
		return nil, ErrMissingEventType
	}

	return &NotificationJobRun{config: cfg}, nil
}

// NotificationJobRun is the executable instance of a notification job.
type NotificationJobRun struct {
	config NotificationJobConfig
}

// checkNotificationPolicy returns a permanent error when the operator's
// integration policy forbids the connection's type.
func checkNotificationPolicy(ctx context.Context, jctx *jobdef.JobContext, connection *models.Integration) error {
	policyErr := notifications.CheckTypeAllowed(jctx.AppConfig, connection.Type)
	if policyErr == nil {
		return nil
	}

	jctx.Logger.WarnContext(ctx, "Notification skipped: integration type disabled by policy",
		"connection_uid", connection.UID, "connection_type", connection.Type)

	return jobdef.NewPermanentError(policyErr)
}

// Run executes the notification job.
func (r *NotificationJobRun) Run(ctx context.Context, jctx *jobdef.JobContext) error {
	log := jctx.Logger

	// 1. Load connection
	connection, err := jctx.DBService.GetChannel(ctx, r.config.ConnectionUID)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrConnectionNotFound, err)
	}

	// Decrypt and merge any encrypted settings (slack tokens, webhook
	// URLs, PagerDuty routing keys, etc.) before passing them down to the sender.
	// On decrypt failure we don't ship a half-credential — fail the job.
	if connection.SettingsPrivate != nil && *connection.SettingsPrivate != "" {
		merged, decErr := credentials.OpenConnectionSettings(ctx, jctx.Services.Credentials, connection)
		if decErr != nil {
			if errors.Is(decErr, credentials.ErrEncryptionDisabled) {
				return fmt.Errorf("%w: %s", ErrEncryptionDisabled, connection.UID)
			}

			return fmt.Errorf("decrypt connection settings: %w", decErr)
		}

		connection.Settings = models.JSONMap(merged)
	}

	// 2. Load incident
	incident, err := jctx.DBService.GetIncident(ctx, connection.OrganizationUID, r.config.IncidentUID)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrIncidentNotFound, err)
	}

	// 3. Load check. An incident closed because its check was deleted (spec
	// 2026-10-08-02) still has to name that check in its one "resolved"
	// notification, so only that case reads past deleted_at.
	check, err := loadNotificationCheck(ctx, jctx, connection.OrganizationUID, incident)
	if err != nil {
		err = fmt.Errorf("%w: %w", ErrCheckNotFound, err)
		// The check is gone: no retry can bring it back, so the job ends as a
		// permanent failure, logged at WARN (spec 2026-12-03-02).
		if errors.Is(err, sql.ErrNoRows) {
			return jobdef.NewPermanentError(err)
		}

		return err
	}

	// 3b. An integration type the operator forbids never sends, and retrying
	// cannot change that (spec 2026-12-12-06): a permanent failure, no event.
	if policyErr := checkNotificationPolicy(ctx, jctx, connection); policyErr != nil {
		return policyErr
	}

	// 4. Get sender for connection type
	sender, ok := notifications.GetSender(connection.Type)
	if !ok {
		return fmt.Errorf("%w: %s", ErrSenderNotFound, connection.Type)
	}

	// Webhook senders may auto-generate / rotate their signing secret on
	// delivery. Inject a persistence callback so the mutated secret is written
	// back (re-encrypted) to the channel row.
	if ws, isWebhook := sender.(*notifications.WebhookSender); isWebhook {
		ws.UpdateChannel = webhookChannelUpdater(jctx)
	}

	// Web Push senders prune dead subscriptions; inject the same persistence
	// callback so the pruned list is written back to the channel row.
	if wps, isWebPush := sender.(*notifications.WebPushSender); isWebPush {
		wps.UpdateChannel = webhookChannelUpdater(jctx)
	}

	// 5. Build notification payload
	payload := r.buildPayload(ctx, jctx, log, connection, incident, check,
		notifications.WantsCheckContext(sender, connection))

	// 6. Send notification
	log.InfoContext(ctx, "Sending notification",
		"connectionType", connection.Type,
		"connectionUid", connection.UID,
		"incidentUid", incident.UID,
		"eventType", r.config.EventType,
	)

	if sendErr := r.sendAndAudit(ctx, jctx, sender, payload); sendErr != nil {
		return sendErr
	}

	log.InfoContext(ctx, "Notification sent successfully")

	// Activation funnel: idempotent — fires once on the first successful
	// incident notification dispatch for this org. Links the milestone to
	// the incident/check that triggered it so the dashboard can render a
	// named check link even for this historically-payload-thin event type.
	activation.Emit(ctx, jctx.DBService, connection.OrganizationUID,
		models.EventTypeOrgActivationFirstIncidentPaged,
		activation.SourceSystem, "", models.JSONMap{
			"_incident_uid": incident.UID,
			"_check_uid":    check.UID,
			"check_slug":    check.Slug,
			"check_name":    check.Name,
		})

	return nil
}

// loadNotificationCheck loads the incident's check. Only an incident resolved
// by its check's deletion may load a soft-deleted check: every other event on
// a deleted check keeps failing the job as before.
func loadNotificationCheck(
	ctx context.Context, jctx *jobdef.JobContext, orgUID string, incident *models.Incident,
) (*models.Check, error) {
	if incident.OrganizationUID == "" {
		incident.OrganizationUID = orgUID
	}

	deleted := incident.ResolutionType != nil && *incident.ResolutionType == models.ResolutionTypeCheckDeleted

	return LoadIncidentCheck(ctx, jctx.DBService, incident, deleted)
}

// buildPayload assembles everything a sender needs for one delivery.
func (r *NotificationJobRun) buildPayload(
	ctx context.Context, jctx *jobdef.JobContext, log *slog.Logger,
	connection *models.Integration, incident *models.Incident, check *models.Check,
	withCheckContext bool,
) *notifications.Payload {
	org := r.lookupOrgIdentity(ctx, jctx, log, connection.OrganizationUID)

	// Group and labels cost two queries; only the senders that render them
	// for this connection ask for them (notifications.CheckContextSender).
	var checkCtx checkDisplayContext
	if withCheckContext {
		checkCtx = r.lookupCheckContext(ctx, jctx, log, check)
	}

	return &notifications.Payload{
		EventType:   r.config.EventType,
		Incident:    incident,
		Check:       check,
		Integration: connection,
		OrgSlug:     org.Slug,
		OrgName:     org.Name,
		OrgLogoURL:  org.LogoURL,
		AppBaseURL:  appBaseURL(jctx),
		// Where the failing check sits, for the channels that spell it out.
		CheckGroupName: checkCtx.GroupName,
		CheckGroupSlug: checkCtx.GroupSlug,
		CheckLabels:    checkCtx.Labels,
		// Resolved at send time, not at incident-open: the on-call rotation may
		// have handed over since. Returns nil for every uncertain case, so a
		// mention is only ever added when we know exactly who to name.
		OnCallMentions: ResolveOnCallMentions(
			ctx, jctx, log, connection, check, r.config.EventType, r.config.StepUID),
		// Non-nil only for `incident.comment`.
		Comment: r.config.Comment,
		// Non-nil only for `incident.acknowledged`.
		Acknowledgment: r.config.Acknowledgment,
		// Non-zero only for `incident.reminder`.
		ReminderSeq: r.config.ReminderSeq,
		// Which regions saw the failure, labeled at send time (spec
		// 2026-10-12-15). Nil when none is known.
		Regions: resolveRegionInfo(ctx, jctx, log, incident),
		// What a declared incident covers (spec 2026-12-07-01). Nil otherwise.
		Targets: resolveIncidentTargets(ctx, jctx, log, incident),
		// Stable across retries of this delivery (spec 2026-10-18-02).
		EventKey: rootJobUID(ctx, jctx),
		// What earlier attempts of this delivery already served.
		DeliveredRecipients: slices.Clone(r.config.DeliveredRecipients),
		AbandonedRecipients: slices.Clone(r.config.AbandonedRecipients),
		PriorTranscript:     r.config.DeliveryTranscript,
	}
}

// maxRetryChainWalk bounds the walk back to the first job of a retry chain.
// The retry cap is far below it; the bound only guards against a cycle.
const maxRetryChainWalk = 32

// rootJobUID returns the UID of the first job of the current job's retry
// chain. A retry is a clone with a new UID whose PreviousJobUID points at the
// attempt before it, so the first UID is the one id that names this delivery
// across every attempt. Returns "" without a job, and the oldest UID it could
// reach when a lookup fails.
func rootJobUID(ctx context.Context, jctx *jobdef.JobContext) string {
	if jctx == nil || jctx.Job == nil {
		return ""
	}

	uid := jctx.Job.UID
	previous := jctx.Job.PreviousJobUID

	for range maxRetryChainWalk {
		if previous == nil || *previous == "" || jctx.Services == nil || jctx.Services.Jobs == nil {
			break
		}

		uid = *previous

		job, err := jctx.Services.Jobs.GetJob(ctx, uid)
		if err != nil || job == nil {
			break
		}

		previous = job.PreviousJobUID
	}

	return uid
}

// resolveRegionInfo reads the incident's regions and attaches the dashboard
// labels ("{emoji} {name}") from the global and the org's private region
// definitions. A label lookup that fails is logged and the raw slugs are
// shown: a notification is never failed over a label.
func resolveRegionInfo(
	ctx context.Context, jctx *jobdef.JobContext, log *slog.Logger, incident *models.Incident,
) *notifications.RegionInfo {
	info := notifications.RegionInfoFor(incident)
	if info == nil {
		return nil
	}

	svc := regions.NewService(jctx.DBService)
	labels := make(map[string]notifications.RegionLabel)

	global, err := svc.GetGlobalRegions(ctx)
	if err != nil {
		log.WarnContext(ctx, "Failed to load region labels, using region slugs", "error", err)
	}

	for i := range global {
		labels[global[i].Slug] = notifications.RegionLabel{Emoji: global[i].Emoji, Name: global[i].Name}
	}

	custom, err := svc.GetOrgCustomRegions(ctx, incident.OrganizationUID)
	if err != nil {
		log.WarnContext(ctx, "Failed to load org region labels, using region slugs", "error", err)
	}

	for i := range custom {
		labels[regions.PrivateRegionSlug(custom[i].Slug)] = notifications.RegionLabel{
			Emoji: custom[i].Emoji, Name: custom[i].Name,
		}
	}

	info.Labels = labels

	return info
}

// lookupOrgIdentity resolves the organization slug (so senders can build
// user-facing URLs: the email magic-link ack endpoint, Slack dashboard links),
// plus the name and logo the email templates brand with. One lookup, three
// values — the slug already required loading the whole row.
//
// A missing org is logged but does not fail the notification — recipients
// still get notified, just without one-click links or org branding.
func (r *NotificationJobRun) lookupOrgIdentity(
	ctx context.Context, jctx *jobdef.JobContext, log *slog.Logger, orgUID string,
) orgIdentity {
	org, err := jctx.DBService.GetOrganization(ctx, orgUID)
	if err != nil || org == nil {
		log.WarnContext(ctx, "Failed to load org identity for notification URLs and branding",
			"orgUid", orgUID, "error", err)

		return orgIdentity{}
	}

	identity := orgIdentity{Slug: org.Slug, Name: org.Name}
	if org.LogoURL != nil {
		identity.LogoURL = *org.LogoURL
	}

	return identity
}

// orgIdentity is what one org lookup yields for a notification: the slug that
// builds user-facing URLs, plus the name and logo the email templates brand
// with. The zero value is the "org could not be loaded" case — senders treat
// every field as optional.
type orgIdentity struct {
	Slug    string
	Name    string
	LogoURL string
}

// checkDisplayContext is what one check-context lookup yields for a chat
// alert: the group the check belongs to and the check's labels. The zero value
// is the "nothing to show" case — an ungrouped, unlabelled check, or a failed
// lookup — and every sender must treat each field as optional.
type checkDisplayContext struct {
	GroupName string
	GroupSlug string
	Labels    map[string]string
}

// lookupCheckContext resolves the group and labels of the failing check. Both
// are best-effort: a notification is more useful without them than not at all,
// so failures are logged and the corresponding field stays empty.
func (r *NotificationJobRun) lookupCheckContext(
	ctx context.Context, jctx *jobdef.JobContext, log *slog.Logger, check *models.Check,
) checkDisplayContext {
	if check == nil {
		return checkDisplayContext{}
	}

	var out checkDisplayContext

	if check.CheckGroupUID != nil && *check.CheckGroupUID != "" {
		group, err := jctx.DBService.GetCheckGroup(ctx, check.OrganizationUID, *check.CheckGroupUID)
		switch {
		case err != nil || group == nil:
			log.WarnContext(ctx, "Failed to load check group for the notification context",
				"checkUid", check.UID, "checkGroupUid", *check.CheckGroupUID, "error", err)
		default:
			out.GroupName, out.GroupSlug = group.Name, group.Slug
		}
	}

	labels, err := jctx.DBService.GetLabelsForCheck(ctx, check.UID)
	switch {
	case err != nil:
		log.WarnContext(ctx, "Failed to load labels for the notification context",
			"checkUid", check.UID, "error", err)
	case len(labels) > 0:
		out.Labels = make(map[string]string, len(labels))
		for _, label := range labels {
			out.Labels[label.Key] = label.Value
		}
	}

	return out
}

// appBaseURL returns the application base URL from the job context's app
// config, or "" when no config is present. Senders treat an empty base URL as
// "no dashboard links", so this keeps notification dispatch nil-safe.
func appBaseURL(jctx *jobdef.JobContext) string {
	if jctx.AppConfig == nil {
		return ""
	}

	return jctx.AppConfig.Server.BaseURL
}

// sendAndAudit delivers the notification and updates the audit row, which is
// keyed by the UID of the first job of the retry chain (the one the row was
// created with), whichever attempt this is.
func (r *NotificationJobRun) sendAndAudit(
	ctx context.Context,
	jctx *jobdef.JobContext,
	sender notifications.Sender,
	payload *notifications.Payload,
) error {
	auditUID := rootJobUID(ctx, jctx)

	if err := sender.Send(ctx, jctx, payload); err != nil {
		// Network errors should be retryable. The audit row stays pending while
		// a retry remains, and is marked failed on the last attempt.
		if notifications.IsNetworkError(err) || jobdef.IsRetryable(err) {
			lastAttempt := jctx.Job.RetryCount >= jobsvc.RetryPolicyForJob(jctx.Job).MaxRetries

			_ = jctx.DBService.MarkIncidentNotificationFailedByJob(
				ctx, auditUID, time.Now(), notifications.DeliveryErrorText(err), !lastAttempt, payload.DeliveryDetails,
			)

			return r.retryableWithConfig(err, payload)
		}

		_ = jctx.DBService.MarkIncidentNotificationFailedByJob(
			ctx, auditUID, time.Now(), notifications.DeliveryErrorText(err), false, payload.DeliveryDetails,
		)

		return err
	}

	// Most senders have no message_id. Webhook senders set the Standard
	// Webhooks `webhook-id`; surface it on the audit row, along with any
	// captured delivery artifacts.
	_ = jctx.DBService.MarkIncidentNotificationSentByJob(
		ctx, auditUID, time.Now(), payload.MessageID, payload.DeliveryDetails,
	)

	return nil
}

// retryableWithConfig returns err as a retryable error that carries, for the
// retry clone, this job's config updated with what the attempt delivered. A
// Retry-After hint on err is kept.
func (r *NotificationJobRun) retryableWithConfig(err error, payload *notifications.Payload) error {
	next := r.config
	next.DeliveredRecipients = slices.Clone(payload.DeliveredRecipients)
	next.AbandonedRecipients = slices.Clone(payload.AbandonedRecipients)

	if payload.Integration != nil && payload.DeliveryDetails != nil &&
		payload.Integration.Type == models.ConnectionTypeEmail {
		next.DeliveryTranscript = payload.DeliveryDetails.ResponseBody
	}

	patch, marshalErr := json.Marshal(next)
	if marshalErr != nil {
		// Unreachable (plain fields); retry with the unchanged config.
		return jobdef.NewRetryableError(err)
	}

	return &jobdef.RetryableError{Err: err, After: jobdef.RetryAfterHint(err), Config: patch}
}

// webhookChannelUpdater returns a callback that re-encrypts a webhook
// channel's (now-decrypted, mutated) Settings and persists them. Used by the
// WebhookSender when it auto-generates or purges a signing secret. When
// encryption is disabled, secrets fall back to plaintext storage (V1 behavior).
func webhookChannelUpdater(
	jctx *jobdef.JobContext,
) func(ctx context.Context, channel *models.Integration) error {
	return func(ctx context.Context, channel *models.Integration) error {
		secrets := credentials.ConnectionSecretFields(channel.Type)
		effective := credentials.MergeConfig(channel.Settings, nil)
		public, private := credentials.SplitConfig(effective, secrets)

		update := &models.IntegrationUpdate{}

		creds := jctx.Services.Credentials
		if creds == nil || !creds.Enabled() || len(private) == 0 {
			// Plaintext fallback: secrets stay on the public Settings map so
			// delivery keeps working without a master key.
			merged := credentials.MergeConfig(public, private)
			settings := models.JSONMap(merged)
			update.Settings = &settings
			update.ClearSettingsPrivate = true
		} else {
			envelope, err := creds.EncryptForOrg(ctx, channel.OrganizationUID, private)
			if err != nil {
				return fmt.Errorf("encrypt webhook channel settings: %w", err)
			}

			keysJSON, err := json.Marshal(credentials.SortedKeys(private))
			if err != nil {
				return fmt.Errorf("marshal webhook settings private keys: %w", err)
			}

			keysStr := string(keysJSON)
			settings := models.JSONMap(public)
			update.Settings = &settings
			update.SettingsPrivate = &envelope
			update.SettingsPrivateKeys = &keysStr
		}

		return jctx.DBService.UpdateChannel(ctx, channel.UID, update)
	}
}

// resolveIncidentTargets names a declared incident's targets for the body.
// Best-effort: a lookup failure sends the notification without them.
func resolveIncidentTargets(
	ctx context.Context, jctx *jobdef.JobContext, log *slog.Logger, incident *models.Incident,
) []notifications.IncidentTarget {
	targets, err := LoadIncidentTargets(ctx, jctx.DBService, incident)
	if err != nil {
		log.WarnContext(ctx, "Failed to load incident targets", "error", err)

		return nil
	}

	return targets
}
