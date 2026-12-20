package masterkey_test

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/crypto/masterkey"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/postgres"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/testsupport"
)

func newKey(t *testing.T) []byte {
	t.Helper()

	key := make([]byte, 32)
	_, err := io.ReadFull(rand.Reader, key)
	require.NoError(t, err)

	return key
}

func newSQLite(t *testing.T) db.Service {
	t.Helper()

	dbSvc, err := sqlite.New(t.Context(), sqlite.Config{InMemory: true})
	require.NoError(t, err)
	require.NoError(t, dbSvc.Initialize(t.Context()))
	t.Cleanup(func() { _ = dbSvc.Close() })

	return dbSvc
}

// fixture is a database with two orgs and the system scope sealed under oldKey.
type fixture struct {
	db        db.Service
	orgs      []*models.Organization
	envelopes map[string]string // org UID -> sealed secret
	system    string
}

func seed(ctx context.Context, t *testing.T, dbSvc db.Service, oldKey []byte) *fixture {
	t.Helper()
	r := require.New(t)

	fix := &fixture{db: dbSvc, envelopes: map[string]string{}}

	svc, err := credentials.NewService(oldKey, credentials.NewParamStore(dbSvc))
	r.NoError(err)

	for _, slug := range []string{"acme", "globex"} {
		org := models.NewOrganization(slug, "")
		r.NoError(dbSvc.CreateOrganization(ctx, org))

		envelope, encErr := svc.EncryptForOrg(ctx, org.UID, map[string]any{"password": "pw-" + slug})
		r.NoError(encErr)

		fix.orgs = append(fix.orgs, org)
		fix.envelopes[org.UID] = envelope
	}

	sealer, err := credentials.NewSystemSealer(oldKey, dbSvc)
	r.NoError(err)

	fix.system, err = sealer.Seal(ctx, map[string]any{"smtp": "hunter2"})
	r.NoError(err)

	return fix
}

// requireReadable opens every sealed value with the given key alone.
func (f *fixture) requireReadable(ctx context.Context, t *testing.T, key []byte) {
	t.Helper()
	r := require.New(t)

	svc, err := credentials.NewService(key, credentials.NewParamStore(f.db))
	r.NoError(err)

	for _, org := range f.orgs {
		got, decErr := svc.DecryptForOrg(ctx, org.UID, f.envelopes[org.UID])
		r.NoError(decErr)
		r.Equal("pw-"+org.Slug, got["password"])
	}

	sealer, err := credentials.NewSystemSealer(key, f.db)
	r.NoError(err)

	got, err := sealer.Open(ctx, f.system)
	r.NoError(err)
	r.Equal("hunter2", got["smtp"])
}

func TestRewrapSQLite(t *testing.T) {
	t.Parallel()

	runRewrap(t, newSQLite(t))
}

func TestRewrapPostgres(t *testing.T) {
	t.Parallel()

	runRewrap(t, newPostgres(t))
}

func newPostgres(t *testing.T) db.Service {
	t.Helper()

	if testing.Short() {
		t.Skip("skipping embedded-postgres test in -short mode")
	}

	dbSvc, err := postgres.New(t.Context(), &postgres.Config{Embedded: true, Port: testsupport.FreePort(t)})
	if err != nil {
		testsupport.PostgresUnavailable(t, err)
	}

	require.NoError(t, dbSvc.Initialize(t.Context()))
	t.Cleanup(func() { _ = dbSvc.Close() })

	return dbSvc
}

func runRewrap(t *testing.T, dbSvc db.Service) {
	t.Helper()
	r := require.New(t)
	ctx := t.Context()

	oldKey, newKey := newKey(t), newKey(t)
	fix := seed(ctx, t, dbSvc, oldKey)

	ring, err := credentials.NewKeyRing(newKey, oldKey)
	r.NoError(err)

	rewrapper := &masterkey.Rewrapper{DB: dbSvc.DB(), Ring: ring}

	before, err := rewrapper.Inspect(ctx)
	r.NoError(err)
	r.Equal(3, before.Total)
	r.Equal(3, before.Pending)
	r.Equal(3, before.Counts[credentials.Fingerprint(oldKey)])

	// Concurrent runs: one does the work, the other finds nothing left.
	var (
		wg    sync.WaitGroup
		mu    sync.Mutex
		total int
	)

	for range 2 {
		wg.Go(func() {
			n, rewrapErr := rewrapper.Rewrap(ctx)
			mu.Lock()
			defer mu.Unlock()
			if rewrapErr == nil {
				total += n
			}
		})
	}

	wg.Wait()

	// Two writers racing on SQLite may lose one run to a busy error; either way
	// every row ended up rewrapped exactly once.
	r.Equal(3, total)

	after, err := rewrapper.Inspect(ctx)
	r.NoError(err)
	r.Equal(0, after.Pending)
	r.Equal(3, after.Counts[credentials.Fingerprint(newKey)])
	r.Zero(after.Counts[credentials.Fingerprint(oldKey)])

	// The sealed values did not change and open with the new key ALONE.
	fix.requireReadable(ctx, t, newKey)

	again, err := rewrapper.Rewrap(ctx)
	r.NoError(err)
	r.Zero(again)
}

