package incidentlinks_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/incidentlinks"
	"github.com/fclairamb/solidping/server/internal/signingkeys"
)

// ringSource is a two-key source: "k2" signs, "k1" is retired but verifies,
// "" is the legacy key, anything else is unknown.
type ringSource struct{}

func (ringSource) Active(context.Context) (signingkeys.Key, error) {
	return signingkeys.Key{KID: "k2", Secret: []byte("secret-two")}, nil
}

func (ringSource) Lookup(_ context.Context, kid string) (signingkeys.Key, error) {
	switch kid {
	case "k1":
		return signingkeys.Key{KID: "k1", Secret: []byte("secret-one")}, nil
	case "k2":
		return signingkeys.Key{KID: "k2", Secret: []byte("secret-two")}, nil
	case "":
		return signingkeys.Key{Secret: []byte("legacy")}, nil
	}

	return signingkeys.Key{}, signingkeys.ErrUnknownKey
}

type brokenSource struct{ ringSource }

func (brokenSource) Lookup(context.Context, string) (signingkeys.Key, error) {
	return signingkeys.Key{}, context.DeadlineExceeded
}

func TestAckLinkCarriesKidAndVerifies(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	exp := time.Now().Add(time.Hour)

	token, err := incidentlinks.SignAckLink(ctx, ringSource{}, "inc-1", "a@acme.test", exp)
	r.NoError(err)
	r.Contains(token, "k2"+signingkeys.LinkSeparator)

	payload, err := incidentlinks.VerifyAckLink(ctx, ringSource{}, "inc-1", token)
	r.NoError(err)
	r.Equal("a@acme.test", payload.RecipientEmail)

	// A pre-ring token (no kid) is verified with the legacy key.
	old := incidentlinks.Sign([]byte("legacy"), "inc-1", "a@acme.test", exp)
	_, err = incidentlinks.VerifyAckLink(ctx, ringSource{}, "inc-1", old)
	r.NoError(err)

	// A token of a retired key still verifies; of an unknown key, it does not.
	retired := "k1" + signingkeys.LinkSeparator + incidentlinks.Sign([]byte("secret-one"), "inc-1", "a@acme.test", exp)
	_, err = incidentlinks.VerifyAckLink(ctx, ringSource{}, "inc-1", retired)
	r.NoError(err)

	gone := "k0" + signingkeys.LinkSeparator + incidentlinks.Sign([]byte("secret-zero"), "inc-1", "a@acme.test", exp)
	_, err = incidentlinks.VerifyAckLink(ctx, ringSource{}, "inc-1", gone)
	r.ErrorIs(err, incidentlinks.ErrSignature)

	// A token signed with another key than the one it names is a bad signature.
	forged := "k1" + signingkeys.LinkSeparator + incidentlinks.Sign([]byte("secret-two"), "inc-1", "a@acme.test", exp)
	_, err = incidentlinks.VerifyAckLink(ctx, ringSource{}, "inc-1", forged)
	r.ErrorIs(err, incidentlinks.ErrSignature)

	// A source that fails is not a signature error.
	_, err = incidentlinks.VerifyAckLink(ctx, brokenSource{}, "inc-1", token)
	r.Error(err)
	r.NotErrorIs(err, incidentlinks.ErrSignature)

	// No key: no token, no URL.
	_, err = incidentlinks.SignAckLink(ctx, signingkeys.Static(nil), "inc-1", "a@acme.test", exp)
	r.ErrorIs(err, signingkeys.ErrNoKey)
	r.Empty(incidentlinks.AckLinkURL(ctx, signingkeys.Static(nil), "https://x.test", "acme", "inc-1", "a@acme.test", exp))
	r.Empty(incidentlinks.AckLinkURL(ctx, ringSource{}, "", "acme", "inc-1", "a@acme.test", exp))

	url := incidentlinks.AckLinkURL(ctx, ringSource{}, "https://x.test/", "acme", "inc-1", "a@acme.test", exp)
	r.Contains(url, "https://x.test/api/v1/orgs/acme/incidents/inc-1/ack?token=k2~")
}

