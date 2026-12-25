package jobtypes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/email"
	"github.com/fclairamb/solidping/server/internal/i18n"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
)

// Email job validation errors.
var (
	ErrEmailNoRecipients     = errors.New("email job requires at least one recipient in 'to'")
	ErrEmailNoSubject        = errors.New("email job requires a subject")
	ErrEmailNoContent        = errors.New("email job requires either content (html/text) or a template")
	ErrEmailContentConflict  = errors.New("email job cannot have both raw content and template")
	ErrEmailInvalidRecipient = errors.New("email job has an unparseable recipient address")
	ErrEmailSenderMissing    = errors.New("email sender not configured")
	ErrEmailFormatterMissing = errors.New("email formatter not configured")
	ErrEmailSealedData       = errors.New("email job sealed template data cannot be opened")
)

// EmailJobConfig configures email parameters.
type EmailJobConfig struct {
	// Recipients
	To      []string `json:"to"`                // Primary recipients (required)
	CC      []string `json:"cc,omitempty"`      // Carbon copy recipients
	BCC     []string `json:"bcc,omitempty"`     // Blind carbon copy recipients
	ReplyTo string   `json:"replyTo,omitempty"` // Reply-to address

	// Content (either raw content OR template)
	Subject string `json:"subject"`        // Email subject (required)
	HTML    string `json:"html,omitempty"` // Raw HTML content
	Text    string `json:"text,omitempty"` // Raw plain text content

	// Template-based content (alternative to raw HTML/Text)
	Template     string `json:"template,omitempty"`     // Template name (e.g., "incident-created.html")
	TemplateData any    `json:"templateData,omitempty"` // Data to pass to template

	// SealedTemplateData holds the template values that carry a credential (a
	// one-time token in a link, a verification code), sealed by
	// credentials.JobSecrets: the system DEK for a job with no organization,
	// the org DEK otherwise (spec 2026-12-18-14). The job opens it and merges
	// it over TemplateData just before rendering, so a database copy holds
	// only ciphertext. A value that cannot be opened fails the job: an email
	// with a missing link is never sent.
	SealedTemplateData string `json:"sealedTemplateData,omitempty"`

	// ListUnsubscribeURL, when set, adds the RFC 2369 / RFC 8058 unsubscribe
	// headers. Bulk mail (the uptime report digests) must carry them;
	// transactional mail (password reset, invitation) must NOT — an unsubscribe
	// link on a password reset is both nonsense and a way to suppress security
	// mail. Empty is therefore the correct default and the sender skips both
	// headers for it.
	ListUnsubscribeURL string `json:"listUnsubscribeUrl,omitempty"`

	// Locale and Timezone are the recipient's language and IANA zone, resolved
	// by the enqueuer, which knows who the mail is for (spec 2026-10-21-01).
	// The job may run later and has no other way to know. Empty means
	// English, UTC (i18n.New falls back for each one independently).
	Locale   string `json:"locale,omitempty"`
	Timezone string `json:"timezone,omitempty"`
}

// EmailJobDefinition is the factory for email jobs.
type EmailJobDefinition struct{}

// Type returns the job type identifier.
func (d *EmailJobDefinition) Type() jobdef.JobType {
	return jobdef.JobTypeEmail
}

// CreateJobRun creates a new email job run instance.
//
//nolint:ireturn // Factory pattern requires interface return
func (d *EmailJobDefinition) CreateJobRun(config json.RawMessage) (jobdef.JobRunner, error) {
	var cfg EmailJobConfig
	if err := json.Unmarshal(config, &cfg); err != nil {
		return nil, fmt.Errorf("parsing email config: %w", err)
	}

	if err := validateEmailConfig(&cfg); err != nil {
		return nil, err
	}

	return &EmailJobRun{config: cfg}, nil
}

func validateEmailConfig(cfg *EmailJobConfig) error {
	if len(cfg.To) == 0 {
		return ErrEmailNoRecipients
	}

	hasContent := cfg.HTML != "" || cfg.Text != ""
	hasTemplate := cfg.Template != ""

	if !hasContent && !hasTemplate {
		return ErrEmailNoContent
	}

	if hasContent && hasTemplate {
		return ErrEmailContentConflict
	}

	// Subject is required when sending raw content. With a template, the
	// template may define its own subject via {{define "subject"}}, so we
	// can't require Subject here without parsing the template — defer that
	// check to runtime if neither is supplied.
	if hasContent && cfg.Subject == "" {
		return ErrEmailNoSubject
	}

	return nil
}

