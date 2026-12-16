package usernotifications

import (
	"context"
	crypto_rand "crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"time"

	"github.com/fclairamb/solidping/server/internal/db/models"
	smssvc "github.com/fclairamb/solidping/server/internal/integrations/sms"
	"github.com/fclairamb/solidping/server/internal/integrations/twilio"
)

// Phone-verification tuning.
const (
	// verifyCodeTTL is how long an issued code stays valid.
	verifyCodeTTL = 10 * time.Minute
	// verifyMaxAttempts is the failed-confirm cap before a code is invalidated.
	verifyMaxAttempts = 5
	// verifyResendWindow / verifyResendMax rate-limit code issuance per contact.
	verifyResendWindow = time.Hour
	verifyResendMax    = 3
	// verifyDestinationWindow / verifyDestinationMax cap the DISTINCT
	// destinations one organization may send codes to (spec 2026-11-15-01),
	// verifyDestinationMaxYoung when the requesting account is younger than
	// verifyYoungAccountAge: a fresh account is the usual probing vehicle.
	verifyDestinationWindow   = time.Hour
	verifyDestinationMax      = 5
	verifyDestinationMaxYoung = 2
	verifyYoungAccountAge     = 24 * time.Hour
)

// Verification errors.
var (
	// ErrNotAPhoneContact is returned when verification is requested for a
	// contact type that has no code round-trip (web push / Slack / ...).
	ErrNotAPhoneContact = errors.New("only phone, WhatsApp and email contacts can be verified")
	// ErrNoWhatsAppProvider is returned when a WhatsApp contact is verified on
	// an instance that has no WhatsApp credentials configured.
	ErrNoWhatsAppProvider = errors.New("WhatsApp is not configured on this instance")
	// ErrAlreadyVerified is returned when a contact is already verified.
	ErrAlreadyVerified = errors.New("contact is already verified")
	// ErrNoProvider is returned when the org has no Twilio connection to send
	// the code through.
	ErrNoProvider = errors.New("no SMS provider configured for this organization")
	// ErrResendTooSoon is returned when a verification rate limit is hit: the
	// per-contact resend limit, the per-org distinct-destination limit, or the
	// temporary block of an org flagged for destination probing. One error, so
	// the dashboard shows the same rate-limited message for all three.
	ErrResendTooSoon = errors.New("verification code was requested too recently")
	// ErrNoPendingCode is returned when confirm is called without an in-flight code.
	ErrNoPendingCode = errors.New("no verification code pending; request one first")
	// ErrCodeExpired is returned when the pending code has expired.
	ErrCodeExpired = errors.New("verification code has expired")
	// ErrTooManyAttempts is returned when the attempt cap is exceeded.
	ErrTooManyAttempts = errors.New("too many incorrect attempts; request a new code")
	// ErrCodeMismatch is returned when the submitted code is wrong.
	ErrCodeMismatch = errors.New("incorrect verification code")
)

// resendTracker rate-limits code issuance per contact in-memory. A restart
// resets it (acceptable — the DB attempt cap and TTL remain the durable
// controls; this only throttles resends).
//
//nolint:gochecknoglobals // process-wide per-contact resend throttle.
var resendTracker = newResendLimiter()

// destinationTracker caps distinct verification destinations per org, across
// contacts. Same restart posture as resendTracker.
//
//nolint:gochecknoglobals // process-wide per-org destination throttle.
var destinationTracker = newDestinationLimiter()

// destinationLimitFor is the distinct-destination cap for a request made by
// user at now.
func destinationLimitFor(user *models.User, now time.Time) int {
	if user != nil && now.Sub(user.CreatedAt) < verifyYoungAccountAge {
		return verifyDestinationMaxYoung
	}

	return verifyDestinationMax
}

// codeTransport delivers one verification code to one destination. Resolved
// per contact type so the shared issue/confirm machinery below stays
// channel-agnostic: only the transport is new for WhatsApp.
type codeTransport func(ctx context.Context, to, code string) error

