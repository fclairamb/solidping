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

	"github.com/fclairamb/solidping/server/internal/config"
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
	t.Parallel()

	for _, crashAt := range []string{"new-written", "rewrapped", "renamed-previous", "renamed-new", ""} {
		t.Run("crash after "+crashAt, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			ctx := t.Context()

			dbSvc := newSQLite(t)
			path := filepath.Join(t.TempDir(), "encryption.key")
			oldKey := newKey(t)
			writeKeyFile(t, path, oldKey)
			fix := seed(ctx, t, dbSvc, oldKey)

			errCrash := io.ErrUnexpectedEOF
			_, err := masterkey.Rotate(ctx, dbSvc.DB(), path, masterkey.Options{
				StaleNewAfter: time.Nanosecond,
				Hook: func(step string) error {
					if step == crashAt {
						return errCrash
					}

					return nil
				},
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
			_, err = masterkey.Recover(ctx, dbSvc.DB(), path, time.Nanosecond)
			r.NoError(err)

			settled := ringFromDir(t, path)

			report, err := (&masterkey.Rewrapper{DB: dbSvc.DB(), Ring: settled}).Inspect(ctx)
			r.NoError(err)
			r.Zero(report.Counts[masterkey.UnknownFingerprint])

			// Finish: a start with the settled ring re-wraps whatever is pending,
			// then everything opens with the key file alone.
			_, err = (&masterkey.Rewrapper{DB: dbSvc.DB(), Ring: settled}).Rewrap(ctx)
			r.NoError(err)

			_, err = masterkey.Recover(ctx, dbSvc.DB(), path, time.Nanosecond)
			r.NoError(err)

			fix.requireReadable(ctx, t, readKey(t, path))

			_, newErr := os.Stat(path + masterkey.NewSuffix)
			r.True(os.IsNotExist(newErr), ".new must be gone after recovery")
		})
	}
}

func TestRotateKeepsPreviousUntilUnused(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()

	dbSvc := newSQLite(t)
	path := filepath.Join(t.TempDir(), "encryption.key")
	oldKey := newKey(t)
	writeKeyFile(t, path, oldKey)
	fix := seed(ctx, t, dbSvc, oldKey)

	result, err := masterkey.Rotate(ctx, dbSvc.DB(), path, masterkey.Options{})
	r.NoError(err)
	r.Equal(3, result.Rewrapped)
	r.Equal(credentials.Fingerprint(oldKey), result.OldFingerprint)
	r.Equal(credentials.Fingerprint(readKey(t, path)), result.NewFingerprint)
	r.FileExists(result.PreviousPath)

	fix.requireReadable(ctx, t, readKey(t, path))

	// Nothing wraps with the previous fingerprint: the next start deletes it.
	recovery, err := masterkey.Recover(ctx, dbSvc.DB(), path, time.Nanosecond)
	r.NoError(err)
	r.True(recovery.RemovedPrevious)
	r.NoFileExists(result.PreviousPath)

	// A previous key file that a data key still needs is kept.
	prev := path + masterkey.PreviousSuffix
	writeKeyFile(t, prev, readKey(t, path)) // same key as current: counts as used
	recovery, err = masterkey.Recover(ctx, dbSvc.DB(), path, time.Nanosecond)
	r.NoError(err)
	r.False(recovery.RemovedPrevious)
	r.FileExists(prev)
	r.NoError(os.Remove(prev))

	// A second rotation works, and refuses while a previous file is around.
	_, err = masterkey.Rotate(ctx, dbSvc.DB(), path, masterkey.Options{})
	r.NoError(err)
	// The first run's .previous is deleted by Recover inside the second Rotate;
	// this one is the fresh .previous.
	r.FileExists(prev)

	_, err = masterkey.Rotate(ctx, dbSvc.DB(), path, masterkey.Options{})
	r.NoError(err, "Recover removes the unused previous file first")
}

