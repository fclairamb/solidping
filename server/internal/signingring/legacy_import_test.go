package signingring_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/signingkeys"
	"github.com/fclairamb/solidping/server/internal/signingring"
)

const legacySecret = "legacy-secret"

// startRing is a process start: a fresh ring over the same database.
func startRing(
	t *testing.T, store signingring.Store, keyType models.SigningKeyType, clock *fakeClock,
) *signingring.Ring {
	t.Helper()

	ring := signingring.New(store, keyType, time.Hour)
	ring.SetClock(clock.Now)
	ring.SetLegacySource(func() string { return legacySecret })

	return ring
}

func importedKeys(t *testing.T, ring *signingring.Ring) []signingring.Info {
	t.Helper()

	infos, err := ring.List(t.Context())
	require.NoError(t, err)

	var imported []signingring.Info

	for i := range infos {
		if infos[i].Source != nil {
			imported = append(imported, infos[i])
		}
	}

	return imported
}

// insertUnmarkedImport stores an imported key as the versions without the
// durable marker did.
func insertUnmarkedImport(t *testing.T, store db.Service, keyType models.SigningKeyType, now time.Time) {
	t.Helper()

	until := now.Add(time.Hour)
	source := models.SigningKeySourceImportedEnv

	require.NoError(t, store.CreateSigningKey(t.Context(), &models.SigningKey{
		KID: "unmarked", Type: keyType, Secret: legacySecret,
		CreatedAt: now, RetiredAt: &now, VerifyUntil: &until, Source: &source,
	}))
}

// TestLegacyIsNeverImportedTwice: once the imported key is gone, expired or
// revoked, neither a restart nor a kid-less token makes the secret valid again.
func TestLegacyIsNeverImportedTwice(t *testing.T) {
	t.Parallel()

	expire := func(t *testing.T, ring *signingring.Ring, clock *fakeClock) {
		t.Helper()
		clock.Advance(2 * time.Hour)

		_, deleted, err := ring.Maintain(t.Context(), 0)
		require.NoError(t, err)
		require.Equal(t, 1, deleted)
	}
	revoke := func(t *testing.T, ring *signingring.Ring, _ *fakeClock) {
		t.Helper()
		require.NoError(t, ring.Revoke(t.Context(), importedKeys(t, ring)[0].KID))
	}

	tests := []struct {
		name     string
		unmarked bool
		remove   func(*testing.T, *signingring.Ring, *fakeClock)
	}{
		{name: "expired", remove: expire},
		{name: "revoked", remove: revoke},
		{name: "expired, imported by a version without the marker", unmarked: true, remove: expire},
		{name: "revoked, imported by a version without the marker", unmarked: true, remove: revoke},
	}

	for _, keyType := range models.SigningKeyTypes() {
		for _, tt := range tests {
			t.Run(string(keyType)+" "+tt.name, func(t *testing.T) {
				t.Parallel()

				r := require.New(t)
				ctx := t.Context()
				store := newSQLite(t)
				clock := &fakeClock{now: time.Now().UTC().Truncate(time.Second)}

				if tt.unmarked {
					insertUnmarkedImport(t, store, keyType, clock.Now())
				}

				ring := startRing(t, store, keyType, clock)
				r.NoError(ring.Bootstrap(ctx, legacySecret))
				r.Len(importedKeys(t, ring), 1)

				key, err := ring.Lookup(ctx, "")
				r.NoError(err, "the imported key verifies until it is removed")
				r.Equal([]byte(legacySecret), key.Secret)

				tt.remove(t, ring, clock)

				// The running process, a kid-less token first.
				_, err = ring.Lookup(ctx, "")
				r.ErrorIs(err, signingkeys.ErrUnknownKey)

				// A process that never bootstraps.
				_, err = startRing(t, store, keyType, clock).Lookup(ctx, "")
				r.ErrorIs(err, signingkeys.ErrUnknownKey)

				// A restart.
				restarted := startRing(t, store, keyType, clock)
				r.NoError(restarted.Bootstrap(ctx, legacySecret))

				_, err = restarted.Lookup(ctx, "")
				r.ErrorIs(err, signingkeys.ErrUnknownKey)
				r.Empty(importedKeys(t, restarted))

				// Another secret is still imported: the marker is per secret.
				r.NoError(restarted.Bootstrap(ctx, "other-secret"))
				r.Len(importedKeys(t, restarted), 1)
			})
		}
	}
}

