package signingring

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// ErrUnknownType means a key type that is neither session nor link.
var ErrUnknownType = errors.New("signing key: unknown key type")

// Set holds the ring of every key type: session keys sign bearer and purpose
// tokens and retire within about an hour, link keys sign what is sent in mails
// and messages and retire after up to a year. The API, the CLI and the
// maintenance job work on the set; signers and verifiers use one ring.
type Set struct {
	Session *Ring
	Link    *Ring
}

// NewSet builds both rings over one store.
func NewSet(store Store, sessionRetention, linkRetention time.Duration) *Set {
	return &Set{
		Session: New(store, models.SigningKeyTypeSession, sessionRetention),
		Link:    New(store, models.SigningKeyTypeLink, linkRetention),
	}
}

// Rings returns the rings in listing order.
func (s *Set) Rings() []*Ring {
	return []*Ring{s.Session, s.Link}
}

// Ring returns the ring of a key type.
func (s *Set) Ring(keyType models.SigningKeyType) (*Ring, error) {
	for _, ring := range s.Rings() {
		if ring.Type() == keyType {
			return ring, nil
		}
	}

	return nil, fmt.Errorf("%w: %q", ErrUnknownType, keyType)
}

// SetLegacySource gives both rings the pre-ring secret: it signed sessions and
// links alike, so each ring imports it.
func (s *Set) SetLegacySource(legacy func() string) {
	for _, ring := range s.Rings() {
		ring.SetLegacySource(legacy)
	}
}

// SetClock replaces the clock of both rings (tests).
func (s *Set) SetClock(now func() time.Time) {
	for _, ring := range s.Rings() {
		ring.SetClock(now)
	}
}

// Bootstrap bootstraps both rings.
func (s *Set) Bootstrap(ctx context.Context, legacy string) error {
	for _, ring := range s.Rings() {
		if err := ring.Bootstrap(ctx, legacy); err != nil {
			return fmt.Errorf("%s keys: %w", ring.Type(), err)
		}
	}

	return nil
}

// List returns the keys of both rings, session first, never the secrets.
func (s *Set) List(ctx context.Context) ([]Info, error) {
	var infos []Info

	for _, ring := range s.Rings() {
		keys, err := ring.List(ctx)
		if err != nil {
			return nil, err
		}

		infos = append(infos, keys...)
	}

	return infos, nil
}

// Rotated is one rotation done by Set.Rotate.
type Rotated struct {
	Type string `json:"type"`
	KID  string `json:"kid"`
}

// Rotate rotates the rings of the given types, or both when none is given, and
// returns the new active key of each.
func (s *Set) Rotate(ctx context.Context, keyTypes ...models.SigningKeyType) ([]Rotated, error) {
	rings := s.Rings()

	if len(keyTypes) > 0 {
		rings = make([]*Ring, 0, len(keyTypes))

		for _, keyType := range keyTypes {
			ring, err := s.Ring(keyType)
			if err != nil {
				return nil, err
			}

			rings = append(rings, ring)
		}
	}

	rotated := make([]Rotated, 0, len(rings))

	for _, ring := range rings {
		kid, err := ring.Rotate(ctx)
		if err != nil {
			return rotated, fmt.Errorf("rotate %s key: %w", ring.Type(), err)
		}

		rotated = append(rotated, Rotated{Type: string(ring.Type()), KID: kid})
	}

	return rotated, nil
}

// Revoke deletes the key with that kid, whichever ring holds it, and returns its
// type. Revoking an active key creates its successor first.
func (s *Set) Revoke(ctx context.Context, kid string) (models.SigningKeyType, error) {
	for _, ring := range s.Rings() {
		err := ring.Revoke(ctx, kid)
		if errors.Is(err, ErrKeyNotFound) {
			continue
		}

		if err != nil {
			return "", err
		}

		return ring.Type(), nil
	}

	return "", ErrKeyNotFound
}

// Maintain rotates each ring whose active key is older than interval (when
// interval > 0) and deletes the expired keys of both. It reports the types
// rotated and the number of keys deleted.
func (s *Set) Maintain(ctx context.Context, interval time.Duration) ([]models.SigningKeyType, int, error) {
	var rotated []models.SigningKeyType

	deleted := 0

	for _, ring := range s.Rings() {
		didRotate, n, err := ring.Maintain(ctx, interval)
		deleted += n

		if didRotate {
			rotated = append(rotated, ring.Type())
		}

		if err != nil {
			return rotated, deleted, fmt.Errorf("%s keys: %w", ring.Type(), err)
		}
	}

	return rotated, deleted, nil
}
