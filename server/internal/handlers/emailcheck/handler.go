// Package emailcheck implements the JMAP email handler that turns inbound
// emails into SolidPing check results. Recipient addresses look like
// `<48-hex-token>[+status]@<inbox-domain>`; the token resolves to a
// configured email-type check, and the optional plus-suffix (or a
// X-SolidPing-Status header / [STATUS] subject tag) sets the result status.
package emailcheck

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	emailconfig "github.com/fclairamb/solidping/server/internal/checkers/checkemail/config"
	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/incidents"
	"github.com/fclairamb/solidping/server/internal/jmap"
	"github.com/fclairamb/solidping/server/internal/jobs/jobsvc"
	"github.com/fclairamb/solidping/server/internal/maintenance"
	"github.com/fclairamb/solidping/server/internal/prommetrics"
	"github.com/fclairamb/solidping/server/internal/realtime"
	"github.com/fclairamb/solidping/server/internal/resultinvert"
	"github.com/fclairamb/solidping/server/internal/utils/clock"
)

const (
	statusUp      = "up"
	statusDown    = "down"
	statusError   = "error"
	statusRunning = "running"

	headerSolidPingStatus = "X-SolidPing-Status"

	// headerSourceCheckUID and headerSentAt are the send-mode SMTP attribution
	// headers (spec 2026-08-19-04), set by checksmtp when send_email is on
	// (see checksmtp/checker.go's headerSourceCheckUID/headerSentAt — same
	// literal values, duplicated rather than shared to keep checksmtp and
	// emailcheck decoupled packages). Both are optional: an intermediate MTA
	// stripping them must degrade gracefully to today's plain behavior, never
	// break delivery.
	headerSourceCheckUID = "X-SolidPing-Check"
	headerSentAt         = "X-SolidPing-Sent-At"

	outputKeyMessage        = "message"
	outputKeyFrom           = "from"
	outputKeySubject        = "subject"
	outputKeyMessageID      = "messageId"
	outputKeyReceivedAt     = "receivedAt"
	outputKeySourceCheckUID = "sourceCheckUid"
	outputKeySentAt         = "sentAt"
	outputKeySentAtSource   = "sentAtSource"
	outputKeyLatencyMs      = "latencyMs"
	outputKeyAuth           = "auth"
	metricBlocklistedCount  = "blocklisted_count"
)

// maxSaneDeliveryLatency bounds the send→receive latency that is recorded as
// an enrichment. Greylisting can legitimately add minutes; nothing in this
// feature's design implies delays beyond a day, so anything larger reads as a
// clock problem (the worker's clock and the mail path's clock are not the
// same box) rather than a genuinely slow delivery, and is dropped rather than
// charted as if it were real.
const maxSaneDeliveryLatency = 24 * time.Hour

// resultDedupWindow bounds the idempotency lookup that keeps one inbound email
// from minting several raw results (spec 2026-08-22-01, layer 3). There is no
// unique index to lean on — no migration was allowed — so the guard is a query
// over `output.messageId`, and the window is what keeps that query inside the
// check's recent-results range instead of its whole history.
//
// Seven days is far longer than any plausible duplicate delivery (replicas
// racing the same mailbox are milliseconds apart; a crash-recovery re-scan
// looks back 24 h) and still short enough that the scan stays bounded. A
// Message-ID older than this reappearing is not a duplicate of a live signal —
// it is a replayed mail, and recording it is the right answer.
const resultDedupWindow = 7 * 24 * time.Hour

// recipientPattern captures the 48-hex token and an optional +status suffix
// from the local part of the recipient address.
var recipientPattern = regexp.MustCompile(`^([0-9a-f]{48})(?:\+(up|down|error|running))?@`)

// subjectTagPattern captures an optional [STATUS] tag at the start of the
// subject line. Case-insensitive.
var subjectTagPattern = regexp.MustCompile(`(?i)^\s*\[(up|down|error|running)\]`)

// Handler implements jmap.Handler for the email check type.
type Handler struct {
	db          db.Service
	incidentSvc *incidents.Service
	logger      *slog.Logger

	// fetchBlob downloads an email's raw message (DKIM needs the exact bytes);
	// dnsResolver does the sender-authentication lookups. Both are optional:
	// nil means "no raw message available" and the system resolver.
	fetchBlob   blobFetcher
	dnsResolver authResolver
	authTimeout time.Duration
}

// SetBlobFetcher wires the raw-message download used by the DKIM / DMARC
// verification. Without it a check that requires them records temperror.
func (h *Handler) SetBlobFetcher(fetch func(ctx context.Context, blobID string) ([]byte, error)) {
	h.fetchBlob = fetch
}

