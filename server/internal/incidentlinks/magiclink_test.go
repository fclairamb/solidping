package incidentlinks_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/incidentlinks"
)

func TestSignVerifyRoundTrip(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	secret := []byte("top-secret-key")
	incidentUID := "inc-123"
	email := "alice@example.com"
	exp := time.Now().Add(time.Hour)

	token := incidentlinks.Sign(secret, incidentUID, email, exp)
	r.NotEmpty(token)
	r.Contains(token, ".") // payload.sig

	payload, err := incidentlinks.Verify(secret, incidentUID, token)
	r.NoError(err)
	r.Equal(incidentUID, payload.IncidentUID)
	r.Equal(email, payload.RecipientEmail)
	r.WithinDuration(exp, payload.Expiry, time.Second)
}

func TestVerifyRejectsWrongSecret(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	token := incidentlinks.Sign([]byte("secret-a"), "inc", "u@x", time.Now().Add(time.Hour))

	_, err := incidentlinks.Verify([]byte("secret-b"), "inc", token)
	r.ErrorIs(err, incidentlinks.ErrSignature)
}

func TestVerifyRejectsExpired(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	secret := []byte("k")
	token := incidentlinks.Sign(secret, "inc", "u@x", time.Now().Add(-time.Minute))

	_, err := incidentlinks.Verify(secret, "inc", token)
	r.ErrorIs(err, incidentlinks.ErrExpired)
}

func TestVerifyRejectsIncidentMismatch(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	secret := []byte("k")
	token := incidentlinks.Sign(secret, "inc-A", "u@x", time.Now().Add(time.Hour))

	_, err := incidentlinks.Verify(secret, "inc-B", token)
	r.ErrorIs(err, incidentlinks.ErrIncidentMismatch)
}

func TestVerifyRejectsMalformed(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	secret := []byte("k")

	for _, bad := range []string{"", "no-dot", "one.two.three", strings.Repeat("!", 8) + "." + strings.Repeat("!", 8)} {
		_, err := incidentlinks.Verify(secret, "inc", bad)
		r.ErrorIs(err, incidentlinks.ErrMalformed, "input=%q", bad)
	}
}

// --- Unsubscribe token tests (D4) ---

func TestSignVerifyUnsubscribeRoundTrip(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	secret := []byte("top-secret-key")
	orgSlug := "acme"
	email := "alice@example.com"
	checkUID := "check-123"
	exp := time.Now().Add(90 * 24 * time.Hour)

	token := incidentlinks.SignUnsubscribe(secret, orgSlug, email, checkUID, exp)
	r.NotEmpty(token)
	r.Contains(token, ".")

	payload, err := incidentlinks.VerifyUnsubscribe(secret, token)
	r.NoError(err)
	r.Equal(orgSlug, payload.OrgSlug)
	r.Equal(email, payload.Email)
	r.Equal(checkUID, payload.CheckUID)
	r.WithinDuration(exp, payload.Expiry, time.Second)
}

func TestSignVerifyUnsubscribeRoundTrip_OrgWide(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	secret := []byte("k")

	// Empty checkUID means "all checks in the org" — the org-wide scope.
	token := incidentlinks.SignUnsubscribe(secret, "acme", "alice@example.com", "", time.Now().Add(time.Hour))

	payload, err := incidentlinks.VerifyUnsubscribe(secret, token)
	r.NoError(err)
	r.Empty(payload.CheckUID, "empty check UID means org-wide scope")
}

func TestVerifyUnsubscribeRejectsWrongSecret(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	token := incidentlinks.SignUnsubscribe([]byte("secret-a"), "acme", "u@x", "", time.Now().Add(time.Hour))

	_, err := incidentlinks.VerifyUnsubscribe([]byte("secret-b"), token)
	r.ErrorIs(err, incidentlinks.ErrSignature)
}

func TestVerifyUnsubscribeRejectsExpired(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	secret := []byte("k")
	token := incidentlinks.SignUnsubscribe(secret, "acme", "u@x", "", time.Now().Add(-time.Minute))

	_, err := incidentlinks.VerifyUnsubscribe(secret, token)
	r.ErrorIs(err, incidentlinks.ErrExpired)
}

