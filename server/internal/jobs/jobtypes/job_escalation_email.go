package jobtypes

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/email"
	"github.com/fclairamb/solidping/server/internal/i18n"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
	"github.com/fclairamb/solidping/server/internal/jobs/jobsvc"
)

// Keys of the job output of a mail job.
const (
	outputKeySent    = "sent"
	outputKeyMessage = "message"
)

// escalationTemplate is the template of the escalation mail.
const escalationTemplate = "escalation.html"

var (
	// ErrMissingNotificationUID is returned when an escalation_email job has
	// no audit row to report to.
	ErrMissingNotificationUID = errors.New("notificationUid is required")
	// errMissingOrganizationUID is returned when the job config names no org.
	errMissingOrganizationUID = errors.New("organizationUid is required")
	// errRelayRefusing is the cause recorded when a mail is not even tried
	// because the relay already refused one of this step for its rate.
	errRelayRefusing = errors.New("the SMTP relay is rate limiting, and the retry could not be queued")
	// errEscalationIncidentGone is the permanent failure of a retry whose
	// incident was deleted.
	errEscalationIncidentGone = errors.New("incident no longer exists")
)

// EscalationEmailJobConfig configures the retry of one escalation email. It
// deliberately holds no subject, body or acknowledgment link: the link is a
// credential, so the mail is built again at send time. The incidentUid key is
// the one jobsvc.CancelPendingForIncident matches, and notificationUid makes
// every config unique, so CreateJob never merges two pages.
type EscalationEmailJobConfig struct {
	OrganizationUID string `json:"organizationUid"`
	IncidentUID     string `json:"incidentUid"`
	NotificationUID string `json:"notificationUid"`
	Address         string `json:"address"`
	Locale          string `json:"locale,omitempty"`
	Timezone        string `json:"timezone,omitempty"`
}

// EscalationEmailJobDefinition is the factory for escalation_email jobs.
type EscalationEmailJobDefinition struct{}

// Type returns the job type identifier.
func (d *EscalationEmailJobDefinition) Type() jobdef.JobType {
	return jobdef.JobTypeEscalationEmail
}

// CreateJobRun builds a new escalation email run.
//
//nolint:ireturn // Factory pattern requires interface return
func (d *EscalationEmailJobDefinition) CreateJobRun(config json.RawMessage) (jobdef.JobRunner, error) {
	var cfg EscalationEmailJobConfig
	if err := json.Unmarshal(config, &cfg); err != nil {
		return nil, fmt.Errorf("parsing escalation email config: %w", err)
	}

	switch {
	case cfg.OrganizationUID == "":
		return nil, errMissingOrganizationUID
	case cfg.IncidentUID == "":
		return nil, ErrMissingIncidentUID
	case cfg.NotificationUID == "":
		return nil, ErrMissingNotificationUID
	case cfg.Address == "":
		return nil, ErrEmailNoRecipients
	}

	return &EscalationEmailJobRun{config: cfg}, nil
}

// EscalationEmailJobRun sends one escalation email that was refused
// temporarily by the step that paged.
type EscalationEmailJobRun struct {
	config EscalationEmailJobConfig
}

