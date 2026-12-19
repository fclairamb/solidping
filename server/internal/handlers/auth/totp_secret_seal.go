package auth

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"strings"

	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/utils/passwords"
)

// ErrTOTPSecretUnreadable reports a stored 2FA secret that is a sealed
// envelope but cannot be opened: no master key, a different master key, or a
// corrupt envelope. Unlike a wrong TOTP code (a user error), this is a
// server-side fault and the handlers answer 500 for it.
var ErrTOTPSecretUnreadable = errors.New("stored 2FA secret cannot be decrypted")

// totpSecretValueKey is the key under which the plaintext TOTP seed sits in
// the sealed envelope, mirroring the other system-sealed values.
const totpSecretValueKey = "value"

// SetSystemSealer wires the system-DEK sealer used to encrypt the TOTP seeds
// at rest. Wired late, like SetJobSecrets. A nil or disabled sealer means no
// master key is configured: secrets are stored as the legacy base32 plaintext.
func (s *Service) SetSystemSealer(sealer credentials.SystemScopeSealer) {
	s.systemSealer = sealer
}

// isTOTPSecretSealed reports whether the stored TOTP secret is a sealed
// envelope. A sealed envelope is a JSON object, so it always starts with '{';
// the legacy value is a base32 seed, which never does. TrimSpace first so a
// stray surrounding whitespace cannot fool the check.
func isTOTPSecretSealed(stored string) bool {
	return strings.HasPrefix(strings.TrimSpace(stored), "{")
}

// sealTOTPSecret seals a plaintext TOTP seed for storage. With no sealer, or
// with encryption disabled (no master key), it returns the plaintext
// unchanged — the same documented fallback every other sealed value uses.
func (s *Service) sealTOTPSecret(ctx context.Context, plaintext string) (string, error) {
	if s.systemSealer == nil || !s.systemSealer.Enabled() {
		return plaintext, nil
	}

	sealed, err := s.systemSealer.Seal(ctx, map[string]any{totpSecretValueKey: plaintext})
	if err != nil {
		return "", fmt.Errorf("seal TOTP secret: %w", err)
	}

	return sealed, nil
}

// openTOTPSecret turns the stored TOTP secret back into the plaintext seed.
// An empty value is empty. A legacy plaintext seed passes through as-is, so
// rows written before encryption at rest keep working. A sealed envelope
// requires a configured, enabled sealer and a non-empty "value" string
// inside; anything else fails with an error wrapping
// ErrTOTPSecretUnreadable — a sealed value is never silently treated as
// plaintext or as empty.
func (s *Service) openTOTPSecret(ctx context.Context, stored string) (string, error) {
	if stored == "" {
		return "", nil
	}

	if !isTOTPSecretSealed(stored) {
		return stored, nil
	}

	if s.systemSealer == nil || !s.systemSealer.Enabled() {
		return "", fmt.Errorf("%w: sealed TOTP secret but no master key configured", ErrTOTPSecretUnreadable)
	}

	values, err := s.systemSealer.Open(ctx, stored)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrTOTPSecretUnreadable, err)
	}

	plaintext, ok := values[totpSecretValueKey].(string)
	if !ok || plaintext == "" {
		return "", fmt.Errorf("%w: sealed TOTP envelope has no %q string value", ErrTOTPSecretUnreadable, totpSecretValueKey)
	}

	return plaintext, nil
}

// verifyRecoveryCode checks candidate against one stored recovery-code entry.
// Fresh entries are password-hash digests (Argon2id by default); rows written before hashing store the
// plaintext code, which is still verified in constant time. The caller keeps
// looping over every entry regardless of the result, so the cost of a
// verification does not leak which entry matched.
func verifyRecoveryCode(candidate, stored string) bool {
	if passwords.IsHash(stored) {
		return passwords.Verify(candidate, stored)
	}

	return subtle.ConstantTimeCompare([]byte(candidate), []byte(stored)) == 1
}

// TwoFAMigrationStats counts what Migrate2FAMaterial did, for the startup log.
type TwoFAMigrationStats struct {
	UsersScanned        int // users examined
	SecretsSealed       int // TOTP seeds moved from plaintext to a sealed envelope
	RecoverySetsHashed  int // users whose recovery-code list still held plaintext codes
	RecoveryCodesHashed int // individual recovery codes hashed
}

