package credentials_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

const testAuthKey = "AABBCCDD-EEFF0011-GGHH2233-JIHH4455"

// webpushSub builds a subscription JSON with the given auth key.
func webpushSub(t *testing.T, endpoint, auth string) string {
	keys := map[string]any{"p256dh": "p256dh-value"}
	if auth != "" {
		keys["auth"] = auth
	}

	sub, err := json.Marshal(map[string]any{"endpoint": endpoint, "keys": keys})
	require.NoError(t, err)

	return string(sub)
}

func TestContactValueSealed(t *testing.T) {
	t.Parallel()

	require.True(t, credentials.ContactValueSealed(models.UserContactTypeWebPush))
	require.True(t, credentials.ContactValueSealed(models.UserContactTypePushover))
	require.False(t, credentials.ContactValueSealed(models.UserContactTypeEmail))
	require.False(t, credentials.ContactValueSealed(models.UserContactTypePhone))
	require.False(t, credentials.ContactValueSealed(models.UserContactTypeTelegram))
}

func TestSplitContactValueWebPushWithAuth(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	public, private, hasSecret := credentials.SplitContactValue(
		models.UserContactTypeWebPush, webpushSub(t, "https://push.example/sub-1", testAuthKey))
	r.True(hasSecret)
	r.Equal(map[string]any{"auth": testAuthKey}, private)
	r.NotContains(public, testAuthKey)

	// The public form keeps the endpoint and p256dh — the non-secret halves
	// dash0's endpoint join and the push sender rely on.
	var pub map[string]any
	r.NoError(json.Unmarshal([]byte(public), &pub))
	r.Equal("https://push.example/sub-1", pub["endpoint"])
	keys, ok := pub["keys"].(map[string]any)
	r.True(ok)
	r.Equal("p256dh-value", keys["p256dh"])
	r.NotContains(keys, "auth")
}

func TestSplitContactValueWebPushWithoutAuth(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	sub := webpushSub(t, "https://push.example/sub-2", "")
	public, private, hasSecret := credentials.SplitContactValue(models.UserContactTypeWebPush, sub)
	r.False(hasSecret)
	r.Nil(private)
	r.Equal(sub, public, "nothing to seal: the value is used unchanged")
}

func TestSplitContactValueWebPushMalformedJSON(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	public, private, hasSecret := credentials.SplitContactValue(models.UserContactTypeWebPush, "not-json{")
	r.False(hasSecret)
	r.Nil(private)
	r.Equal("not-json{", public, "malformed JSON is kept public, not lost")
}

func TestSplitContactValuePushover(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	key := "uQiRzpo4DXghDmr9QzzfQu27cmVRsG"
	public, private, hasSecret := credentials.SplitContactValue(models.UserContactTypePushover, key)
	r.True(hasSecret)
	r.Equal(map[string]any{"value": key}, private)
	r.Equal(key[:8]+"…", public, "hint is the first 8 runes plus an ellipsis")
	r.NotContains(public, key[len(key)-8:])

	// Two different keys must not collapse onto one hint: the unique index
	// (user_uid, organization_uid, type, value) must still admit several
	// pushover contacts per user.
	_, priv2, _ := credentials.SplitContactValue(models.UserContactTypePushover, "vQiRzpo4DXghDmr9QzzfQu27cmVRsG")
	r.NotEqual(private["value"], priv2["value"])

	// A short value is masked whole rather than echoing itself.
	shortPublic, _, shortHas := credentials.SplitContactValue(models.UserContactTypePushover, "abc")
	r.True(shortHas)
	r.Equal("…", shortPublic)
}

func TestSplitContactValueNonSecretPassthrough(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	for _, contactType := range []string{
		models.UserContactTypeEmail, models.UserContactTypePhone,
		models.UserContactTypeSlackUser, models.UserContactTypeTelegram,
	} {
		public, private, hasSecret := credentials.SplitContactValue(contactType, "some-value")
		r.False(hasSecret, contactType)
		r.Nil(private, contactType)
		r.Equal("some-value", public, contactType)
	}
}