// Run sends the mail, unless the incident no longer needs paging or the audit
// row was closed meanwhile.
func (r *EscalationEmailJobRun) Run(ctx context.Context, jctx *jobdef.JobContext) error {
	log := jctx.Logger.With(
		"incidentUid", r.config.IncidentUID,
		"notificationUid", r.config.NotificationUID,
	)

	incident, err := jctx.DBService.GetIncident(ctx, r.config.OrganizationUID, r.config.IncidentUID)
	if errors.Is(err, sql.ErrNoRows) {
		r.markFailed(ctx, jctx, log, errEscalationIncidentGone)

		return jobdef.NewPermanentError(errEscalationIncidentGone)
	}

	if err != nil {
		return r.retry(ctx, jctx, log, fmt.Errorf("load incident: %w", err))
	}

	row, err := jctx.DBService.GetIncidentNotification(
		ctx, r.config.OrganizationUID, r.config.IncidentUID, r.config.NotificationUID)
	if errors.Is(err, sql.ErrNoRows) {
		r.skip(jctx, "audit row no longer exists")

		return nil
	}

	if err != nil {
		return r.retry(ctx, jctx, log, fmt.Errorf("load audit row: %w", err))
	}

	pending := row.Status == models.IncidentNotificationStatusPending

	if !incidentNeedsPaging(incident, jctx.ClockNow()) {
		// The cancel sweep may have run before this retry clone existed. Only
		// this job's row is closed: the incident's other pending rows may belong
		// to notification jobs that will still deliver (paging suppressed on an
		// open incident, ack or resolve notices queued after the sweep).
		if pending {
			if cancelErr := jctx.DBService.CancelIncidentNotificationByUID(
				ctx, r.config.NotificationUID, jctx.ClockNow()); cancelErr != nil {
				return r.retry(ctx, jctx, log, fmt.Errorf("cancel audit row: %w", cancelErr))
			}
		}

		log.InfoContext(ctx, "escalation email dropped, incident already handled")
		r.skip(jctx, "incident no longer needs paging")

		return nil
	}

	if !pending {
		log.InfoContext(ctx, "escalation email dropped, audit row already closed", "status", row.Status)
		r.skip(jctx, "audit row is "+row.Status)

		return nil
	}

	return r.send(ctx, jctx, log, incident)
}

func (r *EscalationEmailJobRun) send(
	ctx context.Context, jctx *jobdef.JobContext, log *slog.Logger, incident *models.Incident,
) error {
	if jctx.Services == nil || jctx.Services.EmailSender == nil || jctx.Services.EmailFormatter == nil {
		r.markFailed(ctx, jctx, log, ErrEmailSenderMissing)

		return jobdef.NewPermanentError(ErrEmailSenderMissing)
	}

	messageID, err := deliverEscalationEmail(
		ctx, jctx, incident, r.config.Address, i18n.New(r.config.Locale, r.config.Timezone))

	switch {
	case err == nil:
		if markErr := jctx.DBService.MarkIncidentNotificationSentByUID(
			ctx, r.config.NotificationUID, time.Now(), messageID); markErr != nil {
			log.WarnContext(ctx, "failed to mark escalation email sent", "error", markErr)
		}

		jctx.Job.Output = models.JSONMap{outputKeySent: true, "messageId": messageID}

		return nil
	case errors.Is(err, email.ErrSendDeferred):
		// Nothing left the process: no retry consumed.
		return jobdef.NewDeferredError(err, 0)
	case isTemporaryEmailError(err):
		return r.retry(ctx, jctx, log, fmt.Errorf("sending escalation email: %w", err))
	default:
		r.markFailed(ctx, jctx, log, err)

		return jobdef.NewPermanentError(fmt.Errorf("sending escalation email: %w", err))
	}
}

// retry returns cause as retryable. The audit row stays pending while a retry
// remains, and is marked failed on the last attempt.
func (r *EscalationEmailJobRun) retry(
	ctx context.Context, jctx *jobdef.JobContext, log *slog.Logger, cause error,
) error {
	if jctx.Job.RetryCount >= jobsvc.RetryPolicyForJob(jctx.Job).MaxRetries {
		r.markFailed(ctx, jctx, log, cause)
	} else {
		log.WarnContext(ctx, "escalation email failed, will retry", "error", cause)
	}

	return jobdef.NewRetryableError(cause)
}

func (r *EscalationEmailJobRun) markFailed(
	ctx context.Context, jctx *jobdef.JobContext, log *slog.Logger, cause error,
) {
	if err := jctx.DBService.MarkIncidentNotificationFailedByUID(
		ctx, r.config.NotificationUID, time.Now(), cause.Error()); err != nil {
		log.WarnContext(ctx, "failed to mark escalation email failed", "error", err)
	}
}

