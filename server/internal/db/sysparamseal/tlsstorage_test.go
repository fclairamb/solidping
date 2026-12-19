package sysparamseal_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/db/sysparamseal"
)

// newTLSStorageDB returns an in-memory SQLite with the migrations applied,
// tls_storage included.
func newTLSStorageDB(t *testing.T) db.Service {
	t.Helper()

	raw, err := sqlite.New(t.Context(), sqlite.Config{InMemory: true})
	require.NoError(t, err)
	require.NoError(t, raw.Initialize(t.Context()))
	t.Cleanup(func() { _ = raw.Close() })

	return raw
}

const (
	tlsTestPEMKey = "-----BEGIN EC PRIVATE KEY-----\nMHcCAQEEIIK9\n-----END EC PRIVATE KEY-----\n"
	tlsTestPEMCrt = "-----BEGIN CERTIFICATE-----\nMIIBkTCB+wIJ\n-----END CERTIFICATE-----\n"
	// certmagic metadata is JSON, never PEM.
	tlsTestMeta = `{"san":["acme.example.org"]}`
)

// tlsWrap wraps raw with the decorator using a real SystemSealer, like
// BuildSystemParamSealer does at startup.
func tlsWrap(t *testing.T, raw db.Service, masterKey []byte) *sysparamseal.Service {
	t.Helper()

	sealer, err := credentials.NewSystemSealer(masterKey, raw)
	require.NoError(t, err)

	return sysparamseal.Wrap(raw, sealer, nil)
}

// rawTLSValue reads the stored tls_storage bytes with a plain SELECT,
// bypassing the decorator.
func rawTLSValue(ctx context.Context, t *testing.T, svc db.Service, key string) string {
	t.Helper()

	var value string
	require.NoError(t, svc.DB().NewRaw(
		"SELECT CAST(value AS TEXT) FROM tls_storage WHERE key = ?", key,
	).Scan(ctx, &value))

	return value
}

// TestTLSStorageSealedAtRest covers the decorator's TLS storage contract on
// SQLite with a real SystemSealer (issue #1636).
//
//nolint:paralleltest // subtests share one in-memory database and its decorator
func TestTLSStorageSealedAtRest(t *testing.T) {
	ctx := context.Background()
	r := require.New(t)

	raw := newTLSStorageDB(t)

	key := newMasterKey(t)
	svc := tlsWrap(t, raw, key)

	const metaKey = "certificates/acme.example.org/acme.example.org.json"
	const keyKey = "certificates/acme.example.org/acme.example.org.key"

	t.Run("Store seals a PEM private key", func(t *testing.T) {
		r.NoError(svc.TLSStorageStore(ctx, keyKey, []byte(tlsTestPEMKey)))

		stored := rawTLSValue(ctx, t, raw, keyKey)
		r.True(hasTLSPrefix(stored), "the row starts with the marker")
		r.NotContains(stored, "-----BEGIN", "no PEM reaches the database")
	})

	t.Run("Store seals certmagic JSON metadata too", func(t *testing.T) {
		r.NoError(svc.TLSStorageStore(ctx, metaKey, []byte(tlsTestMeta)))

		stored := rawTLSValue(ctx, t, raw, metaKey)
		r.True(hasTLSPrefix(stored))
		r.NotContains(stored, `"san"`)
	})

	t.Run("Load returns the exact bytes", func(*testing.T) {
		value, err := svc.TLSStorageLoad(ctx, keyKey)
		r.NoError(err)
		r.Equal(tlsTestPEMKey, string(value))

		value, err = svc.TLSStorageLoad(ctx, metaKey)
		r.NoError(err)
		r.JSONEq(tlsTestMeta, string(value))
	})

	t.Run("Legacy plaintext rows load unchanged", func(*testing.T) {
		const legacyKey = "certificates/legacy.example.org/legacy.example.org.key"

		r.NoError(raw.TLSStorageStore(ctx, legacyKey, []byte(tlsTestPEMKey)))

		value, err := svc.TLSStorageLoad(ctx, legacyKey)
		r.NoError(err)
		r.Equal(tlsTestPEMKey, string(value), "a PEM row is never mistaken for sealed")
	})

	t.Run("Disabled wrapper fails a sealed row loudly", func(t *testing.T) {
		noKey := tlsWrap(t, raw, nil)

		_, err := noKey.TLSStorageLoad(ctx, keyKey)
		r.ErrorIs(err, sysparamseal.ErrSealedUnavailable)
		r.ErrorContains(err, "SP_ENCRYPTION_MASTER_KEY")

		// The raw bytes are never handed back as ciphertext.
		stored := rawTLSValue(ctx, t, raw, keyKey)
		r.True(hasTLSPrefix(stored))

		// And its writes stay plaintext, the documented fallback.
		const plainKey = "certificates/plain.example.org/plain.example.org.key"
		r.NoError(noKey.TLSStorageStore(ctx, plainKey, []byte(tlsTestPEMKey)))
		r.Equal(tlsTestPEMKey, rawTLSValue(ctx, t, raw, plainKey))
	})

	t.Run("Wrong master key fails a sealed row", func(t *testing.T) {
		wrong := tlsWrap(t, raw, newMasterKey(t))

		_, err := wrong.TLSStorageLoad(ctx, keyKey)
		r.ErrorIs(err, sysparamseal.ErrSealedUnavailable)
		r.ErrorContains(err, "SP_ENCRYPTION_MASTER_KEY")
	})

	t.Run("Empty binary value round-trips", func(*testing.T) {
		const emptyKey = "certificates/empty.example.org/empty.example.org.crt"
		r.NoError(svc.TLSStorageStore(ctx, emptyKey, []byte{}))

		value, err := svc.TLSStorageLoad(ctx, emptyKey)
		r.NoError(err)
		r.Empty(value)
	})
}

