package db_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
)

// TestJWTSigningKeysQueryErrors: every ring query reports a missing table
// instead of swallowing it.
func TestJWTSigningKeysQueryErrors(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()

	svc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(svc.Initialize(ctx))
	t.Cleanup(func() { _ = svc.Close() })

	_, err = svc.DB().ExecContext(ctx, "DROP TABLE jwt_signing_keys")
	r.NoError(err)

	now := time.Now()
	key := &models.JWTSigningKey{KID: "k", Secret: "s", Source: models.JWTKeySourceGenerated}

	r.Error(db.CreateJWTSigningKey(ctx, svc.DB(), key))

	_, err = db.ListJWTSigningKeys(ctx, svc.DB())
	r.Error(err)

	r.Error(db.RotateJWTSigningKey(ctx, svc.DB(), key, now, now))
	r.Error(db.SetJWTSigningKeySecret(ctx, svc.DB(), "k", "s"))

	_, err = db.DeleteJWTSigningKey(ctx, svc.DB(), "k")
	r.Error(err)

	_, err = db.DeleteExpiredJWTSigningKeys(ctx, svc.DB(), now)
	r.Error(err)
}
