package checkssl

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
)

func buildResultWithCurve(
	t *testing.T, curve tls.CurveID, leafDays int, params execParams,
) *checkerdef.Result {
	t.Helper()

	chain := []*x509.Certificate{makeCert(t, "leaf.example.com", leafDays)}
	conn := &tlsConnResult{
		connectionTime: 5 * time.Millisecond,
		handshakeTime:  5 * time.Millisecond,
		state: tls.ConnectionState{
			Version:          tls.VersionTLS13,
			CurveID:          curve,
			PeerCertificates: chain,
			VerifiedChains:   [][]*x509.Certificate{chain},
		},
	}

	return (&SSLChecker{}).buildResult(conn, "127.0.0.1", params, false, time.Now())
}

func TestBuildResult_PostQuantum(t *testing.T) {
	t.Parallel()

	base := execParams{port: 443, warningDays: 30, criticalDays: 7, host: "example.com"}
	required := base
	required.requirePostQuantum = true

	tests := []struct {
		name            string
		curve           tls.CurveID
		leafDays        int
		params          execParams
		wantStatus      checkerdef.Status
		wantPostQuantum bool
		wantExchange    string
		wantPQWarning   bool
		wantError       string
	}{
		{
			name: "pq negotiated, option off", curve: tls.X25519MLKEM768, leafDays: 200, params: base,
			wantStatus: checkerdef.StatusUp, wantPostQuantum: true, wantExchange: "X25519MLKEM768",
		},
		{
			name: "classical negotiated, option off", curve: tls.X25519, leafDays: 200, params: base,
			wantStatus: checkerdef.StatusUp, wantExchange: "X25519",
		},
		{
			name: "pq negotiated, option on", curve: tls.SecP256r1MLKEM768, leafDays: 200, params: required,
			wantStatus: checkerdef.StatusUp, wantPostQuantum: true, wantExchange: "SecP256r1MLKEM768",
		},
		{
			name: "classical negotiated, option on", curve: tls.X25519, leafDays: 200, params: required,
			wantStatus: checkerdef.StatusWarning, wantExchange: "X25519", wantPQWarning: true,
			wantError: "key exchange X25519 is not post-quantum",
		},
		{
			name: "legacy RSA key exchange, option on", curve: 0, leafDays: 200, params: required,
			wantStatus: checkerdef.StatusWarning, wantPQWarning: true,
			wantError: "key exchange RSA is not post-quantum",
		},
		{
			name: "classical and expiry warning, option on", curve: tls.CurveP256, leafDays: 20, params: required,
			wantStatus: checkerdef.StatusWarning, wantExchange: "CurveP256", wantPQWarning: true,
			wantError: "key exchange CurveP256 is not post-quantum",
		},
		{
			name: "classical and expiry critical stays down", curve: tls.X25519, leafDays: 3, params: required,
			wantStatus: checkerdef.StatusDown, wantExchange: "X25519", wantPQWarning: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			res := buildResultWithCurve(t, tt.curve, tt.leafDays, tt.params)
			r := require.New(t)

			r.Equal(tt.wantStatus, res.Status)
			r.Equal(tt.wantPostQuantum, res.Output["postQuantum"])
			r.Equal(false, res.Output["postQuantumCertificate"])

			if tt.wantExchange == "" {
				r.NotContains(res.Output, "keyExchange")
			} else {
				r.Equal(tt.wantExchange, res.Output["keyExchange"])
			}

			if tt.wantPQWarning {
				r.Equal(true, res.Output["postQuantumWarning"])
			} else {
				r.NotContains(res.Output, "postQuantumWarning")
			}

			if tt.wantError == "" {
				r.NotContains(res.Output, checkerdef.OutputKeyError)
			} else {
				r.Equal(tt.wantError, res.Output[checkerdef.OutputKeyError])
			}
		})
	}
}

func TestBuildResult_ChainAlgorithms(t *testing.T) {
	t.Parallel()

	res := buildResultWithCurve(t, tls.X25519MLKEM768, 200,
		execParams{port: 443, warningDays: 30, criticalDays: 7, host: "example.com"})

	chain, ok := res.Output["chain"].([]chainCertReport)
	require.True(t, ok)
	require.Len(t, chain, 1)
	require.Equal(t, "SHA256-RSA", chain[0].SignatureAlgorithm)
	require.Equal(t, "RSA-2048", chain[0].PublicKeyAlgorithm)
	require.False(t, chain[0].PostQuantum)
}

