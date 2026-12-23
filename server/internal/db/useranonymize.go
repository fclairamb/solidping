package db

import (
	"context"
	"fmt"
	"time"

	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// AnonymizedUserEmail is the address a deleted account keeps: unique per user,
// on a reserved TLD (RFC 2606), so it can never receive mail nor match a login.
func AnonymizedUserEmail(userUID string) string {
	return "deleted-" + userUID + "@deleted.invalid"
}

// AnonymizeUser erases the personal data of an account that asked to be
// deleted (GDPR art. 17). Both engines delegate here: every query is plain bun.
//
// In one transaction it hard-deletes the user's notification contacts (phone
// numbers, addresses, chat ids; their routes cascade), identity-provider links,
// passkeys and tokens, soft-deletes the memberships, and rewrites the user row:
// email replaced by {@link AnonymizedUserEmail}, username, name, avatar, password
// hash, 2FA material, preferences and signup attribution cleared, deleted_at set.
//
// The row itself stays so that incidents, comments and audit events that name
// the user keep a valid foreign key: they now point at an anonymous account.
func AnonymizeUser(ctx context.Context, idb bun.IDB, userUID string, now time.Time) error {
	return idb.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if _, err := tx.NewDelete().
			Model((*models.UserContact)(nil)).
			Where("user_uid = ?", userUID).
			ForceDelete().
			Exec(ctx); err != nil {
			return fmt.Errorf("delete user contacts: %w", err)
		}

		if _, err := tx.NewDelete().
			Model((*models.UserNotificationRoute)(nil)).
			Where("user_uid = ?", userUID).
			Exec(ctx); err != nil {
			return fmt.Errorf("delete notification routes: %w", err)
		}

		for _, model := range []any{
			(*models.UserProvider)(nil),
			(*models.UserPasskey)(nil),
			(*models.UserToken)(nil),
		} {
			if _, err := tx.NewDelete().
				Model(model).
				Where("user_uid = ?", userUID).
				Exec(ctx); err != nil {
				return fmt.Errorf("delete %T: %w", model, err)
			}
		}

		if _, err := tx.NewUpdate().
			Model((*models.OrganizationMember)(nil)).
			Where("user_uid = ?", userUID).
			Where("deleted_at IS NULL").
			Set("deleted_at = ?", now).
			Exec(ctx); err != nil {
			return fmt.Errorf("delete memberships: %w", err)
		}

		if _, err := tx.NewUpdate().
			Model((*models.User)(nil)).
			Where("uid = ?", userUID).
			Set("email = ?", AnonymizedUserEmail(userUID)).
			Set("username = NULL").
			Set("name = ''").
			Set("avatar_url = ''").
			Set("password_hash = NULL").
			Set("email_verified_at = NULL").
			Set("totp_secret = NULL").
			Set("totp_enabled = ?", false).
			Set("totp_recovery_codes = NULL").
			Set("preferences = NULL").
			Set("signup_attribution = NULL").
			Set("updated_at = ?", now).
			Set("deleted_at = ?", now).
			Exec(ctx); err != nil {
			return fmt.Errorf("anonymize user: %w", err)
		}

		return nil
	})
}
