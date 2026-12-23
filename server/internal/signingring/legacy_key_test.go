package signingring_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/signingkeys"
	"github.com/fclairamb/solidping/server/internal/signingring"
)

const legacySecret = "legacy-secret"

// insertImportedKey stores the pre-ring secret the way v0.73.0 to v0.76.x
// imported it.
func insertImportedKey(t *testing.T, store db.Service, keyType models.SigningKeyType, now time.Time) string {
	t.Helper()

	until := now.Add(365 * 24 * time.Hour)
	source := models.SigningKeySourceImportedEnv
	kid := "imported-" + string(keyType)

	require.NoError(t, store.CreateSigningKey(t.Context(), &models.SigningKey{
		KID: kid, Type: keyType, Secret: legacySecret,
		CreatedAt: now, RetiredAt: &now, VerifyUntil: &until, Source: &source,
	}))

	return kid
}

// TestImportedKeyKeepsVerifyingUntilItExpires: nothing imports the pre-ring
// secret since v0.77.0, but a key an earlier release imported verifies the
// tokens with no kid until its own expiry, and never signs.
func TestImportedKeyKeepsVerifyingUntilItExpires(t *testing.T) {
	t.Parallel()

	for _, keyType := range models.SigningKeyTypes() {
		t.Run(string(keyType), func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			ctx := t.Context()
			store := newSQLite(t)
			clock := &fakeClock{now: time.Now().UTC().Truncate(time.Second)}
			kid := insertImportedKey(t, store, keyType, clock.Now())

			ring := signingring.New(store, keyType, time.Hour)
			ring.SetClock(clock.Now)
			r.NoError(ring.Bootstrap(ctx))

			key, err := ring.Lookup(ctx, "")
			r.NoError(err)
			r.Equal([]byte(legacySecret), key.Secret)

			active, err := ring.Active(ctx)
			r.NoError(err)
			r.NotEqual(kid, active.KID, "the imported key never signs")

			infos, err := ring.List(ctx)
			r.NoError(err)
			r.Len(infos, 2)

			for i := range infos {
				if infos[i].KID != kid {
					continue
				}

				r.False(infos[i].Active)
				r.NotNil(infos[i].Source)
				r.Equal(models.SigningKeySourceImportedEnv, *infos[i].Source)
			}

			clock.Advance(364 * 24 * time.Hour)

			_, _, err = ring.Maintain(ctx, 0)
			r.NoError(err)
			_, err = ring.Lookup(ctx, "")
			r.NoError(err, "it verifies up to its own expiry, not the ring's retention")

			clock.Advance(2 * 24 * time.Hour)

			_, err = ring.Lookup(ctx, "")
			r.ErrorIs(err, signingkeys.ErrUnknownKey)

			_, deleted, err := ring.Maintain(ctx, 0)
			r.NoError(err)
			r.Equal(1, deleted)
		})
	}
}

// TestRevokedImportedKeyStaysGone: revoking the imported key ends the pre-ring
// tokens at once, and a restart does not bring it back.
func TestRevokedImportedKeyStaysGone(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	store := newSQLite(t)
	kid := insertImportedKey(t, store, models.SigningKeyTypeLink, time.Now().UTC())

	r.NoError(signingring.New(store, models.SigningKeyTypeLink, time.Hour).Revoke(ctx, kid))

	restarted := signingring.New(store, models.SigningKeyTypeLink, time.Hour)
	r.NoError(restarted.Bootstrap(ctx))

	_, err := restarted.Lookup(ctx, "")
	r.ErrorIs(err, signingkeys.ErrUnknownKey)
}
