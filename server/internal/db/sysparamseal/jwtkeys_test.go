package sysparamseal_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sysparamseal"
)

func rawKeySecret(t *testing.T, svc db.Service, kid string) string {
	t.Helper()

	var value string
	require.NoError(t, svc.DB().NewRaw(
		"SELECT secret FROM jwt_signing_keys WHERE kid = ?", kid,
	).Scan(context.Background(), &value))

	return value
}

// testJWTSigningKeysSealed covers the key ring sealing (spec 2026-12-20-02): a
// secret is sealed on create and rotate, opened on list, sealed afterwards by the
// plaintext sweep when a master key appears, and a sealed key never reads as
// missing.
func testJWTSigningKeysSealed(t *testing.T, raw db.Service, key []byte) {
	t.Helper()

	ctx := t.Context()
	r := require.New(t)
	sealed := wrap(t, raw, key)

	now := time.Now()

	r.NoError(sealed.CreateJWTSigningKey(ctx, &models.JWTSigningKey{
		KID: "seal-a", Secret: "plain-secret-a", Source: models.JWTKeySourceGenerated,
		RetiredAt: &now, VerifyUntil: &now,
	}))

	stored := rawKeySecret(t, raw, "seal-a")
	r.NotContains(stored, "plain-secret-a")
	r.Contains(stored, sysparamseal.SealedMarkerKey)

	r.NoError(sealed.RotateJWTSigningKey(ctx, &models.JWTSigningKey{
		KID: "seal-b", Secret: "plain-secret-b", Source: models.JWTKeySourceGenerated,
	}, now, now.Add(time.Hour)))
	r.NotContains(rawKeySecret(t, raw, "seal-b"), "plain-secret-b")

	keys, err := sealed.ListJWTSigningKeys(ctx)
	r.NoError(err)

	opened := map[string]string{}
	for _, k := range keys {
		opened[k.KID] = k.Secret
	}

	r.Equal("plain-secret-a", opened["seal-a"])
	r.Equal("plain-secret-b", opened["seal-b"])

	// No master key: a sealed row fails loudly instead of reading as missing.
	_, err = wrap(t, raw, nil).ListJWTSigningKeys(ctx)
	r.ErrorIs(err, sysparamseal.ErrSealedUnavailable)

	// Another master key cannot open it either.
	_, err = wrap(t, raw, newMasterKey(t)).ListJWTSigningKeys(ctx)
	r.ErrorIs(err, sysparamseal.ErrSealedUnavailable)

	// Plaintext rows (written without a master key) are counted, and sealed by the sweep.
	r.NoError(wrap(t, raw, nil).CreateJWTSigningKey(ctx, &models.JWTSigningKey{
		KID: "seal-plain", Secret: "plain-secret-c", Source: models.JWTKeySourceImportedEnv,
		RetiredAt: &now, VerifyUntil: &now,
	}))
	r.Equal("plain-secret-c", rawKeySecret(t, raw, "seal-plain"))

	count, err := sealed.PlaintextJWTSigningKeyCount(ctx)
	r.NoError(err)
	r.Equal(1, count)

	n, err := wrap(t, raw, nil).SealPlaintextJWTSigningKeys(ctx)
	r.NoError(err)
	r.Zero(n, "nothing is sealed without a master key")

	n, err = sealed.SealPlaintextJWTSigningKeys(ctx)
	r.NoError(err)
	r.Equal(1, n)
	r.NotContains(rawKeySecret(t, raw, "seal-plain"), "plain-secret-c")

	count, err = sealed.PlaintextJWTSigningKeyCount(ctx)
	r.NoError(err)
	r.Zero(count)

	n, err = sealed.SealPlaintextJWTSigningKeys(ctx)
	r.NoError(err)
	r.Zero(n, "the sweep is idempotent")

	for _, kid := range []string{"seal-a", "seal-b", "seal-plain"} {
		deleted, delErr := sealed.DeleteJWTSigningKey(ctx, kid)
		r.NoError(delErr)
		r.True(deleted)
	}
}
