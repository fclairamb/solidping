package email

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/textproto"
	"regexp"
	"strings"
	"sync"
	"syscall"

	"github.com/wneessen/go-mail"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/version"
)

// defaultFromName is used as the display name in the From header when the
// operator has not set one explicitly. Mail clients render bare addresses
// awkwardly, so we always send a name.
const defaultFromName = "SolidPing"

// ErrNoRecipients is returned when no recipients are specified.
var ErrNoRecipients = errors.New("no recipients specified")

// sendSlots is the process-wide semaphore bounding concurrent SMTP sends. It is
// sized on first use from email.max_concurrent_sends and is shared by every
// sender, including the per-send copies a dynamic sender builds.
//
//nolint:gochecknoglobals // process-wide by design
var (
	sendSlotsOnce sync.Once
	sendSlots     chan struct{}
)

// acquireSendSlot blocks until a send slot is free or ctx ends. The returned
// func releases the slot.
func acquireSendSlot(ctx context.Context, limit int) (func(), error) {
	sendSlotsOnce.Do(func() {
		if limit <= 0 {
			limit = config.DefaultEmailMaxConcurrentSends
		}

		sendSlots = make(chan struct{}, limit)
	})

	select {
	case sendSlots <- struct{}{}:
		return func() { <-sendSlots }, nil
	case <-ctx.Done():
		return nil, fmt.Errorf("waiting for an SMTP send slot: %w", ctx.Err())
	}
}

// SMTPSender implements the Sender interface using SMTP.
type SMTPSender struct {
	config *config.EmailConfig
	logger *slog.Logger
	// provider, when set, returns the effective email config at send time, so
	// a saved setting applies without a restart and the test mail and real
	// alerts can never disagree.
	provider ConfigProvider
}

// ConfigProvider returns the effective email configuration (env over DB).
type ConfigProvider func(ctx context.Context) (*config.EmailConfig, error)

// NewSender creates a new SMTP sender.
func NewSender(cfg *config.EmailConfig, logger *slog.Logger) *SMTPSender {
	return &SMTPSender{
		config: cfg,
		logger: logger,
	}
}

// NewDynamicSender creates an SMTP sender that resolves its configuration
// through provider on every send. fallback is used when provider fails.
func NewDynamicSender(fallback *config.EmailConfig, provider ConfigProvider, logger *slog.Logger) *SMTPSender {
	return &SMTPSender{config: fallback, logger: logger, provider: provider}
}

// SendResult contains the result of sending an email.
type SendResult struct {
	Sent    bool   `json:"sent"`
	Message string `json:"message"`
	// MessageID is the RFC 5322 Message-ID auto-stamped by go-mail (or set by
	// the caller). Brackets are stripped so the JSON value is a plain id. This
	// header is generated locally when composing the message, so it is a
	// correlation handle — not proof of delivery.
	MessageID string `json:"messageId,omitempty"`
	// ServerResponse is the SMTP server's reply to the final DATA command,
	// typically carrying the relay's queue id (e.g. "250 2.0.0 Ok: queued as
	// 4F2a1B"). The exact format is server-specific, so callers must parse it
	// themselves. Empty when the server returned nothing. This proves the
	// message was accepted by the next hop — not that it reached the inbox.
	ServerResponse string `json:"serverResponse,omitempty"`
}

// Send delivers an email. Returns nil immediately if email is disabled (no-op).
// The seeded admin address is removed from the recipients; ErrSeedAddress means
// that nobody else was left.
func (s *SMTPSender) Send(ctx context.Context, msg *Message) (*SendResult, error) {
	if s.provider != nil {
		fresh, err := s.provider(ctx)
		if err != nil {
			s.logger.WarnContext(ctx, "loading effective email config failed, using startup config", "error", err)
		} else if fresh != nil {
			static := &SMTPSender{config: fresh, logger: s.logger}

			return static.Send(ctx, msg)
		}
	}

	if !s.config.Enabled {
		s.logger.DebugContext(ctx, "email sending disabled, skipping", "subject", msg.Subject)

		return &SendResult{Sent: false, Message: "email sending disabled"}, nil
	}

	if len(msg.Recipients.To) == 0 {
		return nil, ErrNoRecipients
	}

	// Last line of defense for every path, present and future.
	msg, err := withoutSeedRecipients(ctx, s.logger, msg)
	if err != nil {
		return nil, err
	}

	mailMsg, err := s.buildMessage(msg)
	if err != nil {
		return nil, err
	}

	return s.sendMessage(ctx, mailMsg, msg)
}

