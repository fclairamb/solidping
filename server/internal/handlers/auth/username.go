package auth

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/fclairamb/solidping/server/internal/audit"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/utils/passwords"
)

// Optional sign-in username (issue #1751): accepted next to the email at
// password sign-in, set by its owner through PATCH /auth/me.

// Username refusals.
var (
	// ErrInvalidUsername: the name is outside the grammar. Mapped to 400.
	ErrInvalidUsername = errors.New("a username has 3 to 32 characters: letters, digits, dots, hyphens and " +
		"underscores, starting and ending with a letter or a digit")
	// ErrUsernameReserved: the name is on the reserved list and the account is
	// not a super admin. Mapped to 400.
	ErrUsernameReserved = errors.New("this username is reserved")
	// ErrUsernameAlreadyTaken: another live account signs in with that value.
	// Mapped to 409.
	ErrUsernameAlreadyTaken = errors.New("this username is already taken")
	// ErrUsernameChangeDemo: the shared demo principal gets no username.
	ErrUsernameChangeDemo = errors.New("the shared demo account's username cannot be changed")
)

const (
	auditKeyOldUsername = "old_username"
	auditKeyNewUsername = "new_username"

	// The 409 tells a signed-in user that a name exists, so attempts are
	// capped per account. A success does not reset the count: alternating with
	// a free name would otherwise probe without limit.
	usernameChangeCountKeyPrefix = "username_change_count:"
	usernameChangeMaxPerUser     = 10
	usernameChangeWindow         = time.Hour
)

