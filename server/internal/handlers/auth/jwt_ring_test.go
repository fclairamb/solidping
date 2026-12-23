package auth

import (
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/signingring"
)

// newRingFixture is the token-purpose fixture with the key ring installed: the
// legacy key a v0.73.0 to v0.76.x release imported is there, a generated key
// signs.
func newRingFixture(t *testing.T) (*tokenPurposeFixture, *signingring.Ring) {
	t.Helper()

	f := newTokenPurposeFixture(t)
	ctx := t.Context()

	store, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	require.NoError(t, err)
	require.NoError(t, store.Initialize(ctx))
	t.Cleanup(func() { _ = store.Close() })

	ring := signingring.New(store, models.SigningKeyTypeSession, 365*24*time.Hour)
	insertLegacyKey(t, store)
	require.NoError(t, ring.Bootstrap(ctx))

	f.svc.fullCfg.Auth.Keys = ring

	return f, ring
}

// insertLegacyKey stores the pre-ring secret the way v0.73.0 to v0.76.x
// imported it.
func insertLegacyKey(t *testing.T, store *sqlite.Service) {
	t.Helper()

	now := time.Now()
	until := now.Add(time.Hour)
	source := models.SigningKeySourceImportedEnv

	require.NoError(t, store.CreateSigningKey(t.Context(), &models.SigningKey{
		KID: "legacy", Type: models.SigningKeyTypeSession, Secret: tokenPurposeTestSecret,
		CreatedAt: now, RetiredAt: &now, VerifyUntil: &until, Source: &source,
	}))
}

func kidOf(t *testing.T, token string) string {
	t.Helper()

	parsed, _, err := jwt.NewParser().ParseUnverified(token, jwt.MapClaims{})
	require.NoError(t, err)

	kid, _ := parsed.Header["kid"].(string)

	return kid
}

func TestJWTsCarryTheActiveKid(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	f, ring := newRingFixture(t)

	active, err := ring.Active(t.Context())
	r.NoError(err)

	access, err := f.svc.generateAccessToken(f.user.UID, "acme", "admin", "refresh-1", false, sessionSignIn{})
	r.NoError(err)
	r.Equal(active.KID, kidOf(t, access))

	claims, err := f.svc.ValidateToken(t.Context(), access)
	r.NoError(err)
	r.Equal(f.user.UID, claims.UserUID)

	// Purpose tokens carry the kid too, and verify with a key derived from the
	// ring key that signed them.
	twoFA, err := f.svc.generate2FATempToken(f.user.UID, "acme", "admin", AuthMethodPassword)
	r.NoError(err)
	r.Equal(active.KID, kidOf(t, twoFA))

	_, err = f.svc.validate2FATempToken(twoFA)
	r.NoError(err)

	// A purpose token is never accepted as a bearer token.
	_, err = f.svc.ValidateToken(t.Context(), twoFA)
	r.ErrorIs(err, ErrInvalidToken)
}

// TestRotationKeepsSessionsAlive is the rotation requirement: a token signed
// before the rotation keeps verifying, and the next one is signed by the new key.
func TestRotationKeepsSessionsAlive(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	f, ring := newRingFixture(t)

	before, err := f.svc.generateAccessToken(f.user.UID, "acme", "admin", "refresh-1", false, sessionSignIn{})
	r.NoError(err)

	newKID, err := ring.Rotate(t.Context())
	r.NoError(err)

	_, err = f.svc.ValidateToken(t.Context(), before)
	r.NoError(err, "the retired key still verifies what it signed")

	after, err := f.svc.generateAccessToken(f.user.UID, "acme", "admin", "refresh-1", false, sessionSignIn{})
	r.NoError(err)
	r.Equal(newKID, kidOf(t, after))

	_, err = f.svc.ValidateToken(t.Context(), after)
	r.NoError(err)

	// Revoking the old key logs out what it signed, not what the new one signed.
	r.NoError(ring.Revoke(t.Context(), kidOf(t, before)))

	_, err = f.svc.ValidateToken(t.Context(), before)
	r.ErrorIs(err, ErrInvalidToken)

	_, err = f.svc.ValidateToken(t.Context(), after)
	r.NoError(err)
}

func TestPreRingTokenVerifiesWithTheLegacyKey(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	f, _ := newRingFixture(t)

	claims := &Claims{UserUID: f.user.UID, OrgSlug: "acme", Role: "admin", RegisteredClaims: validRegistered(true)}
	old := rawSign(t, jwt.SigningMethodHS256, claims)
	r.Empty(kidOf(t, old))

	got, err := f.svc.ValidateToken(t.Context(), old)
	r.NoError(err)
	r.Equal(f.user.UID, got.UserUID)

	// An unknown kid is refused.
	forged := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	forged.Header["kid"] = "ffffffffffff"
	signed, err := forged.SignedString([]byte(tokenPurposeTestSecret))
	r.NoError(err)

	_, err = f.svc.ValidateToken(t.Context(), signed)
	r.ErrorIs(err, ErrInvalidToken)
}

func TestSigningWithoutAKeyFails(t *testing.T) {
	t.Parallel()

	f := newTokenPurposeFixture(t)
	f.svc.fullCfg.Auth.Keys = nil

	_, err := f.svc.generate2FATempToken(f.user.UID, "acme", "admin", AuthMethodPassword)
	require.Error(t, err)

	_, err = f.svc.parsePurposeJWT("x.y.z", "", &TwoFAClaims{})
	require.ErrorIs(t, err, errEmptyJWTPurpose)
}