// buildMessage creates a go-mail message from our Message struct.
func (s *SMTPSender) buildMessage(msg *Message) (*mail.Msg, error) {
	// The instance support Reply-To and its notice are applied here rather than
	// at every call site: one place to audit, and a caller cannot forget it.
	// It is a no-op unless the message explicitly opted in AND the instance has
	// a support mailbox configured. See applySupportReply.
	applySupportReply(msg, s.config.ReplyTo)

	mailMsg := mail.NewMsg()

	// Identify ourselves; otherwise go-mail stamps "go-mail vX.Y.Z" as X-Mailer.
	mailMsg.SetGenHeader(mail.HeaderXMailer, "SolidPing/"+version.Version)

	if err := s.setFrom(mailMsg); err != nil {
		return nil, err
	}

	if err := s.setRecipients(mailMsg, &msg.Recipients); err != nil {
		return nil, err
	}

	mailMsg.Subject(msg.Subject)
	s.setBody(mailMsg, msg)
	setListUnsubscribeHeaders(mailMsg, msg)
	setAutomationHeaders(mailMsg, msg)
	s.setThreadHeaders(mailMsg, msg)

	return mailMsg, nil
}

// headerAutoSubmitted is RFC 3834's Auto-Submitted. go-mail has no constant for
// it, so it is spelled out here.
const headerAutoSubmitted = "Auto-Submitted"

// HeaderSupportMirror is the private marker stamped on support-inbox mirror
// notifications (spec 2026-08-22-02). It exists so a future inbound-email
// capture can recognize our own mail and skip it instead of re-capturing it,
// mirroring it again, and looping forever. Exported because the skip lives in a
// different package than the stamp.
const HeaderSupportMirror = "X-SolidPing-Support-Mirror"

// setAutomationHeaders stamps the machine-generated markers. Both are opt-in
// booleans on Message, so ordinary mail is untouched.
func setAutomationHeaders(mailMsg *mail.Msg, msg *Message) {
	if msg.AutoSubmitted {
		mailMsg.SetGenHeader(headerAutoSubmitted, "auto-generated")
	}

	if msg.SupportMirror {
		mailMsg.SetGenHeader(HeaderSupportMirror, "1")
	}
}

// setThreadHeaders points the message at a conversation root that is never
// sent itself: the id only has to be stable and shared by every message of the
// thread.
func (s *SMTPSender) setThreadHeaders(mailMsg *mail.Msg, msg *Message) {
	if msg.ThreadID == "" {
		return
	}

	domain := "solidping.invalid"
	if at := strings.LastIndex(s.config.From, "@"); at >= 0 && at < len(s.config.From)-1 {
		domain = s.config.From[at+1:]
	}

	root := "<" + msg.ThreadID + "@" + domain + ">"
	mailMsg.SetGenHeader(mail.HeaderInReplyTo, root)
	mailMsg.SetGenHeader(mail.HeaderReferences, root)
}

// setListUnsubscribeHeaders sets RFC 2369 List-Unsubscribe and RFC 8058
// List-Unsubscribe-Post per spec 2026-07-05-10 (D4). Only incident/alert
// emails populate msg.ListUnsubscribeURL — transactional emails
// (registration, reset, invitation, password-changed) never set it, so this
// is a no-op for them and they carry no List-Unsubscribe headers at all
// (spec acceptance criterion 6).
func setListUnsubscribeHeaders(mailMsg *mail.Msg, msg *Message) {
	if msg.ListUnsubscribeURL == "" {
		return
	}

	mailMsg.SetGenHeader(mail.HeaderListUnsubscribe, "<"+msg.ListUnsubscribeURL+">")

	if msg.ListUnsubscribePostOneClick {
		mailMsg.SetGenHeader(mail.HeaderListUnsubscribePost, "List-Unsubscribe=One-Click")
	}
}