// TestRevokeMarksAnUnmarkedImport: the CLI revokes without bootstrapping, so
// Revoke itself has to remember a key imported before the marker existed.
func TestRevokeMarksAnUnmarkedImport(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	store := newSQLite(t)
	clock := &fakeClock{now: time.Now().UTC().Truncate(time.Second)}
	insertUnmarkedImport(t, store, models.SigningKeyTypeLink, clock.Now())

	r.NoError(startRing(t, store, models.SigningKeyTypeLink, clock).Revoke(ctx, "unmarked"))

	restarted := startRing(t, store, models.SigningKeyTypeLink, clock)
	r.NoError(restarted.Bootstrap(ctx, legacySecret))
	r.Empty(importedKeys(t, restarted))
}

// staleStore hides the marker and the keys, as seen by an instance that read
// them just before another one imported the secret.
type staleStore struct {
	signingring.Store
	stale bool
}

func (s *staleStore) ListSigningKeys(ctx context.Context) ([]*models.SigningKey, error) {
	if s.stale {
		s.stale = false

		return nil, nil
	}

	return s.Store.ListSigningKeys(ctx)
}

func (s *staleStore) GetSystemParameter(context.Context, string) (*models.Parameter, error) {
	s.stale = true

	return nil, nil //nolint:nilnil // the db.Service contract for a missing parameter
}

// TestConcurrentImportLeavesOneKey: two instances importing at the same moment
// leave one key, so revoking it is enough.
func TestConcurrentImportLeavesOneKey(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	store := newSQLite(t)
	clock := &fakeClock{now: time.Now().UTC().Truncate(time.Second)}

	r.NoError(startRing(t, store, models.SigningKeyTypeSession, clock).Bootstrap(ctx, legacySecret))

	late := startRing(t, &staleStore{Store: store}, models.SigningKeyTypeSession, clock)
	r.NoError(late.Bootstrap(ctx, legacySecret))
	r.Len(importedKeys(t, late), 1)

	_, err := late.Lookup(ctx, "")
	r.NoError(err)
}

// markerFaultStore fails the marker reads or writes on demand.
type markerFaultStore struct {
	signingring.Store
	failGet, failCreate bool
}

var errMarker = errors.New("marker fault")

func (f *markerFaultStore) GetSystemParameter(ctx context.Context, key string) (*models.Parameter, error) {
	if f.failGet {
		return nil, errMarker
	}

	return f.Store.GetSystemParameter(ctx, key)
}

func (f *markerFaultStore) GetOrCreateSystemParameter(
	ctx context.Context, key string, value any, secret bool,
) (*models.Parameter, bool, error) {
	if f.failCreate {
		return nil, false, errMarker
	}

	return f.Store.GetOrCreateSystemParameter(ctx, key, value, secret)
}

// TestLegacyMarkerErrors: an unreadable marker imports nothing, and an import
// or a revocation that cannot be remembered is reported.
func TestLegacyMarkerErrors(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	store := &markerFaultStore{Store: newSQLite(t), failGet: true}
	clock := &fakeClock{now: time.Now().UTC().Truncate(time.Second)}
	ring := startRing(t, store, models.SigningKeyTypeSession, clock)

	r.ErrorIs(ring.Bootstrap(ctx, legacySecret), errMarker)

	_, err := ring.Lookup(ctx, "")
	r.ErrorIs(err, signingkeys.ErrUnknownKey)
	r.Empty(importedKeys(t, ring))

	store.failGet, store.failCreate = false, true
	r.ErrorIs(ring.Bootstrap(ctx, legacySecret), errMarker)

	imported := importedKeys(t, ring)
	r.Len(imported, 1)
	r.ErrorIs(ring.Revoke(ctx, imported[0].KID), errMarker)

	// The next start finds the key and writes the marker it lacks.
	store.failCreate = false
	r.NoError(ring.Bootstrap(ctx, legacySecret))
	r.NoError(ring.Revoke(ctx, imported[0].KID))
	r.NoError(ring.Bootstrap(ctx, legacySecret))
	r.Empty(importedKeys(t, ring))
}
