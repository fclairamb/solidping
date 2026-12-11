// Package agents implements the server-side identity, enrollment, and
// signature-authentication primitives for deported (org-scoped) check agents.
//
// A deported agent holds two keypairs it generates itself and never shares the
// private halves of:
//
//   - Ed25519 for identity — every reconnect and signed HTTP call is
//     authenticated by an Ed25519 signature. The current (v2) challenge covers
//     method|requestURI|timestamp|nonce|sha256(body), so the signature binds
//     the query string and the exact payload, not just the path. The legacy
//     v1 challenge (method|path|timestamp|nonce) is still verified for older
//     agents. The server never stores a replayable bearer credential for an
//     agent, only its public key.
//   - X25519 (age) for credential decryption — see internal/crypto/credentials.
//
// Enrollment is one-shot: an admin mints a token (shown once), the agent presents
// it on its first connection, and the server atomically consumes it while
// creating the agent row.
package agents

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// EnrollmentTokenPrefix is prepended to a minted enrollment token so it is
// recognizable in logs and pasteable config. The token is shown exactly once at
// creation; only its SHA-256 hash is ever stored.
const EnrollmentTokenPrefix = "spe_"

// enrollmentTokenBytes is the number of random bytes in an enrollment token.
const enrollmentTokenBytes = 32

// DefaultClockSkew is the accepted +/- clock skew for reconnect signatures.
const DefaultClockSkew = 5 * time.Minute

// Errors returned by the agent crypto/auth primitives.
var (
	ErrBadSignature     = errors.New("agent signature verification failed")
	ErrClockSkew        = errors.New("agent request timestamp outside accepted clock skew")
	ErrInvalidPublicKey = errors.New("invalid ed25519 public key")
	ErrInvalidTimestamp = errors.New("invalid timestamp")
)

// GenerateEnrollmentToken returns a fresh one-shot enrollment token (with the
// spe_ prefix) and its SHA-256 hash, in that order. Only the hash is persisted;
// the token is displayed once and never stored.
func GenerateEnrollmentToken() (string, string, error) {
	buf := make([]byte, enrollmentTokenBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", "", fmt.Errorf("generate enrollment token: %w", err)
	}

	token := EnrollmentTokenPrefix + hex.EncodeToString(buf)

	return token, HashEnrollmentToken(token), nil
}

// HashEnrollmentToken returns the SHA-256 hex digest of an enrollment token. The
// server stores and looks up tokens exclusively by this hash.
func HashEnrollmentToken(token string) string {
	sum := sha256.Sum256([]byte(token))

	return hex.EncodeToString(sum[:])
}

// KeyFingerprint returns a short, stable, non-secret fingerprint of a
// base64-encoded Ed25519 public key, shown in UI/logs to identify an agent.
func KeyFingerprint(publicKeyB64 string) string {
	sum := sha256.Sum256([]byte(publicKeyB64))

	return hex.EncodeToString(sum[:8])
}

// SignatureChallenge builds the LEGACY (v1) canonical message an agent signs:
// the HTTP method, request path, timestamp, and nonce joined by '|'. It covers
// neither the query string nor the body; kept only so agents that have not
// upgraded yet can still authenticate. New signatures use SignatureChallengeV2.
func SignatureChallenge(method, path, timestamp, nonce string) []byte {
	return []byte(method + "|" + path + "|" + timestamp + "|" + nonce)
}

// SignatureVersionV2 is the value of the X-Sp-Signature-Version header that
// marks a request as signed with the v2 challenge. An absent header means the
// legacy v1 challenge; any other value is refused.
const SignatureVersionV2 = "2"

// HeaderSignatureVersion carries the challenge version the agent signed with.
// Same name on the agent side and on both server verification paths (HTTP
// signed calls and the WebSocket reconnect).
const HeaderSignatureVersion = "X-Sp-Signature-Version"

