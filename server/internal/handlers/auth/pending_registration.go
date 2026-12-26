package auth

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/i18n"
	"github.com/fclairamb/solidping/server/internal/i18n/recipient"
	"github.com/fclairamb/solidping/server/internal/utils/passwords"
)

const (
	keyPasswordHash = "passwordHash"
	// keyPendingTokenHash is set on the registration_token entry of a resent
	// link: the keyTokenHash of the pending sign-up the link belongs to.
	keyPendingTokenHash = "pendingTokenHash"

	// Limits of ResendConfirmation. The per-address ones are keyed on the
	// SHA-256 of the lowercased address, whether or not a sign-up is pending.
	resendIPKeyPrefix       = "registration_resend_ip_rl:"
	resendMaxPerIP          = 5
	resendIPWindow          = time.Minute
	resendCooldownKeyPrefix = "registration_resend_rl:"
	resendCooldown          = time.Minute
	resendDailyKeyPrefix    = "registration_resend_day:"
	resendMaxPerDay         = 5
	resendDailyWindow       = 24 * time.Hour

	// Limit of the emails Register sends to one address, keyed like the resend
	// ones. The counter is separate from theirs: someone whose sign-ups were
	// used up by a third party can still ask for the email again.
	signUpMailDailyKeyPrefix = "registration_mail_day:"
	signUpMailMaxPerDay      = 5
	signUpMailDailyWindow    = 24 * time.Hour

	// resendTimeout bounds the work a resend does after its response.
	resendTimeout = 30 * time.Second
)

// ErrEmailNotConfirmed refuses a sign-in whose identifier and password are
// those of a sign-up still waiting for its email confirmation.
var ErrEmailNotConfirmed = errors.New("email address not confirmed")

// ResendConfirmationRequest is the body of POST /auth/resend-confirmation.
type ResendConfirmationRequest struct {
	Email string `json:"email"`
}

// ResendConfirmationResponse is the response of POST /auth/resend-confirmation.
type ResendConfirmationResponse struct {
	Message string `json:"message"`
}

// resendConfirmationResponse is the one answer of ResendConfirmation, so it
// says nothing about the address.
//
//nolint:gochecknoglobals // immutable response literal, not mutable state
var resendConfirmationResponse = &ResendConfirmationResponse{
	Message: "If a sign-up is waiting for confirmation at that address, a new email has been sent.",
}

// registrationKey is the state key of the pending sign-up of an address.
// Accounts are matched without regard to case, so pending sign-ups are too.
func registrationKey(address string) string {
	return registrationKeyPrefix + strings.ToLower(address)
}

// newRegistrationToken mints the plaintext token of a confirmation link.
func newRegistrationToken() string {
	tokenBytes := make([]byte, registrationTokenSize)
	_, _ = rand.Read(tokenBytes) // never fails: crypto/rand aborts the process instead

	return hex.EncodeToString(tokenBytes)
}

// passwordMatches checks a password against a stored hash.
func (s *Service) passwordMatches(password, hash string) bool {
	if s.verifyPassword != nil {
		return s.verifyPassword(password, hash)
	}

	return passwords.Verify(password, hash)
}

// refusePendingRegistration picks the refusal of a sign-in whose credentials
// were rejected with refusal: ErrEmailNotConfirmed when they are those of a
// pending sign-up, refusal itself otherwise. It never lets anybody in.
//
// It costs one lookup and one password hash whoever the identifier names.
// Skipping the hash when nothing is pending would reveal, by the duration of
// the answer, which addresses have a pending sign-up.
func (s *Service) refusePendingRegistration(
	ctx context.Context, identifier, password string, refusal error,
) error {
	if !errors.Is(refusal, ErrInvalidCredentials) {
		return refusal
	}

	entry, err := s.db.GetStateEntry(ctx, nil, registrationKey(strings.TrimSpace(identifier)))
	if err != nil {
		slog.ErrorContext(ctx, "Failed to look up the pending sign-up of a refused sign-in", "error", err)
	}

	pendingHash := ""
	if err == nil && entry != nil && entry.Value != nil {
		pendingHash = stringFromMap(*entry.Value, keyPasswordHash)
	}

	if pendingHash == "" {
		s.spendPasswordHash(ctx, password)

		return refusal
	}

	if s.passwordMatches(password, pendingHash) {
		return ErrEmailNotConfirmed
	}

	return refusal
}