func TestVerifyUnsubscribeRejectsMalformed(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	secret := []byte("k")

	for _, bad := range []string{"", "no-dot", "one.two.three", strings.Repeat("!", 8) + "." + strings.Repeat("!", 8)} {
		_, err := incidentlinks.VerifyUnsubscribe(secret, bad)
		r.ErrorIs(err, incidentlinks.ErrMalformed, "input=%q", bad)
	}
}

// --- Purpose separation (spec acceptance criterion 5) ---
//
// A real security property: an ack token must never verify as an
// unsubscribe token, and an unsubscribe token must never verify as an ack
// token — even though both are HMAC-signed with the same secret and share
// the same wire framing (base64(payload).base64(sig)). Both directions are
// tested explicitly below.

func TestPurposeSeparation_AckTokenRejectedByVerifyUnsubscribe(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	secret := []byte("shared-secret")

	// A validly-signed ack token …
	ackToken := incidentlinks.Sign(secret, "inc-123", "alice@example.com", time.Now().Add(time.Hour))

	// … must be rejected by the unsubscribe verifier, with the specific
	// ErrPurposeMismatch sentinel (not just "some error") so the handler can
	// map it to the right response.
	_, err := incidentlinks.VerifyUnsubscribe(secret, ackToken)
	r.ErrorIs(err, incidentlinks.ErrPurposeMismatch,
		"an ack token must never be usable as an unsubscribe token")
}

func TestPurposeSeparation_UnsubscribeTokenRejectedByVerify(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	secret := []byte("shared-secret")

	// A validly-signed unsubscribe token …
	unsubToken := incidentlinks.SignUnsubscribe(secret, "acme", "alice@example.com", "check-1", time.Now().Add(time.Hour))

	// … must be rejected by the ack verifier, with ErrPurposeMismatch.
	_, err := incidentlinks.Verify(secret, "inc-123", unsubToken)
	r.ErrorIs(err, incidentlinks.ErrPurposeMismatch,
		"an unsubscribe token must never be usable as an ack token")
}

// TestPurposeSeparation_BothTokensStillVerifyForTheirOwnPurpose is a sanity
// companion to the two rejection tests above — confirms the mismatch checks
// don't accidentally reject legitimate same-purpose verification too (i.e.
// the fix isn't "reject everything").
func TestPurposeSeparation_BothTokensStillVerifyForTheirOwnPurpose(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	secret := []byte("shared-secret")
	exp := time.Now().Add(time.Hour)

	ackToken := incidentlinks.Sign(secret, "inc-123", "alice@example.com", exp)
	_, err := incidentlinks.Verify(secret, "inc-123", ackToken)
	r.NoError(err)

	unsubToken := incidentlinks.SignUnsubscribe(secret, "acme", "alice@example.com", "check-1", exp)
	_, err = incidentlinks.VerifyUnsubscribe(secret, unsubToken)
	r.NoError(err)
}

func TestAckURL(t *testing.T) {
	t.Parallel()

	secret := []byte("top-secret-key")
	exp := time.Now().Add(incidentlinks.AckTokenTTL)

	t.Run("composes a verifiable link", func(t *testing.T) {
		t.Parallel()

		r := require.New(t)

		link := incidentlinks.AckURL("https://solidping.example/", "acme", "inc-123", "alice@acme.com", secret, exp)

		const prefix = "https://solidping.example/api/v1/orgs/acme/incidents/inc-123/ack?token="
		r.True(strings.HasPrefix(link, prefix), link)

		payload, err := incidentlinks.Verify(secret, "inc-123", strings.TrimPrefix(link, prefix))
		r.NoError(err)
		r.Equal("alice@acme.com", payload.RecipientEmail)
	})

	cases := []struct {
		name                                     string
		baseURL, orgSlug, incidentUID, recipient string
		secret                                   []byte
	}{
		{"no base URL", "", "acme", "inc-123", "alice@acme.com", secret},
		{"base URL is only a slash", "/", "acme", "inc-123", "alice@acme.com", secret},
		{"no org slug", "https://solidping.example", "", "inc-123", "alice@acme.com", secret},
		{"no incident", "https://solidping.example", "acme", "", "alice@acme.com", secret},
		{"no recipient", "https://solidping.example", "acme", "inc-123", "", secret},
		{"no secret", "https://solidping.example", "acme", "inc-123", "alice@acme.com", nil},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Empty(t, incidentlinks.AckURL(tc.baseURL, tc.orgSlug, tc.incidentUID, tc.recipient, tc.secret, exp))
		})
	}
}

