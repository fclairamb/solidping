package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/mail"
	"strings"
	"time"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/defaults"
	"github.com/fclairamb/solidping/server/internal/email"
	"github.com/fclairamb/solidping/server/internal/i18n/recipient"
)

// maxEmailLength is the practical upper bound of an address (RFC 5321 path
// limit).
const maxEmailLength = 254

// Email-change refusals (spec 2026-09-30-08).
var (
	// ErrInvalidEmail: the new address is empty or not a plain address.
	// Mapped to 400 VALIDATION_ERROR.
	ErrInvalidEmail = errors.New("invalid email address")
	// ErrEmailChangeNoPassword: the account has no local password (it signs in
	// through OAuth, OIDC, SAML or LDAP), so there is nothing to re-verify the
	// caller with. Mapped to 403.
	ErrEmailChangeNoPassword = errors.New(
		"this account has no password: change your email address at your identity provider")
	// ErrEmailChangeDemo: the shared demo principal's address is fixed.
	ErrEmailChangeDemo = errors.New("the shared demo account's email address cannot be changed")
	// ErrEmailChangeNotSuperAdmin: the system endpoint's actor is not a super
	// admin. The route is already behind RequireSuperAdmin; this is the
	// service's own check.
	ErrEmailChangeNotSuperAdmin = errors.New("only a super admin can change another user's email")
	// ErrFirstLoginEmailNotAllowed: the change-password call carried an email
	// while the caller is not in the mustChangeEmail state. Mapped to 400.
	ErrFirstLoginEmailNotAllowed = errors.New(
		"an email can only be set here on the first login of the default admin: use your profile instead")
	// ErrDefaultEmailRefused: the new address is the published default one.
	// Mapped to 400.
	ErrDefaultEmailRefused = errors.New("choose an email address other than the default one")
)

// Who changed an email, recorded on auth.email_changed.
const (
	emailChangedBySelf       = "self"
	emailChangedBySuperAdmin = "super_admin"

	auditKeyOldEmail  = "old_email"
	auditKeyNewEmail  = "new_email"
	auditKeyChangedBy = "changed_by"

	// tmplKeyChangedAt is the timestamp field of the security-notice email
	// templates (password-changed.html, email-changed.html).
	tmplKeyChangedAt = "ChangedAt"
)

// normalizeEmail trims and lowercases an address and checks it is a single
// plain address ("alice@acme.com", never "Alice <alice@acme.com>").
func normalizeEmail(raw string) (string, error) {
	normalized := strings.ToLower(strings.TrimSpace(raw))
	if normalized == "" || len(normalized) > maxEmailLength {
		return "", ErrInvalidEmail
	}

	addr, err := mail.ParseAddress(normalized)
	if err != nil || addr.Name != "" || addr.Address != normalized {
		return "", ErrInvalidEmail
	}

	at := strings.LastIndex(normalized, "@")
	if at <= 0 || at == len(normalized)-1 {
		return "", ErrInvalidEmail
	}

	return normalized, nil
}

// plainSendableAddress trims raw and reports whether it is a single plain
// address the mail sender can parse ("alice@acme.com", never
// "Alice <alice@acme.com>" nor "alice@@acme.com"). Unlike normalizeEmail it
// keeps the case: sign-up and invitation store the address as typed.
func plainSendableAddress(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > maxEmailLength {
		return "", false
	}

	addr, err := mail.ParseAddress(trimmed)
	if err != nil || addr.Name != "" || addr.Address != trimmed {
		return "", false
	}

	return trimmed, true
}

// mustChangeEmail reports whether the account still signs in with the
// published seed address while it must rotate its password (spec
// 2026-10-13-02). It is computed from the row only.
func mustChangeEmail(user *models.User) bool {
	return user != nil && user.MustChangePassword && strings.EqualFold(user.Email, defaults.Email)
}

// isDefaultEmail reports whether the address is the published seed address.
func isDefaultEmail(address string) bool {
	return strings.EqualFold(strings.TrimSpace(address), defaults.Email)
}

// firstLoginEmail validates the optional email of a forced first-login
// password change and returns it normalized ("" when none was sent).
func (s *Service) firstLoginEmail(ctx context.Context, user *models.User, raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", nil
	}

	if !mustChangeEmail(user) {
		return "", ErrFirstLoginEmailNotAllowed
	}

	newEmail, err := normalizeEmail(raw)
	if err != nil {
		return "", err
	}

	if isDefaultEmail(newEmail) {
		return "", ErrDefaultEmailRefused
	}

	if err := s.ensureEmailAvailable(ctx, user.UID, newEmail); err != nil {
		return "", err
	}

	return newEmail, nil
}