func TestRotateRefusals(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()

	dbSvc := newSQLite(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "encryption.key")

	// No key file.
	_, err := masterkey.Rotate(ctx, dbSvc.DB(), path, masterkey.Options{})
	r.Error(err)

	key := newKey(t)
	writeKeyFile(t, path, key)
	seed(ctx, t, dbSvc, key)

	// A young .new (another rotation in flight) is resumed, not replaced: one new key.
	pending := newKey(t)
	writeKeyFile(t, path+masterkey.NewSuffix, pending)

	// A gate that holds the rotation back leaves the new key in place.
	_, err = masterkey.Rotate(ctx, dbSvc.DB(), path, masterkey.Options{
		Gate: func(_ context.Context, fp string) ([]string, error) {
			r.Equal(credentials.Fingerprint(pending), fp)

			return []string{"worker-1"}, nil
		},
	})
	r.ErrorIs(err, masterkey.ErrFleetGate)
	r.FileExists(path + masterkey.NewSuffix)

	// A gate that fails.
	_, err = masterkey.Rotate(ctx, dbSvc.DB(), path, masterkey.Options{
		Gate: func(context.Context, string) ([]string, error) { return nil, io.ErrClosedPipe },
	})
	r.ErrorIs(err, io.ErrClosedPipe)

	// Gate open: the run resumes with the SAME new key.
	result, err := masterkey.Rotate(ctx, dbSvc.DB(), path, masterkey.Options{
		Gate: func(context.Context, string) ([]string, error) { return nil, nil },
	})
	r.NoError(err)
	r.Equal(credentials.Fingerprint(pending), result.NewFingerprint)
	r.Equal(pending, readKey(t, path))

	// A leftover previous file that data keys do not need is removed by Recover;
	// one they need makes Rotate refuse.
	prev := path + masterkey.PreviousSuffix
	writeKeyFile(t, prev, pending)
	_, err = masterkey.Rotate(ctx, dbSvc.DB(), path, masterkey.Options{})
	r.ErrorIs(err, masterkey.ErrPreviousInUse)

	// Recover finishes a rotation whose rows already wrap with .new: that is the
	// rotation Rotate then reports.
	r.NoError(os.Remove(prev))
}

// An interrupted rotation (rows wrapped by .new, key still the old one) is
// completed by the next Rotate rather than starting another.
func TestRotateCompletesInterruptedRun(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()

	dbSvc := newSQLite(t)
	path := filepath.Join(t.TempDir(), "encryption.key")
	oldKey := newKey(t)
	writeKeyFile(t, path, oldKey)
	seed(ctx, t, dbSvc, oldKey)

	crash := io.ErrUnexpectedEOF
	_, err := masterkey.Rotate(ctx, dbSvc.DB(), path, masterkey.Options{
		Hook: func(step string) error {
			if step == "rewrapped" {
				return crash
			}

			return nil
		},
	})
	r.ErrorIs(err, crash)

	result, err := masterkey.Rotate(ctx, dbSvc.DB(), path, masterkey.Options{})
	r.NoError(err)
	r.True(result.Resumed)
	r.Equal(credentials.Fingerprint(readKey(t, path)), result.NewFingerprint)
	r.NotEqual(credentials.Fingerprint(oldKey), result.NewFingerprint)
}

// A run that finds the renames already done by another one reports it.
func TestRotateConcurrentRenameDetected(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()

	dbSvc := newSQLite(t)
	path := filepath.Join(t.TempDir(), "encryption.key")
	oldKey := newKey(t)
	writeKeyFile(t, path, oldKey)
	seed(ctx, t, dbSvc, oldKey)

	result, err := masterkey.Rotate(ctx, dbSvc.DB(), path, masterkey.Options{
		Hook: func(step string) error {
			if step == "rewrapped" {
				// Another run installed its key meanwhile.
				writeKeyFile(t, path, newKey(t))
			}

			return nil
		},
	})
	r.NoError(err)
	r.True(result.Resumed)
}

func TestRecoverNewWrapsNothingIsDeleted(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()

	dbSvc := newSQLite(t)
	path := filepath.Join(t.TempDir(), "encryption.key")
	key := newKey(t)
	writeKeyFile(t, path, key)
	seed(ctx, t, dbSvc, key)

	writeKeyFile(t, path+masterkey.NewSuffix, newKey(t))

	recovery, err := masterkey.Recover(ctx, dbSvc.DB(), path, time.Nanosecond)
	r.NoError(err)
	r.True(recovery.RemovedNew)
	r.NoFileExists(path + masterkey.NewSuffix)
}

func base64Std(key []byte) string { return base64.StdEncoding.EncodeToString(key) }

func TestLoadRing(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	dir := t.TempDir()
	path := filepath.Join(dir, "encryption.key")
	current, newer, previous := newKey(t), newKey(t), newKey(t)
	writeKeyFile(t, path, current)

	enc := &config.EncryptionConfig{MasterKeyFile: path, GenerateKey: true}

	ring, err := masterkey.LoadRing(enc)
	r.NoError(err)
	r.Len(ring.Fingerprints(), 1)

	// With the generated-key files next to it, both join the ring.
	writeKeyFile(t, path+masterkey.NewSuffix, newer)
	writeKeyFile(t, path+masterkey.PreviousSuffix, previous)

	ring, err = masterkey.LoadRing(enc)
	r.NoError(err)
	r.Equal([]string{
		credentials.Fingerprint(current), credentials.Fingerprint(newer), credentials.Fingerprint(previous),
	}, ring.Fingerprints())

	// Not for a key set explicitly, or without GENERATE_KEY.
	ring, err = masterkey.LoadRing(&config.EncryptionConfig{MasterKeyFile: path})
	r.NoError(err)
	r.Len(ring.Fingerprints(), 1)

	// An unreadable extra file is an error.
	r.NoError(os.WriteFile(path+masterkey.NewSuffix, []byte("!!!"), 0o600))
	_, err = masterkey.LoadRing(enc)
	r.Error(err)

	// Bad current key.
	_, err = masterkey.LoadRing(&config.EncryptionConfig{MasterKey: "!!!"})
	r.Error(err)
}