// resolveCodeTransport picks the delivery transport for a contact type and
// fails early when the provider it needs is unavailable — we must never stamp
// a code we cannot deliver.
//
// `to` is the destination the code will go to. It is needed here, before a
// code is stamped, because the SMS path clears the instance-spend guards at
// this point: a verification code is an outbound SMS on the same bill as an
// escalation page, and refusing it after stamping would burn a code and a
// resend slot for a message that was never going to be sent.
func (s *Service) resolveCodeTransport(
	ctx context.Context, orgUID string, user *models.User, contactType, destination string,
) (codeTransport, error) {
	switch contactType {
	case models.UserContactTypeEmail:
		if s.contactMailer == nil {
			return nil, ErrEmailSenderNotConfigured
		}

		return func(ctx context.Context, to, code string) error {
			return s.contactMailer.SendContactVerificationCode(ctx, user, orgUID, to, code)
		}, nil
	case models.UserContactTypePhone:
		sender, err := s.resolveGuardedSMSSender(ctx, orgUID, destination)
		if err != nil {
			return nil, err
		}

		return func(ctx context.Context, to, code string) error {
			return sendVerificationSMS(ctx, sender, to, code)
		}, nil
	case models.UserContactTypeWhatsApp:
		sender, err := s.whatsAppCodeSender()
		if err != nil {
			return nil, err
		}

		return sender.SendVerificationCode, nil
	default:
		return nil, ErrNotAPhoneContact
	}
}

// VerifyContact issues a fresh 6-digit code for a verifiable contact (phone,
// WhatsApp or email) and sends it over that contact type's transport: an SMS
// via the org's default Twilio connection, the instance's WhatsApp
// authentication template, or an email to the address. Everything else — the
// code, its hash, the TTL, the resend limiter
// — is shared.
func (s *Service) VerifyContact(
	ctx context.Context, orgSlug string, user *models.User, contactUID string,
) error {
	// A verified contact is a paging channel (spec 2026-11-19-02).
	if err := refuseChannelBinding(ctx); err != nil {
		return err
	}

	orgUID, err := s.resolveOrgUID(ctx, orgSlug)
	if err != nil {
		return err
	}

	contact, err := s.loadOwnedContact(ctx, orgUID, user, contactUID)
	if err != nil {
		return err
	}

	if !contactCodeVerifiable(contact.Type) {
		return ErrNotAPhoneContact
	}

	if contact.VerifiedAt != nil {
		return ErrAlreadyVerified
	}

	// An org flagged for destination probing gets nothing sent for an hour,
	// whatever the destination: the provider is never called.
	if s.entitlements != nil && s.entitlements.SMSVerificationBlocked(orgUID) {
		return ErrResendTooSoon
	}

	now := s.now()
	if !destinationTracker.allow(orgUID, contact.Value, destinationLimitFor(user, now), now) {
		return ErrResendTooSoon
	}

	if !resendTracker.allow(contactUID, now) {
		return ErrResendTooSoon
	}

	// Resolve the provider first so we don't stamp a code we can't deliver.
	send, err := s.resolveCodeTransport(ctx, orgUID, user, contact.Type, contact.Value)
	if err != nil {
		return err
	}

	code, err := generateCode()
	if err != nil {
		return fmt.Errorf("generate verification code: %w", err)
	}

	hash := hashCode(code)
	expires := s.now().Add(verifyCodeTTL)
	if setErr := s.db.SetUserContactVerifyState(ctx, contactUID, &hash, &expires, 0); setErr != nil {
		return fmt.Errorf("store verification code: %w", setErr)
	}

	if sendErr := send(ctx, contact.Value, code); sendErr != nil {
		return s.handleCodeSendError(ctx, contactUID, now, sendErr)
	}

	return nil
}

// handleCodeSendError undoes a code issuance the provider definitely refused:
// nothing left, so the stored code is cleared and the resend slot given back.
// A transport error (timeout, reset) keeps both: the code may have gone out.
// The destination slot stays counted either way, so a refused number cannot be
// probed for free. A destination refusal is the user's to fix (another channel),
// not a server fault.
func (s *Service) handleCodeSendError(ctx context.Context, contactUID string, now time.Time, sendErr error) error {
	var apiErr *twilio.APIError
	if errors.As(sendErr, &apiErr) {
		resendTracker.release(contactUID, now)

		if clearErr := s.db.SetUserContactVerifyState(ctx, contactUID, nil, nil, 0); clearErr != nil {
			slog.WarnContext(ctx, "Failed to clear a verification code that was never sent",
				"contactUid", contactUID, "error", clearErr)
		}
	}

	if errors.Is(sendErr, twilio.ErrDestinationRefused) {
		return fmt.Errorf("%w: %w", ErrSMSDestinationRefused, sendErr)
	}

	return fmt.Errorf("send verification code: %w", sendErr)
}

