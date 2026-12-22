package db_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
)

// TestSigningKeysQueryErrors: every ring query reports a missing table
// instead of swallowing it.
func TestSigningKeysQueryErrors(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()

	svc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(svc.Initialize(ctx))
	t.Cleanup(func() { _ = svc.Close() })

	_, err = svc.DB().ExecContext(ctx, "DROP TABLE signing_keys")
	r.NoError(err)

	now := time.Now()
	key := &models.SigningKey{KID: "k", Secret: "s", Type: models.SigningKeyTypeSession}

	r.Error(db.CreateSigningKey(ctx, svc.DB(), key))

	_, err = db.ListSigningKeys(ctx, svc.DB())
	r.Error(err)

	r.Error(db.RotateSigningKey(ctx, svc.DB(), key, now, now))
	r.Error(db.SetSigningKeySecret(ctx, svc.DB(), "k", "s"))

	_, err = db.DeleteSigningKey(ctx, svc.DB(), "k")
	r.Error(err)

	_, err = db.DeleteExpiredSigningKeys(ctx, svc.DB(), now)
	r.Error(err)
}