// --- Mattermost action token tests ---

func TestSignVerifyMattermostActionRoundTrip(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	secret := []byte("top-secret-key")
	exp := time.Now().Add(incidentlinks.MattermostActionTTL)

	token := incidentlinks.SignMattermostAction(secret, "org-1", "inc-1", "conn-1", "ack", exp)
	r.NotEmpty(token)

	payload, err := incidentlinks.VerifyMattermostAction(secret, token)
	r.NoError(err)
	r.Equal("org-1", payload.OrgUID)
	r.Equal("inc-1", payload.IncidentUID)
	r.Equal("conn-1", payload.IntegrationUID)
	r.Equal("ack", payload.Action)
	r.WithinDuration(exp, payload.Expiry, time.Second)
}

func TestMattermostActionValidate(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	payload := &incidentlinks.MattermostActionTokenPayload{
		OrgUID: "org-1", IncidentUID: "inc-1", IntegrationUID: "conn-1", Action: "ack",
	}

	r.NoError(payload.Validate("org-1", "inc-1", "conn-1", "ack"))
	r.ErrorIs(payload.Validate("other", "inc-1", "conn-1", "ack"), incidentlinks.ErrOrganizationMismatch)
	r.ErrorIs(payload.Validate("org-1", "inc-2", "conn-1", "ack"), incidentlinks.ErrIncidentMismatch)
	r.ErrorIs(payload.Validate("org-1", "inc-1", "conn-2", "ack"), incidentlinks.ErrIntegrationMismatch)
	r.ErrorIs(payload.Validate("org-1", "inc-1", "conn-1", "snooze"), incidentlinks.ErrActionMismatch)
}

func TestVerifyMattermostActionRejectsWrongSecret(t *testing.T) {
	t.Parallel()

	token := incidentlinks.SignMattermostAction(
		[]byte("secret-a"), "org-1", "inc-1", "conn-1", "ack", time.Now().Add(time.Hour),
	)

	_, err := incidentlinks.VerifyMattermostAction([]byte("secret-b"), token)
	require.ErrorIs(t, err, incidentlinks.ErrSignature)
}

func TestVerifyMattermostActionRejectsExpired(t *testing.T) {
	t.Parallel()

	secret := []byte("k")
	token := incidentlinks.SignMattermostAction(
		secret, "org-1", "inc-1", "conn-1", "ack", time.Now().Add(-time.Minute),
	)

	_, err := incidentlinks.VerifyMattermostAction(secret, token)
	require.ErrorIs(t, err, incidentlinks.ErrExpired)
}

func TestVerifyMattermostActionRejectsCrossPurposeToken(t *testing.T) {
	t.Parallel()

	secret := []byte("k")
	ackToken := incidentlinks.Sign(secret, "inc-1", "alice@example.com", time.Now().Add(time.Hour))

	_, err := incidentlinks.VerifyMattermostAction(secret, ackToken)
	require.ErrorIs(t, err, incidentlinks.ErrPurposeMismatch)
}

// --- status-page subscriber unsubscribe tokens (purpose "spsub", no expiry) ---

func TestSignVerifyStatusSubscriberUnsubscribeRoundTrip(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	secret := []byte("spsub-secret")

	token := incidentlinks.SignStatusSubscriberUnsubscribe(secret, "page-1", "sub-1")
	r.NotEmpty(token)
	r.Contains(token, ".")
	r.NotContains(token, "|") // payload is base64

	pageUID, subUID, err := incidentlinks.VerifyStatusSubscriberUnsubscribe(secret, token)
	r.NoError(err)
	r.Equal("page-1", pageUID)
	r.Equal("sub-1", subUID)

	// Deterministic: the same page + subscriber always produce the same token,
	// so every mail of one subscription carries the same link.
	again := incidentlinks.SignStatusSubscriberUnsubscribe(secret, "page-1", "sub-1")
	r.Equal(token, again)
}

