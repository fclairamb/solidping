package signingring_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/postgres"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/signingkeys"
	"github.com/fclairamb/solidping/server/internal/signingring"
)

const (
	retention      = 365 * 24 * time.Hour
	embeddedPGPort = 5498
)

func newSQLite(t *testing.T) db.Service {
	t.Helper()

	svc, err := sqlite.New(t.Context(), sqlite.Config{InMemory: true})
	require.NoError(t, err)
	require.NoError(t, svc.Initialize(t.Context()))
	t.Cleanup(func() { _ = svc.Close() })

	return svc
}

// fakeClock is a settable clock shared by a ring and the test.
type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.now
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.now = c.now.Add(d)
}

func newRing(t *testing.T, store db.Service) (*signingring.Ring, *fakeClock) {
	t.Helper()

	clock := &fakeClock{now: time.Now().UTC().Truncate(time.Second)}
	ring := signingring.New(store, models.SigningKeyTypeLink, retention)
	ring.SetClock(clock.Now)

	return ring, clock
}

func TestBootstrapCreatesOneActiveKey(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	store := newSQLite(t)
	ring, _ := newRing(t, store)

	r.NoError(ring.Bootstrap(ctx, ""))
	r.NoError(ring.Bootstrap(ctx, ""))

	infos, err := ring.List(ctx)
	r.NoError(err)
	r.Len(infos, 1)
	r.True(infos[0].Active)
	r.Nil(infos[0].Source, "a generated key has no source")
	r.Equal(string(models.SigningKeyTypeLink), infos[0].Type)
	r.Nil(infos[0].RetiredAt)
	r.Nil(infos[0].VerifyUntil)

	active, err := ring.Active(ctx)
	r.NoError(err)
	r.Equal(infos[0].KID, active.KID)

	found, err := ring.Lookup(ctx, active.KID)
	r.NoError(err)
	r.Equal(active, found)

	_, err = ring.Lookup(ctx, "nope")
	r.ErrorIs(err, signingkeys.ErrUnknownKey)

	// No legacy key: a kid-less (pre-ring) token has nothing to verify with.
	_, err = ring.Lookup(ctx, "")
	r.ErrorIs(err, signingkeys.ErrUnknownKey)
}

func TestBootstrapImportsLegacyOnceAsRetiredKey(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	store := newSQLite(t)
	ring, clock := newRing(t, store)

	r.NoError(ring.Bootstrap(ctx, "legacy-secret"))
	r.NoError(ring.Bootstrap(ctx, "legacy-secret"))

	infos, err := ring.List(ctx)
	r.NoError(err)
	r.Len(infos, 2)

	var legacyInfo signingring.Info

	for _, info := range infos {
		if info.Source != nil && *info.Source == models.SigningKeySourceImportedEnv {
			legacyInfo = info
		}
	}

	r.False(legacyInfo.Active)
	r.NotNil(legacyInfo.RetiredAt)
	r.NotNil(legacyInfo.VerifyUntil)
	r.WithinDuration(clock.Now().Add(signingring.LegacyRetention), *legacyInfo.VerifyUntil, time.Second)

	// A kid-less token is verified with the legacy key, and the ring signs with
	// a generated one.
	legacy, err := ring.Lookup(ctx, "")
	r.NoError(err)
	r.Equal([]byte("legacy-secret"), legacy.Secret)

	active, err := ring.Active(ctx)
	r.NoError(err)
	r.NotEqual([]byte("legacy-secret"), active.Secret)
	r.NotEmpty(active.KID)

	// The legacy key stops verifying past verify_until.
	clock.Advance(signingring.LegacyRetention + time.Hour)

	_, err = ring.Lookup(ctx, "")
	r.ErrorIs(err, signingkeys.ErrUnknownKey)
}

func TestLegacyImportedLazily(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	store := newSQLite(t)
	ring, _ := newRing(t, store)

	// No legacy source: nothing to import.
	_, err := ring.Lookup(ctx, "")
	r.ErrorIs(err, signingkeys.ErrUnknownKey)

	secret := ""
	ring.SetLegacySource(func() string { return secret })

	_, err = ring.Lookup(ctx, "")
	r.ErrorIs(err, signingkeys.ErrUnknownKey)

	secret = "late-secret"

	key, err := ring.Lookup(ctx, "")
	r.NoError(err)
	r.Equal([]byte("late-secret"), key.Secret)
}

