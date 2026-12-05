package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

type fakeKeyDB struct {
	systemDEK bool
	orgDEKs   int
}

//nolint:nilnil // mirrors db.Service: a missing parameter is (nil, nil)
func (f fakeKeyDB) GetSystemParameter(_ context.Context, key string) (*models.Parameter, error) {
	if key == credentials.SystemDEKParameterKey && f.systemDEK {
		return &models.Parameter{}, nil
	}

	return nil, nil
}

func (f fakeKeyDB) ListOrgParametersByKey(_ context.Context, key string) ([]*models.Parameter, error) {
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

		kek, err := loadEncryptionMasterKey(&config.Config{Encryption: *cfg})
		r.NoError(err)
		r.Len(kek, 32)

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

	t.Run("off by default", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)

		path := filepath.Join(t.TempDir(), "encryption.key")
		cfg := &config.EncryptionConfig{MasterKeyFile: path}

		r.NoError(ensureGeneratedMasterKey(ctx, cfg, fakeKeyDB{}))
		r.NoFileExists(path)
	})
}