// pendingRegistrationOfToken returns the pending sign-up a confirmation token
// names. Entries written before keys were lowercased are found under the
// address as typed.
func (s *Service) pendingRegistrationOfToken(ctx context.Context, address string) (*models.StateEntry, error) {
	entry, err := s.db.GetStateEntry(ctx, nil, registrationKey(address))
	if err != nil || entry != nil || strings.ToLower(address) == address {
		return entry, err
	}

	return s.db.GetStateEntry(ctx, nil, registrationKeyPrefix+address)
}

// confirmsPendingRegistration reports whether a token belongs to a pending
// sign-up: it is the one of the first email, or a resent one carrying its hash.
func confirmsPendingRegistration(tokenValue, pending models.JSONMap, tokenHash string) bool {
	pendingHash := stringFromMap(pending, keyTokenHash)

	return pendingHash != "" &&
		(pendingHash == tokenHash || pendingHash == stringFromMap(tokenValue, keyPendingTokenHash))
}

// ResendConfirmation sends the email of a pending sign-up again. It returns the
// same response whatever the address, and ErrRateLimited only for a client IP
// over its limit.
//
// Everything that depends on the address runs after the response, so neither
// the answer nor its duration tells anything about it. An address over its own
// limit is silently not mailed: refusing would tell the caller that someone
// else just asked for an email there.
func (s *Service) ResendConfirmation(
	ctx context.Context, rawAddress, clientIP string,
) (*ResendConfirmationResponse, error) {
	if clientIP != "" {
		limited, err := s.bumpCounter(ctx, resendIPKeyPrefix+clientIP, resendMaxPerIP, resendIPWindow)
		if err != nil {
			return nil, fmt.Errorf("failed to count confirmation resends: %w", err)
		}

		if limited {
			return nil, ErrRateLimited
		}
	}

	address, ok := plainSendableAddress(rawAddress)
	if !ok {
		return resendConfirmationResponse, nil
	}

	detached := context.WithoutCancel(ctx)

	s.resendWG.Go(func() {
		bounded, cancel := context.WithTimeout(detached, resendTimeout)
		defer cancel()

		if err := s.resendPendingEmail(bounded, address); err != nil {
			slog.ErrorContext(bounded, "Failed to resend a sign-up email", "error", err)
		}
	})

	return resendConfirmationResponse, nil
}

// resendPendingEmail mails the pending sign-up of an address again, within the
// limits of the address: a new confirmation link, or the "you already have an
// account" email when an account exists. No pending sign-up sends nothing.
func (s *Service) resendPendingEmail(ctx context.Context, address string) error {
	limited, err := s.bumpResendCooldown(ctx, address)
	if err != nil || limited {
		return err
	}

	limited, err = s.bumpCounter(ctx, resendDailyKeyPrefix+resendAddressHash(address), resendMaxPerDay, resendDailyWindow)
	if err != nil || limited {
		return err
	}

	entry, err := s.db.GetStateEntry(ctx, nil, registrationKey(address))
	if err != nil {
		return fmt.Errorf("failed to get registration: %w", err)
	}

	if entry == nil || entry.Value == nil {
		return nil
	}

	existing, err := s.db.GetUserByEmail(ctx, address)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("failed to look up the account: %w", err)
	}

	if existing != nil {
		s.sendAccountExistsEmail(ctx, existing)

		return nil
	}

	return s.resendConfirmationLink(ctx, entry)
}