func (r *EscalationEmailJobRun) skip(jctx *jobdef.JobContext, why string) {
	jctx.Job.Output = models.JSONMap{outputKeySent: false, outputKeyMessage: why}
}

// isTemporaryEmailError reports whether a send failure is worth a retry: our
// own send rate limit, a network error, or a transient SMTP refusal. Shared by
// the email job and the escalation mails.
func isTemporaryEmailError(err error) bool {
	return errors.Is(err, email.ErrSendDeferred) || isNetworkError(err) || email.IsRetryableSendError(err)
}

// deliverEscalationEmail renders the escalation mail for the reader in loc and
// sends it, returning the message ID. Used by the step's first attempt and by
// the escalation_email job.
func deliverEscalationEmail(
	ctx context.Context, jctx *jobdef.JobContext, incident *models.Incident, address string, loc i18n.Locale,
) (string, error) {
	viewModel := buildEscalationEmailViewModel(ctx, jctx, incident, address, loc)

	subject, htmlBody, textBody, err := jctx.Services.EmailFormatter.Format(escalationTemplate, loc, viewModel)
	if err != nil {
		return "", fmt.Errorf("formatting escalation email: %w", err)
	}

	result, err := jctx.Services.EmailSender.Send(ctx, &email.Message{
		Recipients:       email.Recipients{To: []string{address}},
		Subject:          subject,
		HTML:             htmlBody,
		Text:             textBody,
		SupportReplyable: email.SupportReplyable(escalationTemplate),
		ThreadID:         email.IncidentThreadID(incident.UID),
		Locale:           loc.Lang(),
		Timezone:         loc.Timezone(),
	})
	if err != nil {
		return "", err
	}

	if result == nil {
		return "", nil
	}

	return result.MessageID, nil
}

// retryEscalationEmail queues an escalation_email job for a mail that could
// not leave now. It returns 1 when the page is on its way (the audit row stays
// pending), 0 when it could not be queued (the row is marked failed). recorded
// says the audit row exists: without it the job would have nothing to report
// to and would drop the mail.
func retryEscalationEmail(
	ctx context.Context, jctx *jobdef.JobContext, log *slog.Logger,
	cfg *EscalationEmailJobConfig, recorded bool, cause error,
) int {
	err := queueEscalationEmail(ctx, jctx, cfg, recorded)
	if err == nil {
		log.WarnContext(ctx, "escalation email refused temporarily, it will be retried",
			"recipient", cfg.Address, "error", cause)

		return 1
	}

	log.WarnContext(ctx, "failed to send escalation email, and to queue its retry",
		"recipient", cfg.Address, "error", cause, "queueError", err)
	_ = jctx.DBService.MarkIncidentNotificationFailedByUID(ctx, cfg.NotificationUID, time.Now(), cause.Error())

	return 0
}

var errCannotQueueEscalationEmail = errors.New("no job service or no audit row")

func queueEscalationEmail(
	ctx context.Context, jctx *jobdef.JobContext, cfg *EscalationEmailJobConfig, recorded bool,
) error {
	if !recorded || jctx.Services.Jobs == nil {
		return errCannotQueueEscalationEmail
	}

	// A struct of strings always marshals.
	raw, _ := json.Marshal(cfg) //nolint:errchkjson // see above

	at := time.Now().Add(jobsvc.Jitter(jobsvc.EmailRetryPolicy.Delay(0)))

	if _, err := jctx.Services.Jobs.CreateJob(ctx, cfg.OrganizationUID, string(jobdef.JobTypeEscalationEmail), raw,
		&jobsvc.JobOptions{ScheduledAt: &at}); err != nil {
		return fmt.Errorf("create escalation email job: %w", err)
	}

	return nil
}