// SetMaintenanceResolver shares the process-wide maintenance resolver
// (issue #1615), so a window write reaches the email-check ingest path on its
// next result instead of up to maintenance.CacheTTL later. Nil-safe both ways.
func (h *Handler) SetMaintenanceResolver(resolver *maintenance.Resolver) {
	if resolver != nil && h.incidentSvc != nil {
		h.incidentSvc.SetMaintenanceResolver(resolver)
	}
}

// NewHandler builds a handler wired to the db service and incident pipeline.
// rt may be nil (realtime disabled) — hint publishing is a nil-safe no-op then.
//
// publicationHook may be nil; see heartbeat.NewService for why it is a
// parameter rather than a setter.
//
// defaultCheckTimeout is the operator-configured `scheduling.check_timeout_ms`
// (config.SchedulingConfig.CheckTimeout) and is required for the same reason:
// an inbound mail opens incidents through the same rollup gate as a probe
// result, so leaving it unset would give this ingest path a confirmation-hold
// cap that disagrees with the worker's for the identical check. Non-positive
// values keep incidents.DefaultCheckTimeoutFallback.
func NewHandler(
	dbService db.Service, jobSvc jobsvc.Service, rtPub *realtime.Publisher,
	publicationHook incidents.PublicationHook, logger *slog.Logger,
	defaultCheckTimeout time.Duration,
) *Handler {
	if logger == nil {
		logger = slog.Default()
	}

	incidentSvc := incidents.NewService(dbService, jobSvc, clock.Real{}, rtPub)
	incidentSvc.SetDefaultCheckTimeout(defaultCheckTimeout)

	if publicationHook != nil {
		incidentSvc.SetPublicationHook(publicationHook)
	}

	return &Handler{
		db:          dbService,
		incidentSvc: incidentSvc,
		logger:      logger,
	}
}

// ClaimsEmail reports whether this handler would act on the email, with no
// side effects — the manager calls it to decide which inbox messages to claim
// (move to Processed) *before* any handler runs (spec 2026-08-22-01, layer 1).
//
// The predicate is deliberately the cheap, purely syntactic half of
// HandleEmail: a recipient whose local part is a 48-hex token. It does not hit
// the database to confirm the token resolves to a live check, because
// HandleEmail's answer for an unresolvable token is OutcomeRejected — "claim
// it and file it away" — not "leave it in the inbox". Claiming and then
// rejecting is exactly the intended path for those.
//
//nolint:gocritic // jmap.Handler interface passes Email by value
func (h *Handler) ClaimsEmail(email jmap.Email) bool {
	token, _, _ := h.extractTokenAndStatus(&email)

	return token != ""
}

// HandleEmail tries to resolve the email to a configured check. Returns
// OutcomeIgnored when no token is found in any recipient, OutcomeProcessed
// once a result has been recorded, and OutcomeRejected if the token format
// matches but no check exists (the email cannot ever succeed).
//
//nolint:gocritic // jmap.Handler interface passes Email by value
func (h *Handler) HandleEmail(
	ctx context.Context, _ *jmap.Mailboxes, email jmap.Email, origin jmap.Origin,
) (jmap.Outcome, error) {
	token, status, recipient := h.extractTokenAndStatus(&email)
	if token == "" {
		return jmap.OutcomeIgnored, nil
	}

	check, err := h.db.GetCheckByEmailToken(ctx, token)
	if errors.Is(err, db.ErrDuplicateEmailToken) {
		// The unique index makes this unreachable: two live checks sharing an
		// inbound address is data corruption, and recording the mail on either
		// would hand one org's mail to another (spec 2026-11-14-01).
		h.logger.ErrorContext(ctx, "email token resolves to more than one check, mail rejected",
			"token", token, "recipient", recipient)

		return jmap.OutcomeRejected, nil
	}

	if err != nil || check == nil {
		// Token-shaped local-part but no matching check — won't ever match.
		// Reject so the email moves to Processed and the handler chain stops.
		h.logger.WarnContext(ctx, "email token did not resolve to a check",
			"token", token, "recipient", recipient, "error", err)

		return jmap.OutcomeRejected, nil
	}

	if err := h.recordResult(ctx, check, &email, status, origin); err != nil {
		return jmap.OutcomeIgnored, err
	}

	return jmap.OutcomeProcessed, nil
}

