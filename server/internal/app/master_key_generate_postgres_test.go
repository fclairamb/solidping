package app

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/postgres"
	"github.com/fclairamb/solidping/server/internal/testsupport"
)

// TestEnsureGeneratedMasterKeyFreshPostgres is issue #1364: the first boot of
// the root docker-compose.yml (SP_ENCRYPTION_GENERATE_KEY on, no key file yet)
// against an empty PostgreSQL database. NewServer generates the key before
// Initialize runs the migrations, so the parameters table does not exist yet;
// that must generate a key, not fail the boot.
func TestEnsureGeneratedMasterKeyFreshPostgres(t *testing.T) {
	t.Parallel()

	if testing.Short() {
		t.Skip("skipping embedded-postgres test in -short mode")
	}

	ctx := t.Context()
	r := require.New(t)

	// New connects without migrating, like NewServer before Initialize.
	database, err := postgres.New(ctx, &postgres.Config{Embedded: true, Port: testsupport.FreePort(t)})
	if err != nil {
		testsupport.PostgresUnavailable(t, err)
	}

	t.Cleanup(func() { _ = database.Close() })

	path := filepath.Join(t.TempDir(), "encryption.key")
	cfg := &config.EncryptionConfig{MasterKeyFile: path, GenerateKey: true}

	r.NoError(ensureGeneratedMasterKey(ctx, cfg, database))
	r.FileExists(path)

	// The migrated database then starts with that key, and a restart keeps it.
	r.NoError(database.Initialize(ctx))
	r.NoError(ensureGeneratedMasterKey(ctx, cfg, database))
	r.FileExists(path)
}