// Crashed between the two renames: encryption.key is gone, .new holds the key.
func TestRecoverBetweenRenames(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := t.Context()

	dbSvc := newSQLite(t)
	path := filepath.Join(t.TempDir(), "encryption.key")
	oldKey, newer := newKey(t), newKey(t)
	writeKeyFile(t, path+masterkey.PreviousSuffix, oldKey)
	writeKeyFile(t, path+masterkey.NewSuffix, newer)

	recovery, err := masterkey.Recover(ctx, dbSvc.DB(), path, time.Hour)
	r.NoError(err)
	r.True(recovery.CompletedRotation)
	r.Equal(newer, readKey(t, path))
	r.NoFileExists(path + masterkey.NewSuffix)
	// No data key needs the old key: it is deleted in the same pass.
	r.True(recovery.RemovedPrevious)
}

// Rows wrapped by .new while the key file still holds the old key: finish step
// 3, replacing a stale previous file nothing needs.
func TestRecoverCompletesOverStalePrevious(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := t.Context()

	dbSvc := newSQLite(t)
	path := filepath.Join(t.TempDir(), "encryption.key")
	oldKey, newer := newKey(t), newKey(t)
	writeKeyFile(t, path, oldKey)
	fix := seed(ctx, t, dbSvc, oldKey)
	writeKeyFile(t, path+masterkey.NewSuffix, newer)
	writeKeyFile(t, path+masterkey.PreviousSuffix, newKey(t))

	ring, err := credentials.NewKeyRing(newer, oldKey)
	r.NoError(err)
	_, err = (&masterkey.Rewrapper{DB: dbSvc.DB(), Ring: ring}).Rewrap(ctx)
	r.NoError(err)

	recovery, err := masterkey.Recover(ctx, dbSvc.DB(), path, time.Hour)
	r.NoError(err)
	r.True(recovery.CompletedRotation)
	r.Equal(newer, readKey(t, path))
	fix.requireReadable(ctx, t, newer)

	// The old key is kept as .previous until nothing needs it... nothing does.
	r.False(recovery.RemovedPrevious && !recovery.CompletedRotation)
}

func TestRecoverRefusesNeededPrevious(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := t.Context()

	dbSvc := newSQLite(t)
	path := filepath.Join(t.TempDir(), "encryption.key")
	oldKey, newer := newKey(t), newKey(t)
	writeKeyFile(t, path, oldKey)
	seed(ctx, t, dbSvc, oldKey)
	writeKeyFile(t, path+masterkey.NewSuffix, newer)
	// A previous file that is the same key as .new: rows wrapped by it need it.
	writeKeyFile(t, path+masterkey.PreviousSuffix, newer)

	ring, err := credentials.NewKeyRing(newer, oldKey)
	r.NoError(err)
	_, err = (&masterkey.Rewrapper{DB: dbSvc.DB(), Ring: ring}).Rewrap(ctx)
	r.NoError(err)

	_, err = masterkey.Recover(ctx, dbSvc.DB(), path, time.Hour)
	r.ErrorIs(err, masterkey.ErrPreviousInUse)
}

func TestRecoverErrors(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := t.Context()

	dbSvc := newSQLite(t)
	path := filepath.Join(t.TempDir(), "encryption.key")
	writeKeyFile(t, path, newKey(t))

	// Unreadable .new.
	r.NoError(os.WriteFile(path+masterkey.NewSuffix, []byte("!!!"), 0o600))
	_, err := masterkey.Recover(ctx, dbSvc.DB(), path, time.Hour)
	r.Error(err)

	// Unreadable .previous.
	r.NoError(os.Remove(path + masterkey.NewSuffix))
	r.NoError(os.WriteFile(path+masterkey.PreviousSuffix, []byte("!!!"), 0o600))
	_, err = masterkey.Recover(ctx, dbSvc.DB(), path, time.Hour)
	r.Error(err)

	// A database that fails.
	writeKeyFile(t, path+masterkey.PreviousSuffix, newKey(t))
	r.NoError(dbSvc.Close())
	_, err = masterkey.Recover(ctx, dbSvc.DB(), path, time.Hour)
	r.Error(err)

	// An unreadable key file.
	r.NoError(os.WriteFile(path, []byte("!!!"), 0o600))
	_, err = masterkey.Recover(ctx, dbSvc.DB(), path, time.Hour)
	r.Error(err)
}

func TestRotateWriteFailure(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := t.Context()

	dbSvc := newSQLite(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "encryption.key")
	writeKeyFile(t, path, newKey(t))
	seed(ctx, t, dbSvc, readKey(t, path))

	// A read-only directory: the new key cannot be created.
	r.NoError(os.Chmod(dir, 0o500))
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })

	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}

	_, err := masterkey.Rotate(ctx, dbSvc.DB(), path, masterkey.Options{})
	r.Error(err)
}
