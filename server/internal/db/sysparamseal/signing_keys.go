package sysparamseal

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// signingKeyValueField is the JSON field holding the secret inside the sealed envelope.
const signingKeyValueField = "value"

// The signing key ring (spec 2026-12-20-02) is sealed with the system DEK
// like the secret system parameters: the master key rotation re-wraps that one
// DEK, so it covers every key of the ring. A row holds the sealed marker object
// as JSON (`{"$sp_sealed": "<envelope>"}`), or the plain secret when no master
// key is configured.

// CreateSigningKey inserts a key, its secret sealed when a master key is set.
func (s *Service) CreateSigningKey(ctx context.Context, key *models.SigningKey) error {
	stored, err := s.sealJWTSecret(ctx, key)
	if err != nil {
		return err
	}

	return s.Service.CreateSigningKey(ctx, stored)
}

// RotateSigningKey retires the active key and inserts next, sealed.
func (s *Service) RotateSigningKey(
	ctx context.Context, next *models.SigningKey, now, verifyUntil time.Time,
) error {
	stored, err := s.sealJWTSecret(ctx, next)
	if err != nil {
		return err
	}

	return s.Service.RotateSigningKey(ctx, stored, now, verifyUntil)
}

// ListSigningKeys returns the ring with every secret opened. A sealed secret
// this process cannot open is ErrSealedUnavailable: the ring must never treat it
// as missing and generate a new key over it.
func (s *Service) ListSigningKeys(ctx context.Context) ([]*models.SigningKey, error) {
	keys, err := s.Service.ListSigningKeys(ctx)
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

// SealPlaintextSigningKeys seals the keys still stored in plaintext. The
// secret does not change. A no-op without a master key. Returns how many rows
// it sealed.
func (s *Service) SealPlaintextSigningKeys(ctx context.Context) (int, error) {
	if !s.Enabled() {
		return 0, nil
	}

	keys, err := s.Service.ListSigningKeys(ctx)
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

		if setErr := s.SetSigningKeySecret(ctx, key.KID, stored.Secret); setErr != nil {
			return sealed, setErr
		}

		sealed++
	}

	return sealed, nil
}

// PlaintextSigningKeyCount counts the keys stored in plaintext, for the
// startup warning.
func (s *Service) PlaintextSigningKeyCount(ctx context.Context) (int, error) {
	keys, err := s.Service.ListSigningKeys(ctx)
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
func (s *Service) sealJWTSecret(ctx context.Context, key *models.SigningKey) (*models.SigningKey, error) {
	stored := *key

	if !s.Enabled() {
		return &stored, nil
	}

	envelope, err := s.sealer.Seal(ctx, map[string]any{signingKeyValueField: key.Secret})
	if err != nil {
		return nil, fmt.Errorf("seal signing key %q: %w", key.KID, err)
	}

	encoded, err := json.Marshal(map[string]string{SealedMarkerKey: envelope})
	if err != nil {
		return nil, fmt.Errorf("encode sealed signing key %q: %w", key.KID, err)
	}

	stored.Secret = string(encoded)

	return &stored, nil
}

// openJWTSecret returns the plaintext secret of a stored key.
func (s *Service) openJWTSecret(ctx context.Context, key *models.SigningKey) (string, error) {
	envelope, isSealed := SealedAppSettingEnvelope(key.Secret)
	if !isSealed {
		return key.Secret, nil
	}

	if !s.Enabled() {
		return "", fmt.Errorf("%w: signing key %q: %s", ErrSealedUnavailable, key.KID, hintNoKey)
	}

	plain, err := s.sealer.Open(ctx, envelope)
	if err != nil {
		slog.ErrorContext(ctx, "cannot open encrypted signing key", "kid", key.KID, "error", err)

		return "", fmt.Errorf("%w: signing key %q: %s: %w", ErrSealedUnavailable, key.KID, hintWrongKey, err)
	}

	opened, ok := plain[signingKeyValueField].(string)
	if !ok {
		return "", fmt.Errorf("%w: signing key %q: unexpected sealed content", ErrSealedUnavailable, key.KID)
	}

	return opened, nil
}
