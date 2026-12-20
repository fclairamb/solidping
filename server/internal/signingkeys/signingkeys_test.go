package signingkeys_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/signingkeys"
)

func TestStaticSource(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := context.Background()
	src := signingkeys.Static([]byte("secret"))

	active, err := src.Active(ctx)
	r.NoError(err)
	r.Empty(active.KID)
	r.Equal([]byte("secret"), active.Secret)

	legacy, err := src.Lookup(ctx, "")
	r.NoError(err)
	r.Equal(active, legacy)

	_, err = src.Lookup(ctx, "other")
	r.ErrorIs(err, signingkeys.ErrUnknownKey)

	empty := signingkeys.Static(nil)

	_, err = empty.Active(ctx)
	r.ErrorIs(err, signingkeys.ErrNoKey)

	_, err = empty.Lookup(ctx, "")
	r.ErrorIs(err, signingkeys.ErrUnknownKey)
}

func TestStaticFuncReadsLive(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	value := "first"
	src := signingkeys.StaticFunc(func() string { return value })

	key, err := src.Active(context.Background())
	r.NoError(err)
	r.Equal([]byte("first"), key.Secret)

	value = "second"
	key, err = src.Active(context.Background())
	r.NoError(err)
	r.Equal([]byte("second"), key.Secret)
}

type kidSource struct{ signingkeys.Source }

func (kidSource) Active(_ context.Context) (signingkeys.Key, error) {
	return signingkeys.Key{KID: "abc123", Secret: []byte("s")}, nil
}

func (kidSource) Lookup(_ context.Context, kid string) (signingkeys.Key, error) {
	if kid == "abc123" {
		return signingkeys.Key{KID: kid, Secret: []byte("s")}, nil
	}

	return signingkeys.Key{}, signingkeys.ErrUnknownKey
}

func TestLinkFraming(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := context.Background()

	token, err := signingkeys.SignLink(ctx, kidSource{}, func(secret []byte) string { return "tok:" + string(secret) })
	r.NoError(err)
	r.Equal("abc123~tok:s", token)

	key, bare, err := signingkeys.OpenLink(ctx, kidSource{}, token)
	r.NoError(err)
	r.Equal("abc123", key.KID)
	r.Equal("tok:s", bare)

	_, _, err = signingkeys.OpenLink(ctx, kidSource{}, "zzz~tok:s")
	r.ErrorIs(err, signingkeys.ErrUnknownKey)

	// A kid-less token predates the ring: it goes to the legacy key (empty kid).
	_, _, err = signingkeys.OpenLink(ctx, kidSource{}, "tok:s")
	r.ErrorIs(err, signingkeys.ErrUnknownKey)

	legacy, bare, err := signingkeys.OpenLink(ctx, signingkeys.Static([]byte("old")), "payload.sig")
	r.NoError(err)
	r.Equal([]byte("old"), legacy.Secret)
	r.Equal("payload.sig", bare)

	r.Equal("tok", signingkeys.WrapLink("", "tok"))

	_, err = signingkeys.SignLink(ctx, signingkeys.Static(nil), func([]byte) string { return "x" })
	r.ErrorIs(err, signingkeys.ErrNoKey)
}