func TestUnsubscribeAndMattermostLinks(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	exp := time.Now().Add(time.Hour)

	token, err := incidentlinks.SignUnsubscribeLink(ctx, ringSource{}, "acme", "a@acme.test", "chk", exp)
	r.NoError(err)

	payload, err := incidentlinks.VerifyUnsubscribeLink(ctx, ringSource{}, token)
	r.NoError(err)
	r.Equal("chk", payload.CheckUID)

	old := incidentlinks.SignUnsubscribe([]byte("legacy"), "acme", "a@acme.test", "", exp)
	_, err = incidentlinks.VerifyUnsubscribeLink(ctx, ringSource{}, old)
	r.NoError(err)

	_, err = incidentlinks.VerifyUnsubscribeLink(ctx, ringSource{}, "k0~"+old)
	r.ErrorIs(err, incidentlinks.ErrSignature)

	mm, err := incidentlinks.SignMattermostActionLink(ctx, ringSource{}, "org", "inc", "int", "ack", exp)
	r.NoError(err)

	action, err := incidentlinks.VerifyMattermostActionLink(ctx, ringSource{}, mm)
	r.NoError(err)
	r.NoError(action.Validate("org", "inc", "int", "ack"))

	_, err = incidentlinks.VerifyMattermostActionLink(ctx, ringSource{}, "k0~"+mm)
	r.Error(err)

	_, err = incidentlinks.SignUnsubscribeLink(ctx, signingkeys.Static(nil), "acme", "a@acme.test", "", exp)
	r.Error(err)
}

func TestStatusSubscriberLinkExpiresAndKeepsLegacyShape(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()

	token, err := incidentlinks.SignStatusSubscriberLink(ctx, ringSource{}, "page", "sub",
		time.Now().Add(incidentlinks.StatusSubscriberTokenTTL))
	r.NoError(err)

	page, sub, err := incidentlinks.VerifyStatusSubscriberLink(ctx, ringSource{}, token)
	r.NoError(err)
	r.Equal("page", page)
	r.Equal("sub", sub)

	// Past its expiry the link is ErrExpired, and still names its subscriber so
	// the landing page can offer a fresh one.
	expired, err := incidentlinks.SignStatusSubscriberLink(ctx, ringSource{}, "page", "sub",
		time.Now().Add(-time.Hour))
	r.NoError(err)

	page, sub, err = incidentlinks.VerifyStatusSubscriberLink(ctx, ringSource{}, expired)
	r.ErrorIs(err, incidentlinks.ErrExpired)
	r.Equal("page", page)
	r.Equal("sub", sub)

	// A pre-ring link has no expiry and no kid: it is verified with the legacy key.
	legacy := incidentlinks.SignStatusSubscriberUnsubscribe([]byte("legacy"), "page", "sub")
	page, sub, err = incidentlinks.VerifyStatusSubscriberLink(ctx, ringSource{}, legacy)
	r.NoError(err)
	r.Equal("page", page)
	r.Equal("sub", sub)

	// Tampered, unknown key, wrong purpose.
	_, _, err = incidentlinks.VerifyStatusSubscriberLink(ctx, ringSource{}, "k0~"+legacy)
	r.ErrorIs(err, incidentlinks.ErrSignature)

	ack := incidentlinks.Sign([]byte("legacy"), "inc", "a@acme.test", time.Now().Add(time.Hour))
	_, _, err = incidentlinks.VerifyStatusSubscriberLink(ctx, ringSource{}, ack)
	r.ErrorIs(err, incidentlinks.ErrPurposeMismatch)

	_, err = incidentlinks.SignStatusSubscriberLink(ctx, signingkeys.Static(nil), "p", "s", time.Now())
	r.Error(err)
}