// TestSealPlaintextTLSStorageRows covers the startup migration on SQLite: raw
// plaintext rows are sealed in place, idempotently, and read through the
// decorator as before.
func TestSealPlaintextTLSStorageRows(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r := require.New(t)

	raw := newTLSStorageDB(t)

	key := newMasterKey(t)

	// Legacy rows exactly as pre-0.73.0 wrote them.
	type row struct{ key, value string }
	rows := []row{
		{"certificates/acme-v02/api.example.org/api.example.org.key", tlsTestPEMKey},
		{"certificates/acme-v02/api.example.org/api.example.org.crt", tlsTestPEMCrt},
		{"certificates/acme-v02/api.example.org/api.example.org.json", tlsTestMeta},
		{"keys/alpha/acme.example.org/acme.example.org.key", tlsTestPEMKey},
	}

	for _, row := range rows {
		r.NoError(raw.TLSStorageStore(ctx, row.key, []byte(row.value)))
	}

	svc := tlsWrap(t, raw, key)

	sealed, err := svc.SealPlaintextTLSStorageRows(ctx)
	r.NoError(err)
	r.Len(rows, 4, "sanity")
	r.Equal(len(rows), sealed, "every plaintext row is sealed")

	// Idempotent: the second sweep finds nothing to do.
	sealed, err = svc.SealPlaintextTLSStorageRows(ctx)
	r.NoError(err)
	r.Zero(sealed)

	for _, row := range rows {
		stored := rawTLSValue(ctx, t, raw, row.key)
		r.True(hasTLSPrefix(stored), "%s is sealed", row.key)
		r.NotContains(stored, "-----BEGIN", "%s holds no PEM", row.key)

		value, loadErr := svc.TLSStorageLoad(ctx, row.key)
		r.NoError(loadErr)
		r.Equal(row.value, string(value), "%s reads back the original bytes", row.key)
	}

	// A wrong key or none cannot read the sealed rows.
	for name, other := range map[string]*sysparamseal.Service{
		"wrong key": tlsWrap(t, raw, newMasterKey(t)),
		"no key":    tlsWrap(t, raw, nil),
	} {
		_, loadErr := other.TLSStorageLoad(ctx, rows[0].key)
		r.ErrorIs(loadErr, sysparamseal.ErrSealedUnavailable, name)
	}

	// Row counts, for the startup warnings.
	sealedCount, err := svc.SealedTLSRowCount(ctx)
	r.NoError(err)
	r.Equal(len(rows), sealedCount)

	plainKeys, err := svc.PlaintextTLSKeyCount(ctx)
	r.NoError(err)
	r.Zero(plainKeys)

	// Delete drops a sealed row like any other.
	r.NoError(svc.TLSStorageDelete(ctx, "certificates/acme-v02/api.example.org/api.example.org.key"))
	exists, err := svc.TLSStorageExists(ctx, "certificates/acme-v02/api.example.org/api.example.org.key")
	r.NoError(err)
	r.False(exists)

	// DeleteSite drops the whole site folder, sealed rows included.
	r.NoError(tlsedgeDeleteSite(t, svc, "api.example.org"))
	_, err = svc.TLSStorageLoad(ctx, "certificates/acme-v02/api.example.org/api.example.org.crt")
	r.Error(err)

	// Stat reports the sealed length, terminal, and List sees the rest.
	info, err := svc.TLSStorageStat(ctx, "keys/alpha/acme.example.org/acme.example.org.key")
	r.NoError(err)
	r.EqualValues(len(rawTLSValue(ctx, t, raw, "keys/alpha/acme.example.org/acme.example.org.key")), info.Size)
}

func hasTLSPrefix(value string) bool {
	_, ok := sysparamseal.SealedTLSValue([]byte(value))

	return ok
}

// tlsedgeDeleteSite mirrors tlsedge Storage.DeleteSite on this db.Service:
// it drops the site folder certmagic keeps the assets in, sealed or not.
func tlsedgeDeleteSite(t *testing.T, svc *sysparamseal.Service, domain string) error {
	t.Helper()

	return svc.TLSStorageDelete(context.Background(), "certificates/acme-v02/"+domain)
}

