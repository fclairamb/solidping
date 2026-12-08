package checkssl

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"strings"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
)

// postQuantumGroups are the TLS key exchange groups that resist a quantum
// adversary: the hybrid ML-KEM groups browsers and CDNs negotiate today, and
// pure ML-KEM.
//
//nolint:gochecknoglobals // read-only lookup table
var postQuantumGroups = map[tls.CurveID]bool{
	tls.X25519MLKEM768:     true,
	tls.SecP256r1MLKEM768:  true,
	tls.SecP384r1MLKEM1024: true,
	tls.MLKEM1024:          true,
}

// postQuantumSignatures are the certificate signature algorithms that resist a
// quantum adversary.
//
//nolint:gochecknoglobals // read-only lookup table
var postQuantumSignatures = map[x509.SignatureAlgorithm]bool{
	x509.MLDSA44: true,
	x509.MLDSA65: true,
	x509.MLDSA87: true,
}

// isPostQuantumKeyExchange reports whether the negotiated group is post-quantum.
func isPostQuantumKeyExchange(curve tls.CurveID) bool {
	return postQuantumGroups[curve]
}

// keyExchangeName is the negotiated group's name, or "" when there is none
// (a legacy RSA key exchange).
func keyExchangeName(curve tls.CurveID) string {
	if curve == 0 {
		return ""
	}

	return curve.String()
}

// isPostQuantumSignature reports whether a certificate is signed with a
// post-quantum algorithm (ML-DSA).
func isPostQuantumSignature(cert *x509.Certificate) bool {
	return postQuantumSignatures[cert.SignatureAlgorithm]
}

// publicKeyDescription names a certificate's key with its size, such as
// "RSA-2048" or "ECDSA-P256".
func publicKeyDescription(cert *x509.Certificate) string {
	switch key := cert.PublicKey.(type) {
	case *rsa.PublicKey:
		return fmt.Sprintf("RSA-%d", key.N.BitLen())
	case *ecdsa.PublicKey:
		return "ECDSA-" + key.Curve.Params().Name
	case ed25519.PublicKey:
		return "Ed25519"
	default:
		return cert.PublicKeyAlgorithm.String()
	}
}

// isPostQuantumChain reports whether every presented certificate is signed
// with a post-quantum algorithm. The root is usually not presented, and its
// self-signature is not what the client relies on.
func isPostQuantumChain(certs []*x509.Certificate) bool {
	for _, cert := range certs {
		if !isPostQuantumSignature(cert) {
			return false
		}
	}

	return len(certs) > 0
}

// applyPostQuantum reports the negotiated key exchange and whether the chain is
// signed with a post-quantum algorithm. Each requirement the check sets and the
// server does not meet turns an otherwise-up result to Warning: the endpoint
// works and is encrypted, so it does not page. A result already Down stays
// Down.
func applyPostQuantum(
	state *tls.ConnectionState, params execParams, status checkerdef.Status, output map[string]any,
) checkerdef.Status {
	postQuantum := isPostQuantumKeyExchange(state.CurveID)
	postQuantumCert := isPostQuantumChain(state.PeerCertificates)
	exchange := keyExchangeName(state.CurveID)

	if exchange != "" {
		output["keyExchange"] = exchange
	}

	output["postQuantum"] = postQuantum
	output["postQuantumCertificate"] = postQuantumCert

	var reasons []string

	if params.requirePostQuantum && !postQuantum {
		output["postQuantumWarning"] = true

		if exchange == "" {
			exchange = "RSA"
		}

		reasons = append(reasons, fmt.Sprintf("key exchange %s is not post-quantum", exchange))
	}

	if params.requirePostQuantumCertificate && !postQuantumCert {
		output["postQuantumCertificateWarning"] = true
		reasons = append(reasons, fmt.Sprintf(
			"certificate signature %s is not post-quantum",
			firstClassicalSignature(state.PeerCertificates),
		))
	}

	if len(reasons) == 0 || (status != checkerdef.StatusUp && status != checkerdef.StatusWarning) {
		return status
	}

	if _, hasError := output[checkerdef.OutputKeyError]; !hasError {
		output[checkerdef.OutputKeyError] = strings.Join(reasons, "; ")
	}

	return checkerdef.StatusWarning
}

// firstClassicalSignature names the signature algorithm of the first presented
// certificate that is not post-quantum.
func firstClassicalSignature(certs []*x509.Certificate) string {
	for _, cert := range certs {
		if !isPostQuantumSignature(cert) {
			return cert.SignatureAlgorithm.String()
		}
	}

	return "none"
}
