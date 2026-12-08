package checkssl

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"fmt"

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

// applyPostQuantum reports the negotiated key exchange and whether the leaf is
// signed with a post-quantum algorithm. When the check requires a post-quantum
// key exchange and the server negotiated a classical one, an otherwise-up result
// becomes Warning: the endpoint works and is encrypted, so it does not page. A
// result already Down stays Down.
func applyPostQuantum(
	state *tls.ConnectionState, required bool, status checkerdef.Status, output map[string]any,
) checkerdef.Status {
	postQuantum := isPostQuantumKeyExchange(state.CurveID)
	exchange := keyExchangeName(state.CurveID)

	if exchange != "" {
		output["keyExchange"] = exchange
	}

	output["postQuantum"] = postQuantum
	output["postQuantumCertificate"] = isPostQuantumSignature(state.PeerCertificates[0])

	if !required || postQuantum {
		return status
	}

	output["postQuantumWarning"] = true

	if status != checkerdef.StatusUp && status != checkerdef.StatusWarning {
		return status
	}

	if exchange == "" {
		exchange = "RSA"
	}

	if _, hasError := output[checkerdef.OutputKeyError]; !hasError {
		output[checkerdef.OutputKeyError] = fmt.Sprintf("key exchange %s is not post-quantum", exchange)
	}

	return checkerdef.StatusWarning
}