// resendConfirmationLink mails a second link for a pending sign-up. It only
// adds a token entry: the first link keeps working, and rewriting the pending
// entry could undo a concurrent sign-up or confirmation.
func (s *Service) resendConfirmationLink(ctx context.Context, entry *models.StateEntry) error {
	pendingHash := stringFromMap(*entry.Value, keyTokenHash)
	address := stringFromMap(*entry.Value, keyEmail)

	// No hash: the address had an account at sign-up, this entry can never be
	// confirmed.
	if pendingHash == "" || address == "" || entry.ExpiresAt == nil {
		return nil
	}

	// Under a minute the link would expire before anyone reads the email.
	remaining := time.Until(*entry.ExpiresAt)
	if remaining < time.Minute {
		return nil
	}

	token := newRegistrationToken()
	value := &models.JSONMap{keyEmail: address, keyPendingTokenHash: pendingHash}

	key := registrationTokenKeyPrefix + hashPendingToken(token)
	if err := s.db.SetStateEntry(ctx, nil, key, value, &remaining); err != nil {
		return fmt.Errorf("failed to index registration: %w", err)
	}

	prefs := signupPreferencesFromState((*entry.Value)[keyPreferences])
	s.sendConfirmationEmail(ctx, address, token, recipient.ForUser(&models.User{Preferences: prefs}), remaining)

	return nil
}

// bumpResendCooldown counts one sign-up email to an address, and reports
// whether one already left in the last minute.
func (s *Service) bumpResendCooldown(ctx context.Context, address string) (bool, error) {
	return s.bumpCounter(ctx, resendCooldownKeyPrefix+resendAddressHash(address), 1, resendCooldown)
}

// bumpSignUpMailDaily counts one sign-up at an address, and reports whether the
// address already got its daily number of sign-up emails.
func (s *Service) bumpSignUpMailDaily(ctx context.Context, address string) (bool, error) {
	return s.bumpCounter(ctx,
		signUpMailDailyKeyPrefix+resendAddressHash(address), signUpMailMaxPerDay, signUpMailDailyWindow)
}

func resendAddressHash(address string) string {
	return hashPendingToken(strings.ToLower(address))
}

// sendConfirmationEmail queues the email carrying a confirmation link that
// lives for lifetime.
func (s *Service) sendConfirmationEmail(
	ctx context.Context, address, token string, loc i18n.Locale, lifetime time.Duration,
) {
	confirmURL := fmt.Sprintf("%s%s/confirm-registration/%s",
		s.fullCfg.Server.BaseURL, config.DashboardBasePath, token)

	s.enqueueSecretEmail(ctx, "", address, "registration.html", loc,
		map[string]any{"ExpiresIn": linkLifetime(loc, lifetime)},
		map[string]any{"ConfirmURL": confirmURL},
	)
}

// sendAccountExistsEmail tells the owner of an account that someone signed up
// with its address. It is in the account's language, never the one the sign-up
// sent, and carries no token.
func (s *Service) sendAccountExistsEmail(ctx context.Context, user *models.User) {
	// An AI agent reads no email and has no password.
	if user.IsAgent() {
		return
	}

	dashboard := s.fullCfg.Server.BaseURL + config.DashboardBasePath

	s.enqueueEmail(ctx, "", user.Email, "account-exists.html", recipient.ForUser(user), map[string]any{
		"LoginURL": dashboard + "/login",
		"ResetURL": dashboard + "/forgot-password",
	})
}

// linkLifetime words how long a link still works, rounded down so the email
// never promises more: whole days, else hours, else minutes.
func linkLifetime(loc i18n.Locale, lifetime time.Duration) string {
	const day = 24 * time.Hour

	switch {
	case lifetime >= day && lifetime%day == 0:
		return loc.Tn("account.duration.days", int(lifetime/day))
	case lifetime >= time.Hour:
		return loc.Tn("account.duration.hours", int(lifetime/time.Hour))
	default:
		return loc.Tn("account.duration.minutes", int(lifetime/time.Minute))
	}
}
