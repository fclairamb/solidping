package masterkey

// Rotation of a key file the server generated itself (SP_ENCRYPTION_GENERATE_KEY,
// procedure 2 of spec 2026-12-20-01). The order is what makes a crash at any
// point safe:
//
//  1. write encryption.key.new (O_EXCL, 0600), fsync it and the directory, read it back
//  2. re-wrap every data key under it, in one transaction, with a read-back
//  3. rename encryption.key to encryption.key.previous, then .new to
//     encryption.key, then fsync the directory
//
// Every key some row needs is on disk at every moment, and Recover finishes or
// undoes a half-done rotation at the next start.

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db/dbfault"
)

// File name suffixes next to the key file.
const (
	NewSuffix      = ".new"
	PreviousSuffix = ".previous"
)

// StaleNewAfter is how old an unused encryption.key.new must be before Recover
// deletes it: a younger one may belong to a rotation another replica is running.
var StaleNewAfter = 10 * time.Minute //nolint:gochecknoglobals // overridden by tests

// Errors of the key file rotation.
var (
	ErrRotationInProgress = errors.New("a key file rotation is in progress or was interrupted")
	ErrPreviousInUse      = errors.New("the previous key file is still needed by a data key")
	ErrReadBackMismatch   = errors.New("the new key file does not read back as written")
)

// Hook observes the steps of Rotate ("new-written", "rewrapped",
// "renamed-previous", "renamed-new"). An error it returns aborts the rotation
// on the spot, leaving the files as a crash would; tests use it to kill the
// process between steps.
type Hook func(step string) error

// Result is what a rotation did.
type Result struct {
	OldFingerprint string
	NewFingerprint string
	Rewrapped      int
	PreviousPath   string
	// Resumed is true when another run (or a recovery) had already done the work.
	Resumed bool
}

// Recovery is what Recover did.
type Recovery struct {
	CompletedRotation bool
	RemovedNew        bool
	RemovedPrevious   bool
}

func syncDir(dir string) error {
	handle, err := os.Open(dir)
	if err != nil {
		return fmt.Errorf("open directory: %w", err)
	}

	syncErr := handle.Sync()

	return errors.Join(syncErr, handle.Close())
}

func exists(path string) bool {
	_, err := os.Stat(path)

	return err == nil
}

// writeNewKey writes a fresh random key to path (O_EXCL, 0600), fsyncs the file
// and its directory, and reads it back.
func writeNewKey(path string) ([]byte, error) {
	raw := make([]byte, 32)
	_, _ = rand.Read(raw)

	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return nil, fmt.Errorf("%w: %s exists", ErrRotationInProgress, path)
	}

	if err != nil {
		return nil, fmt.Errorf("create %s: %w", path, err)
	}

	_, writeErr := file.WriteString(base64.StdEncoding.EncodeToString(raw) + "\n")
	syncErr := file.Sync()

	if err := errors.Join(writeErr, syncErr, file.Close()); err != nil {
		_ = os.Remove(path)

		return nil, fmt.Errorf("write %s: %w", path, err)
	}

	if err := syncDir(filepath.Dir(path)); err != nil {
		_ = os.Remove(path)

		return nil, err
	}

	back, err := credentials.ReadKeyFile(path)
	if err != nil || !bytes.Equal(back, raw) {
		_ = os.Remove(path)

		return nil, errors.Join(ErrReadBackMismatch, err)
	}

	return raw, nil
}

// inspect counts the data keys per wrapping key; a database that is not migrated
// yet holds none.
func inspect(ctx context.Context, database *bun.DB, ring *credentials.KeyRing) (*Report, error) {
	report, err := (&Rewrapper{DB: database, Ring: ring}).Inspect(ctx)
	if err != nil {
		if fault := dbfault.Describe(err); fault != nil && fault.Reason == "undefined_table" {
			return &Report{Counts: map[string]int{}}, nil
		}

		return nil, err
	}

	return report, nil
}

// Options tune Rotate.
type Options struct {
	// Hook observes the steps (tests kill the rotation between them).
	Hook Hook
	// Gate is asked, once the new key is on disk, which live direct-DB workers do
	// not hold the new fingerprint yet; any blocker stops the rotation before a
	// row depends on the new key.
	Gate func(ctx context.Context, newFingerprint string) ([]string, error)
}

