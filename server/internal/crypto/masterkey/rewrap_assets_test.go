package masterkey_test

import (
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/crypto/masterkey"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/sysparamseal"
)

// sealedAssets holds a TLS asset, a check secret and a system parameter, all
// sealed under one key through the production decorators.
type sealedAssets struct {
	orgUID string
	tlsKey string
	check  string
}

const (
	assetTLSKey   = "certificates/acme-v02/api.acme.test/api.acme.test.key"
	assetTLSValue = "-----BEGIN EC PRIVATE KEY-----\nacme\n-----END EC PRIVATE KEY-----\n"
	assetVAPID    = "vapid-private-acme"
)

func sealAssets(t *testing.T, dbSvc db.Service, key []byte) *sealedAssets {
	t.Helper()
	r := require.New(t)
	ctx := t.Context()

	fix := seed(ctx, t, dbSvc, key)

	sealer, err := credentials.NewSystemSealer(key, dbSvc)
	r.NoError(err)

	wrapped := sysparamseal.Wrap(dbSvc, sealer, nil)
	r.NoError(wrapped.TLSStorageStore(ctx, assetTLSKey, []byte(assetTLSValue)))
	r.NoError(wrapped.SetAppSetting(ctx, sysparamseal.AppSettingVAPIDPrivateKey, assetVAPID))

	orgSvc, err := credentials.NewService(key, credentials.NewParamStore(dbSvc))
	r.NoError(err)

	checkEnvelope, err := credentials.NewJobSecrets(orgSvc, sealer).
		Seal(ctx, fix.orgs[0].UID, map[string]any{"token": "check-secret"})
	r.NoError(err)

	return &sealedAssets{orgUID: fix.orgs[0].UID, tlsKey: assetTLSKey, check: checkEnvelope}
}

// requireOpens reads every asset back with the given key alone.
func (a *sealedAssets) requireOpens(t *testing.T, dbSvc db.Service, key []byte) {
	t.Helper()
	r := require.New(t)
	ctx := t.Context()

	sealer, err := credentials.NewSystemSealer(key, dbSvc)
	r.NoError(err)

	wrapped := sysparamseal.Wrap(dbSvc, sealer, nil)

	tls, err := wrapped.TLSStorageLoad(ctx, a.tlsKey)
	r.NoError(err)
	r.Equal(assetTLSValue, string(tls))

	vapid, err := wrapped.GetAppSetting(ctx, sysparamseal.AppSettingVAPIDPrivateKey)
	r.NoError(err)
	r.Equal(assetVAPID, vapid)

	orgSvc, err := credentials.NewService(key, credentials.NewParamStore(dbSvc))
	r.NoError(err)

	got, err := credentials.NewJobSecrets(orgSvc, sealer).Open(ctx, a.orgUID, a.check)
	r.NoError(err)
	r.Equal("check-secret", got["token"])
}

func TestRewrapKeepsAssetsReadableWithNewKeyOnly(t *testing.T) {
	t.Parallel()

	for name, newDB := range map[string]func(*testing.T) db.Service{"sqlite": newSQLite, "postgres": newPostgres} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)

			dbSvc := newDB(t)
			oldKey, newKey := newKey(t), newKey(t)
			assets := sealAssets(t, dbSvc, oldKey)
			assets.requireOpens(t, dbSvc, oldKey)

			ring, err := credentials.NewKeyRing(newKey, oldKey)
			r.NoError(err)

			rewrapped, err := (&masterkey.Rewrapper{DB: dbSvc.DB(), Ring: ring}).Rewrap(t.Context())
			r.NoError(err)
			r.Positive(rewrapped)

			assets.requireOpens(t, dbSvc, newKey)
		})
	}
}

// TestRotateConcurrentPostgres runs two real Rotate calls at once: the advisory
// lock serializes the re-wrap, and both end on the one new key.
func TestRotateConcurrentPostgres(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	dbSvc := newPostgres(t)
	path := filepath.Join(t.TempDir(), "encryption.key")
	oldKey := newKey(t)
	writeKeyFile(t, path, oldKey)
	assets := sealAssets(t, dbSvc, oldKey)

	var (
		wg   sync.WaitGroup
		errs [2]error
	)

	for i := range errs {
		wg.Go(func() {
			_, errs[i] = masterkey.Rotate(t.Context(), dbSvc.DB(), path, masterkey.Options{})
		})
	}

	wg.Wait()

	// A run may lose the file race with a refusal; at least one succeeded.
	r.True(errs[0] == nil || errs[1] == nil, "errors: %v, %v", errs[0], errs[1])

	current := readKey(t, path)
	r.NotEqual(oldKey, current, "the key file now holds the new key")

	report, err := (&masterkey.Rewrapper{DB: dbSvc.DB(), Ring: ringFromDir(t, path)}).Inspect(t.Context())
	r.NoError(err)
	r.Zero(report.Pending)
	r.Equal(report.Total, report.Counts[credentials.Fingerprint(current)])

	assets.requireOpens(t, dbSvc, current)
}