func TestRotateKeepsRetiredKeyVerifying(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	store := newSQLite(t)
	ring, clock := newRing(t, store)
	r.NoError(ring.Bootstrap(ctx, ""))

	before, err := ring.Active(ctx)
	r.NoError(err)

	kid, err := ring.Rotate(ctx)
	r.NoError(err)
	r.NotEqual(before.KID, kid)

	after, err := ring.Active(ctx)
	r.NoError(err)
	r.Equal(kid, after.KID)

	// The old key still verifies until verify_until, then is rejected.
	old, err := ring.Lookup(ctx, before.KID)
	r.NoError(err)
	r.Equal(before.Secret, old.Secret)

	infos, err := ring.List(ctx)
	r.NoError(err)

	for _, info := range infos {
		if info.KID == before.KID {
			r.False(info.Active)
			r.NotNil(info.VerifyUntil)
			r.WithinDuration(clock.Now().Add(retention), *info.VerifyUntil, time.Second)
		}
	}

	clock.Advance(retention + time.Hour)

	_, err = ring.Lookup(ctx, before.KID)
	r.ErrorIs(err, signingkeys.ErrUnknownKey)

	// The cleanup deletes it; the active key stays.
	_, deleted, err := ring.Maintain(ctx, 0)
	r.NoError(err)
	r.Equal(1, deleted)

	infos, err = ring.List(ctx)
	r.NoError(err)
	r.Len(infos, 1)
	r.Equal(kid, infos[0].KID)
}

func TestMaintainRotatesWhenDue(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	store := newSQLite(t)
	ring, clock := newRing(t, store)
	r.NoError(ring.Bootstrap(ctx, ""))

	first, err := ring.Active(ctx)
	r.NoError(err)

	rotated, _, err := ring.Maintain(ctx, 30*24*time.Hour)
	r.NoError(err)
	r.False(rotated, "a young key is not rotated")

	clock.Advance(31 * 24 * time.Hour)

	rotated, _, err = ring.Maintain(ctx, 30*24*time.Hour)
	r.NoError(err)
	r.True(rotated)

	second, err := ring.Active(ctx)
	r.NoError(err)
	r.NotEqual(first.KID, second.KID)

	// 0 turns the rotation off.
	clock.Advance(400 * 24 * time.Hour)

	rotated, _, err = ring.Maintain(ctx, 0)
	r.NoError(err)
	r.False(rotated)
}

func TestRevoke(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	store := newSQLite(t)
	ring, _ := newRing(t, store)
	r.NoError(ring.Bootstrap(ctx, ""))

	r.ErrorIs(ring.Revoke(ctx, "unknown"), signingring.ErrKeyNotFound)

	first, err := ring.Active(ctx)
	r.NoError(err)

	// Revoking the active key creates its successor first.
	r.NoError(ring.Revoke(ctx, first.KID))

	_, err = ring.Lookup(ctx, first.KID)
	r.ErrorIs(err, signingkeys.ErrUnknownKey)

	second, err := ring.Active(ctx)
	r.NoError(err)
	r.NotEqual(first.KID, second.KID)

	// Revoking a retired key deletes only it.
	third, err := ring.Rotate(ctx)
	r.NoError(err)
	r.NoError(ring.Revoke(ctx, second.KID))

	infos, err := ring.List(ctx)
	r.NoError(err)
	r.Len(infos, 1)
	r.Equal(third, infos[0].KID)
}

// TestOtherInstanceRotationIsPickedUp covers the shared cache rule: a kid this
// instance does not know triggers a reload, so a rotation done elsewhere is seen
// without a restart.
func TestOtherInstanceRotationIsPickedUp(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	store := newSQLite(t)
	one, clock := newRing(t, store)
	other, _ := newRing(t, store)
	other.SetClock(clock.Now)
	r.NoError(one.Bootstrap(ctx, ""))

	_, err := other.Active(ctx)
	r.NoError(err)

	kid, err := one.Rotate(ctx)
	r.NoError(err)

	key, err := other.Lookup(ctx, kid)
	r.NoError(err)
	r.Equal(kid, key.KID)

	// A kid that exists nowhere reloads at most once a second.
	_, err = other.Lookup(ctx, "ghost")
	r.ErrorIs(err, signingkeys.ErrUnknownKey)

	_, err = other.Lookup(ctx, "ghost")
	r.ErrorIs(err, signingkeys.ErrUnknownKey)

	// A revocation done elsewhere is seen within the cache TTL.
	r.NoError(one.Revoke(ctx, kid))
	clock.Advance(2 * time.Minute)

	_, err = other.Lookup(ctx, kid)
	r.ErrorIs(err, signingkeys.ErrUnknownKey)
}

