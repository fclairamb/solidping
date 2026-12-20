package credentials

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

var errStore = errors.New("store down")

// rotatingStore is a DEKStore that also holds a previous data key.
type rotatingStore struct {
	mu       sync.Mutex
	current  []byte
	previous []byte
	loadErr  error
	prevErr  error
}

func (s *rotatingStore) LoadDEK(context.Context, string) ([]byte, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.loadErr != nil {
		return nil, false, s.loadErr
	}

	return s.current, s.current != nil, nil
}

func (s *rotatingStore) SaveDEK(_ context.Context, _ string, wrapped []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.current = wrapped

	return nil
}

func (s *rotatingStore) LoadPreviousDEK(context.Context, string) ([]byte, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.prevErr != nil {
		return nil, false, s.prevErr
	}

	return s.previous, s.previous != nil, nil
}

func testKey(t *testing.T) []byte {
	t.Helper()

	key, err := generateDEK()
	require.NoError(t, err)

	return key
}

func TestEnvelopesCarryDKID(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := t.Context()

	store := &rotatingStore{}
	svc, err := newService(testKey(t), store)
	r.NoError(err)

	envelope, err := svc.EncryptForOrg(ctx, "org", map[string]any{"a": "b"})
	r.NoError(err)

	dek, err := svc.ring.UnwrapDEK(store.current)
	r.NoError(err)
	r.Equal(DEKID(dek), EnvelopeDKID(envelope))
	r.True(IsDEKEnvelope(envelope))

	got, err := svc.DecryptForOrg(ctx, "org", envelope)
	r.NoError(err)
	r.Equal("b", got["a"])

	r.Empty(EnvelopeDKID("not json"))
	r.False(IsDEKEnvelope("not json"))
	r.False(IsDEKEnvelope(`{"v":3}`))
}

func TestOpenWithPreviousDataKey(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := t.Context()

	master := testKey(t)
	ring, err := NewKeyRing(master)
	r.NoError(err)

	oldDEK, newDEK := testKey(t), testKey(t)
	oldWrapped, err := ring.WrapDEK(oldDEK)
	r.NoError(err)
	newWrapped, err := ring.WrapDEK(newDEK)
	r.NoError(err)

	store := &rotatingStore{current: newWrapped, previous: oldWrapped}
	svc := newServiceWithRing(ring, store)

	body := []byte(`{"x":"1"}`)

	// Sealed before rotation existed (no dkid): current key fails, previous opens it.
	legacy, err := encryptEnvelope(oldDEK, body, "")
	r.NoError(err)
	r.Empty(EnvelopeDKID(string(legacy)))

	got, err := svc.DecryptForOrg(ctx, "org", string(legacy))
	r.NoError(err)
	r.Equal("1", got["x"])

	// Sealed without dkid under the current key.
	current, err := encryptEnvelope(newDEK, body, "")
	r.NoError(err)

	_, err = svc.DecryptForOrg(ctx, "org", string(current))
	r.NoError(err)

	// Sealed by the previous key, with its id.
	tagged, err := encryptEnvelopeDKID(oldDEK, body, "", DEKID(oldDEK))
	r.NoError(err)

	_, err = svc.DecryptForOrg(ctx, "org", string(tagged))
	r.NoError(err)

	// Sealed by a key the scope does not hold.
	stranger, err := encryptEnvelopeDKID(testKey(t), body, "", "0123456789abcdef")
	r.NoError(err)

	_, err = svc.DecryptForOrg(ctx, "org", string(stranger))
	r.ErrorIs(err, ErrDataKeyNotHeld)

	// New seals use the current key.
	fresh, err := svc.EncryptForOrg(ctx, "org", map[string]any{"x": "2"})
	r.NoError(err)
	r.Equal(DEKID(newDEK), EnvelopeDKID(fresh))
}