// EmailJobRun is the executable instance of an email job.
type EmailJobRun struct {
	config EmailJobConfig
}

// Run executes the email job.
func (r *EmailJobRun) Run(ctx context.Context, jctx *jobdef.JobContext) error {
	log := jctx.Logger

	// Check if email sender is available
	if jctx.Services.EmailSender == nil {
		return ErrEmailSenderMissing
	}

	if invalid := r.invalidAddresses(); len(invalid) > 0 {
		log.WarnContext(ctx, "Email job has an unparseable address, not sending",
			"template", r.config.Template,
			"invalid", email.RedactAddresses(invalid),
		)

		return jobdef.NewPermanentError(fmt.Errorf("%w: %d invalid", ErrEmailInvalidRecipient, len(invalid)))
	}

	log.InfoContext(ctx, "Preparing email",
		"to", r.config.To,
		"subject", r.config.Subject,
		"template", r.config.Template,
	)

	// Build the email message
	msg, err := r.buildMessage(ctx, jctx)
	if err != nil {
		// A sealed link that cannot be opened stays unopenable on a retry
		// (wrong or missing key): fail now, never send without the link.
		if errors.Is(err, ErrEmailSealedData) {
			log.ErrorContext(ctx, "Email job sealed template data cannot be opened, not sending",
				"template", r.config.Template, "error", err)

			return jobdef.NewPermanentError(fmt.Errorf("building email message: %w", err))
		}

		return fmt.Errorf("building email message: %w", err)
	}

	// Send the email
	log.InfoContext(ctx, "Sending email",
		"to", r.config.To,
		"subject", r.config.Subject,
	)

	result, err := jctx.Services.EmailSender.Send(ctx, msg)
	if err != nil {
		return sendFailure(ctx, jctx, err)
	}

	// Store send result in job output
	output := models.JSONMap{
		outputKeySent:    result.Sent,
		outputKeyMessage: result.Message,
	}
	if result.MessageID != "" {
		output["messageId"] = result.MessageID
	}

	jctx.Job.Output = output

	log.InfoContext(ctx, "Email sent successfully",
		"to", r.config.To,
		"subject", r.config.Subject,
	)

	return nil
}

// sendFailure maps a refused send to the outcome of the job.
func sendFailure(ctx context.Context, jctx *jobdef.JobContext, err error) error {
	// Queued before the address was blocked: nothing to retry and nothing
	// broken, the job is done and its output says why nothing left.
	if errors.Is(err, email.ErrSeedAddress) {
		jctx.Job.Output = models.JSONMap{outputKeySent: false, outputKeyMessage: err.Error()}

		return nil
	}

	// The process-wide send rate left no token in time: not a failure.
	// The worker puts the job back to the queue 10-30 s later without
	// consuming a retry, and frees its slot meanwhile.
	if errors.Is(err, email.ErrSendDeferred) {
		return jobdef.NewDeferredError(err, 0)
	}

	// Check if this is a network error (retryable)
	if isTemporaryEmailError(err) {
		jctx.Logger.WarnContext(ctx, "Email send failed due to network error, will retry",
			"error", err,
		)

		return jobdef.NewRetryableError(fmt.Errorf("network error sending email: %w", err))
	}

	// A refused recipient (unknown mailbox) is bad input: it bounces the
	// same way on every run, so the worker logs it once at WARN.
	if email.IsRecipientRejection(err) {
		return jobdef.NewPermanentError(fmt.Errorf("recipient rejected: %w", err))
	}

	return fmt.Errorf("sending email: %w", err)
}

// invalidAddresses returns the configured addresses the sender cannot parse.
func (r *EmailJobRun) invalidAddresses() []string {
	all := make([]string, 0, len(r.config.To)+len(r.config.CC)+len(r.config.BCC)+1)
	all = append(all, r.config.To...)
	all = append(all, r.config.CC...)
	all = append(all, r.config.BCC...)

	if r.config.ReplyTo != "" {
		all = append(all, r.config.ReplyTo)
	}

	_, invalid := email.ValidRecipients(all)

	return invalid
}

