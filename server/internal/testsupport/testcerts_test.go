package testsupport_test

import (
	"crypto/x509"
	"encoding/pem"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/testsupport"
)

func TestTestCAIssuesVerifiableCertificates(t *testing.T) {
	t.Parallel()

	ca := testsupport.NewTestCA(t)
	server := ca.ServerTLS(t)
	require.NotNil(t, server.Leaf)

	_, err := server.Leaf.Verify(x509.VerifyOptions{Roots: ca.Pool(), DNSName: "localhost"})
	require.NoError(t, err)

	expiry := time.Now().Add(-time.Hour)
	certPEM, _ := ca.Issue(t, &testsupport.CertOptions{CommonName: "old", Client: true, NotAfter: expiry})
	block, _ := pem.Decode([]byte(certPEM))
	cert, err := x509.ParseCertificate(block.Bytes)
	require.NoError(t, err)
	require.True(t, cert.NotAfter.Before(time.Now()))
	require.Contains(t, ca.PEM(), "BEGIN CERTIFICATE")
}