// TestTLSSealGateDefersSweepAndWrites mirrors the org-parameter gate test:
// while a live reader cannot open sealed TLS rows, writes stay plaintext and
// the sweep defers; once the gate opens, the sweep seals and pending clears.
func TestTLSSealGateDefersSweepAndWrites(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r := require.New(t)

	raw := newTLSStorageDB(t)
	svc := tlsWrap(t, raw, newMasterKey(t))

	const key = "certificates/acme-v02/api.example.org/api.example.org.key"

	blockers := []string{"eu-west-1 (0.72.0)"}
	svc.SetTLSSealGate(func(context.Context) ([]string, error) { return blockers, nil })

	sealed, err := svc.SealPlaintextTLSStorageRows(ctx)
	r.ErrorIs(err, sysparamseal.ErrTLSSealDeferred)
	r.ErrorContains(err, "eu-west-1 (0.72.0)")
	r.Zero(sealed)
	r.True(svc.TLSSealPending())

	var deferred *sysparamseal.TLSSealDeferredError
	r.ErrorAs(err, &deferred)
	r.Equal(blockers, deferred.Blockers)

	// A write while the gate is closed stays plaintext.
	r.NoError(svc.TLSStorageStore(ctx, key, []byte(tlsTestPEMKey)))
	r.Equal(tlsTestPEMKey, rawTLSValue(ctx, t, raw, key))

	// The gate opens: the sweep seals, the flag clears, writes seal again.
	blockers = nil

	sealed, err = svc.SealPlaintextTLSStorageRows(ctx)
	r.NoError(err)
	r.Equal(1, sealed)
	r.False(svc.TLSSealPending())

	value, err := svc.TLSStorageLoad(ctx, key)
	r.NoError(err)
	r.Equal(tlsTestPEMKey, string(value))

	r.NoError(svc.TLSStorageStore(ctx, key, []byte(tlsTestPEMKey)))
	r.True(hasTLSPrefix(rawTLSValue(ctx, t, raw, key)))
}

// TestTLSSealGateErrorDefers: a gate that cannot answer defers too —
// plaintext is safe for every reader, a seal is not.
func TestTLSSealGateErrorDefers(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r := require.New(t)

	raw := newTLSStorageDB(t)
	svc := tlsWrap(t, raw, newMasterKey(t))
	svc.SetTLSSealGate(func(context.Context) ([]string, error) { return nil, errBoom })

	sealed, err := svc.SealPlaintextTLSStorageRows(ctx)
	r.ErrorIs(err, sysparamseal.ErrTLSSealDeferred)
	r.ErrorIs(err, errBoom)
	r.Zero(sealed)
	r.True(svc.TLSSealPending())

	r.NoError(svc.TLSStorageStore(ctx, "keys/x/x.key", []byte(tlsTestPEMKey)))
	r.Equal(tlsTestPEMKey, rawTLSValue(ctx, t, raw, "keys/x/x.key"))
}

// TestTLSSealGateIgnoredWithoutKey: without a master key nothing is sealed
// and the gate is not even asked.
func TestTLSSealGateIgnoredWithoutKey(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r := require.New(t)

	raw := newTLSStorageDB(t)
	svc := tlsWrap(t, raw, nil)
	svc.SetTLSSealGate(func(context.Context) ([]string, error) {
		t.Fatal("the gate must not be asked without a master key")

		return nil, nil
	})

	sealed, err := svc.SealPlaintextTLSStorageRows(ctx)
	r.NoError(err)
	r.Zero(sealed)
	r.NoError(svc.TLSStorageStore(ctx, "keys/x/x.key", []byte(tlsTestPEMKey)))
	r.False(svc.TLSSealPending())
}

// TestPlaintextTLSKeyCountAndSealedCount covers the counts the startup
// warnings read, on rows written while encryption is disabled.
func TestPlaintextTLSKeyCountAndSealedCount(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r := require.New(t)

	raw := newTLSStorageDB(t)
	noKey := tlsWrap(t, raw, nil)

	// Written plaintext: two private keys, one certificate, one metadata.
	for key, value := range map[string]string{
		"certificates/acme-v02/a.example.org/a.example.org.key":  tlsTestPEMKey,
		"keys/alpha/b.example.org/b.example.org.key":             tlsTestPEMKey,
		"certificates/acme-v02/a.example.org/a.example.org.crt":  tlsTestPEMCrt,
		"certificates/acme-v02/a.example.org/a.example.org.json": tlsTestMeta,
	} {
		r.NoError(noKey.TLSStorageStore(ctx, key, []byte(value)))
	}

	// One row sealed by a process that had the master key.
	sealedSvc := tlsWrap(t, raw, newMasterKey(t))
	r.NoError(sealedSvc.TLSStorageStore(ctx, "keys/alpha/c.example.org/c.example.org.key", []byte(tlsTestPEMKey)))

	sealed, err := noKey.SealedTLSRowCount(ctx)
	r.NoError(err)
	r.Equal(1, sealed, "the sealed row is counted even with encryption disabled")

	plainKeys, err := noKey.PlaintextTLSKeyCount(ctx)
	r.NoError(err)
	r.Equal(2, plainKeys, "only the plaintext .key rows count")
}