func TestDEKSetReseal(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	oldDEK, newDEK := testKey(t), testKey(t)
	set := NewDEKSet(newDEK, oldDEK)
	r.Equal(DEKID(newDEK), set.CurrentID())
	r.Equal(DEKID(oldDEK), set.PreviousID())
	r.Empty(set.CurrentOnly().PreviousID())

	legacy, err := encryptEnvelope(oldDEK, []byte(`{"x":"1"}`), "")
	r.NoError(err)

	out, changed, err := set.Reseal(string(legacy))
	r.NoError(err)
	r.True(changed)
	r.Equal(set.CurrentID(), EnvelopeDKID(out))

	// Already current: untouched.
	same, changed, err := set.Reseal(out)
	r.NoError(err)
	r.False(changed)
	r.Equal(out, same)

	// Plaintext v3 envelope: nothing to do.
	plain, err := SealPlaintext(map[string]any{"a": 1})
	r.NoError(err)
	_, changed, err = set.Reseal(plain)
	r.NoError(err)
	r.False(changed)

	_, _, err = set.Reseal("hello")
	r.ErrorIs(err, ErrNotEnvelope)

	// The previous key cannot be gone from under an envelope that names it.
	_, _, err = set.CurrentOnly().Reseal(string(legacy))
	r.Error(err)

	tagged, err := encryptEnvelopeDKID(oldDEK, []byte(`{}`), "", DEKID(oldDEK))
	r.NoError(err)
	_, _, err = set.CurrentOnly().Reseal(string(tagged))
	r.ErrorIs(err, ErrDataKeyNotHeld)

	// A forged ciphertext under a held id.
	forged, err := encryptEnvelopeDKID(testKey(t), []byte(`{}`), "", set.CurrentID())
	r.NoError(err)
	_, err = set.open(forged)
	r.Error(err)

	_, err = set.open([]byte("not json"))
	r.Error(err)

	r.True(IsSystemDEKKey(SystemDEKParameterKey))
	r.True(IsSystemDEKKey(SystemDEKPreviousParameterKey))
	r.False(IsSystemDEKKey(OrgDEKParameterKey))
}

func TestDEKCacheReloadsAfterTTL(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := t.Context()

	master := testKey(t)
	ring, err := NewKeyRing(master)
	r.NoError(err)

	firstDEK, secondDEK := testKey(t), testKey(t)
	first, err := ring.WrapDEK(firstDEK)
	r.NoError(err)
	second, err := ring.WrapDEK(secondDEK)
	r.NoError(err)

	store := &rotatingStore{current: first}
	svc := newServiceWithRing(ring, store)

	clock := time.Now()
	svc.now = func() time.Time { return clock }

	before, err := svc.EncryptForOrg(ctx, "org", map[string]any{"a": 1})
	r.NoError(err)
	r.Equal(DEKID(firstDEK), EnvelopeDKID(before))

	// Another process rotated the key. Within the TTL this one keeps the old one.
	store.current, store.previous = second, first

	cached, err := svc.EncryptForOrg(ctx, "org", map[string]any{"a": 1})
	r.NoError(err)
	r.Equal(DEKID(firstDEK), EnvelopeDKID(cached))

	// Past it, the new key is loaded, and the old envelope still opens.
	clock = clock.Add(DEKCacheTTL + time.Second)

	after, err := svc.EncryptForOrg(ctx, "org", map[string]any{"a": 1})
	r.NoError(err)
	r.Equal(DEKID(secondDEK), EnvelopeDKID(after))

	_, err = svc.DecryptForOrg(ctx, "org", before)
	r.NoError(err)

	// A store that is down keeps the stale set rather than failing.
	clock = clock.Add(DEKCacheTTL + time.Second)
	store.loadErr = errStore

	_, err = svc.EncryptForOrg(ctx, "org", map[string]any{"a": 1})
	r.NoError(err)

	// With nothing cached it is an error.
	_, err = newServiceWithRing(ring, store).EncryptForOrg(ctx, "other", nil)
	r.ErrorIs(err, ErrOrgKeyUnavailable)

	// A previous key that cannot be read or opened is an error too.
	store.loadErr = nil
	store.prevErr = errStore

	_, err = newServiceWithRing(ring, store).EncryptForOrg(ctx, "org", nil)
	r.ErrorIs(err, ErrOrgKeyUnavailable)

	store.prevErr = nil
	store.previous = []byte(`{"v":1,"alg":"AES-256-GCM","nonce":"AAAA","ct":"AAAA"}`)

	_, err = newServiceWithRing(ring, store).EncryptForOrg(ctx, "org", nil)
	r.ErrorIs(err, ErrOrgKeyUnavailable)
}

func TestCachedSetErrors(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	svc, err := newService(testKey(t), &rotatingStore{})
	r.NoError(err)

	_, err = svc.cachedSet("none")
	r.ErrorIs(err, ErrDEKNotLoaded)

	svc.dekCache.Store("bad", "not a cache entry")

	_, err = svc.cachedSet("bad")
	r.ErrorIs(err, ErrDEKBadType)

	_, fresh := svc.freshDEK("bad")
	r.False(fresh)
}