// selfSignedECDSA mints a P-256 certificate usable by a local tls.Server.
func selfSignedECDSA(t *testing.T) tls.Certificate {
	t.Helper()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)

	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "localhost"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(200 * 24 * time.Hour),
		DNSNames:     []string{"localhost"},
	}

	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	require.NoError(t, err)

	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

// handshakeWith runs a real handshake against a server restricted to the given
// groups. The client uses Go's default groups, like tlsConnect, and only skips
// verification because the certificate is self-signed.
func handshakeWith(t *testing.T, serverGroups []tls.CurveID) tls.ConnectionState {
	t.Helper()

	listener, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		Certificates:     []tls.Certificate{selfSignedECDSA(t)},
		CurvePreferences: serverGroups,
		MinVersion:       tls.VersionTLS13,
	})
	require.NoError(t, err)

	t.Cleanup(func() { _ = listener.Close() })

	go func() {
		conn, acceptErr := listener.Accept()
		if acceptErr != nil {
			return
		}

		if tlsConn, ok := conn.(*tls.Conn); ok {
			_ = tlsConn.HandshakeContext(context.Background())
		}

		_ = conn.Close()
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)

	dialer := &net.Dialer{}
	conn, err := dialer.DialContext(ctx, "tcp", listener.Addr().String())
	require.NoError(t, err)

	t.Cleanup(func() { _ = conn.Close() })

	client := tls.Client(conn, &tls.Config{ServerName: "localhost", InsecureSkipVerify: true})
	require.NoError(t, client.HandshakeContext(ctx))

	return client.ConnectionState()
}

func TestHandshake_NegotiatedGroup(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name            string
		serverGroups    []tls.CurveID
		wantStatus      checkerdef.Status
		wantExchange    string
		wantPostQuantum bool
	}{
		{"pq server", []tls.CurveID{tls.X25519MLKEM768}, checkerdef.StatusUp, "X25519MLKEM768", true},
		{"classical server", []tls.CurveID{tls.X25519}, checkerdef.StatusWarning, "X25519", false},
		{"classical server, P-256 only", []tls.CurveID{tls.CurveP256}, checkerdef.StatusWarning, "CurveP256", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			state := handshakeWith(t, tt.serverGroups)
			conn := &tlsConnResult{state: state}
			params := execParams{
				port: 443, warningDays: 30, criticalDays: 7, host: "localhost", requirePostQuantum: true,
			}

			res := (&SSLChecker{}).buildResult(conn, "127.0.0.1", params, false, time.Now())
			require.Equal(t, tt.wantStatus, res.Status)
			require.Equal(t, tt.wantExchange, res.Output["keyExchange"])
			require.Equal(t, tt.wantPostQuantum, res.Output["postQuantum"])

			chain, ok := res.Output["chain"].([]chainCertReport)
			require.True(t, ok)
			require.Equal(t, "ECDSA-SHA256", chain[0].SignatureAlgorithm)
			require.Equal(t, "ECDSA-P-256", chain[0].PublicKeyAlgorithm)
		})
	}
}

func TestSSLConfig_RequirePostQuantum(t *testing.T) {
	t.Parallel()

	t.Run("absent defaults to false and is not emitted", func(t *testing.T) {
		t.Parallel()

		cfg := &SSLConfig{}
		require.NoError(t, cfg.FromMap(map[string]any{"host": "example.com"}))
		require.False(t, cfg.RequirePostQuantum)
		require.NotContains(t, cfg.GetConfig(), "requirePostQuantum")
	})

	t.Run("true round-trips", func(t *testing.T) {
		t.Parallel()

		cfg := &SSLConfig{}
		require.NoError(t, cfg.FromMap(map[string]any{"host": "example.com", "requirePostQuantum": true}))
		require.True(t, cfg.RequirePostQuantum)
		require.Equal(t, true, cfg.GetConfig()["requirePostQuantum"])
		require.True(t, newExecParams(cfg).requirePostQuantum)
	})

	t.Run("false is accepted and not emitted", func(t *testing.T) {
		t.Parallel()

		cfg := &SSLConfig{}
		require.NoError(t, cfg.FromMap(map[string]any{"host": "example.com", "requirePostQuantum": false}))
		require.False(t, cfg.RequirePostQuantum)
		require.NotContains(t, cfg.GetConfig(), "requirePostQuantum")
	})

	t.Run("non-boolean is rejected", func(t *testing.T) {
		t.Parallel()

		cfg := &SSLConfig{}
		require.Error(t, cfg.FromMap(map[string]any{"host": "example.com", "requirePostQuantum": "yes"}))
	})
}
