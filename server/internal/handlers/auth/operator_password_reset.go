package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/utils/passwords"
)

// ErrNoSuperAdmin is returned by OperatorResetPassword when no account is
// named and the instance has no super admin.
var ErrNoSuperAdmin = errors.New("no super admin account on this instance")

// SeveralSuperAdminsError is returned by OperatorResetPassword when no account
// is named and the instance has several super admins: guessing would reset
// somebody else's password.
type SeveralSuperAdminsError struct {
	// Emails are the addresses of the super admins, sorted.
	Emails []string
}

// Error implements error.
func (e *SeveralSuperAdminsError) Error() string {
	return "several super admin accounts: " + strings.Join(e.Emails, ", ")
}

// OperatorPasswordReset is the outcome of OperatorResetPassword.
type OperatorPasswordReset struct {
	// User is the account as it was before the reset.
	User *models.User
	// Password is the generated password: only its hash is stored.
	Password string
}

// HadPassword reports whether the account had a password before the reset. An
// account that only signed in through SSO or LDAP had none.
func (r *OperatorPasswordReset) HadPassword() bool {
	return userHasPassword(r.User)
}

// OperatorResetPassword gives an account a generated password that has to be
// changed at the next sign-in. It is the `solidping admin reset-password`
// command: no HTTP route may call it, access to the server is what authorizes
// the caller.
//
// identifier is an email address or a username. Empty means the super admin of
// the instance, when there is exactly one.
func (s *Service) OperatorResetPassword(ctx context.Context, identifier string) (*OperatorPasswordReset, error) {
	user, err := s.operatorResetTarget(ctx, strings.TrimSpace(identifier))
	if err != nil {
		return nil, err
	}

	if user.Demo {
		return nil, ErrDemoAccountNotResettable
	}

	if err = refuseAgentAccount(user); err != nil {
		return nil, err
	}

	password, err := passwords.Generate(passwords.GeneratedLength)
	if err != nil {
		return nil, fmt.Errorf("failed to generate password: %w", err)
	}

	// bcrypt like the first-boot password: it only lives until the forced
	// change, and argon2id's 64 MiB could push a small container over its
	// memory limit next to the running server.
	hash, err := passwords.HashBcrypt(password)
	if err != nil {
		return nil, fmt.Errorf("failed to hash password: %w", err)
	}

	mustChange := true

	if err = s.db.UpdateUser(ctx, user.UID, &models.UserUpdate{
		PasswordHash:       &hash,
		MustChangePassword: &mustChange,
	}); err != nil {
		return nil, fmt.Errorf("failed to update password: %w", err)
	}

	// Same policy as ResetPassword: reset links and sessions die, PATs survive.
	s.purgePasswordResets(ctx, user.UID)
	s.revokeRefreshTokensForUser(ctx, user.UID)

	slog.WarnContext(ctx, "Password reset from the command line", "userUid", user.UID, "email", user.Email)

	s.recordInUserOrgs(ctx, "", user.UID, user.Email, models.EventTypeAuthPasswordReset,
		models.JSONMap{"email": user.Email, "trigger": "cli"})

	return &OperatorPasswordReset{User: user, Password: password}, nil
}

// operatorResetTarget resolves the account OperatorResetPassword acts on.
func (s *Service) operatorResetTarget(ctx context.Context, identifier string) (*models.User, error) {
	if identifier == "" {
		return s.onlySuperAdmin(ctx)
	}

	lookup := s.db.GetUserByUsername
	if strings.Contains(identifier, "@") {
		lookup = s.db.GetUserByEmail
	}

	user, err := lookup(ctx, identifier)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && user == nil) {
		return nil, ErrUserNotFound
	}

	if err != nil {
		return nil, fmt.Errorf("failed to look up the account: %w", err)
	}

	return user, nil
}

// onlySuperAdmin returns the super admin of the instance when there is one.
func (s *Service) onlySuperAdmin(ctx context.Context) (*models.User, error) {
	users, _, err := s.db.SearchUsers(ctx, models.UserSearchFilter{})
	if err != nil {
		return nil, fmt.Errorf("failed to list the accounts: %w", err)
	}

	users = slices.DeleteFunc(users, func(user *models.User) bool { return !user.SuperAdmin })

	switch len(users) {
	case 0:
		return nil, ErrNoSuperAdmin
	case 1:
		return users[0], nil
	}

	emails := make([]string, 0, len(users))
	for _, user := range users {
		emails = append(emails, user.Email)
	}

	slices.Sort(emails)

	return nil, &SeveralSuperAdminsError{Emails: emails}
}