// ErrFleetGate marks a rotation held back by workers that lack the new key.
var ErrFleetGate = errors.New("live direct-DB workers do not hold the new master key yet")

// Rotate runs procedure 2: a new key file, a re-wrap, the renames. An
// encryption.key.new left by an interrupted or held-back run is resumed, so two
// concurrent runs end on one new key, not two.
func Rotate(ctx context.Context, database *bun.DB, path string, opts Options) (*Result, error) {
	step := func(name string) error {
		if opts.Hook == nil {
			return nil
		}

		return opts.Hook(name)
	}

	recovery, err := Recover(ctx, database, path)
	if err != nil {
		return nil, err
	}

	oldKey, err := credentials.ReadKeyFile(path)
	if err != nil {
		return nil, err
	}

	if recovery.CompletedRotation {
		// An interrupted rotation was finished: that is the rotation.
		return &Result{NewFingerprint: credentials.Fingerprint(oldKey), Resumed: true}, nil
	}

	if exists(path + PreviousSuffix) {
		return nil, fmt.Errorf("%w: %s; back it up next to older database backups, then remove it",
			ErrPreviousInUse, path+PreviousSuffix)
	}

	var newKey []byte

	if exists(path + NewSuffix) {
		newKey, err = credentials.ReadKeyFile(path + NewSuffix)
	} else {
		newKey, err = writeNewKey(path + NewSuffix)
	}

	if err != nil {
		return nil, err
	}

	if err := step("new-written"); err != nil {
		return nil, err
	}

	if opts.Gate != nil {
		blockers, gateErr := opts.Gate(ctx, credentials.Fingerprint(newKey))
		if gateErr != nil {
			return nil, gateErr
		}

		if len(blockers) > 0 {
			return nil, fmt.Errorf("%w: %v: restart them with %s mounted, then run the command again",
				ErrFleetGate, blockers, path)
		}
	}

	ring, err := credentials.NewKeyRing(newKey, oldKey)
	if err != nil {
		return nil, err
	}

	rewrapped, err := (&Rewrapper{DB: database, Ring: ring}).Rewrap(ctx)
	if err != nil {
		return nil, err
	}

	if err := step("rewrapped"); err != nil {
		return nil, err
	}

	// Another run may have finished the renames while this one waited on the lock.
	if now, readErr := credentials.ReadKeyFile(path); readErr != nil ||
		credentials.Fingerprint(now) != credentials.Fingerprint(oldKey) {
		return &Result{NewFingerprint: credentials.Fingerprint(newKey), Rewrapped: rewrapped, Resumed: true}, nil
	}

	if err := os.Rename(path, path+PreviousSuffix); err != nil {
		return nil, fmt.Errorf("keep the old key: %w", err)
	}

	if err := step("renamed-previous"); err != nil {
		return nil, err
	}

	if err := os.Rename(path+NewSuffix, path); err != nil {
		return nil, fmt.Errorf("install the new key: %w", err)
	}

	if err := syncDir(filepath.Dir(path)); err != nil {
		return nil, err
	}

	if err := step("renamed-new"); err != nil {
		return nil, err
	}

	return &Result{
		OldFingerprint: credentials.Fingerprint(oldKey),
		NewFingerprint: credentials.Fingerprint(newKey),
		Rewrapped:      rewrapped,
		PreviousPath:   path + PreviousSuffix,
	}, nil
}

// Recover finishes or undoes an interrupted rotation and deletes a previous key
// file nothing needs any more. It is idempotent and safe to run at every start.
func Recover(ctx context.Context, database *bun.DB, path string) (Recovery, error) {
	var out Recovery

	newPath, prevPath := path+NewSuffix, path+PreviousSuffix

	switch {
	case !exists(path) && exists(newPath):
		// Crashed between the two renames of step 3.
		if err := os.Rename(newPath, path); err != nil {
			return out, fmt.Errorf("install the new key: %w", err)
		}

		if err := syncDir(filepath.Dir(path)); err != nil {
			return out, err
		}

		out.CompletedRotation = true
	case exists(path) && exists(newPath):
		if err := recoverNew(ctx, database, path, &out); err != nil {
			return out, err
		}
	}

	if exists(path) && exists(prevPath) {
		if err := removeUnusedPrevious(ctx, database, path, &out); err != nil {
			return out, err
		}
	}

	return out, nil
}