func TestVerifyStatusSubscriberUnsubscribeNoExpiryFieldAccepted(t *testing.T) {
	t.Parallel()

	// The payload deliberately has NO trailing exp field; the verifier must
	// accept it indefinitely (until the secret rotates).
	secret := []byte("spsub-secret")
	token := incidentlinks.SignStatusSubscriberUnsubscribe(secret, "p", "s")

	for range 2 {
		_, _, err := incidentlinks.VerifyStatusSubscriberUnsubscribe(secret, token)
		require.NoError(t, err)
	}
}

func TestVerifyStatusSubscriberUnsubscribeRejectsWrongSecret(t *testing.T) {
	t.Parallel()

	token := incidentlinks.SignStatusSubscriberUnsubscribe([]byte("k1"), "p", "s")

	_, _, err := incidentlinks.VerifyStatusSubscriberUnsubscribe([]byte("k2"), token)
	require.ErrorIs(t, err, incidentlinks.ErrSignature)
}

func TestVerifyStatusSubscriberUnsubscribeRejectsTampered(t *testing.T) {
	t.Parallel()

	secret := []byte("spsub-secret")
	token := incidentlinks.SignStatusSubscriberUnsubscribe(secret, "page-1", "sub-1")

	// Swap the subscriber UID inside the payload: same shape, new signature
	// needed, so verification must fail (not "malformed").
	forged := "c3BzdWJ8cGFnZS0xfHN1Yi0y" + token[strings.LastIndex(token, "."):]

	_, _, err := incidentlinks.VerifyStatusSubscriberUnsubscribe(secret, forged)
	require.ErrorIs(t, err, incidentlinks.ErrSignature)
}

func TestVerifyStatusSubscriberUnsubscribeRejectsMalformed(t *testing.T) {
	t.Parallel()

	secret := []byte("spsub-secret")

	for _, bad := range []string{"", "nonsense", "a.b.c", "not-base64.!!!"} {
		_, _, err := incidentlinks.VerifyStatusSubscriberUnsubscribe(secret, bad)
		require.ErrorIs(t, err, incidentlinks.ErrMalformed, "token %q", bad)
	}
}

// Cross-purpose rejection, both directions: the "spsub" verifier must refuse
// an ack and an org-unsubscribe token (PURPOSE mismatch, not malformed —
// every verifier checks the leading segment before anything else), and the
// ack / unsubscribe verifiers must refuse an spsub token.
func TestPurposeSeparation_SpsubTokenRejectedByOtherVerifiers(t *testing.T) {
	t.Parallel()

	secret := []byte("k")
	token := incidentlinks.SignStatusSubscriberUnsubscribe(secret, "p", "s")

	_, err := incidentlinks.Verify(secret, "inc-1", token)
	require.ErrorIs(t, err, incidentlinks.ErrPurposeMismatch)

	_, err = incidentlinks.VerifyUnsubscribe(secret, token)
	require.ErrorIs(t, err, incidentlinks.ErrPurposeMismatch)
}

func TestPurposeSeparation_AckAndUnsubTokensRejectedBySpsubVerifier(t *testing.T) {
	t.Parallel()

	secret := []byte("k")

	ackToken := incidentlinks.Sign(secret, "inc-1", "alice@example.com", time.Now().Add(time.Hour))
	_, _, err := incidentlinks.VerifyStatusSubscriberUnsubscribe(secret, ackToken)
	require.ErrorIs(t, err, incidentlinks.ErrPurposeMismatch)

	unsubToken := incidentlinks.SignUnsubscribe(
		secret, "org", "alice@example.com", "", time.Now().Add(time.Hour))
	_, _, err = incidentlinks.VerifyStatusSubscriberUnsubscribe(secret, unsubToken)
	require.ErrorIs(t, err, incidentlinks.ErrPurposeMismatch)
}
