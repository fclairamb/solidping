package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db/dbfault"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

var errBoom = errors.New("boom")

type fakeKeyDB struct {
	systemDEK bool
	orgDEKs   int
	sysErr    error
	orgErr    error
}

//nolint:nilnil // mirrors db.Service: a missing parameter is (nil, nil)
func (f fakeKeyDB) GetSystemParameter(_ context.Context, key string) (*models.Parameter, error) {
	if f.sysErr != nil {
		return nil, f.sysErr
	}

	if key == credentials.SystemDEKParameterKey && f.systemDEK {
		return &models.Parameter{}, nil
	}

	return nil, nil
}

func (f fakeKeyDB) ListOrgParametersByKey(_ context.Context, key string) ([]*models.Parameter, error) {
	if f.orgErr != nil {
		return nil, f.orgErr
	}

	if key != credentials.OrgDEKParameterKey {
		return nil, nil
	}

	return make([]*models.Parameter, f.orgDEKs), nil
}

func TestEnsureGeneratedMasterKey(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	t.Run("generates a usable key on a fresh database", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)

		path := filepath.Join(t.TempDir(), "encryption.key")
		cfg := &config.EncryptionConfig{MasterKeyFile: path, GenerateKey: true}

		r.NoError(ensureGeneratedMasterKey(ctx, cfg, fakeKeyDB{}))

		info, err := os.Stat(path)
		r.NoError(err)
		r.Equal(os.FileMode(0o600), info.Mode().Perm())

		ring, err := LoadEncryptionKeyRing(&config.Config{Encryption: *cfg})
		r.NoError(err)
		r.True(ring.Enabled())

		// A second start keeps the same key.
		before, err := os.ReadFile(path)
		r.NoError(err)
		r.NoError(ensureGeneratedMasterKey(ctx, cfg, fakeKeyDB{systemDEK: true}))
		after, err := os.ReadFile(path)
		r.NoError(err)
		r.Equal(before, after)
	})

	t.Run("refuses when the database holds encrypted secrets", func(t *testing.T) {
		t.Parallel()

		for name, database := range map[string]fakeKeyDB{
			"system dek": {systemDEK: true},
			"org dek":    {orgDEKs: 1},
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				r := require.New(t)

				path := filepath.Join(t.TempDir(), "encryption.key")
				cfg := &config.EncryptionConfig{MasterKeyFile: path, GenerateKey: true}

				r.ErrorIs(ensureGeneratedMasterKey(ctx, cfg, database), errKeyFileLost)
				r.NoFileExists(path)
			})
		}
	})

	t.Run("an explicit key wins and nothing is generated", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)

		path := filepath.Join(t.TempDir(), "encryption.key")
		cfg := &config.EncryptionConfig{MasterKey: "explicit", MasterKeyFile: path, GenerateKey: true}

		r.NoError(ensureGeneratedMasterKey(ctx, cfg, fakeKeyDB{}))
		r.NoFileExists(path)
		r.Empty(cfg.MasterKeyFile)
		r.Equal("explicit", cfg.MasterKey)
	})

	t.Run("database lookup failures are reported and nothing is generated", func(t *testing.T) {
		t.Parallel()

		for name, tc := range map[string]struct {
			database fakeKeyDB
			contains string
		}{
			"system dek": {fakeKeyDB{sysErr: errBoom}, "look up system dek"},
			"org deks":   {fakeKeyDB{orgErr: errBoom}, "look up org deks"},
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				r := require.New(t)

				path := filepath.Join(t.TempDir(), "encryption.key")
				cfg := &config.EncryptionConfig{MasterKeyFile: path, GenerateKey: true}

				err := ensureGeneratedMasterKey(ctx, cfg, tc.database)
				r.ErrorIs(err, errBoom)
				r.ErrorContains(err, tc.contains)
				r.NoFileExists(path)
			})
		}
	})

	t.Run("an unmigrated database generates a key", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)

		// Postgres migrates after this runs: the parameters table is missing (#1364).
		missing := &dbfault.StructuralError{Backend: dbfault.BackendPostgres, Code: "42P01", Reason: "undefined_table"}
		path := filepath.Join(t.TempDir(), "encryption.key")
		cfg := &config.EncryptionConfig{MasterKeyFile: path, GenerateKey: true}

		r.NoError(ensureGeneratedMasterKey(ctx, cfg, fakeKeyDB{sysErr: missing}))
		r.FileExists(path)
	})

	t.Run("a missing column is still a failure", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)

		// Only a missing table means "fresh database"; anything else stays loud.
		broken := &dbfault.StructuralError{Backend: dbfault.BackendPostgres, Code: "42703", Reason: "undefined_column"}
		path := filepath.Join(t.TempDir(), "encryption.key")
		cfg := &config.EncryptionConfig{MasterKeyFile: path, GenerateKey: true}

		r.ErrorContains(ensureGeneratedMasterKey(ctx, cfg, fakeKeyDB{sysErr: broken}), "look up system dek")
		r.NoFileExists(path)
	})

	t.Run("an unreadable key file path is left to the loader", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)

		// A file used as a directory makes Stat fail with ENOTDIR, not ErrNotExist.
		blocker := filepath.Join(t.TempDir(), "file")
		r.NoError(os.WriteFile(blocker, []byte("x"), 0o600))
		cfg := &config.EncryptionConfig{MasterKeyFile: filepath.Join(blocker, "key"), GenerateKey: true}

		r.NoError(ensureGeneratedMasterKey(ctx, cfg, fakeKeyDB{}))
	})

	t.Run("a directory that cannot be written to fails", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)

		cfg := &config.EncryptionConfig{
			MasterKeyFile: filepath.Join(t.TempDir(), "missing-dir", "encryption.key"),
			GenerateKey:   true,
		}

		r.ErrorContains(ensureGeneratedMasterKey(ctx, cfg, fakeKeyDB{}), "create master key file")
	})

	t.Run("a key file created concurrently is kept", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)

		// Stat sees a dangling symlink as missing, yet O_EXCL refuses to create it.
		dir := t.TempDir()
		path := filepath.Join(dir, "encryption.key")
		r.NoError(os.Symlink(filepath.Join(dir, "target"), path))
		cfg := &config.EncryptionConfig{MasterKeyFile: path, GenerateKey: true}

		r.NoError(ensureGeneratedMasterKey(ctx, cfg, fakeKeyDB{}))
		r.NoFileExists(filepath.Join(dir, "target"))
	})

	t.Run("off by default", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)

		path := filepath.Join(t.TempDir(), "encryption.key")
		cfg := &config.EncryptionConfig{MasterKeyFile: path}

		r.NoError(ensureGeneratedMasterKey(ctx, cfg, fakeKeyDB{}))
		r.NoFileExists(path)
	})
}
