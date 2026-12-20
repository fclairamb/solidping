package datakey

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
)

func TestRewriteValue(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	key := newKey(t)
	set := credentials.NewDEKSet(key, nil)

	// An envelope as the previous service wrote it (no dkid).
	other := credentials.NewDEKSet(newKey(t), nil)
	_ = other

	upper := func(env string) (string, bool, error) { return "NEW:" + env, true, nil }

	// Not an object: untouched.
	out, changed, err := rewriteValue("JBSWY3DPEHPK3PXP", upper)
	r.NoError(err)
	r.False(changed)
	r.Equal("JBSWY3DPEHPK3PXP", out)

	// An object that is not JSON.
	_, changed, err = rewriteValue("{nope", upper)
	r.NoError(err)
	r.False(changed)

	// A v3 plaintext envelope holds nothing to re-encrypt.
	plain, err := credentials.SealPlaintext(map[string]any{"a": "b"})
	r.NoError(err)
	_, changed, err = rewriteValue(plain, set.Reseal)
	r.NoError(err)
	r.False(changed)

	// Nested markers, arrays and numbers survive the rewrite.
	envelope := `{"v":1,"alg":"AES-256-GCM","nonce":"AA","ct":"AA"}`
	value := `{"value":{"$sp_sealed":` + quote(envelope) + `},"n":12345678901234567890,"list":[{"sealedTemplateData":` +
		quote(envelope) + `}],"other":"text"}`

	out, changed, err = rewriteValue(value, upper)
	r.NoError(err)
	r.True(changed)
	r.Contains(out, "NEW:")
	r.Contains(out, "12345678901234567890")
	r.Contains(out, `"other":"text"`)

	// Nothing to do when fn leaves it alone.
	_, changed, err = rewriteValue(value, func(env string) (string, bool, error) { return env, false, nil })
	r.NoError(err)
	r.False(changed)

	// fn errors propagate, from a map and from an array.
	boom := errors.New("boom")
	_, _, err = rewriteValue(`{"$sp_sealed":`+quote(envelope)+`}`, func(string) (string, bool, error) { return "", false, boom })
	r.ErrorIs(err, boom)
	_, _, err = rewriteValue(`{"a":[{"$sp_sealed":`+quote(envelope)+`}]}`, func(string) (string, bool, error) { return "", false, boom })
	r.ErrorIs(err, boom)

	// Too deep: left alone.
	deep := `{"$sp_sealed":` + quote(envelope) + `}`
	for range maxEnvelopeNestingDepth + 2 {
		deep = `{"x":` + deep + `}`
	}

	_, changed, err = rewriteValue(deep, upper)
	r.NoError(err)
	r.False(changed)

	// A whole-column envelope.
	out, changed, err = rewriteValue(envelope, upper)
	r.NoError(err)
	r.True(changed)
	r.Equal("NEW:"+envelope, out)
}

func quote(text string) string {
	out := `"`

	for _, char := range text {
		if char == '"' {
			out += `\"`

			continue
		}

		out += string(char)
	}

	return out + `"`
}

func TestRewriteTLS(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	upper := func(env string) (string, bool, error) { return "X" + env, true, nil }

	out, changed, err := rewriteTLS("-----BEGIN CERTIFICATE-----", upper)
	r.NoError(err)
	r.False(changed)
	r.Equal("-----BEGIN CERTIFICATE-----", out)

	out, changed, err = rewriteTLS("$sp_tls_sealed:abc", upper)
	r.NoError(err)
	r.True(changed)
	r.Equal("$sp_tls_sealed:Xabc", out)

	_, changed, err = rewriteTLS("$sp_tls_sealed:abc", func(env string) (string, bool, error) { return env, false, nil })
	r.NoError(err)
	r.False(changed)
}

func TestScope(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	r.True(Scope{}.System())
	r.False(Scope{OrgUID: "x"}.System())
	r.Len(For(Scope{}), 7)
	r.Len(For(Scope{OrgUID: "x"}), 6)
}

func TestRotateSettlesAndNamesTheScope(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := t.Context()

	w := newWorld(ctx, t, newSQLite(t), newKey(t))
	result, err := (&Rotator{DB: w.db.DB(), Ring: w.ring, Opts: Options{Settle: time.Millisecond}}).
		Rotate(ctx, Scope{OrgUID: w.orgs[0].UID})
	r.NoError(err)
	r.Equal(w.orgs[0].UID, result.Scope)
	r.True(result.PreviousDeleted)
}

func TestRotateConcurrentPostgres(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := t.Context()

	w := newWorld(ctx, t, newPostgres(t), newKey(t))
	scope := Scope{OrgUID: w.orgs[0].UID, Name: "acme"}

	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		errs []error
	)

	for range 2 {
		wg.Go(func() {
			_, err := (&Rotator{DB: w.db.DB(), Ring: w.ring}).Rotate(ctx, scope)
			mu.Lock()
			defer mu.Unlock()
			errs = append(errs, err)
		})
	}

	wg.Wait()
	r.Equal([]error{nil, nil}, errs)

	// Whatever the interleaving, no previous key is left and everything opens.
	_, previousKey := keys(scope)
	prev, err := loadRow(ctx, w.db.DB(), scope, previousKey)
	r.NoError(err)
	r.Nil(prev)

	current, err := loadRow(ctx, w.db.DB(), scope, currentKeyOf(scope))
	r.NoError(err)
	dek, err := w.ring.UnwrapDEK(current.wrapped)
	r.NoError(err)

	w.requireReadable(ctx, t, scope, credentials.DEKID(dek))
}
