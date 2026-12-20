package db

import (
	"context"
	"fmt"
	"time"

	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// JWT signing keys (spec 2026-12-20-02). Both engines delegate here: every
// query is plain bun. The secret column is sealed by the sysparamseal
// decorator, never here.

// CreateJWTSigningKey inserts a key. A second active key violates the unique
// index (see IsUniqueViolation): that is how instances started together on an
// empty database converge on one key.
func CreateJWTSigningKey(ctx context.Context, idb bun.IDB, key *models.JWTSigningKey) error {
	if _, err := idb.NewInsert().Model(key).Exec(ctx); err != nil {
		return fmt.Errorf("insert jwt signing key: %w", err)
	}

	return nil
}

// ListJWTSigningKeys returns every key of both rings, by type then oldest first.
func ListJWTSigningKeys(ctx context.Context, idb bun.IDB) ([]*models.JWTSigningKey, error) {
	var keys []*models.JWTSigningKey

	err := idb.NewSelect().Model(&keys).Order("type ASC", "created_at ASC", "kid ASC").Scan(ctx)
	if err != nil {
		return nil, fmt.Errorf("list jwt signing keys: %w", err)
	}

	return keys, nil
}

// RotateJWTSigningKey retires the active key of next's type (when there is
// one) and inserts next as the new active key of that type, in one
// transaction. A concurrent rotation that won the race makes the insert violate
// the unique index.
func RotateJWTSigningKey(
	ctx context.Context, bunDB *bun.DB, next *models.JWTSigningKey, now, verifyUntil time.Time,
) error {
	err := bunDB.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		_, err := tx.NewUpdate().Model((*models.JWTSigningKey)(nil)).
			Set("retired_at = ?", now).
			Set("verify_until = ?", verifyUntil).
			Where("retired_at IS NULL").
			Where("type = ?", next.Type).
			Exec(ctx)
		if err != nil {
			return fmt.Errorf("retire active jwt signing key: %w", err)
		}

		return CreateJWTSigningKey(ctx, tx, next)
	})
	if err != nil {
		return fmt.Errorf("rotate jwt signing key: %w", err)
	}

	return nil
}

// SetJWTSigningKeySecret replaces the stored secret of a key (sealing a
// plaintext row).
func SetJWTSigningKeySecret(ctx context.Context, idb bun.IDB, kid, secret string) error {
	_, err := idb.NewUpdate().Model((*models.JWTSigningKey)(nil)).
		Set("secret = ?", secret).
		Where("kid = ?", kid).
		Exec(ctx)
	if err != nil {
		return fmt.Errorf("update jwt signing key secret: %w", err)
	}

	return nil
}

// DeleteJWTSigningKey removes a key and reports whether it existed.
func DeleteJWTSigningKey(ctx context.Context, idb bun.IDB, kid string) (bool, error) {
	res, err := idb.NewDelete().Model((*models.JWTSigningKey)(nil)).Where("kid = ?", kid).Exec(ctx)
	if err != nil {
		return false, fmt.Errorf("delete jwt signing key: %w", err)
	}

	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("delete jwt signing key: %w", err)
	}

	return n > 0, nil
}

// DeleteExpiredJWTSigningKeys removes the retired keys past verify_until.
func DeleteExpiredJWTSigningKeys(ctx context.Context, idb bun.IDB, now time.Time) (int, error) {
	res, err := idb.NewDelete().Model((*models.JWTSigningKey)(nil)).
		Where("retired_at IS NOT NULL").
		Where("verify_until < ?", now).
		Exec(ctx)
	if err != nil {
		return 0, fmt.Errorf("delete expired jwt signing keys: %w", err)
	}

	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("delete expired jwt signing keys: %w", err)
	}

	return int(n), nil
}
