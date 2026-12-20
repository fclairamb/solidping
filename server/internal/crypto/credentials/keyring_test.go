package credentials_test

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
)

func b64(key []byte) string { return base64.StdEncoding.EncodeToString(key) }

func TestFingerprintStable(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	key := newKey(t)
	r.Equal(credentials.Fingerprint(append([]byte{}, key...)), credentials.Fingerprint(key))
	r.Len(credentials.Fingerprint(key), 16)
	r.NotEqual(credentials.Fingerprint(key), credentials.Fingerprint(newKey(t)))
}

func TestKeyRingWrapCarriesKIDAndUnwraps(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	oldKey, newK := newKey(t), newKey(t)
	ring, err := credentials.NewKeyRing(newK, oldKey)
	r.NoError(err)
	r.Equal([]string{credentials.Fingerprint(newK), credentials.Fingerprint(oldKey)}, ring.Fingerprints())

	dek := newKey(t)
	wrapped, err := ring.Wrap(dek)
	r.NoError(err)

	var env map[string]any
	r.NoError(json.Unmarshal(wrapped, &env))
	r.Equal(credentials.Fingerprint(newK), env["kid"])

	got, fp, err := ring.Unwrap(wrapped)
	r.NoError(err)
	r.Equal(dek, got)
	r.Equal(credentials.Fingerprint(newK), fp)
}

func TestKeyRingUnwrapEnvelopeWithoutKID(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	oldKey, newK := newKey(t), newKey(t)
	dek := newKey(t)

	legacy, err := credentials.NewKeyRing(oldKey)
	r.NoError(err)

	// A kid-less envelope: strip the kid from a wrapped one.
	wrapped, err := legacy.Wrap(dek)
	r.NoError(err)

	var env map[string]any
	r.NoError(json.Unmarshal(wrapped, &env))
	delete(env, "kid")
	noKID, err := json.Marshal(env)
	r.NoError(err)

	ring, err := credentials.NewKeyRing(newK, oldKey)
	r.NoError(err)

	got, fp, err := ring.Unwrap(noKID)
	r.NoError(err)
	r.Equal(dek, got)
	r.Equal(credentials.Fingerprint(oldKey), fp, "the previous key opened it")

	// With no key that opens it, the error says so.
	other, err := credentials.NewKeyRing(newK)
	r.NoError(err)
	_, _, err = other.Unwrap(noKID)
	r.ErrorIs(err, credentials.ErrKeyNotLoaded)
}

func TestKeyRingMissingKeyNamesKID(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	oldKey, newK := newKey(t), newKey(t)
	oldRing, err := credentials.NewKeyRing(oldKey)
	r.NoError(err)

	wrapped, err := oldRing.Wrap(newKey(t))
	r.NoError(err)

	ring, err := credentials.NewKeyRing(newK)
	r.NoError(err)

	_, _, err = ring.Unwrap(wrapped)
	r.ErrorIs(err, credentials.ErrKeyNotLoaded)
	r.Contains(err.Error(), credentials.Fingerprint(oldKey))
	r.Contains(err.Error(), "SP_ENCRYPTION_MASTER_KEY")
}

func TestKeyRingRewrap(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	oldKey, newK := newKey(t), newKey(t)
	oldRing, err := credentials.NewKeyRing(oldKey)
	r.NoError(err)

	dek := newKey(t)
	wrapped, err := oldRing.Wrap(dek)
	r.NoError(err)

	ring, err := credentials.NewKeyRing(newK, oldKey)
	r.NoError(err)

	rewrapped, changed, err := ring.Rewrap(wrapped)
	r.NoError(err)
	r.True(changed)

	got, _, err := ring.CurrentOnly().Unwrap(rewrapped)
	r.NoError(err)
	r.Equal(dek, got)

	again, changed, err := ring.Rewrap(rewrapped)
	r.NoError(err)
	r.False(changed)
	r.Equal(rewrapped, again)

	_, _, err = ring.Rewrap([]byte("garbage"))
	r.Error(err)
}

func TestKeyRingValidation(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	key := newKey(t)

	_, err := credentials.NewKeyRing(nil, key)
	r.Error(err)

	_, err = credentials.NewKeyRing(key[:5])
	r.ErrorIs(err, credentials.ErrInvalidKey)

	_, err = credentials.NewKeyRing(key, key[:5])
	r.ErrorIs(err, credentials.ErrInvalidKey)

	_, err = credentials.NewKeyRing(key, key)
	r.ErrorIs(err, credentials.ErrDuplicateKey)

	disabled, err := credentials.NewKeyRing(nil)
	r.NoError(err)
	r.False(disabled.Enabled())
	r.Empty(disabled.Fingerprints())
	r.Empty(disabled.CurrentFingerprint())
	r.False(disabled.CurrentOnly().Enabled())

	_, err = disabled.Wrap(key)
	r.ErrorIs(err, credentials.ErrDisabled)
	_, _, err = disabled.Unwrap([]byte("{}"))
	r.ErrorIs(err, credentials.ErrDisabled)

	var nilRing *credentials.KeyRing
	r.False(nilRing.Enabled())
}