// setFrom sets the sender address on the message, defaulting the display
// name when the operator has not configured one.
func (s *SMTPSender) setFrom(mailMsg *mail.Msg) error {
	name := s.config.FromName
	if name == "" {
		name = defaultFromName
	}

	if err := mailMsg.FromFormat(name, s.config.From); err != nil {
		return fmt.Errorf("setting from address: %w", err)
	}

	return nil
}

// setRecipients sets the To, CC, BCC, and ReplyTo addresses on the message.
func (s *SMTPSender) setRecipients(mailMsg *mail.Msg, recipients *Recipients) error {
	if err := mailMsg.To(recipients.To...); err != nil {
		return fmt.Errorf("setting to addresses: %w", err)
	}

	if len(recipients.CC) > 0 {
		if err := mailMsg.Cc(recipients.CC...); err != nil {
			return fmt.Errorf("setting cc addresses: %w", err)
		}
	}

	if len(recipients.BCC) > 0 {
		if err := mailMsg.Bcc(recipients.BCC...); err != nil {
			return fmt.Errorf("setting bcc addresses: %w", err)
		}
	}

	if recipients.ReplyTo != "" {
		if err := mailMsg.ReplyTo(recipients.ReplyTo); err != nil {
			return fmt.Errorf("setting reply-to address: %w", err)
		}
	}

	return nil
}

// setBody sets the plaintext and/or HTML body on the message.
//
// Per RFC 2046 §5.1.4, multipart/alternative parts must be ordered from
// least to most preferred (preferred last). Spec-compliant readers
// (Gmail, Apple Mail) pick the LAST part they can render, so plaintext
// goes first and HTML goes last — otherwise Gmail renders our auto-text
// (which lynx-renders the wrapper tables in base.html) instead of our
// styled HTML.
func (s *SMTPSender) setBody(mailMsg *mail.Msg, msg *Message) {
	switch {
	case msg.HTML != "" && msg.Text != "":
		mailMsg.SetBodyString(mail.TypeTextPlain, msg.Text)
		mailMsg.AddAlternativeString(mail.TypeTextHTML, msg.HTML)
	case msg.HTML != "":
		mailMsg.SetBodyString(mail.TypeTextHTML, msg.HTML)
	case msg.Text != "":
		mailMsg.SetBodyString(mail.TypeTextPlain, msg.Text)
	}
}

// getAuthType returns the SMTP auth type based on config.
// Returns nil for "noauth" to skip authentication.
func (s *SMTPSender) getAuthType() mail.SMTPAuthType {
	switch s.config.AuthType {
	case "plain":
		return mail.SMTPAuthPlain
	case "cram-md5":
		return mail.SMTPAuthCramMD5
	case "noauth":
		return mail.SMTPAuthNoAuth
	case "login", "":
		return mail.SMTPAuthLogin
	default:
		return mail.SMTPAuthLogin
	}
}