// buildMessage creates an email.Message from the job config.
func (r *EmailJobRun) buildMessage(ctx context.Context, jctx *jobdef.JobContext) (*email.Message, error) {
	msg := &email.Message{
		Recipients: email.Recipients{
			To:      r.config.To,
			CC:      r.config.CC,
			BCC:     r.config.BCC,
			ReplyTo: r.config.ReplyTo,
		},
		Subject: r.config.Subject,
		// One-click POST is only meaningful when there is a URL to post to.
		ListUnsubscribeURL:          r.config.ListUnsubscribeURL,
		ListUnsubscribePostOneClick: r.config.ListUnsubscribeURL != "",
		// Classification is derived from the template, centrally and fail
		// closed: the raw-HTML branch below has no template name at all and
		// therefore never carries a support Reply-To. Every auth mail
		// (password-reset, password-changed, registration, invitation) travels
		// this path, which is exactly why the default must be "no".
		SupportReplyable: email.SupportReplyable(r.config.Template),
		Locale:           r.config.Locale,
		Timezone:         r.config.Timezone,
	}

	// Use template if specified
	if r.config.Template != "" {
		if jctx.Services.EmailFormatter == nil {
			return nil, ErrEmailFormatterMissing
		}

		subject, html, text, err := r.formatTemplate(ctx, jctx)
		if err != nil {
			return nil, err
		}

		msg.HTML = html
		msg.Text = text
		// Caller-supplied subject overrides the template's; otherwise use
		// what the template defined.
		if msg.Subject == "" {
			msg.Subject = subject
		}
	} else {
		// Raw content: the caller's HTML/Text is used verbatim, bypassing
		// email.Formatter (no layout, no sanitizing, no branding).
		//
		// This branch is INTERNAL-ONLY BY CONSTRUCTION. It stays because
		// in-process callers legitimately compose their own bodies, but it is
		// a phishing primitive if it can be driven from outside: the message
		// leaves with the deployment's own From: address and its SPF/DKIM
		// alignment, to arbitrary recipients. What keeps it out of reach is
		// the public create endpoint's job-type allowlist
		// (jobdef.IsPubliclyCreatable — "email" is not on it), enforced in
		// jobs.Handler.CreateJob. Do not add "email" to that allowlist, and do
		// not route untrusted input into this branch (spec 2026-08-15-04).
		msg.HTML = r.config.HTML
		msg.Text = r.config.Text
	}

	return msg, nil
}

// isNetworkError checks if an error is a network-related error.
func isNetworkError(err error) bool {
	if err == nil {
		return false
	}

	// Check for net.Error
	var netErr net.Error
	if ok := errorAs(err, &netErr); ok {
		return true
	}

	// Check for common network error messages
	errStr := err.Error()
	networkIndicators := []string{
		"connection refused",
		"connection reset",
		"connection timed out",
		"no such host",
		"network is unreachable",
		"i/o timeout",
		"dial tcp",
		"dial udp",
		"dial failed",
	}

	for _, indicator := range networkIndicators {
		if strings.Contains(strings.ToLower(errStr), indicator) {
			return true
		}
	}

	return false
}

// errorAs is a helper to check error types (avoids import of errors package).
func errorAs(err error, target any) bool {
	// Simple implementation that checks the error chain
	for err != nil {
		if netErr, ok := target.(*net.Error); ok {
			if n, ok := err.(net.Error); ok { //nolint:errorlint // need direct type check
				*netErr = n
				return true
			}
		}

		// Try to unwrap
		if unwrapper, ok := err.(interface{ Unwrap() error }); ok {
			err = unwrapper.Unwrap()
		} else {
			break
		}
	}

	return false
}

// formatTemplate renders the job's template with its data, sealed values
// included.
func (r *EmailJobRun) formatTemplate(ctx context.Context, jctx *jobdef.JobContext) (string, string, string, error) {
	data, err := r.templateData(ctx, jctx)
	if err != nil {
		return "", "", "", err
	}

	subject, html, text, err := jctx.Services.EmailFormatter.Format(
		r.config.Template, i18n.New(r.config.Locale, r.config.Timezone), data)
	if err != nil {
		return "", "", "", fmt.Errorf("formatting template %s: %w", r.config.Template, err)
	}

	return subject, html, text, nil
}

// templateData returns the template data with the sealed values merged in.
func (r *EmailJobRun) templateData(ctx context.Context, jctx *jobdef.JobContext) (any, error) {
	if r.config.SealedTemplateData == "" {
		return r.config.TemplateData, nil
	}

	orgUID := ""
	if jctx.OrganizationUID != nil {
		orgUID = *jctx.OrganizationUID
	}

	data, err := jctx.Services.JobSecrets.OpenTemplateData(
		ctx, orgUID, r.config.SealedTemplateData, r.config.TemplateData)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrEmailSealedData, err)
	}

	return data, nil
}