func TestLoadKeyRing(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	cur, p1, p2 := newKey(t), newKey(t), newKey(t)
	dir := t.TempDir()

	curFile := filepath.Join(dir, "cur")
	r.NoError(os.WriteFile(curFile, []byte(b64(cur)+"\n"), 0o600))

	prevFile := filepath.Join(dir, "prev")
	r.NoError(os.WriteFile(prevFile, []byte(b64(p1)+"\n\n"+b64(p2)+"\n"), 0o600))

	ring, err := credentials.LoadKeyRing("ignored", curFile, "", prevFile)
	r.NoError(err)
	r.Equal([]string{credentials.Fingerprint(cur), credentials.Fingerprint(p1), credentials.Fingerprint(p2)},
		ring.Fingerprints())

	// Inline, comma separated.
	ring, err = credentials.LoadKeyRing(b64(cur), "", b64(p1)+", "+b64(p2), "")
	r.NoError(err)
	r.Len(ring.Fingerprints(), 3)

	// Nothing configured: disabled.
	ring, err = credentials.LoadKeyRing("", "", "", "")
	r.NoError(err)
	r.False(ring.Enabled())

	_, err = credentials.LoadKeyRing("", filepath.Join(dir, "nope"), "", "")
	r.Error(err)

	_, err = credentials.LoadKeyRing(b64(cur), "", "", filepath.Join(dir, "nope"))
	r.Error(err)

	_, err = credentials.LoadKeyRing("!!!", "", "", "")
	r.Error(err)

	_, err = credentials.LoadKeyRing(b64(cur), "", "!!!", "")
	r.Error(err)

	_, err = credentials.LoadKeyRing(b64(cur), "", b64(cur), "")
	r.ErrorIs(err, credentials.ErrDuplicateKey)
}

// A service built on a ring writes kid-stamped DEKs and a service holding the
// old key as previous still opens what the old service sealed.
func TestServiceWithRingOpensOldDEK(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	dbSvc, org, ctx := newSQLiteDB(t, "acme")
	oldKey, newK := newKey(t), newKey(t)

	writer, err := credentials.NewService(oldKey, credentials.NewParamStore(dbSvc))
	r.NoError(err)

	envelope, err := writer.EncryptForOrg(ctx, org.UID, map[string]any{"password": "s3cr3t"})
	r.NoError(err)

	ring, err := credentials.NewKeyRing(newK, oldKey)
	r.NoError(err)

	reader := credentials.NewServiceWithRing(ring, credentials.NewParamStore(dbSvc))
	got, err := reader.DecryptForOrg(ctx, org.UID, envelope)
	r.NoError(err)
	r.Equal("s3cr3t", got["password"])

	// Without the old key it fails and names the fingerprint it needs.
	noOld, err := credentials.NewKeyRing(newK)
	r.NoError(err)

	_, err = credentials.NewServiceWithRing(noOld, credentials.NewParamStore(dbSvc)).
		DecryptForOrg(ctx, org.UID, envelope)
	r.ErrorIs(err, credentials.ErrOrgKeyUnavailable)
	r.ErrorIs(err, credentials.ErrKeyNotLoaded)
}

func TestKeyRingWithAndCapabilities(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	cur, held, extra := newKey(t), newKey(t), newKey(t)
	ring, err := credentials.NewKeyRing(cur, held)
	r.NoError(err)

	more, err := ring.With(held, extra) // held is skipped
	r.NoError(err)
	r.Len(more.Fingerprints(), 3)
	r.Equal([]string{
		"kek-" + credentials.Fingerprint(cur), "kek-" + credentials.Fingerprint(held),
		"kek-" + credentials.Fingerprint(extra),
	}, more.KEKCapabilities())

	disabled, err := credentials.NewKeyRing(nil)
	r.NoError(err)
	same, err := disabled.With(extra)
	r.NoError(err)
	r.False(same.Enabled())

	_, err = ring.With(extra[:3])
	r.ErrorIs(err, credentials.ErrInvalidKey)
}

func TestReadKeyFileAndParseDEKParameterValue(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	key := newKey(t)
	path := filepath.Join(t.TempDir(), "k")
	r.NoError(os.WriteFile(path, []byte(b64(key)+"\n"), 0o600))

	got, err := credentials.ReadKeyFile(path)
	r.NoError(err)
	r.Equal(key, got)

	_, err = credentials.ReadKeyFile(path + "-missing")
	r.Error(err)

	env, err := credentials.ParseDEKParameterValue([]byte(`{"value":"{\"v\":1}"}`))
	r.NoError(err)
	r.JSONEq(`{"v":1}`, string(env))
}
