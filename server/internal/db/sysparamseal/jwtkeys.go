package sysparamseal

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// jwtKeyValueField is the JSON field holding the secret inside the sealed envelope.
const jwtKeyValueField = "value"

// The JWT signing key ring (spec 2026-12-20-02) is sealed with the system DEK
// like the secret system parameters: the master key rotation re-wraps that one
// DEK, so it covers every key of the ring. A row holds the sealed marker object
// as JSON (`{"$sp_sealed": "<envelope>"}`), or the plain secret when no master
// key is configured.

// CreateJWTSigningKey inserts a key, its secret sealed when a master key is set.
func (s *Service) CreateJWTSigningKey(ctx context.Context, key *models.JWTSigningKey) error {
	stored, err := s.sealJWTSecret(ctx, key)
	if err != nil {
		return err
	}

	return s.Service.CreateJWTSigningKey(ctx, stored)
}

// RotateJWTSigningKey retires the active key and inserts next, sealed.
func (s *Service) RotateJWTSigningKey(
	ctx context.Context, next *models.JWTSigningKey, now, verifyUntil time.Time,
) error {
	stored, err := s.sealJWTSecret(ctx, next)
	if err != nil {
		return err
	}

	return s.Service.RotateJWTSigningKey(ctx, stored, now, verifyUntil)
}

// ListJWTSigningKeys returns the ring with every secret opened. A sealed secret
// this process cannot open is ErrSealedUnavailable: the ring must never treat it
// as missing and generate a new key over it.
func (s *Service) ListJWTSigningKeys(ctx context.Context) ([]*models.JWTSigningKey, error) {
	keys, err := s.Service.ListJWTSigningKeys(ctx)
	if err != nil {
		return nil, err
	}

	for _, key := range keys {
		opened, openErr := s.openJWTSecret(ctx, key)
		if openErr != nil {
			return nil, openErr
		}

		key.Secret = opened
	}

	return keys, nil
}

// SealPlaintextJWTSigningKeys seals the keys still stored in plaintext. The
// secret does not change. A no-op without a master key. Returns how many rows
// it sealed.
func (s *Service) SealPlaintextJWTSigningKeys(ctx context.Context) (int, error) {
	if !s.Enabled() {
		return 0, nil
	}

	keys, err := s.Service.ListJWTSigningKeys(ctx)
	if err != nil {
		return 0, err
	}

	sealed := 0

	for _, key := range keys {
		if _, isSealed := SealedAppSettingEnvelope(key.Secret); isSealed {
			continue
		}

		stored, sealErr := s.sealJWTSecret(ctx, key)
		if sealErr != nil {
			return sealed, sealErr
		}

		if setErr := s.SetJWTSigningKeySecret(ctx, key.KID, stored.Secret); setErr != nil {
			return sealed, setErr
		}

		sealed++
	}

	return sealed, nil
}

// PlaintextJWTSigningKeyCount counts the keys stored in plaintext, for the
// startup warning.
func (s *Service) PlaintextJWTSigningKeyCount(ctx context.Context) (int, error) {
	keys, err := s.Service.ListJWTSigningKeys(ctx)
	if err != nil {
		return 0, err
	}

	count := 0

	for _, key := range keys {
		if _, isSealed := SealedAppSettingEnvelope(key.Secret); !isSealed {
			count++
		}
	}

	return count, nil
}

// sealJWTSecret returns a copy of key whose secret is what to store.
func (s *Service) sealJWTSecret(ctx context.Context, key *models.JWTSigningKey) (*models.JWTSigningKey, error) {
	stored := *key

	if !s.Enabled() {
		return &stored, nil
	}

	envelope, err := s.sealer.Seal(ctx, map[string]any{jwtKeyValueField: key.Secret})
	if err != nil {
		return nil, fmt.Errorf("seal jwt signing key %q: %w", key.KID, err)
	}

	encoded, err := json.Marshal(map[string]string{SealedMarkerKey: envelope})
	if err != nil {
		return nil, fmt.Errorf("encode sealed jwt signing key %q: %w", key.KID, err)
	}

	stored.Secret = string(encoded)

	return &stored, nil
}

// openJWTSecret returns the plaintext secret of a stored key.
func (s *Service) openJWTSecret(ctx context.Context, key *models.JWTSigningKey) (string, error) {
	envelope, isSealed := SealedAppSettingEnvelope(key.Secret)
	if !isSealed {
		return key.Secret, nil
	}

	if !s.Enabled() {
		return "", fmt.Errorf("%w: jwt signing key %q: %s", ErrSealedUnavailable, key.KID, hintNoKey)
	}

	plain, err := s.sealer.Open(ctx, envelope)
	if err != nil {
		slog.ErrorContext(ctx, "cannot open encrypted jwt signing key", "kid", key.KID, "error", err)

		return "", fmt.Errorf("%w: jwt signing key %q: %s: %w", ErrSealedUnavailable, key.KID, hintWrongKey, err)
	}

	opened, ok := plain[jwtKeyValueField].(string)
	if !ok {
		return "", fmt.Errorf("%w: jwt signing key %q: unexpected sealed content", ErrSealedUnavailable, key.KID)
	}

	return opened, nil
}
