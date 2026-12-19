package tlsedge

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io/fs"
	"math/big"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/db/sysparamseal"
)

// selfSignedPEMFor mints a throwaway self-signed certificate and returns both
// halves PEM-encoded, exactly how certmagic stores them.
func selfSignedPEMFor(t *testing.T, host string) ([]byte, []byte) {
	t.Helper()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)

	template := x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: host},
		DNSNames:     []string{host},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
	}

	der, err := x509.CreateCertificate(rand.Reader, &template, &template, &key.PublicKey, key)
	require.NoError(t, err)

	keyDER, err := x509.MarshalECPrivateKey(key)
	require.NoError(t, err)

	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})

	return certPEM, keyPEM
}

// sealedTestDB wraps an in-memory SQLite with the sysparamseal decorator and a
// real SystemSealer, the way the server builds the service at startup.
func sealedTestDB(t *testing.T) *sysparamseal.Service {
	t.Helper()

	raw, err := sqlite.New(t.Context(), sqlite.Config{InMemory: true})
	require.NoError(t, err)
	require.NoError(t, raw.Initialize(t.Context()))
	t.Cleanup(func() { _ = raw.Close() })

	key := make([]byte, 32)
	_, err = rand.Read(key)
	require.NoError(t, err)

	sealer, err := credentials.NewSystemSealer(key, raw)
	require.NoError(t, err)

	return sysparamseal.Wrap(raw, sealer, nil)
}

// rawTLSBytes reads the stored tls_storage bytes straight from the database,
// bypassing the decorator.
func rawTLSBytes(t *testing.T, wrapped *sysparamseal.Service, key string) []byte {
	t.Helper()

	raw, err := wrapped.Raw().TLSStorageLoad(context.Background(), key)
	require.NoError(t, err)

	return raw
}

// TestStorageSealsTLSAssets covers issue #1636 end to end: certmagic material
// stored through the database-backed Storage lands sealed at rest and reads
// back identically through the decorator, while legacy plaintext material and
// the full certmagic.Storage contract keep working unchanged.
func TestStorageSealsTLSAssets(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	r := require.New(t)

	wrapped := sealedTestDB(t)
	store := NewStorage(wrapped)

	const host = "api.example.com"
	const site = "certificates/acme-v02/" + host
	certPEM, keyPEM := selfSignedPEMFor(t, host)

	// Store like certmagic does.
	r.NoError(store.Store(ctx, site+"/"+host+".crt", certPEM))
	r.NoError(store.Store(ctx, site+"/"+host+".key", keyPEM))
	r.NoError(store.Store(ctx, site+"/"+host+".json", []byte(`{"san":["`+host+`"]}`)))

	// At rest: the marker, never PEM.
	for _, key := range []string{site + "/" + host + ".crt", site + "/" + host + ".key"} {
		raw := rawTLSBytes(t, wrapped, key)
		_, sealed := sysparamseal.SealedTLSValue(raw)
		r.True(sealed, "%s is sealed at rest", key)
		r.NotContains(string(raw), "-----BEGIN", "%s holds no PEM", key)
	}

	// Through the decorator: the exact bytes come back.
	loaded, err := store.Load(ctx, site+"/"+host+".key")
	r.NoError(err)
	r.Equal(keyPEM, loaded)

	// The handshake-path reader gets a valid pair.
	cert, err := LoadStoredCertificate(ctx, wrapped, host)
	r.NoError(err)
	r.NotNil(cert.Leaf)
	r.Equal(host, cert.Leaf.Subject.CommonName)

	// Legacy plaintext material still loads through the wrapper.
	const legacyHost = "legacy.example.com"
	legacyCert, legacyKey := selfSignedPEMFor(t, legacyHost)
	legacySite := "certificates/acme-v02/" + legacyHost
	r.NoError(wrapped.Raw().TLSStorageStore(ctx, legacySite+"/"+legacyHost+".crt", legacyCert))
	r.NoError(wrapped.Raw().TLSStorageStore(ctx, legacySite+"/"+legacyHost+".key", legacyKey))

	legacyLoaded, err := LoadStoredCertificate(ctx, wrapped, legacyHost)
	r.NoError(err)
	r.NotNil(legacyLoaded.Leaf)

	// The certmagic.Storage contract works over the decorator.
	info, err := store.Stat(ctx, site+"/"+host+".key")
	r.NoError(err)
	r.Equal(site+"/"+host+".key", info.Key)
	r.True(info.IsTerminal)
	r.EqualValues(len(rawTLSBytes(t, wrapped, site+"/"+host+".key")), info.Size)

	keys, err := store.List(ctx, site, true)
	r.NoError(err)
	r.Len(keys, 3)

	r.True(store.Exists(ctx, site+"/"+host+".crt"))

	r.NoError(store.Delete(ctx, site+"/"+host+".json"))
	exists := store.Exists(ctx, site+"/"+host+".json")
	r.False(exists)

	// DeleteSite drops the whole site, sealed rows included.
	r.NoError(store.DeleteSite(ctx, "acme-v02", host))
	_, err = store.Load(ctx, site+"/"+host+".key")
	r.ErrorIs(err, fs.ErrNotExist)
}