// ringOf builds the ring of the key file plus the extra files that exist.
func ringOf(path string, extra ...string) (*credentials.KeyRing, error) {
	current, err := credentials.ReadKeyFile(path)
	if err != nil {
		return nil, err
	}

	ring, err := credentials.NewKeyRing(current)
	if err != nil {
		return nil, err
	}

	var keys [][]byte

	for _, file := range extra {
		if !exists(file) {
			continue
		}

		key, readErr := credentials.ReadKeyFile(file)
		if readErr != nil {
			return nil, readErr
		}

		keys = append(keys, key)
	}

	return ring.With(keys...)
}

func recoverNew(ctx context.Context, database *bun.DB, path string, out *Recovery) error {
	newPath, prevPath := path+NewSuffix, path+PreviousSuffix

	ring, err := ringOf(path, newPath, prevPath)
	if err != nil {
		return err
	}

	report, err := inspect(ctx, database, ring)
	if err != nil {
		return err
	}

	newKey, err := credentials.ReadKeyFile(newPath)
	if err != nil {
		return err
	}

	if report.Counts[credentials.Fingerprint(newKey)] == 0 {
		// Wraps nothing. A young one may be another replica's rotation in flight.
		info, statErr := os.Stat(newPath)
		if statErr != nil || time.Since(info.ModTime()) < StaleNewAfter {
			return nil
		}

		if err := os.Remove(newPath); err != nil {
			return fmt.Errorf("remove unused %s: %w", newPath, err)
		}

		out.RemovedNew = true

		return nil
	}

	// Rows are wrapped by .new while encryption.key is still the old key: finish step 3.
	if exists(prevPath) {
		prevKey, readErr := credentials.ReadKeyFile(prevPath)
		if readErr != nil {
			return readErr
		}

		if report.Counts[credentials.Fingerprint(prevKey)] > 0 {
			return fmt.Errorf("%w: %s", ErrPreviousInUse, prevPath)
		}

		if err := os.Remove(prevPath); err != nil {
			return fmt.Errorf("remove %s: %w", prevPath, err)
		}
	}

	if err := os.Rename(path, prevPath); err != nil {
		return fmt.Errorf("keep the old key: %w", err)
	}

	if err := os.Rename(newPath, path); err != nil {
		return fmt.Errorf("install the new key: %w", err)
	}

	if err := syncDir(filepath.Dir(path)); err != nil {
		return err
	}

	out.CompletedRotation = true

	return nil
}

func removeUnusedPrevious(ctx context.Context, database *bun.DB, path string, out *Recovery) error {
	prevPath := path + PreviousSuffix

	ring, err := ringOf(path, prevPath)
	if err != nil {
		return err
	}

	report, err := inspect(ctx, database, ring)
	if err != nil {
		return err
	}

	prevKey, err := credentials.ReadKeyFile(prevPath)
	if err != nil {
		return err
	}

	if report.Counts[credentials.Fingerprint(prevKey)] > 0 || report.Counts[UnknownFingerprint] > 0 {
		return nil
	}

	if err := os.Remove(prevPath); err != nil {
		return fmt.Errorf("remove %s: %w", prevPath, err)
	}

	out.RemovedPrevious = true

	return nil
}

// LoadRing builds the master key ring from the configuration: the current key,
// the previous ones, and with SP_ENCRYPTION_GENERATE_KEY the
// encryption.key.new / .previous files next to the generated key.
func LoadRing(enc *config.EncryptionConfig) (*credentials.KeyRing, error) {
	ring, err := credentials.LoadKeyRing(enc.MasterKey, enc.MasterKeyFile, enc.MasterKeyPrevious, enc.MasterKeyPreviousFile)
	if err != nil {
		return nil, err
	}

	if !enc.GenerateKey || enc.MasterKeyFile == "" || enc.MasterKey != "" || !ring.Enabled() {
		return ring, nil
	}

	var extra [][]byte

	for _, suffix := range []string{NewSuffix, PreviousSuffix} {
		if !exists(enc.MasterKeyFile + suffix) {
			continue
		}

		key, readErr := credentials.ReadKeyFile(enc.MasterKeyFile + suffix)
		if readErr != nil {
			return nil, fmt.Errorf("%s%s: %w", enc.MasterKeyFile, suffix, readErr)
		}

		extra = append(extra, key)
	}

	return ring.With(extra...)
}
