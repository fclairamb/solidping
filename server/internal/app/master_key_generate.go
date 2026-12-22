package app

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"time"

	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/crypto/masterkey"
	"github.com/fclairamb/solidping/server/internal/db/dbfault"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// errKeyFileLost is returned when the key file to generate is missing but the
// database already holds secrets encrypted under a master key: a new key could
// not read them, so the lost file must be restored instead.
var errKeyFileLost = errors.New("master key file is missing but the database holds secrets encrypted with a master key")

// encryptionKeyDB is the slice of db.Service that tells whether a master key
// was ever used on this database.
type encryptionKeyDB interface {
	GetSystemParameter(ctx context.Context, key string) (*models.Parameter, error)
	ListOrgParametersByKey(ctx context.Context, key string) ([]*models.Parameter, error)
}

// ensureGeneratedMasterKey implements SP_ENCRYPTION_GENERATE_KEY: with no
// explicit master key, it creates SP_ENCRYPTION_MASTER_KEY_FILE with a random
// key when the file does not exist yet. It runs before anything loads the key.
//
// An explicit SP_ENCRYPTION_MASTER_KEY wins over the file here (the reverse of
// the usual precedence), so a compose file can set the generated file as a
// default that a key in .env overrides.
func ensureGeneratedMasterKey(ctx context.Context, cfg *config.EncryptionConfig, database encryptionKeyDB) error {
	if !cfg.GenerateKey || cfg.MasterKeyFile == "" {
		return nil
	}

	if cfg.MasterKey != "" {
		cfg.MasterKeyFile = ""

		return nil
	}

	if _, err := os.Stat(cfg.MasterKeyFile); !errors.Is(err, fs.ErrNotExist) {
		// Present, or unreadable: LoadEncryptionKeyRing reports the latter.
		return nil
	}

	used, err := masterKeyEverUsed(ctx, database)
	if err != nil {
		return err
	}

	if used {
		if _, prevErr := os.Stat(cfg.MasterKeyFile + masterkey.PreviousSuffix); prevErr == nil {
			return fmt.Errorf("%w: %s is the key of an interrupted rotation, restore it as %s",
				errKeyFileLost, cfg.MasterKeyFile+masterkey.PreviousSuffix, cfg.MasterKeyFile)
		}

		return fmt.Errorf("%w: restore %s (or set SP_ENCRYPTION_MASTER_KEY to the original key)",
			errKeyFileLost, cfg.MasterKeyFile)
	}

	// rand.Read never returns an error (it aborts the process if the system
	// source fails), so there is nothing to handle.
	raw := make([]byte, 32)
	_, _ = rand.Read(raw)

	file, err := os.OpenFile(cfg.MasterKeyFile, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, fs.ErrExist) {
		// Another replica sharing the volume created it first.
		return nil
	}

	if err != nil {
		return fmt.Errorf("create master key file: %w", err)
	}

	_, writeErr := file.WriteString(base64.StdEncoding.EncodeToString(raw) + "\n")
	if writeErr = errors.Join(writeErr, file.Close()); writeErr != nil {
		_ = os.Remove(cfg.MasterKeyFile)

		return fmt.Errorf("write master key file: %w", writeErr)
	}

	slog.WarnContext(ctx, "generated a credentials master key",
		"path", cfg.MasterKeyFile,
		"how_to_fix", "back this file up separately from the database: without it the stored credentials are lost")

	return nil
}

// masterKeyEverUsed reports whether a DEK wrapped by a master key is stored,
// system-wide or for any organization.
//
// It runs before the migrations: PostgreSQL only migrates in Initialize, after
// NewServer. On a fresh database the parameters table does not exist yet, so
// nothing can be stored under a master key: that is "never used", not a failed
// boot (issue #1364).
func masterKeyEverUsed(ctx context.Context, database encryptionKeyDB) (bool, error) {
	param, err := database.GetSystemParameter(ctx, credentials.SystemDEKParameterKey)
	if isMissingTable(err) {
		return false, nil
	}

	if err != nil {
		return false, fmt.Errorf("look up system dek: %w", err)
	}

	if param != nil {
		return true, nil
	}

	params, err := database.ListOrgParametersByKey(ctx, credentials.OrgDEKParameterKey)
	if err != nil {
		return false, fmt.Errorf("look up org deks: %w", err)
	}

	return len(params) > 0, nil
}

// isMissingTable reports whether err says the queried table does not exist,
// which is what an unmigrated database answers.
func isMissingTable(err error) bool {
	fault := dbfault.Describe(err)

	return fault != nil && fault.Reason == "undefined_table"
}

// recoverGeneratedKeyFiles finishes or undoes a rotation of the generated key
// file that a crash interrupted, and deletes a previous key file no data key
// needs any more (spec 2026-12-20-01). It runs before the key file is read.
func recoverGeneratedKeyFiles(
	ctx context.Context, cfg *config.EncryptionConfig, database interface{ DB() *bun.DB }, staleAfter time.Duration,
) error {
	if !cfg.GenerateKey || cfg.MasterKeyFile == "" || cfg.MasterKey != "" {
		return nil
	}

	recovery, err := masterkey.Recover(ctx, database.DB(), cfg.MasterKeyFile, staleAfter)
	if err != nil {
		return err
	}

	if recovery.CompletedRotation {
		slog.WarnContext(ctx, "completed an interrupted master key rotation",
			"path", cfg.MasterKeyFile, "previous", cfg.MasterKeyFile+masterkey.PreviousSuffix,
			"how_to_fix", "copy encryption.key.previous next to the database backups taken before the rotation")
	}

	if recovery.RemovedNew {
		slog.WarnContext(ctx, "deleted an unused encryption.key.new left by an interrupted rotation",
			"path", cfg.MasterKeyFile)
	}

	if recovery.RemovedPrevious {
		slog.InfoContext(ctx, "deleted encryption.key.previous: no data key is wrapped by it any more",
			"path", cfg.MasterKeyFile+masterkey.PreviousSuffix)
	}

	return nil
}

// newKeyFileFingerprint is the fingerprint of an encryption.key.new next to the
// generated key file, "" when there is none.
func newKeyFileFingerprint(cfg *config.EncryptionConfig) string {
	if !cfg.GenerateKey || cfg.MasterKeyFile == "" {
		return ""
	}

	key, err := credentials.ReadKeyFile(cfg.MasterKeyFile + masterkey.NewSuffix)
	if err != nil {
		return ""
	}

	return credentials.Fingerprint(key)
}
