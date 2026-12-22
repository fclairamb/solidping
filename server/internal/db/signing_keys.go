package db

import (
	"context"
	"fmt"
	"time"

	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// signing keys (spec 2026-12-20-02). Both engines delegate here: every
// query is plain bun. The secret column is sealed by the sysparamseal
// decorator, never here.

// CreateSigningKey inserts a key. A second active key violates the unique
// index (see IsUniqueViolation): that is how instances started together on an
// empty database converge on one key.
func CreateSigningKey(ctx context.Context, idb bun.IDB, key *models.SigningKey) error {
	if _, err := idb.NewInsert().Model(key).Exec(ctx); err != nil {
		return fmt.Errorf("insert signing key: %w", err)
	}

	return nil
}

// ListSigningKeys returns every key of both rings, by type then oldest first.
func ListSigningKeys(ctx context.Context, idb bun.IDB) ([]*models.SigningKey, error) {
	var keys []*models.SigningKey

	err := idb.NewSelect().Model(&keys).Order("type ASC", "created_at ASC", "kid ASC").Scan(ctx)
	if err != nil {
		return nil, fmt.Errorf("list signing keys: %w", err)
	}

	return keys, nil
}

// RotateSigningKey retires the active key of next's type (when there is
// one) and inserts next as the new active key of that type, in one
// transaction. A concurrent rotation that won the race makes the insert violate
// the unique index.
func RotateSigningKey(
	ctx context.Context, bunDB *bun.DB, next *models.SigningKey, now, verifyUntil time.Time,
) error {
	err := bunDB.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		_, err := tx.NewUpdate().Model((*models.SigningKey)(nil)).
			Set("retired_at = ?", now).
			Set("verify_until = ?", verifyUntil).
			Where("retired_at IS NULL").
			Where("type = ?", next.Type).
			Exec(ctx)
		if err != nil {
			return fmt.Errorf("retire active signing key: %w", err)
		}

		return CreateSigningKey(ctx, tx, next)
	})
	if err != nil {
		return fmt.Errorf("rotate signing key: %w", err)
	}

	return nil
}

// SetSigningKeySecret replaces the stored secret of a key (sealing a
// plaintext row).
func SetSigningKeySecret(ctx context.Context, idb bun.IDB, kid, secret string) error {
	_, err := idb.NewUpdate().Model((*models.SigningKey)(nil)).
		Set("secret = ?", secret).
		Where("kid = ?", kid).
		Exec(ctx)
	if err != nil {
		return fmt.Errorf("update signing key secret: %w", err)
	}

	return nil
}

// DeleteSigningKey removes a key and reports whether it existed.
func DeleteSigningKey(ctx context.Context, idb bun.IDB, kid string) (bool, error) {
	res, err := idb.NewDelete().Model((*models.SigningKey)(nil)).Where("kid = ?", kid).Exec(ctx)
	if err != nil {
		return false, fmt.Errorf("delete signing key: %w", err)
	}

	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("delete signing key: %w", err)
	}

	return n > 0, nil
}

// DeleteExpiredSigningKeys removes the retired keys past verify_until.
func DeleteExpiredSigningKeys(ctx context.Context, idb bun.IDB, now time.Time) (int, error) {
	res, err := idb.NewDelete().Model((*models.SigningKey)(nil)).
		Where("retired_at IS NOT NULL").
		Where("verify_until < ?", now).
		Exec(ctx)
	if err != nil {
		return 0, fmt.Errorf("delete expired signing keys: %w", err)
	}

	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("delete expired signing keys: %w", err)
	}

	return int(n), nil
}