// emailChange describes one validated email change about to be applied.
type emailChange struct {
	user      *models.User
	newEmail  string
	changedBy string
	actorUID  string
	// keepRefreshUID is the caller's own session, spared by the revocation
	// sweep ("" revokes every session).
	keepRefreshUID string
	// name is an optional profile name change applied in the same UPDATE.
	name *string
	// username is an optional username change applied in the same UPDATE.
	username *usernameChange
}

// ensureEmailAvailable returns ErrEmailAlreadyTaken when another non-deleted
// user already holds the address (case-insensitively).
func (s *Service) ensureEmailAvailable(ctx context.Context, userUID, newEmail string) error {
	existing, err := s.db.GetUserByEmail(ctx, newEmail)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}

	if existing != nil && existing.UID != userUID {
		return ErrEmailAlreadyTaken
	}

	return nil
}

// applyEmailChange persists the new address, clears email_verified_at,
// revokes the user's other sessions, notifies the old address and records
// auth.email_changed. The caller has already authorized the change.
func (s *Service) applyEmailChange(ctx context.Context, change *emailChange) error {
	if err := s.ensureEmailAvailable(ctx, change.user.UID, change.newEmail); err != nil {
		return err
	}

	oldEmail := change.user.Email

	update := &models.UserUpdate{
		Name:                 change.name,
		Email:                &change.newEmail,
		ClearEmailVerifiedAt: true,
	}
	change.username.setOn(update)

	if err := s.db.UpdateUser(ctx, change.user.UID, update); err != nil {
		// The pre-check above loses a race against a concurrent signup or
		// change: the unique index is the real guard.
		if db.IsUniqueViolation(err) {
			return s.takenIdentifierError(ctx, change)
		}

		return fmt.Errorf("failed to update email: %w", err)
	}

	// Same policy as a password change: session refresh tokens die (except
	// the caller's own), PATs survive as separately managed credentials.
	s.revokeRefreshTokensForUserExcept(ctx, change.user.UID, change.keepRefreshUID)

	// A reset link mailed to the old address must not outlive the change.
	s.purgePasswordResets(ctx, change.user.UID)

	changedAt := time.Now().UTC()

	switch {
	case isDefaultEmail(oldEmail):
		// The published seed address belongs to the maintainer's domain, not to
		// this install: a notice there would leak the new address to it.
		slog.DebugContext(ctx, "Previous address is the default one: no email-change notice sent",
			"userUid", change.user.UID)
	case s.fullCfg != nil && s.fullCfg.Email.Enabled:
		// The row already carries the new address, so the old one no longer
		// resolves to this account: the locale comes from the user loaded
		// before the update.
		s.enqueueEmail(ctx, "", oldEmail, email.TemplateEmailChanged, recipient.ForUser(change.user), map[string]any{
			tmplKeyChangedAt: changedAt,
			"OldEmail":       oldEmail,
			"NewEmail":       change.newEmail,
		})
	default:
		slog.WarnContext(ctx, "Email sending is disabled: the previous address was not told about the email change",
			"userUid", change.user.UID)
	}

	s.recordEmailChanged(ctx, change, oldEmail)

	if change.username != nil {
		s.recordUsernameChanged(ctx, change.username, change.newEmail)
	}

	return nil
}

// recordEmailChanged writes auth.email_changed in every organization the user
// belongs to.
func (s *Service) recordEmailChanged(ctx context.Context, change *emailChange, oldEmail string) {
	s.recordInUserOrgs(ctx, change.actorUID, change.user.UID, change.newEmail, models.EventTypeAuthEmailChanged,
		models.JSONMap{
			auditKeyOldEmail:  oldEmail,
			auditKeyNewEmail:  change.newEmail,
			auditKeyChangedBy: change.changedBy,
		})
}

// takenIdentifierError says which value of a refused update another account
// holds: the violation can come from either unique index.
func (s *Service) takenIdentifierError(ctx context.Context, change *emailChange) error {
	if err := s.ensureEmailAvailable(ctx, change.user.UID, change.newEmail); err != nil {
		return err
	}

	if change.username != nil && change.username.newUsername != "" {
		if err := s.ensureUsernameAvailable(ctx, change.user.UID, change.username.newUsername); err != nil {
			return err
		}
	}

	return ErrEmailAlreadyTaken
}