// sendMessage creates an SMTP client and sends the message.
func (s *SMTPSender) sendMessage(ctx context.Context, mailMsg *mail.Msg, msg *Message) (*SendResult, error) {
	opts := []mail.Option{
		mail.WithPort(s.config.Port),
		mail.WithSMTPAuth(s.getAuthType()),
		mail.WithUsername(s.config.Username),
		mail.WithPassword(s.config.Password),
	}

	// Implicit TLS (smtps, port 465 style) requires a TLS handshake on
	// connect. STARTTLS upgrades a plaintext connection. We default to
	// opportunistic STARTTLS for back-compat with existing configs that
	// leave protocol unset.
	switch s.config.Protocol {
	case "tls", "ssl", "smtps":
		opts = append(opts, mail.WithSSL())
	case "none", "plain":
		opts = append(opts, mail.WithTLSPortPolicy(mail.NoTLS))
	default:
		opts = append(opts, mail.WithTLSPortPolicy(mail.TLSOpportunistic))
	}

	if s.config.InsecureSkipVerify {
		opts = append(opts, mail.WithTLSConfig(&tls.Config{
			InsecureSkipVerify: true,
		}))
	}

	client, err := mail.NewClient(s.config.Host, opts...)
	if err != nil {
		return nil, fmt.Errorf("creating mail client: %w", err)
	}

	release, err := s.acquireSend(ctx, msg)
	if err != nil {
		return nil, err
	}

	err = client.DialAndSendWithContext(ctx, mailMsg)

	release()

	if err != nil {
		// Transient network errors are retried by the job worker, which logs
		// its own line, and a refused recipient is bad input, not a fault of
		// ours: keep ERROR for the other permanent failures (auth, relay).
		retryable := IsRetryableSendError(err)
		level := slog.LevelError

		if retryable || IsRecipientRejection(err) {
			level = slog.LevelWarn
		}

		// go-mail names the recipients in its error text: drop them so the
		// address stays out of the logs and of the stored job error.
		err = redactRecipients(err)

		s.logger.Log(ctx, level, "failed to send email",
			"to", msg.Recipients.To,
			"subject", msg.Subject,
			"retryable", retryable,
			"error", err,
		)

		return nil, fmt.Errorf("sending email: %w", describeSendError(err))
	}

	messageID := strings.Trim(mailMsg.GetMessageID(), "<>")
	serverResponse := strings.TrimSpace(mailMsg.ServerResponse())

	s.logger.InfoContext(ctx, "email sent successfully",
		"to", msg.Recipients.To,
		"subject", msg.Subject,
		"messageId", messageID,
		"serverResponse", serverResponse,
	)

	return &SendResult{
		Sent:           true,
		Message:        "email sent successfully",
		MessageID:      messageID,
		ServerResponse: serverResponse,
	}, nil
}

// acquireSend waits for a rate token, then for a concurrency slot: a send
// waiting for its token must not hold a slot. The returned func releases the
// slot. ErrSendDeferred means the rate left no token in time.
func (s *SMTPSender) acquireSend(ctx context.Context, msg *Message) (func(), error) {
	if err := sendRate.wait(ctx, s.config.MaxSendsPerSecond); err != nil {
		if errors.Is(err, ErrSendDeferred) {
			s.logger.DebugContext(ctx, "email send deferred by the send rate limit",
				"subject", msg.Subject)
		}

		return nil, err
	}

	s.logger.InfoContext(ctx, "sending email",
		"to", msg.Recipients.To,
		"subject", msg.Subject,
	)

	return acquireSendSlot(ctx, s.config.MaxConcurrentSends)
}

// errSMTPAuthRejected marks an SMTP 535 authentication failure.
var errSMTPAuthRejected = errors.New("the SMTP server rejected the username or password (535)")

// describeSendError turns an SMTP 535 reply into a plain message and keeps
// the raw server text after it. Other errors pass through unchanged.
func describeSendError(err error) error {
	var tpErr *textproto.Error
	if errors.As(err, &tpErr) && tpErr.Code == smtpAuthFailedCode {
		return fmt.Errorf("%w: %w", errSMTPAuthRejected, err)
	}

	if strings.Contains(err.Error(), "535") {
		return fmt.Errorf("%w: %w", errSMTPAuthRejected, err)
	}

	return err
}

const smtpAuthFailedCode = 535

// IsRetryableSendError reports whether err is a transient failure worth a
// retry: dropped or refused connections, timeouts and SMTP 4xx replies.
func IsRetryableSendError(err error) bool {
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.ECONNREFUSED) ||
		errors.Is(err, syscall.EPIPE) {
		return true
	}

	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return true
	}

	// An SMTP reply, from a textproto error or from go-mail's SendError
	// (whose code is parsed from the server reply): 4xx means "try later".
	if code := smtpReply(err).code; code != 0 {
		return code >= smtpTransientMin && code < smtpPermanentMin
	}

	// go-mail wraps some dial failures as plain text.
	msg := err.Error()

	return strings.Contains(msg, "EOF") || strings.Contains(msg, "connection reset") ||
		strings.Contains(msg, "connection refused")
}

