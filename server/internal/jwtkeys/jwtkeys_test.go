package jwtkeys_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/jwtkeys"
)

func TestStaticSource(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := context.Background()
	src := jwtkeys.Static([]byte("secret"))

	active, err := src.Active(ctx)
	r.NoError(err)
	r.Empty(active.KID)
	r.Equal([]byte("secret"), active.Secret)

	legacy, err := src.Lookup(ctx, "")
	r.NoError(err)
	r.Equal(active, legacy)

	_, err = src.Lookup(ctx, "other")
	r.ErrorIs(err, jwtkeys.ErrUnknownKey)

	empty := jwtkeys.Static(nil)

	_, err = empty.Active(ctx)
	r.ErrorIs(err, jwtkeys.ErrNoKey)

	_, err = empty.Lookup(ctx, "")
	r.ErrorIs(err, jwtkeys.ErrUnknownKey)
}

func TestStaticFuncReadsLive(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	value := "first"
	src := jwtkeys.StaticFunc(func() string { return value })

	key, err := src.Active(context.Background())
	r.NoError(err)
	r.Equal([]byte("first"), key.Secret)

	value = "second"
	key, err = src.Active(context.Background())
	r.NoError(err)
	r.Equal([]byte("second"), key.Secret)
}

type kidSource struct{ jwtkeys.Source }

func (kidSource) Active(_ context.Context) (jwtkeys.Key, error) {
	return jwtkeys.Key{KID: "abc123", Secret: []byte("s")}, nil
}

func (kidSource) Lookup(_ context.Context, kid string) (jwtkeys.Key, error) {
	if kid == "abc123" {
		return jwtkeys.Key{KID: kid, Secret: []byte("s")}, nil
	}

	return jwtkeys.Key{}, jwtkeys.ErrUnknownKey
}

func TestLinkFraming(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := context.Background()

	token, err := jwtkeys.SignLink(ctx, kidSource{}, func(secret []byte) string { return "tok:" + string(secret) })
	r.NoError(err)
	r.Equal("abc123~tok:s", token)

	key, bare, err := jwtkeys.OpenLink(ctx, kidSource{}, token)
	r.NoError(err)
	r.Equal("abc123", key.KID)
	r.Equal("tok:s", bare)

	_, _, err = jwtkeys.OpenLink(ctx, kidSource{}, "zzz~tok:s")
	r.ErrorIs(err, jwtkeys.ErrUnknownKey)

	// A kid-less token predates the ring: it goes to the legacy key (empty kid).
	_, _, err = jwtkeys.OpenLink(ctx, kidSource{}, "tok:s")
	r.ErrorIs(err, jwtkeys.ErrUnknownKey)

	legacy, bare, err := jwtkeys.OpenLink(ctx, jwtkeys.Static([]byte("old")), "payload.sig")
	r.NoError(err)
	r.Equal([]byte("old"), legacy.Secret)
	r.Equal("payload.sig", bare)

	r.Equal("tok", jwtkeys.WrapLink("", "tok"))

	_, err = jwtkeys.SignLink(ctx, jwtkeys.Static(nil), func([]byte) string { return "x" })
	r.ErrorIs(err, jwtkeys.ErrNoKey)
}
