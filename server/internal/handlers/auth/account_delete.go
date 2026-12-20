package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// Account-deletion errors.
var (
	// ErrAccountEmailConfirmationMismatch is returned when the email typed to
	// confirm an account deletion is not the account's.
	ErrAccountEmailConfirmationMismatch = errors.New("account email confirmation does not match")
	// ErrSoleOwner is returned when the account is the only owner of an
	// organization: deleting it would leave the organization without an owner.
	ErrSoleOwner = errors.New("account is the sole owner of an organization")
)

// DeleteAccountRequest is the body of DELETE /api/v1/auth/me. The caller
// re-types the account's email, like the org slug for an org deletion.
type DeleteAccountRequest struct {
	Email string `json:"email"`
}

// SoleOwnerError names the organizations that block an account deletion.
type SoleOwnerError struct {
	OrgSlugs []string
}

func (e *SoleOwnerError) Error() string {
	return fmt.Sprintf("%s: %s", ErrSoleOwner, strings.Join(e.OrgSlugs, ", "))
}

func (e *SoleOwnerError) Unwrap() error { return ErrSoleOwner }

// DeleteAccount deletes the caller's own account (GDPR art. 17, self-service).
//
// It refuses while the account is the only owner of an organization (the
// owner deletes the organization or makes someone else owner first). Then
// db.AnonymizeUser erases the personal data in one transaction: contacts,
// identity links, passkeys, tokens (every session ends), memberships, and the
// identifying columns of the user row. The row stays, anonymous, so incidents
// and audit events that reference it remain valid.
func (s *Service) DeleteAccount(ctx context.Context, userUID string, req DeleteAccountRequest) error {
	user, err := s.db.GetUser(ctx, userUID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrUserNotFound
		}

		return err
	}

	if !strings.EqualFold(strings.TrimSpace(req.Email), user.Email) {
		return ErrAccountEmailConfirmationMismatch
	}

	blocking, err := s.soleOwnedOrganizations(ctx, userUID)
	if err != nil {
		return err
	}

	if len(blocking) > 0 {
		return &SoleOwnerError{OrgSlugs: blocking}
	}

	if err := s.db.AnonymizeUser(ctx, userUID, time.Now()); err != nil {
		return fmt.Errorf("failed to delete account: %w", err)
	}

	slog.InfoContext(ctx, "user account deleted", "userUID", userUID)

	return nil
}

// soleOwnedOrganizations lists the slugs of the organizations where the user
// is an owner and no other owner remains.
func (s *Service) soleOwnedOrganizations(ctx context.Context, userUID string) ([]string, error) {
	members, err := s.db.ListMembersByUser(ctx, userUID)
	if err != nil {
		return nil, fmt.Errorf("failed to list memberships: %w", err)
	}

	var slugs []string

	for _, member := range members {
		if member.Role != models.MemberRoleOwner {
			continue
		}

		orgMembers, listErr := s.db.ListMembersByOrg(ctx, member.OrganizationUID)
		if listErr != nil {
			return nil, fmt.Errorf("failed to list organization members: %w", listErr)
		}

		otherOwner := false

		for _, other := range orgMembers {
			if other.UserUID != userUID && other.Role == models.MemberRoleOwner {
				otherOwner = true

				break
			}
		}

		if otherOwner {
			continue
		}

		slug := member.OrganizationUID
		if member.Organization != nil {
			slug = member.Organization.Slug
		}

		slugs = append(slugs, slug)
	}

	return slugs, nil
}