// extractTokenAndStatus walks the email's recipients (To, Cc, Bcc) looking
// for an address whose local part is a 48-hex token. Returns the token, the
// resolved status, and the matched recipient address (for logging).
//
// Status resolution priority:
//  1. plus-addressing in the matched recipient (`token+down@…`)
//  2. X-SolidPing-Status header
//  3. [STATUS] subject tag
//  4. default "up"
func (h *Handler) extractTokenAndStatus(email *jmap.Email) (string, string, string) {
	var (
		token      string
		plusStatus string
		matched    string
	)

	for _, addrs := range [][]jmap.EmailAddress{email.To, email.Cc, email.Bcc} {
		for i := range addrs {
			groups := recipientPattern.FindStringSubmatch(strings.ToLower(addrs[i].Email))
			if groups == nil {
				continue
			}

			token = groups[1]
			matched = addrs[i].Email

			if len(groups) >= 3 && groups[2] != "" {
				plusStatus = groups[2]
			}

			break
		}

		if token != "" {
			break
		}
	}

	if token == "" {
		return "", "", ""
	}

	if plusStatus != "" {
		return token, plusStatus, matched
	}

	if hdr := findHeader(email.Headers, headerSolidPingStatus); hdr != "" {
		if s, ok := normalizeStatus(hdr); ok {
			return token, s, matched
		}
	}

	if tag := subjectTagPattern.FindStringSubmatch(email.Subject); tag != nil {
		if s, ok := normalizeStatus(tag[1]); ok {
			return token, s, matched
		}
	}

	return token, statusUp, matched
}

func findHeader(headers []jmap.EmailHeader, name string) string {
	for i := range headers {
		if strings.EqualFold(strings.TrimSpace(headers[i].Name), name) {
			return strings.TrimSpace(headers[i].Value)
		}
	}

	return ""
}

// Values of the sentAtSource output key: which clock produced sentAt.
const (
	sentAtSourceHeader = "header" // X-SolidPing-Sent-At, SolidPing's own clock
	sentAtSourceDate   = "date"   // the mail's Date header, the sender's clock
)

// emailSentAt decides when a mail was sent: X-SolidPing-Sent-At when it
// parses (SolidPing's own clock), otherwise the mail's Date header
// (jmap.Email.SentAt, the sender's clock, a fallback only). ok is false when
// neither is usable. It returns the send time, its source and ok.
func emailSentAt(email *jmap.Email) (time.Time, string, bool) {
	if raw := findHeader(email.Headers, headerSentAt); raw != "" {
		if parsed, err := time.Parse(time.RFC3339, raw); err == nil {
			return parsed, sentAtSourceHeader, true
		}
	}

	if email.SentAt != nil && !email.SentAt.IsZero() {
		return *email.SentAt, sentAtSourceDate, true
	}

	return time.Time{}, "", false
}

// enrichFromSMTPHeaders adds the send-mode attribution (sourceCheckUid, spec
// 2026-08-19-04) and the delivery timing (sentAt/sentAtSource/latencyMs) to
// output, and records the latency metric. The send time comes from
// emailSentAt, so a mail from any other sender gets a latency from its Date
// header. A mail with neither send time is left as it was.
//
// latencyMs is dropped (sentAt kept) when it would be negative — the sender's
// clock and the mail path's clock are not the same box, so a non-monotonic
// reading is a clock artifact, not a real "email arrived before it was sent" —
// or larger than maxSaneDeliveryLatency. Such a mail is never judged late.
func enrichFromSMTPHeaders(
	output, metrics models.JSONMap, email *jmap.Email, orgUID string,
) (time.Duration, bool) {
	if sourceCheckUID := findHeader(email.Headers, headerSourceCheckUID); sourceCheckUID != "" {
		output[outputKeySourceCheckUID] = sourceCheckUID
	}

	sentAt, source, ok := emailSentAt(email)
	if !ok {
		return 0, false
	}

	output[outputKeySentAt] = sentAt.Format(time.RFC3339)
	output[outputKeySentAtSource] = source

	latency := email.ReceivedAt.Sub(sentAt)
	if latency < 0 || latency > maxSaneDeliveryLatency {
		return 0, false
	}

	latencyMs := float64(latency.Microseconds()) / 1000.0
	output[outputKeyLatencyMs] = latencyMs
	metrics[outputKeyLatencyMs] = latencyMs

	prommetrics.EmailDeliveryLatency.WithLabelValues(orgUID).Observe(latency.Seconds())

	return latency, true
}

func normalizeStatus(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case statusUp:
		return statusUp, true
	case statusDown:
		return statusDown, true
	case statusError:
		return statusError, true
	case statusRunning:
		return statusRunning, true
	default:
		return "", false
	}
}