// signatureChallengeV2Prefix namespaces the v2 canonical message so a v1
// challenge can never be reinterpreted as a v2 one (or the reverse): the two
// formats are unambiguous even before the version header is consulted.
const signatureChallengeV2Prefix = "v2|"

// SignatureChallengeV2 builds the canonical message an agent signs for a
// request: version prefix, HTTP method, full request URI (path AND query),
// timestamp, nonce, and the hex SHA-256 of the exact body bytes (the hash of
// the empty slice for a bodyless call). Binding the query and the body is what
// keeps an on-path attacker on a plain-HTTP agent link from rewriting a
// capture's topic or content, or a worker task's result, inside a validly
// signed, nonce-fresh request.
func SignatureChallengeV2(method, requestURI, timestamp, nonce string, body []byte) []byte {
	sum := sha256.Sum256(body)

	return []byte(signatureChallengeV2Prefix + method + "|" + requestURI + "|" +
		timestamp + "|" + nonce + "|" + hex.EncodeToString(sum[:]))
}

// VerifySignatureV2 checks an Ed25519 signature over the v2 challenge. Both
// the public key and the signature are base64 (standard encoding). body must
// be the exact bytes received (nil for a bodyless call).
func VerifySignatureV2(
	publicKeyB64, method, requestURI, timestamp, nonce string, body []byte, signatureB64 string,
) error {
	pub, err := ParsePublicKey(publicKeyB64)
	if err != nil {
		return err
	}

	sig, err := base64.StdEncoding.DecodeString(signatureB64)
	if err != nil {
		return fmt.Errorf("%w: decode signature: %w", ErrBadSignature, err)
	}

	if !ed25519.Verify(pub, SignatureChallengeV2(method, requestURI, timestamp, nonce, body), sig) {
		return ErrBadSignature
	}

	return nil
}

// VerifySignature checks an Ed25519 signature over the LEGACY (v1) reconnect
// challenge. Both the public key and the signature are base64 (standard
// encoding). Kept for agents that have not upgraded to the v2 challenge; new
// verification paths use VerifySignatureV2.
func VerifySignature(publicKeyB64, method, path, timestamp, nonce, signatureB64 string) error {
	pub, err := ParsePublicKey(publicKeyB64)
	if err != nil {
		return err
	}

	sig, err := base64.StdEncoding.DecodeString(signatureB64)
	if err != nil {
		return fmt.Errorf("%w: decode signature: %w", ErrBadSignature, err)
	}

	if !ed25519.Verify(pub, SignatureChallenge(method, path, timestamp, nonce), sig) {
		return ErrBadSignature
	}

	return nil
}

// ParsePublicKey decodes a base64 Ed25519 public key and validates its length.
func ParsePublicKey(publicKeyB64 string) (ed25519.PublicKey, error) {
	raw, err := base64.StdEncoding.DecodeString(publicKeyB64)
	if err != nil {
		return nil, fmt.Errorf("%w: decode: %w", ErrInvalidPublicKey, err)
	}

	if len(raw) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("%w: got %d bytes, want %d", ErrInvalidPublicKey, len(raw), ed25519.PublicKeySize)
	}

	return ed25519.PublicKey(raw), nil
}

// ValidateTimestamp parses an RFC3339 timestamp and ensures it is within +/- skew
// of now.
func ValidateTimestamp(timestamp string, now time.Time, skew time.Duration) error {
	ts, err := time.Parse(time.RFC3339, timestamp)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidTimestamp, err)
	}

	delta := now.Sub(ts)
	if delta < 0 {
		delta = -delta
	}

	if delta > skew {
		return fmt.Errorf("%w: %s off", ErrClockSkew, delta)
	}

	return nil
}