// Migrated reports whether anything was changed, so the caller can skip the log.
func (st TwoFAMigrationStats) Migrated() bool {
	return st.SecretsSealed > 0 || st.RecoverySetsHashed > 0
}

// Migrate2FAMaterial migrates 2FA material stored by older versions:
// plaintext TOTP seeds are sealed with the system DEK (when a master key is
// configured) and plaintext recovery codes are hashed with the configured password hash (Argon2id by default). Called
// at startup with the other encryption auto-migrations; idempotent — already
// sealed seeds and already hashed codes are left alone, so a second run does
// nothing. A sealed value that cannot be opened (wrong or lost master key,
// corrupt envelope) stops the migration with an error wrapping
// ErrTOTPSecretUnreadable, leaving the row untouched for the next boot with
// the right key.
//
// With no master key the recovery codes are still hashed (hashing needs no
// key); the seeds stay plaintext until one is configured, matching the
// documented no-master-key fallback.
func (s *Service) Migrate2FAMaterial(ctx context.Context) (TwoFAMigrationStats, error) {
	var stats TwoFAMigrationStats

	users, err := s.db.ListUsers(ctx)
	if err != nil {
		return stats, fmt.Errorf("migrate 2FA material: list users: %w", err)
	}

	for _, user := range users {
		stats.UsersScanned++

		update := &models.UserUpdate{}

		sealed, sealedChanged, err := s.migrateUserTOTPSecret(ctx, user)
		if err != nil {
			return stats, err
		}

		if sealedChanged {
			update.TOTPSecret = &sealed
			stats.SecretsSealed++
		}

		hashed, hashedChanged, err := migrateUserRecoveryCodes(user)
		if err != nil {
			return stats, err
		}

		if hashedChanged {
			update.TOTPRecoveryCodes = &hashed
			stats.RecoverySetsHashed++
			stats.RecoveryCodesHashed += len(hashed)
		}

		if update.TOTPSecret == nil && update.TOTPRecoveryCodes == nil {
			continue
		}

		if updateErr := s.db.UpdateUser(ctx, user.UID, update); updateErr != nil {
			return stats, fmt.Errorf("migrate 2FA material: update %s: %w", user.Email, updateErr)
		}
	}

	return stats, nil
}

// migrateUserTOTPSecret seals the seed of a user still storing it in
// plaintext; nil means nothing to change. An already sealed value is only
// verified: it must open with the configured key, or the migration stops
// loudly, so a wrong or lost key never leaves a user unable to sign in at
// the next verification.
func (s *Service) migrateUserTOTPSecret(ctx context.Context, user *models.User) (string, bool, error) {
	if s.systemSealer == nil || !s.systemSealer.Enabled() {
		return "", false, nil
	}

	if user.TOTPSecret == nil || *user.TOTPSecret == "" {
		return "", false, nil
	}

	if isTOTPSecretSealed(*user.TOTPSecret) {
		if _, openErr := s.openTOTPSecret(ctx, *user.TOTPSecret); openErr != nil {
			return "", false, fmt.Errorf("migrate 2FA material: verify TOTP secret of %s: %w", user.Email, openErr)
		}

		return "", false, nil
	}

	sealed, sealErr := s.sealTOTPSecret(ctx, *user.TOTPSecret)
	if sealErr != nil {
		return "", false, fmt.Errorf("migrate 2FA material: seal TOTP secret of %s: %w", user.Email, sealErr)
	}

	return sealed, true, nil
}

// migrateUserRecoveryCodes hashes the legacy plaintext entries of a user's
// recovery-code list, keeping the already-hashed ones; nil means the list was
// already all hashes. Verify-by-hash and plaintext fallback coexist, so
// mixed lists migrate one code at a time without breaking the old ones.
func migrateUserRecoveryCodes(user *models.User) ([]string, bool, error) {
	if len(user.TOTPRecoveryCodes) == 0 {
		return nil, false, nil
	}

	hashed := make([]string, 0, len(user.TOTPRecoveryCodes))
	setChanged := false

	for _, stored := range user.TOTPRecoveryCodes {
		if passwords.IsHash(stored) {
			hashed = append(hashed, stored)

			continue
		}

		hash, err := passwords.Hash(stored)
		if err != nil {
			return nil, false, fmt.Errorf("migrate 2FA material: hash recovery code of %s: %w", user.Email, err)
		}

		hashed = append(hashed, hash)
		setChanged = true
	}

	if !setChanged {
		return nil, false, nil
	}

	return hashed, true, nil
}