// IsRateLimitSendError reports whether err is an SMTP rate-limit reply: 421
// or 452, or an enhanced status 4.4.5 / 4.7.x. Sending more mail right after
// one only makes the relay refuse longer.
func IsRateLimitSendError(err error) bool {
	reply := smtpReply(err)

	switch reply.code {
	case smtpServiceUnavailable, smtpInsufficientStorage:
		return true
	}

	return reply.code >= smtpTransientMin && reply.code < smtpPermanentMin &&
		(reply.enhanced == "4.4.5" || strings.HasPrefix(reply.enhanced, "4.7."))
}

// IsPermanentSendError reports whether err is a 5xx SMTP refusal that retrying
// cannot fix. A 535 (our own credentials) is not: it says nothing about the
// recipient and fails every send.
func IsPermanentSendError(err error) bool {
	code := smtpReply(err).code

	return code >= smtpPermanentMin && code < smtpReplyMax && code != smtpAuthFailedCode
}

const (
	smtpServiceUnavailable  = 421
	smtpInsufficientStorage = 452
)

// affectedRecipientsRe matches the recipient list go-mail appends to a
// SendError text, up to the optional message ID part.
var affectedRecipientsRe = regexp.MustCompile(`, affected recipient\(s\): .*?(, affected message ID: |$)`)

// redactedSendError hides the recipient addresses of a go-mail error text and
// keeps the original error for errors.As / errors.Is.
type redactedSendError struct {
	err error
}

func (e *redactedSendError) Error() string {
	return affectedRecipientsRe.ReplaceAllString(e.err.Error(), "$1")
}

func (e *redactedSendError) Unwrap() error { return e.err }

// redactRecipients wraps err so its text no longer names the recipients.
func redactRecipients(err error) error {
	if err == nil || !strings.Contains(err.Error(), "affected recipient(s): ") {
		return err
	}

	return &redactedSendError{err: err}
}

const (
	smtpTransientMin = 400
	smtpPermanentMin = 500
	smtpReplyMax     = 600
)

// enhancedStatusRe matches an RFC 3463 enhanced status code ("5.1.1").
var enhancedStatusRe = regexp.MustCompile(`\b[245]\.\d{1,3}\.\d{1,3}\b`)

// IsRecipientRejection reports whether err is a permanent SMTP reply refusing
// the recipient (unknown or disabled mailbox): bad input that fails the same
// way on every retry. 5xx replies about our own setup (535 authentication,
// relay denied, rejected sender) are not recipient rejections.
func IsRecipientRejection(err error) bool {
	reply := smtpReply(err)
	if reply.code < smtpPermanentMin || reply.code >= smtpReplyMax || reply.code == smtpAuthFailedCode {
		return false
	}

	enhanced := reply.enhanced

	lower := strings.ToLower(reply.text)
	if strings.Contains(lower, "relay") || strings.Contains(lower, "auth") {
		return false
	}

	switch {
	case enhanced == "5.1.7" || enhanced == "5.1.8": // bad sender address
		return false
	case strings.HasPrefix(enhanced, "5.1.") || strings.HasPrefix(enhanced, "5.2."):
		return true
	case enhanced != "":
		return false
	default:
		return reply.atRcptTo
	}
}

// smtpReplyInfo is what IsRecipientRejection needs from an SMTP reply.
type smtpReplyInfo struct {
	code     int
	enhanced string // RFC 3463 code, "" when absent
	text     string
	atRcptTo bool // the reply answered RCPT TO
}

// smtpReply extracts the SMTP reply from a go-mail or textproto error.
func smtpReply(err error) smtpReplyInfo {
	if err == nil {
		return smtpReplyInfo{}
	}

	var sendErr *mail.SendError
	if errors.As(err, &sendErr) {
		info := smtpReplyInfo{
			code:     sendErr.ErrorCode(),
			enhanced: sendErr.EnhancedStatusCode(),
			text:     sendErr.Error(),
			atRcptTo: sendErr.Reason == mail.ErrSMTPRcptTo,
		}
		if info.enhanced == "" {
			info.enhanced = enhancedStatusRe.FindString(info.text)
		}

		return info
	}

	var tpErr *textproto.Error
	if errors.As(err, &tpErr) {
		return smtpReplyInfo{code: tpErr.Code, enhanced: enhancedStatusRe.FindString(tpErr.Msg), text: tpErr.Msg}
	}

	return smtpReplyInfo{}
}