// changeOwnEmail validates and applies a self-service email change requested
// through PATCH /auth/me. It returns (false, nil) when the address is
// unchanged, so the caller applies the name and the username itself.
func (s *Service) changeOwnEmail(
	ctx context.Context, claims *Claims, req UpdateProfileRequest, username *usernameChange,
) (bool, error) {
	newEmail, err := normalizeEmail(*req.Email)
	if err != nil {
		return false, err
	}

	if claims.IsImpersonation() {
		return false, ErrImpersonationForbidden
	}

	// The sign-in email is a sign-in factor: a PAT bound to one org must not
	// change it (spec 2026-10-28-01). The rest of PATCH /auth/me stays open.
	if claims.IsPAT() {
		return false, ErrPATForbidden
	}

	user, err := s.db.GetUser(ctx, claims.UserUID)
	if err != nil || user == nil {
		return false, ErrUserNotFound
	}

	if strings.EqualFold(user.Email, newEmail) {
		return false, nil
	}

	if user.Demo || claims.Demo {
		return false, ErrEmailChangeDemo
	}

	if user.PasswordHash == nil || *user.PasswordHash == "" {
		return false, ErrEmailChangeNoPassword
	}

	if err := s.verifyCurrentPassword(ctx, user, req.CurrentPassword); err != nil {
		return false, err
	}

	if err := s.applyEmailChange(ctx, &emailChange{
		user:           user,
		newEmail:       newEmail,
		changedBy:      emailChangedBySelf,
		actorUID:       user.UID,
		keepRefreshUID: claims.RefreshUID,
		name:           req.Name,
		username:       username,
	}); err != nil {
		return false, err
	}

	if _, err := s.db.DeleteStateEntry(ctx, nil, changePasswordCountKeyPrefix+user.UID); err != nil {
		slog.DebugContext(ctx, "Failed to delete change-password counter", "error", err)
	}

	return true, nil
}

// AdminUpdateUserRequest is the body of PATCH /api/v1/system/users/:uid.
// Every field is optional; only email exists today.
type AdminUpdateUserRequest struct {
	Email *string `json:"email,omitempty"`
}

// AdminUpdateUserResponse is the updated user, as the system directory shows
// it.
type AdminUpdateUserResponse struct {
	UID           string `json:"uid"`
	Email         string `json:"email"`
	Name          string `json:"name"`
	EmailVerified bool   `json:"emailVerified"`
}

// AdminUpdateUser lets a super admin change any user's email (spec
// 2026-09-30-08). No password is asked of the target: the caller's super
// admin authentication is what authorizes it.
func (s *Service) AdminUpdateUser(
	ctx context.Context, claims *Claims, targetUID string, req AdminUpdateUserRequest,
) (*AdminUpdateUserResponse, error) {
	if claims.IsImpersonation() {
		return nil, ErrImpersonationForbidden
	}

	actor, err := s.db.GetUser(ctx, claims.UserUID)
	if err != nil || actor == nil || !actor.SuperAdmin {
		return nil, ErrEmailChangeNotSuperAdmin
	}

	target, err := s.db.GetUser(ctx, targetUID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrUserNotFound
		}

		return nil, err
	}

	if target == nil || target.DeletedAt != nil {
		return nil, ErrUserNotFound
	}

	if req.Email != nil {
		if changeErr := s.adminChangeEmail(ctx, claims, actor, target, *req.Email); changeErr != nil {
			return nil, changeErr
		}
	}

	updated, err := s.db.GetUser(ctx, target.UID)
	if err != nil {
		return nil, err
	}

	return &AdminUpdateUserResponse{
		UID:           updated.UID,
		Email:         updated.Email,
		Name:          updated.Name,
		EmailVerified: updated.EmailVerifiedAt != nil,
	}, nil
}

// adminChangeEmail applies a super admin's change of target's email. An
// unchanged address (in any case) is a no-op.
func (s *Service) adminChangeEmail(
	ctx context.Context, claims *Claims, actor, target *models.User, rawEmail string,
) error {
	newEmail, err := normalizeEmail(rawEmail)
	if err != nil {
		return err
	}

	if strings.EqualFold(target.Email, newEmail) {
		return nil
	}

	keep := ""
	if target.UID == actor.UID {
		// A super admin renaming themselves keeps their own session.
		keep = claims.RefreshUID
	}

	return s.applyEmailChange(ctx, &emailChange{
		user:           target,
		newEmail:       newEmail,
		changedBy:      emailChangedBySuperAdmin,
		actorUID:       actor.UID,
		keepRefreshUID: keep,
	})
}