// ConfirmVerify checks a submitted code and, on success, marks the contact
// verified. Enforces expiry, the attempt cap, and a constant-time compare.
func (s *Service) ConfirmVerify(
	ctx context.Context, orgSlug string, user *models.User, contactUID, code string,
) error {
	// A verified contact is a paging channel (spec 2026-11-19-02).
	if err := refuseChannelBinding(ctx); err != nil {
		return err
	}

	orgUID, err := s.resolveOrgUID(ctx, orgSlug)
	if err != nil {
		return err
	}

	contact, err := s.loadOwnedContact(ctx, orgUID, user, contactUID)
	if err != nil {
		return err
	}

	if !contactCodeVerifiable(contact.Type) {
		return ErrNotAPhoneContact
	}

	if contact.VerifiedAt != nil {
		return nil // already verified — idempotent success
	}

	if contact.VerifyCodeHash == nil || *contact.VerifyCodeHash == "" {
		return ErrNoPendingCode
	}

	if contact.VerifyExpiresAt == nil || s.now().After(*contact.VerifyExpiresAt) {
		return ErrCodeExpired
	}

	if contact.VerifyAttempts >= verifyMaxAttempts {
		// Invalidate the burnt code so a fresh one must be requested.
		_ = s.db.SetUserContactVerifyState(ctx, contactUID, nil, nil, contact.VerifyAttempts)

		return ErrTooManyAttempts
	}

	if subtle.ConstantTimeCompare([]byte(hashCode(code)), []byte(*contact.VerifyCodeHash)) != 1 {
		attempts := contact.VerifyAttempts + 1
		if attempts >= verifyMaxAttempts {
			// Cap reached on this miss — clear the code.
			_ = s.db.SetUserContactVerifyState(ctx, contactUID, nil, nil, attempts)
		} else {
			_ = s.db.SetUserContactVerifyState(ctx, contactUID, contact.VerifyCodeHash, contact.VerifyExpiresAt, attempts)
		}

		return ErrCodeMismatch
	}

	if markErr := s.db.MarkUserContactVerified(ctx, contactUID, s.now()); markErr != nil {
		return fmt.Errorf("mark verified: %w", markErr)
	}

	return nil
}

// loadOwnedContact fetches a contact and enforces that it belongs to the
// requesting user and org.
func (s *Service) loadOwnedContact(
	ctx context.Context, orgUID string, user *models.User, contactUID string,
) (*models.UserContact, error) {
	contact, err := s.db.GetUserContact(ctx, contactUID)
	if err != nil || contact == nil {
		return nil, ErrContactNotFound
	}

	if contact.UserUID != user.UID || contact.OrganizationUID != orgUID {
		return nil, ErrContactNotFound
	}

	return contact, nil
}

// generateCode returns a zero-padded 6-digit numeric code from crypto/rand.
func generateCode() (string, error) {
	n, err := crypto_rand.Int(crypto_rand.Reader, big.NewInt(1000000))
	if err != nil {
		return "", err
	}

	return fmt.Sprintf("%06d", n.Int64()), nil
}

// hashCode returns the SHA-256 hex of a code, matching the storage column.
func hashCode(code string) string {
	sum := sha256.Sum256([]byte(code))

	return hex.EncodeToString(sum[:])
}

// sendVerificationSMS sends the code through the org's resolved SMS provider,
// whichever mode it is in.
func sendVerificationSMS(
	ctx context.Context, sender smssvc.Sender, toNumber, code string,
) error {
	if sender == nil {
		return ErrNoProvider
	}

	_, err := sender.SendSMS(ctx, &smssvc.SendParams{
		To: toNumber,
		Body: fmt.Sprintf("[SolidPing] Your verification code is %s (valid 10 minutes).", code) +
			twilio.FirstContactFooter,
	})

	return err
}