func toCheckerStatus(s string) checkerdef.Status {
	switch s {
	case statusUp:
		return checkerdef.StatusUp
	case statusDown:
		return checkerdef.StatusDown
	case statusError:
		return checkerdef.StatusError
	case statusRunning:
		return checkerdef.StatusRunning
	default:
		return checkerdef.StatusUp
	}
}

func defaultMessage(s string) string {
	switch s {
	case statusDown:
		return "Email reported failure"
	case statusError:
		return "Email reported error"
	case statusRunning:
		return "Run started via email"
	default:
		return "Email received"
	}
}

// ErrCheckMissing is returned when recordResult is called without a check.
// Callers shouldn't hit this — it's a defensive guard for tests.
var ErrCheckMissing = errors.New("check is required")

// alreadyRecorded is the idempotency backstop (spec 2026-08-22-01, layer 3).
// The mailbox claim (layer 1) and the single-consumer lock (layer 2) already
// make a duplicate unlikely; this is what makes "exactly one result per email"
// true rather than likely, and it is what licenses the crash-recovery re-scan
// to replay recently-processed messages at all.
//
// It reports whether the insert must be SKIPPED, and the two arrival paths
// resolve an unanswerable question in opposite directions — which is the whole
// reason origin is threaded down here:
//
//   - jmap.OriginInbox (fresh, just-claimed mail) fails OPEN. A missing
//     Message-ID, or a lookup that errors, records anyway: layers 1 and 2 make
//     a duplicate unlikely on this path, and dropping a live signal from a
//     genuine inbound email is the worse failure.
//   - jmap.OriginRescan (crash-recovery replay of the Processed mailbox) fails
//     CLOSED. Every message on that path may already have a result and the
//     path repeats on every reconnect, so recording without a positive
//     "not seen before" would turn the repair pass into a duplicate generator —
//     up to one extra row per message per reconnect. Skipping costs at most the
//     signal from one email that really was stranded.
func (h *Handler) alreadyRecorded(
	ctx context.Context, orgUID, checkUID, messageID string, origin jmap.Origin,
) bool {
	strict := origin == jmap.OriginRescan

	if messageID == "" {
		if strict {
			h.logger.WarnContext(ctx, "re-scan skipped an email with no Message-ID; cannot prove it is new",
				"check_uid", checkUID)
		}

		return strict
	}

	seen, err := h.db.HasRawResultWithMessageID(
		ctx, orgUID, checkUID, messageID, time.Now().Add(-resultDedupWindow),
	)
	if err != nil {
		h.logger.WarnContext(ctx, "email dedup lookup failed",
			"check_uid", checkUID, "messageId", messageID,
			"origin", origin, "recorded", !strict, "error", err)

		return strict
	}

	if seen {
		h.logger.DebugContext(ctx, "duplicate inbound email ignored",
			"check_uid", checkUID, "messageId", messageID)
	}

	return seen
}

func (h *Handler) recordResult(
	ctx context.Context, check *models.Check, email *jmap.Email, status string, origin jmap.Origin,
) error {
	if check == nil {
		return ErrCheckMissing
	}

	resultUID, err := uuid.NewV7()
	if err != nil {
		return err
	}

	from, messageID := senderAndMessageID(email)

	if h.alreadyRecorded(ctx, check.OrganizationUID, check.UID, messageID, origin) {
		return nil
	}

	metrics := make(models.JSONMap)
	message := defaultMessage(status)

	output := models.JSONMap{
		outputKeyFrom:       from,
		outputKeySubject:    email.Subject,
		outputKeyMessageID:  messageID,
		outputKeyReceivedAt: email.ReceivedAt.Format(time.RFC3339),
	}

	// The latency is known before the status is decided: the delivery delay
	// limit is part of the verdict.
	latency, hasLatency := enrichFromSMTPHeaders(output, metrics, email, check.OrganizationUID)

	durationMs := float32(0)
	if hasLatency {
		durationMs = float32(latency.Microseconds()) / 1000
	}

	if status == statusUp {
		if failed := h.upStatusFailures(ctx, check, email, output, metrics, latency, hasLatency); failed != "" {
			status, message = statusDown, failed
		}
	}

	output[outputKeyMessage] = message

	checkerStatus := toCheckerStatus(status)
	statusInt := int(checkerStatus)

	now := time.Now()
	result := &models.Result{
		UID:             resultUID.String(),
		OrganizationUID: check.OrganizationUID,
		CheckUID:        check.UID,
		PeriodType:      "raw",
		PeriodStart:     now,
		Status:          &statusInt,
		Duration:        &durationMs,
		Metrics:         metrics,
		Output:          output,
		CreatedAt:       now,
	}

	// Invert the result here, once, before the save (issue #1732).
	resultinvert.ApplyInverted(check, result)

	h.tagMaintenance(ctx, check, result)

	if err := h.db.SaveResultWithStatusTracking(ctx, result); err != nil {
		return err
	}

	// Skip incident processing for non-terminal statuses
	if checkerStatus == checkerdef.StatusRunning {
		return nil
	}

	if err := h.incidentSvc.ProcessCheckResult(ctx, check, result); err != nil {
		h.logger.WarnContext(ctx, "incident processing failed for email check",
			"check_uid", check.UID, "error", err)
	}

	return nil
}