// usernamePattern accepts upper case, lowered afterwards: lowering first would
// let a non-ASCII letter through (the Kelvin sign lowers to "k").
var usernamePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{1,30}[a-zA-Z0-9]$`)

// reservedUsernames could pass for the operator of the instance. A super admin
// may take one: they are the operator.
//
//nolint:gochecknoglobals // Effectively a constant table; Go has no const slices.
var reservedUsernames = []string{
	"admin", "administrator", "root", "system", "support", "security", "solidping",
}

// normalizeUsername trims, lowercases and validates a username.
func normalizeUsername(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if !usernamePattern.MatchString(trimmed) {
		return "", ErrInvalidUsername
	}

	return strings.ToLower(trimmed), nil
}

// usernameForUser normalizes a username its owner asked for and applies the
// reserved list.
func usernameForUser(user *models.User, raw string) (string, error) {
	username, err := normalizeUsername(raw)
	if err != nil {
		return "", err
	}

	if !user.SuperAdmin && slices.Contains(reservedUsernames, username) {
		return "", ErrUsernameReserved
	}

	return username, nil
}

// resolveLoginIdentifier finds the account a typed sign-in identifier names,
// and whether it was matched by username. The email always wins, so accounts
// and clients that predate usernames resolve as before. No match is a nil
// user, never an error: the directory may still know the identifier.
func (s *Service) resolveLoginIdentifier(ctx context.Context, identifier string) (*models.User, bool, error) {
	user, err := s.db.GetUserByEmail(ctx, identifier)
	if err == nil {
		return user, false, nil
	}

	if !errors.Is(err, sql.ErrNoRows) {
		return nil, false, err
	}

	// A value outside the grammar ("@" included) names nobody.
	username, invalid := normalizeUsername(identifier)
	if invalid != nil {
		return nil, false, nil //nolint:nilerr // a non-match, not a validation error
	}

	user, err = s.db.GetUserByUsername(ctx, username)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}

	if err != nil {
		return nil, false, err
	}

	return user, true, nil
}

// spendPasswordHash does the hashing work of a password check whose result
// nobody needs, so a refused sign-in takes as long whether the identifier
// names an account or not.
func (s *Service) spendPasswordHash(ctx context.Context, password string) {
	hash := s.hashPassword
	if hash == nil {
		hash = passwords.Hash
	}

	if _, err := hash(password); err != nil {
		slog.WarnContext(ctx, "Failed to hash the password of an unmatched sign-in", "error", err)
	}
}

// usernameChange is one validated change about to be applied. An empty value
// means no username.
type usernameChange struct {
	user        *models.User
	oldUsername string
	newUsername string
}

// setOn adds the change to an update. A nil change leaves it alone.
func (c *usernameChange) setOn(update *models.UserUpdate) {
	if c == nil {
		return
	}

	if c.newUsername == "" {
		update.ClearUsername = true

		return
	}

	update.Username = &c.newUsername
}

// prepareUsernameChange validates and authorizes the username of a PATCH
// /auth/me without writing it. It returns nil when there is nothing to change.
func (s *Service) prepareUsernameChange(
	ctx context.Context, claims *Claims, raw *string,
) (*usernameChange, error) {
	if raw == nil {
		return nil, nil //nolint:nilnil // nil means "nothing to change"
	}

	user, err := s.db.GetUser(ctx, claims.UserUID)
	if err != nil || user == nil {
		return nil, ErrUserNotFound
	}

	username := ""

	if strings.TrimSpace(*raw) != "" {
		if username, err = usernameForUser(user, *raw); err != nil {
			return nil, err
		}
	}

	change := &usernameChange{user: user, oldUsername: user.UsernameOrEmpty(), newUsername: username}
	if change.oldUsername == change.newUsername {
		return nil, nil //nolint:nilnil // nil means "nothing to change"
	}

	// A username is a sign-in identifier, so it is refused to the same
	// credentials as an email change (see changeOwnEmail). An OAuth access
	// token never gets here: RequireAuth keeps it off this route.
	switch {
	case claims.IsPAT():
		return nil, ErrPATForbidden
	case claims.IsImpersonation():
		return nil, ErrImpersonationForbidden
	case user.Demo || claims.Demo:
		return nil, ErrUsernameChangeDemo
	}

	// Clearing reveals nothing, so it spends no attempt.
	if username == "" {
		return change, nil
	}

	limited, err := s.bumpCounter(ctx,
		usernameChangeCountKeyPrefix+user.UID, usernameChangeMaxPerUser, usernameChangeWindow)
	if err != nil {
		return nil, err
	}

	if limited {
		return nil, ErrRateLimited
	}

	if err := s.ensureUsernameAvailable(ctx, user.UID, username); err != nil {
		return nil, err
	}

	return change, nil
}

// ensureUsernameAvailable returns ErrUsernameAlreadyTaken when another live
// account signs in with that value: as its username, or as its email, since an
// email the LDAP directory provided may have no "@".
func (s *Service) ensureUsernameAvailable(ctx context.Context, userUID, username string) error {
	for _, lookup := range []func(context.Context, string) (*models.User, error){
		s.db.GetUserByUsername, s.db.GetUserByEmail,
	} {
		existing, err := lookup(ctx, username)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}

		if existing != nil && existing.UID != userUID {
			return ErrUsernameAlreadyTaken
		}
	}

	return nil
}

// updateProfileFields writes the name, preferences and username of a PATCH
// /auth/me in one update.
func (s *Service) updateProfileFields(
	ctx context.Context, userUID string, update *models.UserUpdate, username *usernameChange,
) error {
	username.setOn(update)

	if err := s.db.UpdateUser(ctx, userUID, update); err != nil {
		// Two requests for one name both pass the check above: the unique
		// index is the real guard.
		if username != nil && db.IsUniqueViolation(err) {
			return ErrUsernameAlreadyTaken
		}

		return err
	}

	if username != nil {
		s.recordUsernameChanged(ctx, username, username.user.Email)
	}

	return nil
}

// recordUsernameChanged writes auth.username_changed in every organization of
// the user. email is the address of the account after the request.
func (s *Service) recordUsernameChanged(ctx context.Context, change *usernameChange, email string) {
	s.recordInUserOrgs(ctx, change.user.UID, change.user.UID, email, models.EventTypeAuthUsernameChanged,
		models.JSONMap{
			auditKeyOldUsername: change.oldUsername,
			auditKeyNewUsername: change.newUsername,
		})
}

// recordInUserOrgs writes one audit event about the user in every organization
// they belong to, so each org's admins see that a member's sign-in changed.
func (s *Service) recordInUserOrgs(
	ctx context.Context, actorUID, userUID, userLabel string, eventType models.EventType, payload models.JSONMap,
) {
	members, err := s.db.ListMembersByUser(ctx, userUID)
	if err != nil {
		slog.ErrorContext(ctx, "Failed to list memberships for the audit", "eventType", eventType, "error", err)

		return
	}

	actorCtx := auditActorCtx(ctx, actorUID, Context{})

	for _, member := range members {
		audit.Record(actorCtx, s.db, member.OrganizationUID, eventType,
			audit.Target{Type: auditTargetUser, UID: userUID, Name: userLabel}, maps.Clone(payload))
	}
}

// handleUsernameError writes the response of a refused username change.
func (h *Handler) handleUsernameError(writer http.ResponseWriter, req *http.Request, err error) (bool, error) {
	switch {
	case errors.Is(err, ErrInvalidUsername):
		return true, h.WriteErrorErr(writer, req, http.StatusBadRequest, base.ErrorCodeValidationError,
			"A username has 3 to 32 characters: letters, digits, dots, hyphens and underscores, "+
				"starting and ending with a letter or a digit", err)
	case errors.Is(err, ErrUsernameReserved):
		return true, h.WriteErrorErr(writer, req, http.StatusBadRequest, base.ErrorCodeValidationError,
			"This username is reserved", err)
	case errors.Is(err, ErrUsernameAlreadyTaken):
		return true, h.WriteErrorErr(writer, req, http.StatusConflict, base.ErrorCodeConflict,
			"This username is already taken", err)
	case errors.Is(err, ErrUsernameChangeDemo):
		return true, h.WriteErrorErr(writer, req, http.StatusForbidden, base.ErrorCodeDemoReadOnly, err.Error(), err)
	default:
		return false, nil
	}
}