// failingStore fails every call after the first n.
type failingStore struct {
	signingring.Store
	failList bool
}

func (f *failingStore) ListSigningKeys(ctx context.Context) ([]*models.SigningKey, error) {
	if f.failList {
		return nil, context.DeadlineExceeded
	}

	return f.Store.ListSigningKeys(ctx)
}

func TestStoreErrors(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	store := &failingStore{Store: newSQLite(t), failList: true}
	ring := signingring.New(store, models.SigningKeyTypeSession, retention)

	r.Error(ring.Bootstrap(ctx, ""))

	_, err := ring.Active(ctx)
	r.Error(err)

	_, err = ring.Lookup(ctx, "x")
	r.Error(err)

	_, err = ring.List(ctx)
	r.Error(err)

	_, err = ring.Rotate(ctx)
	r.Error(err)

	r.Error(ring.Revoke(ctx, "x"))

	_, _, err = ring.Maintain(ctx, time.Hour)
	r.Error(err)

	// A ring that loaded keeps serving its cache when a refresh fails.
	store.failList = false
	r.NoError(ring.Bootstrap(ctx, ""))

	active, err := ring.Active(ctx)
	r.NoError(err)

	store.failList = true

	ring.SetClock(func() time.Time { return time.Now().Add(time.Hour) })

	cached, err := ring.Active(ctx)
	r.NoError(err)
	r.Equal(active, cached)
	r.Equal(retention, ring.Retention())
}

// TestInstancesStartedTogetherConverge is the concurrency requirement: many
// instances bootstrapping one empty database end with a single active key.
func runConvergence(t *testing.T, store db.Service) {
	t.Helper()

	r := require.New(t)
	ctx := t.Context()

	const instances = 8

	var wg sync.WaitGroup

	errs := make(chan error, instances)

	for range instances {
		wg.Add(1)

		go func() {
			defer wg.Done()

			errs <- signingring.New(store, models.SigningKeyTypeSession, retention).Bootstrap(ctx, "")
		}()
	}

	wg.Wait()
	close(errs)

	for err := range errs {
		r.NoError(err)
	}

	keys, err := store.ListSigningKeys(ctx)
	r.NoError(err)

	active := 0

	for _, key := range keys {
		if key.Active() {
			active++
		}
	}

	r.Equal(1, active, "exactly one active key")
}

func TestInstancesStartedTogetherConvergeSQLite(t *testing.T) {
	t.Parallel()
	runConvergence(t, newSQLite(t))
}

func TestInstancesStartedTogetherConvergePostgres(t *testing.T) { //nolint:paralleltest // shares process-global state
	if testing.Short() {
		t.Skip("embedded postgres: non-short only")
	}

	store, err := postgres.NewEmbedded(t.Context(), "signingring", embeddedPGPort, false, "", false, 0)
	require.NoError(t, err)
	require.NoError(t, store.Initialize(t.Context()))
	t.Cleanup(func() { _ = store.Close() })

	runConvergence(t, store)

	// Concurrent rotations also leave exactly one active key.
	var wg sync.WaitGroup

	ring := signingring.New(store, models.SigningKeyTypeSession, retention)
	require.NoError(t, ring.Bootstrap(t.Context(), ""))

	for range 6 {
		wg.Add(1)

		go func() {
			defer wg.Done()

			_, _ = ring.Rotate(t.Context())
		}()
	}

	wg.Wait()

	keys, err := store.ListSigningKeys(t.Context())
	require.NoError(t, err)

	active := 0

	for _, key := range keys {
		if key.Active() {
			active++
		}
	}

	require.Equal(t, 1, active)
}

// faultyStore fails the write paths on demand.
type faultyStore struct {
	signingring.Store
	failCreate, failRotate, failDelete, failExpired bool
	failListAfterDelete                             bool
}

var errFault = context.DeadlineExceeded

func (f *faultyStore) CreateSigningKey(ctx context.Context, key *models.SigningKey) error {
	if f.failCreate {
		return errFault
	}

	return f.Store.CreateSigningKey(ctx, key)
}