func TestRewrapErrors(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := t.Context()

	dbSvc := newSQLite(t)
	oldKey, other := newKey(t), newKey(t)
	seed(ctx, t, dbSvc, oldKey)

	// Disabled ring.
	empty, err := credentials.NewKeyRing(nil)
	r.NoError(err)
	_, err = (&masterkey.Rewrapper{DB: dbSvc.DB(), Ring: empty}).Rewrap(ctx)
	r.ErrorIs(err, credentials.ErrDisabled)

	// A ring that does not hold the old key: nothing opens, nothing is written.
	ring, err := credentials.NewKeyRing(other)
	r.NoError(err)
	rewrapper := &masterkey.Rewrapper{DB: dbSvc.DB(), Ring: ring}

	_, err = rewrapper.Rewrap(ctx)
	r.ErrorIs(err, credentials.ErrKeyNotLoaded)

	report, err := rewrapper.Inspect(ctx)
	r.NoError(err)
	r.Equal(3, report.Counts[masterkey.UnknownFingerprint])
	r.Len(report.Unknown, 3)
}

func TestRewrapCorruptRow(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := t.Context()

	dbSvc := newSQLite(t)
	key := newKey(t)
	fix := seed(ctx, t, dbSvc, key)

	r.NoError(dbSvc.SetOrgParameter(ctx, fix.orgs[0].UID, credentials.OrgDEKParameterKey, true, true))

	ring, err := credentials.NewKeyRing(key)
	r.NoError(err)

	_, err = (&masterkey.Rewrapper{DB: dbSvc.DB(), Ring: ring}).Inspect(ctx)
	r.Error(err)
}

func readKey(t *testing.T, path string) []byte {
	t.Helper()

	key, err := credentials.ReadKeyFile(path)
	require.NoError(t, err)

	return key
}

func writeKeyFile(t *testing.T, path string, key []byte) {
	t.Helper()

	tmp := filepath.Join(t.TempDir(), "k")
	require.NoError(t, os.WriteFile(tmp, []byte(base64Std(key)+"\n"), 0o600))
	require.NoError(t, os.Rename(tmp, path))
}

// ringFromDir is what the server loads at start with GENERATE_KEY: the key
// file plus .new and .previous.
func ringFromDir(t *testing.T, path string) *credentials.KeyRing {
	t.Helper()

	current := readKey(t, path)
	ring, err := credentials.NewKeyRing(current)
	require.NoError(t, err)

	var extra [][]byte

	for _, suffix := range []string{masterkey.NewSuffix, masterkey.PreviousSuffix} {
		if _, statErr := os.Stat(path + suffix); statErr == nil {
			extra = append(extra, readKey(t, path+suffix))
		}
	}

	ring, err = ring.With(extra...)
	require.NoError(t, err)

	return ring
}

// A crash after each step of the rotation leaves every secret readable with
// the keys on disk, and Recover (what the next start runs) settles the files.
func TestRotateCrashAtEveryStep(t *testing.T) {
	for _, crashAt := range []string{"new-written", "rewrapped", "renamed-previous", "renamed-new", ""} {
		t.Run("crash after "+crashAt, func(t *testing.T) {
			r := require.New(t)
			ctx := t.Context()

			dbSvc := newSQLite(t)
			path := filepath.Join(t.TempDir(), "encryption.key")
			oldKey := newKey(t)
			writeKeyFile(t, path, oldKey)
			fix := seed(ctx, t, dbSvc, oldKey)

			masterkey.StaleNewAfter = 0

			errCrash := io.ErrUnexpectedEOF
			_, err := masterkey.Rotate(ctx, dbSvc.DB(), path, func(step string) error {
				if step == crashAt {
					return errCrash
				}

				return nil
			})

			if crashAt != "" {
				r.ErrorIs(err, errCrash)
			} else {
				r.NoError(err)
			}

			// Whatever the crash point, the keys on disk open everything. (Before
			// the renames, a row still under the old key or the new one is found by
			// kid in the ring of every file.)
			var ring *credentials.KeyRing

			if _, statErr := os.Stat(path); statErr != nil {
				// Between the two renames: encryption.key is gone, .new and
				// .previous hold both keys.
				var rerr error

				ring, rerr = credentials.NewKeyRing(readKey(t, path+masterkey.NewSuffix), readKey(t, path+masterkey.PreviousSuffix))
				r.NoError(rerr)
			} else {
				ring = ringFromDir(t, path)
			}

			svc := credentials.NewServiceWithRing(ring, credentials.NewParamStore(dbSvc))

			for _, org := range fix.orgs {
				got, decErr := svc.DecryptForOrg(ctx, org.UID, fix.envelopes[org.UID])
				r.NoError(decErr)
				r.Equal("pw-"+org.Slug, got["password"])
			}

			// The next start recovers.
			_, err = masterkey.Recover(ctx, dbSvc.DB(), path)
			r.NoError(err)

			settled := ringFromDir(t, path)

			report, err := (&masterkey.Rewrapper{DB: dbSvc.DB(), Ring: settled}).Inspect(ctx)
			r.NoError(err)
			r.Zero(report.Counts[masterkey.UnknownFingerprint])

			// Finish: a start with the settled ring re-wraps whatever is pending,
			// then everything opens with the key file alone.
			_, err = (&masterkey.Rewrapper{DB: dbSvc.DB(), Ring: settled}).Rewrap(ctx)
			r.NoError(err)

			_, err = masterkey.Recover(ctx, dbSvc.DB(), path)
			r.NoError(err)

			fix.requireReadable(ctx, t, readKey(t, path))

			_, newErr := os.Stat(path + masterkey.NewSuffix)
			r.True(os.IsNotExist(newErr), ".new must be gone after recovery")
		})
	}
}