// upStatusFailures runs the two checks a token-derived up goes through (sender
// authentication, then the delivery delay) and returns their joined failure
// message, "" when both pass. The auth block is added to output in every case.
func (h *Handler) upStatusFailures(
	ctx context.Context, check *models.Check, email *jmap.Email,
	output, metrics models.JSONMap, latency time.Duration, hasLatency bool,
) string {
	var failures []string

	authOutput, failed := h.applySenderAuth(ctx, check, email, metrics)
	if authOutput != nil {
		output[outputKeyAuth] = authOutput
	}

	if failed != "" {
		failures = append(failures, failed)
	}

	if late := lateDeliveryMessage(check, latency, hasLatency); late != "" {
		failures = append(failures, late)
	}

	return strings.Join(failures, "; ")
}

// lateDeliveryMessage returns the failure message when the check has a
// max_delivery_delay and the probe took longer than it, "" otherwise. A mail
// without a trustworthy send time (no X-SolidPing-Sent-At) is never late.
func lateDeliveryMessage(check *models.Check, latency time.Duration, hasLatency bool) string {
	if !hasLatency {
		return ""
	}

	cfg := &emailconfig.EmailConfig{}
	if err := cfg.FromMap(check.Config); err != nil || cfg.MaxDeliveryDelay <= 0 {
		return ""
	}

	if latency <= cfg.MaxDeliveryDelay {
		return ""
	}

	return fmt.Sprintf("delivered after %s, limit %s",
		emailconfig.FormatDuration(latency.Round(time.Second)), emailconfig.FormatDuration(cfg.MaxDeliveryDelay))
}

// applySenderAuth runs the optional sender-authentication evaluation of the check
// (see evaluateSenderAuth). It returns the "auth" output object (nil when the
// check enabled nothing) and, when a requirement failed, the result message.
// Only called for a message whose token-derived status is up: an explicit down /
// error from the sender is never masked.
func (h *Handler) applySenderAuth(
	ctx context.Context, check *models.Check, email *jmap.Email, metrics models.JSONMap,
) (map[string]any, string) {
	cfg := &emailconfig.EmailConfig{}
	if err := cfg.FromMap(check.Config); err != nil || !cfg.AuthEnabled() {
		return nil, ""
	}

	auth := h.evaluateSenderAuth(ctx, email, cfg)

	if len(auth.TempErrors) > 0 {
		attrs := []any{"check_uid", check.UID, "temperror", auth.TempErrors}
		if auth.DMARCDomain != "" {
			attrs = append(attrs, "dmarc_domain", auth.DMARCDomain)
		}

		h.logger.WarnContext(ctx, "sender authentication incomplete", attrs...)
	}

	if auth.ran.blocklists {
		metrics[metricBlocklistedCount] = len(auth.BlocklistedOn)
	}

	if len(auth.Failures) == 0 {
		return auth.output(), ""
	}

	return auth.output(), auth.failureMessage()
}

// senderAndMessageID returns the first From address and the Message-ID.
func senderAndMessageID(email *jmap.Email) (string, string) {
	from, messageID := "", ""
	if len(email.From) > 0 {
		from = email.From[0].Email
	}

	if len(email.MessageID) > 0 {
		messageID = email.MessageID[0]
	}

	return from, messageID
}

// tagMaintenance tags the result as maintenance before the insert (spec
// 2026-08-20-01) — see incidents.Service.IsCheckInActiveMaintenance. Best-effort.
func (h *Handler) tagMaintenance(ctx context.Context, check *models.Check, result *models.Result) {
	inMaintenance, err := h.incidentSvc.IsCheckInActiveMaintenance(ctx, check.UID)
	if err != nil {
		h.logger.WarnContext(ctx, "Failed to resolve maintenance window for result tagging",
			"check_uid", check.UID, "error", err)

		return
	}

	result.Maintenance = inMaintenance
}