func (f *faultyStore) RotateSigningKey(
	ctx context.Context, next *models.SigningKey, now, verifyUntil time.Time,
) error {
	if f.failRotate {
		return errFault
	}

	return f.Store.RotateSigningKey(ctx, next, now, verifyUntil)
}

func (f *faultyStore) DeleteSigningKey(ctx context.Context, kid string) (bool, error) {
	if f.failDelete {
		return false, errFault
	}

	return f.Store.DeleteSigningKey(ctx, kid)
}

func (f *faultyStore) DeleteExpiredSigningKeys(ctx context.Context, now time.Time) (int, error) {
	if f.failExpired {
		return 0, errFault
	}

	deleted, err := f.Store.DeleteExpiredSigningKeys(ctx, now)
	if f.failListAfterDelete {
		f.Store = &failingStore{Store: f.Store, failList: true}
	}

	return deleted, err
}

func TestWriteErrors(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()

	// Creating the first key fails.
	store := &faultyStore{Store: newSQLite(t), failCreate: true}
	ring := signingring.New(store, models.SigningKeyTypeSession, retention)
	r.Error(ring.Bootstrap(ctx, ""))

	// Importing the legacy secret fails.
	r.Error(ring.Bootstrap(ctx, "legacy-secret"))

	// The lazy legacy import fails: the lookup stays unknown.
	lazy := signingring.New(store, models.SigningKeyTypeSession, retention)
	lazy.SetLegacySource(func() string { return "legacy-secret" })

	_, err := lazy.Lookup(ctx, "")
	r.ErrorIs(err, signingkeys.ErrUnknownKey)

	// Rotation, revocation of the active key and the maintenance rotation fail.
	store.failCreate = false
	r.NoError(ring.Bootstrap(ctx, ""))

	store.failRotate = true

	infos, err := ring.List(ctx)
	r.NoError(err)
	r.Len(infos, 1)

	r.Error(ring.Revoke(ctx, infos[0].KID))

	_, _, err = ring.Maintain(ctx, time.Nanosecond)
	r.Error(err)

	// Revoking a retired key fails on the delete.
	store.failRotate = false
	_, err = ring.Rotate(ctx)
	r.NoError(err)

	store.failDelete = true
	r.Error(ring.Revoke(ctx, infos[0].KID))

	// The expiry sweep fails, then its reload fails.
	store.failExpired = true
	_, _, err = ring.Maintain(ctx, 0)
	r.Error(err)

	store.failExpired = false
	store.failListAfterDelete = true

	clock := &fakeClock{now: time.Now().UTC().Add(2 * retention)}
	ring.SetClock(clock.Now)

	_, deleted, err := ring.Maintain(ctx, 0)
	r.Error(err)
	r.Positive(deleted)
}

var errStoreDown = errors.New("database unavailable")

// failingListStore fails the key listing with err when it is set.
type failingListStore struct {
	db.Service

	err error
}

func (s *failingListStore) ListSigningKeys(ctx context.Context) ([]*models.SigningKey, error) {
	if s.err != nil {
		return nil, s.err
	}

	return s.Service.ListSigningKeys(ctx)
}

// TestRefreshOnCanceledRequestIsNotLogged: a refresh cut short by a client that
// went away keeps the cached keys without a warning. A database failure warns.
//
//nolint:paralleltest // Swaps the process-global slog default logger.
func TestRefreshOnCanceledRequestIsNotLogged(t *testing.T) {
	const warning = "cannot refresh the signing key ring"

	r := require.New(t)

	var logs bytes.Buffer

	previous := slog.Default()

	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	store := &failingListStore{Service: newSQLite(t)}
	clock := &fakeClock{now: time.Now().UTC().Truncate(time.Second)}
	ring := signingring.New(store, models.SigningKeyTypeLink, retention)
	ring.SetClock(clock.Now)
	r.NoError(ring.Bootstrap(t.Context(), ""))

	want, err := ring.Active(t.Context())
	r.NoError(err)

	clock.Advance(2 * time.Minute)

	canceled, cancel := context.WithCancel(t.Context())
	cancel()

	store.err = context.Canceled
	got, err := ring.Active(canceled)
	r.NoError(err)
	r.Equal(want, got)
	r.NotContains(logs.String(), warning)

	store.err = errStoreDown
	got, err = ring.Active(t.Context())
	r.NoError(err)
	r.Equal(want, got)
	r.Contains(logs.String(), warning)
}