// AgentKeys is the full keypair set an agent generates at first startup. The
// private halves stay on the agent (persisted to file or env); only the two
// public strings are ever sent to the server.
type AgentKeys struct {
	// Ed25519PublicKey is the base64 identity public key (auth signatures).
	Ed25519PublicKey string `json:"ed25519PublicKey"`
	// Ed25519PrivateKey is the base64 identity private key (agent-only).
	Ed25519PrivateKey string `json:"ed25519PrivateKey"`
	// X25519Recipient is the age recipient ("age1…") credentials are sealed to.
	X25519Recipient string `json:"x25519Recipient"`
	// X25519Identity is the age identity ("AGE-SECRET-KEY-1…", agent-only).
	// With SealingIdentities, it is the classic identity the server currently
	// seals to, so an older binary reading the file still starts.
	X25519Identity string `json:"x25519Identity"`
	// SealingIdentities are every sealing identity the agent holds, newest
	// first (issue #1177 part B): the newest is the one it registers, the
	// older ones open the blobs not yet re-wrapped. A file written before it
	// existed reads as [X25519Identity] (NormalizeSealing).
	SealingIdentities []string `json:"sealingIdentities,omitempty"`
}

// NormalizeSealing fills SealingIdentities from X25519Identity on keys
// written before it existed.
func (k *AgentKeys) NormalizeSealing() {
	if len(k.SealingIdentities) == 0 && k.X25519Identity != "" {
		k.SealingIdentities = []string{k.X25519Identity}
	}
}

// SealingIdentityList returns every sealing identity, newest first.
func (k *AgentKeys) SealingIdentityList() []string {
	if len(k.SealingIdentities) == 0 {
		if k.X25519Identity == "" {
			return nil
		}

		return []string{k.X25519Identity}
	}

	return append([]string(nil), k.SealingIdentities...)
}

// NewestSealingRecipient returns the public key of the newest sealing
// identity: the one the agent registers.
func (k *AgentKeys) NewestSealingRecipient() (string, error) {
	identities := k.SealingIdentityList()
	if len(identities) == 0 {
		return "", credentials.ErrInvalidIdentity
	}

	return credentials.RecipientOf(identities[0])
}

// AddSealingIdentity generates a new sealing identity and puts it first. The
// classic fields keep the key the server seals to until it confirms the new
// one (SetServerSealingKey).
func (k *AgentKeys) AddSealingIdentity() (string, error) {
	k.NormalizeSealing()

	identity, recipient, err := credentials.GenerateSealingKeypair()
	if err != nil {
		return "", err
	}

	k.SealingIdentities = append([]string{identity}, k.SealingIdentities...)

	return recipient, nil
}

// SetServerSealingKey points the classic fields at the held identity whose
// fingerprint is the one the server currently seals to. It reports whether it
// changed anything.
func (k *AgentKeys) SetServerSealingKey(fingerprint string) bool {
	for _, identity := range k.SealingIdentityList() {
		recipient, err := credentials.RecipientOf(identity)
		if err != nil || credentials.RecipientFingerprint(recipient) != fingerprint {
			continue
		}

		if k.X25519Identity == identity && k.X25519Recipient == recipient {
			return false
		}

		k.X25519Identity = identity
		k.X25519Recipient = recipient

		return true
	}

	return false
}

// KeepSealingIdentities drops the sealing identities whose fingerprint is not
// in keep, never the newest one. It reports whether it dropped any.
func (k *AgentKeys) KeepSealingIdentities(keep ...string) bool {
	identities := k.SealingIdentityList()
	if len(identities) <= 1 {
		return false
	}

	kept := identities[:1:1]

	for _, identity := range identities[1:] {
		recipient, err := credentials.RecipientOf(identity)
		if err == nil && slices.Contains(keep, credentials.RecipientFingerprint(recipient)) {
			kept = append(kept, identity)
		}
	}

	if len(kept) == len(identities) {
		return false
	}

	k.SealingIdentities = kept

	return true
}

// UseClassicSealingKey replaces the sealing identity of a new agent, never
// enrolled, by a classic X25519 one: its server does not announce hybrid keys
// (no sealingKinds on the hello) and could not seal to a hybrid key.
func (k *AgentKeys) UseClassicSealingKey() error {
	identity, recipient, err := credentials.GenerateClassicKeypairForLegacyServer()
	if err != nil {
		return err
	}

	k.X25519Identity = identity
	k.X25519Recipient = recipient
	k.SealingIdentities = []string{identity}

	return nil
}

