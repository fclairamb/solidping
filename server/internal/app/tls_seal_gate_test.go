package app

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/app/services"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/db/sysparamseal"
)

// TestDirectWorkerTLSSealGate covers the TLS storage seal gate (issue #1636):
// only a live direct-DB worker with no version or one older than
// minSealedTLSStorageVersion blocks; the server's own build and enrolled
// agents pass.
func TestDirectWorkerTLSSealGate(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	r := require.New(t)

	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	live := now.Add(-time.Minute)
	stale := now.Add(-time.Hour)

	workers := []*models.Worker{
		{Slug: "eu-west-old", Name: "eu-west-old", LastActiveAt: &live, Version: strPtr("0.72.0")},
		{Slug: "eu-west-unknown", Name: "eu-west-unknown", LastActiveAt: &live},
		{Slug: "eu-west-new", Name: "eu-west-new", LastActiveAt: &live, Version: strPtr("0.73.0")},
		{Slug: "eu-west-same", Name: "eu-west-same", LastActiveAt: &live, Version: strPtr("dev")},
		{Slug: "eu-west-stale", Name: "eu-west-stale", LastActiveAt: &stale, Version: strPtr("0.40.0")},
		{Slug: "ag-0123456789ab", Name: "agent:acme-lan", LastActiveAt: &live, Version: strPtr("0.50.0")},
		nil,
	}

	blockers, err := directWorkerTLSSealGate(fakeWorkerLister{workers: workers}, "dev", func() time.Time {
		return now
	})(ctx)
	r.NoError(err)
	r.Equal([]string{"eu-west-old (0.72.0)", "eu-west-unknown (no version)"}, blockers)

	_, err = directWorkerTLSSealGate(fakeWorkerLister{err: errListWorkers}, "dev", time.Now)(ctx)
	r.ErrorIs(err, errListWorkers)
}

// TestStartupDefersTLSSealForOldWorker: with a live v0.72.0 direct-DB worker,
// the startup pass leaves the TLS storage assets in plaintext (and the boot
// succeeds); once the worker is upgraded to 0.73.0, the retry tick seals them
// and certmagic keeps loading the same material.
func TestStartupDefersTLSSealForOldWorker(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r := require.New(t)

	raw, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(raw.Initialize(ctx))
	t.Cleanup(func() { _ = raw.Close() })

	const (
		keyKey = "certificates/acme-v02/api.example.org/api.example.org.key"
		pem    = "-----BEGIN EC PRIVATE KEY-----\nMHcCAQEEIIK9\n-----END EC PRIVATE KEY-----\n"
	)

	r.NoError(raw.TLSStorageStore(ctx, keyKey, []byte(pem)))

	_, err = raw.RegisterOrUpdateWorker(ctx, &models.Worker{
		UID: "0b7c1f7e-0000-4000-8000-000000000002", Slug: "eu-west-1", Name: "eu-west-1",
		Version: strPtr("0.72.0"),
	})
	r.NoError(err)

	kek := make([]byte, 32)
	_, err = rand.Read(kek)
	r.NoError(err)

	cfg := &config.Config{}
	cfg.Encryption.MasterKey = base64.StdEncoding.EncodeToString(kek)
	cfg.Encryption.AutoMigrate = true

	sysParams, err := BuildSystemParamSealer(cfg, raw)
	r.NoError(err)
	sysParams.SetTLSSealGate(directWorkerTLSSealGate(raw, "0.74.0", time.Now))

	creds, err := BuildCredentialsService(cfg, sysParams)
	r.NoError(err)

	registry := services.NewRegistry()
	registry.Credentials = creds

	server := &Server{config: cfg, dbService: sysParams, sysParams: sysParams, services: registry}
	r.NoError(server.MaybeAutoMigrateEncryption(ctx), "a deferred seal never fails the boot")

	stored, err := raw.TLSStorageLoad(ctx, keyKey)
	r.NoError(err)
	r.Equal(pem, string(stored), "the seal waits for the old direct-DB worker")
	r.True(sysParams.TLSSealPending())

	// A write while the gate is closed stays plaintext too.
	r.NoError(sysParams.TLSStorageStore(ctx, "certificates/acme-v02/b.example.org/b.example.org.key", []byte(pem)))
	plainStored, err := raw.TLSStorageLoad(ctx, "certificates/acme-v02/b.example.org/b.example.org.key")
	r.NoError(err)
	r.Equal(pem, string(plainStored))

	// Still gated: the retry tick seals nothing.
	r.True(server.retryDeferredTLSSeal(ctx))

	// The worker is upgraded past minSealedTLSStorageVersion.
	_, err = raw.RegisterOrUpdateWorker(ctx, &models.Worker{Slug: "eu-west-1", Version: strPtr("0.73.0")})
	r.NoError(err)

	r.False(server.retryDeferredTLSSeal(ctx))
	r.False(sysParams.TLSSealPending())

	for key := range map[string]bool{keyKey: true, "certificates/acme-v02/b.example.org/b.example.org.key": true} {
		row, getErr := raw.TLSStorageLoad(ctx, key)
		r.NoError(getErr)
		_, sealed := sysparamseal.SealedTLSValue(row)
		r.True(sealed, "the retry seals %s once the gate opens", key)

		opened, loadErr := sysParams.TLSStorageLoad(ctx, key)
		r.NoError(loadErr)
		r.Equal(pem, string(opened))
	}

	// Nothing pending: the next tick is a no-op.
	r.False(server.retryDeferredTLSSeal(ctx))
}

// TestWarnCountersCoverTLSRows exercises the two startup warning counts
// end-to-end: sealed rows are counted with encryption disabled, and plaintext
// .key rows are counted when no master key is configured.
func TestWarnCountersCoverTLSRows(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r := require.New(t)

	raw, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(raw.Initialize(ctx))
	t.Cleanup(func() { _ = raw.Close() })

	const keyKey = "certificates/acme-v02/api.example.org/api.example.org.key"

	// Sealed with a key this process then "loses".
	kek := make([]byte, 32)
	_, err = rand.Read(kek)
	r.NoError(err)

	lost := &config.Config{}
	lost.Encryption.MasterKey = base64.StdEncoding.EncodeToString(kek)
	lost.Encryption.AutoMigrate = true

	sealedSvc, err := BuildSystemParamSealer(lost, raw)
	r.NoError(err)
	r.NoError(sealedSvc.TLSStorageStore(ctx, keyKey, []byte("secret key bytes")))

	// A process without the master key counts the sealed row.
	none := &config.Config{}
	none.Encryption.AutoMigrate = true

	noKey, err := BuildSystemParamSealer(none, raw)
	r.NoError(err)

	tlsCount, err := noKey.SealedTLSRowCount(ctx)
	r.NoError(err)
	r.Equal(1, tlsCount)

	server := &Server{config: none, dbService: noKey, sysParams: noKey}
	server.warnIfEncryptedRowsExist(ctx)

	// And plaintext .key rows feed the no-master-key warning.
	r.NoError(noKey.TLSStorageStore(ctx, "keys/alpha/b.example.org/b.example.org.key", []byte("plain key")))

	plainKeys, err := noKey.PlaintextTLSKeyCount(ctx)
	r.NoError(err)
	r.Equal(1, plainKeys)

	server.warnPlaintextSystemSecrets(ctx)
}