func TestRotateKeepsPreviousUntilUnused(t *testing.T) {
	r := require.New(t)
	ctx := t.Context()

	dbSvc := newSQLite(t)
	path := filepath.Join(t.TempDir(), "encryption.key")
	oldKey := newKey(t)
	writeKeyFile(t, path, oldKey)
	fix := seed(ctx, t, dbSvc, oldKey)

	result, err := masterkey.Rotate(ctx, dbSvc.DB(), path, nil)
	r.NoError(err)
	r.Equal(3, result.Rewrapped)
	r.Equal(credentials.Fingerprint(oldKey), result.OldFingerprint)
	r.Equal(credentials.Fingerprint(readKey(t, path)), result.NewFingerprint)
	r.FileExists(result.PreviousPath)

	fix.requireReadable(ctx, t, readKey(t, path))

	// Nothing wraps with the previous fingerprint: the next start deletes it.
	recovery, err := masterkey.Recover(ctx, dbSvc.DB(), path)
	r.NoError(err)
	r.True(recovery.RemovedPrevious)
	r.NoFileExists(result.PreviousPath)

	// A previous key file that a data key still needs is kept.
	prev := path + masterkey.PreviousSuffix
	writeKeyFile(t, prev, readKey(t, path)) // same key as current: counts as used
	recovery, err = masterkey.Recover(ctx, dbSvc.DB(), path)
	r.NoError(err)
	r.False(recovery.RemovedPrevious)
	r.FileExists(prev)
	r.NoError(os.Remove(prev))

	// A second rotation works, and refuses while a previous file is around.
	_, err = masterkey.Rotate(ctx, dbSvc.DB(), path, nil)
	r.NoError(err)
	// The first run's .previous is deleted by Recover inside the second Rotate;
	// this one is the fresh .previous.
	r.FileExists(prev)

	_, err = masterkey.Rotate(ctx, dbSvc.DB(), path, nil)
	r.NoError(err, "Recover removes the unused previous file first")
}

func TestRotateRefusals(t *testing.T) {
	r := require.New(t)
	ctx := t.Context()

	dbSvc := newSQLite(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "encryption.key")

	// No key file.
	_, err := masterkey.Rotate(ctx, dbSvc.DB(), path, nil)
	r.Error(err)

	key := newKey(t)
	writeKeyFile(t, path, key)
	seed(ctx, t, dbSvc, key)

	// A young .new (another rotation in flight) is refused, not deleted.
	masterkey.StaleNewAfter = time.Hour
	writeKeyFile(t, path+masterkey.NewSuffix, newKey(t))

	_, err = masterkey.Rotate(ctx, dbSvc.DB(), path, nil)
	r.ErrorIs(err, masterkey.ErrRotationInProgress)
	r.FileExists(path + masterkey.NewSuffix)
}

func TestRecoverNewWrapsNothingIsDeleted(t *testing.T) {
	r := require.New(t)
	ctx := t.Context()

	dbSvc := newSQLite(t)
	path := filepath.Join(t.TempDir(), "encryption.key")
	key := newKey(t)
	writeKeyFile(t, path, key)
	seed(ctx, t, dbSvc, key)

	writeKeyFile(t, path+masterkey.NewSuffix, newKey(t))
	masterkey.StaleNewAfter = 0

	recovery, err := masterkey.Recover(ctx, dbSvc.DB(), path)
	r.NoError(err)
	r.True(recovery.RemovedNew)
	r.NoFileExists(path + masterkey.NewSuffix)
}

func base64Std(key []byte) string { return base64.StdEncoding.EncodeToString(key) }