func TestMergeContactValueRoundTrip(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	// Web push: merge restores exactly the original subscription JSON shape.
	full := webpushSub(t, "https://push.example/sub-3", testAuthKey)
	public, private, hasSecret := credentials.SplitContactValue(models.UserContactTypeWebPush, full)
	r.True(hasSecret)

	merged, err := credentials.MergeContactValue(models.UserContactTypeWebPush, public, private)
	r.NoError(err)

	var orig, back map[string]any
	r.NoError(json.Unmarshal([]byte(full), &orig))
	r.NoError(json.Unmarshal([]byte(merged), &back))
	r.Equal(orig, back)

	// Pushover: merge restores the exact key.
	key := "uQiRzpo4DXghDmr9QzzfQu27cmVRsG"
	pub, priv, has := credentials.SplitContactValue(models.UserContactTypePushover, key)
	r.True(has)
	merged, err = credentials.MergeContactValue(models.UserContactTypePushover, pub, priv)
	r.NoError(err)
	r.Equal(key, merged)
}

func TestSealOpenContactValueRoundTrip(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	svc, err := credentials.NewService(newKey(t), newFakeStore())
	r.NoError(err)

	const orgUID = "org-1"

	full := webpushSub(t, "https://push.example/sub-4", testAuthKey)
	public, envelope, sealErr := credentials.SealContactValue(
		t.Context(), svc, models.UserContactTypeWebPush, orgUID, full)
	r.NoError(sealErr)
	r.NotNil(envelope)
	r.NotContains(public, testAuthKey)
	r.True(credentials.RequiresKey(*envelope), "enabled service seals under the org key")

	contact := &models.UserContact{
		UID:             "contact-1",
		OrganizationUID: orgUID,
		Type:            models.UserContactTypeWebPush,
		Value:           public,
		ValuePrivate:    envelope,
	}

	value, openErr := credentials.OpenContactValue(t.Context(), svc, contact)
	r.NoError(openErr)

	var orig, back map[string]any
	r.NoError(json.Unmarshal([]byte(full), &orig))
	r.NoError(json.Unmarshal([]byte(value), &back))
	r.Equal(orig, back)

	// The input row is never mutated.
	r.Equal(public, contact.Value)
}

func TestSealContactValueKeylessPlaintextEnvelope(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	// No master key: the documented plaintext-envelope fallback — marked, not raw.
	public, envelope, sealErr := credentials.SealContactValue(
		t.Context(), nil, models.UserContactTypePushover, "org-1", "uQiRzpo4DXghDmr9QzzfQu27cmVRsG")
	r.NoError(sealErr)
	r.NotNil(envelope)
	r.False(credentials.RequiresKey(*envelope), "keyless seal is a plaintext envelope")
	r.Equal("uQiRzpo4…", public)

	contact := &models.UserContact{
		UID:             "contact-2",
		OrganizationUID: "org-1",
		Type:            models.UserContactTypePushover,
		Value:           public,
		ValuePrivate:    envelope,
	}

	value, openErr := credentials.OpenContactValue(t.Context(), nil, contact)
	r.NoError(openErr)
	r.Equal("uQiRzpo4DXghDmr9QzzfQu27cmVRsG", value)
}

func TestOpenContactValueNULLPrivatePassthrough(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	contact := &models.UserContact{
		UID:   "contact-3",
		Type:  models.UserContactTypeEmail,
		Value: "user@example.com",
	}

	value, err := credentials.OpenContactValue(t.Context(), nil, contact)
	r.NoError(err)
	r.Equal("user@example.com", value)
}

func TestOpenContactValueSealedWithoutServiceFails(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	svc, err := credentials.NewService(newKey(t), newFakeStore())
	r.NoError(err)

	envelope, sealErr := credentials.SealPlaintext(map[string]any{"auth": "x"})
	r.NoError(sealErr)

	// Resign the plaintext envelope shape out of the equation: build a real
	// sealed envelope through the service, then open with no service.
	_, sealedEnvelope, sealErr2 := credentials.SealContactValue(
		t.Context(), svc, models.UserContactTypeWebPush, "org-9",
		webpushSub(t, "https://push.example/sub-5", testAuthKey))
	r.NoError(sealErr2)

	_ = envelope
	r.True(strings.Contains(*sealedEnvelope, "AES-256-GCM"))

	contact := &models.UserContact{
		UID:             "contact-4",
		OrganizationUID: "org-9",
		Type:            models.UserContactTypeWebPush,
		Value:           "https://push.example/sub-5",
		ValuePrivate:    sealedEnvelope,
	}

	_, openErr := credentials.OpenContactValue(t.Context(), nil, contact)
	r.ErrorIs(openErr, credentials.ErrEncryptionDisabled)
}