// HasOnlyClassicSealingKey reports whether every sealing identity the agent
// holds is classic (X25519): it holds no hybrid key yet.
func (k *AgentKeys) HasOnlyClassicSealingKey() bool {
	identities := k.SealingIdentityList()
	if len(identities) == 0 {
		return false
	}

	for _, identity := range identities {
		if kind, err := credentials.IdentityKind(identity); err != nil || kind != credentials.KindClassic {
			return false
		}
	}

	return true
}

// GenerateAgentKeys generates a fresh Ed25519 identity keypair and a hybrid
// (post-quantum) age sealing keypair for a new agent. Used agent-side at
// enrollment.
func GenerateAgentKeys() (*AgentKeys, error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generate ed25519 key: %w", err)
	}

	identity, recipient, err := credentials.GenerateSealingKeypair()
	if err != nil {
		return nil, err
	}

	return &AgentKeys{
		Ed25519PublicKey:  base64.StdEncoding.EncodeToString(pub),
		Ed25519PrivateKey: base64.StdEncoding.EncodeToString(priv),
		X25519Recipient:   recipient,
		X25519Identity:    identity,
		SealingIdentities: []string{identity},
	}, nil
}

// Sign produces the base64 Ed25519 signature over the LEGACY (v1) challenge,
// using a base64 private key. Kept so tests can still mint old-style agent
// signatures; agents sign with SignV2.
func (k *AgentKeys) Sign(method, path, timestamp, nonce string) (string, error) {
	return k.signChallenge(SignatureChallenge(method, path, timestamp, nonce))
}

// SignV2 produces the base64 Ed25519 signature over the v2 challenge: the full
// request URI (path AND query) and the exact body bytes are bound into the
// signature. Used agent-side for every signed call (WS reconnect included,
// with a nil body).
func (k *AgentKeys) SignV2(method, requestURI, timestamp, nonce string, body []byte) (string, error) {
	return k.signChallenge(SignatureChallengeV2(method, requestURI, timestamp, nonce, body))
}

// signChallenge signs a canonical challenge with the agent's Ed25519 private
// key — the one place the private half is decoded and used.
func (k *AgentKeys) signChallenge(challenge []byte) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(k.Ed25519PrivateKey)
	if err != nil {
		return "", fmt.Errorf("decode private key: %w", err)
	}

	if len(raw) != ed25519.PrivateKeySize {
		return "", fmt.Errorf("%w: bad private key length", ErrBadSignature)
	}

	sig := ed25519.Sign(ed25519.PrivateKey(raw), challenge)

	return base64.StdEncoding.EncodeToString(sig), nil
}

// ConstantTimeHashEqual compares two token hashes without leaking timing.
func ConstantTimeHashEqual(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

// WorkerSlug derives the deterministic workers.slug an enrolled agent's worker
// row uses. It lives here (rather than in the WS handler) because the agent GC
// job must resolve the same slug to retire a dead machine's worker row.
func WorkerSlug(agentUID string) string {
	compact := strings.ReplaceAll(agentUID, "-", "")
	if len(compact) > 12 {
		compact = compact[:12]
	}

	return workerSlugPrefix + strings.ToLower(compact)
}

// workerSlugPrefix starts the workers.slug of every enrolled agent's row.
const workerSlugPrefix = models.AgentWorkerSlugPrefix

// IsWorkerSlug reports whether a workers.slug is an enrolled agent's (see
// WorkerSlug). Such a worker gets its jobs over the agent protocol, with every
// `${param:…}` already resolved by the server, unlike a direct-DB worker.
func IsWorkerSlug(slug string) bool {
	return strings.HasPrefix(slug, workerSlugPrefix)
}
