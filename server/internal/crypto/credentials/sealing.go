package credentials

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"sort"
	"strings"

	"filippo.io/age"
)

// Asymmetric (region-sealed) envelope constants. The sealed envelope lives in
// the SAME `config_private` TEXT column as the v1 symmetric envelope, but with a
// distinct version/alg marker so the two never collide and either side can tell
// which decrypt path applies. Credentials destined only for an org-private
// region are sealed to the region's agents' keys — the server cannot recover
// them after write (it holds no matching identity).
//
// Two key kinds exist (issue #1177 part C): classic age X25519 keys, which
// still open the blobs sealed before, and hybrid post-quantum keys
// (ML-KEM-768 + X25519), the only kind generated now. A blob is sealed to keys
// of one kind; its envelope `alg` names that kind.
const (
	sealedEnvelopeVersion = 2
	// SealedAlgClassic is the envelope alg of a blob sealed to X25519 keys.
	SealedAlgClassic = "age-x25519"
	// SealedAlgHybrid is the envelope alg of a blob sealed to hybrid keys.
	SealedAlgHybrid = "age-mlkem768x25519"
)

// Kind is the kind of a sealing key (recipient or identity).
type Kind string

// Sealing key kinds. The values are the ones the hellos carry in sealingKinds.
const (
	// KindClassic is an age X25519 key ("age1…", "AGE-SECRET-KEY-1…").
	KindClassic Kind = "x25519"
	// KindHybrid is an age ML-KEM-768 + X25519 key ("age1pq1…",
	// "AGE-SECRET-KEY-PQ-1…").
	KindHybrid Kind = "mlkem768x25519"
)

// Key string prefixes. A prefix only routes to a parser: it never validates.
const (
	hybridRecipientPrefix  = "age1pq1"
	classicRecipientPrefix = "age1"
	hybridIdentityPrefix   = "AGE-SECRET-KEY-PQ-1"
	classicIdentityPrefix  = "AGE-SECRET-KEY-1"
)

// Age header stanza types of each kind.
const (
	stanzaTypeClassic = "X25519"
	stanzaTypeHybrid  = "mlkem768x25519"
)

// Alg returns the envelope alg of a blob sealed to keys of this kind.
func (k Kind) Alg() string {
	if k == KindHybrid {
		return SealedAlgHybrid
	}

	return SealedAlgClassic
}

// stanzaType returns the age stanza type of this kind.
func (k Kind) stanzaType() string {
	if k == KindHybrid {
		return stanzaTypeHybrid
	}

	return stanzaTypeClassic
}

// kindOfAlg returns the kind of an envelope alg.
func kindOfAlg(alg string) (Kind, bool) {
	switch alg {
	case SealedAlgClassic:
		return KindClassic, true
	case SealedAlgHybrid:
		return KindHybrid, true
	default:
		return "", false
	}
}

// SupportedSealingKinds is what the server announces on both hellos.
func SupportedSealingKinds() []string {
	return []string{string(KindClassic), string(KindHybrid)}
}

// Errors returned by the sealing primitive.
var (
	ErrNoRecipients        = errors.New("no recipients to seal credentials to")
	ErrNotSealedEnvelope   = errors.New("envelope is not an age sealed blob")
	ErrInvalidRecipient    = errors.New("invalid age recipient")
	ErrInvalidIdentity     = errors.New("invalid age identity")
	ErrMixedRecipientKinds = errors.New("recipients mix classic and hybrid keys: a blob is sealed to keys of one kind")
	ErrSealedAlgMismatch   = errors.New("sealed envelope alg does not match its ciphertext")
)

// sealedEnvelopeJSON is the on-disk shape of a region-sealed blob. `CT` is the
// base64 of the raw age binary file (JSON of the secret map encrypted to every
// recipient). `Fingerprints` records which recipients the blob was sealed to so
// a "needs re-seal" state can be computed (recipient set vs current active
// agents) without decrypting.
type sealedEnvelopeJSON struct {
	Version      int      `json:"v"`
	Alg          string   `json:"alg"`
	Fingerprints []string `json:"fingerprints"`
	CT           string   `json:"ct"`
	// Origin records who produced the ciphertext: SealOriginServer,
	// SealOriginBrowser (spec 2026-11-08-01) or SealOriginAgent (a peer
	// re-wrap of a server blob, spec 2026-11-12-03). Written by the server, never
	// taken from a request. Absent on legacy server-sealed blobs. The agent's
	// decoder ignores it.
	Origin string `json:"origin,omitempty"`
	// Bound records that the client said it sealed a `_binding` next to the
	// secrets (spec 2026-11-11-01). Display only (the Re-seal page lists the
	// unbound blobs): the agent checks the binding inside the plaintext and
	// never trusts this flag.
	Bound bool `json:"bound,omitempty"`
	// TargetFields records the target list the client said it digested the
	// binding over (spec 2026-11-12-02). Display only, like Bound: the Re-seal
	// page compares it with the type's current list. Absent on blobs bound
	// before it existed.
	TargetFields []string `json:"targetFields,omitempty"`
	// Unconfirmed records a blob re-sealed by an agent (peer re-wrap) that no
	// second agent confirmed (spec 2026-11-11-02): NeedsReseal keeps it
	// flagged until a re-wrap is confirmed or the secrets are typed again.
	Unconfirmed bool `json:"unconfirmed,omitempty"`
}

// Seal origins (spec 2026-11-08-01).
const (
	// SealOriginServer marks a blob the server sealed from plaintext it
	// received.
	SealOriginServer = "server"
	// SealOriginBrowser marks a blob sealed by the client (dash0 or any API
	// client) for the agents' public keys: the server never saw the plaintext.
	SealOriginBrowser = "browser"
	// SealOriginAgent marks a server blob an agent re-sealed (peer re-wrap,
	// spec 2026-11-12-03): the server never saw the new plaintext, so it gets
	// the strict-keys rule of a browser blob at claim.
	SealOriginAgent = "agent"
)

// MaxSealedCiphertextBytes caps a client-sealed age file (decoded).
const MaxSealedCiphertextBytes = 64 * 1024

// Client-sealed ciphertext validation errors.
var (
	ErrSealedCiphertextEncoding = errors.New("ct is not valid base64")
	ErrSealedCiphertextTooLarge = errors.New("ct is larger than 64 KiB")
	ErrSealedCiphertextHeader   = errors.New("ct is not an age file sealed only to recipients of one supported kind")
	ErrSealedStanzaCount        = errors.New("ct does not hold one stanza per fingerprint")
	// ErrSealedTooLargeForRecipients is a blob sealed to so many agents that
	// it exceeds MaxSealedCiphertextBytes (hybrid stanzas weigh ~1.5 KB each).
	ErrSealedTooLargeForRecipients = errors.New("the sealed secrets exceed 64 KiB for this many agent keys: " +
		"give the private region a shared region key")
)

// RecipientFingerprint returns a short, stable, non-secret fingerprint of an age
// X25519 recipient string (public key). Used to record who a sealed blob was
// sealed to and to detect membership drift. Safe to show in UI/logs.
func RecipientFingerprint(recipient string) string {
	sum := sha256.Sum256([]byte(recipient))

	return hex.EncodeToString(sum[:8])
}

// GenerateSealingKeypair generates a fresh hybrid (post-quantum) age
// identity. It returns the secret identity string ("AGE-SECRET-KEY-PQ-1…",
// kept by the agent or the operator) and the public recipient string
// ("age1pq1…", stored on the server so credentials can be sealed to it), in
// that order. The server never holds the identity.
func GenerateSealingKeypair() (string, string, error) {
	id, err := age.GenerateHybridIdentity()
	if err != nil {
		return "", "", fmt.Errorf("generate hybrid identity: %w", err)
	}

	return id.String(), id.Recipient().String(), nil
}

// GenerateClassicKeypairForLegacyServer generates a classic age X25519
// identity, in the order of GenerateSealingKeypair. Its only non-test caller
// is a new agent enrolling with a server that does not announce hybrid keys
// (no sealingKinds on its hello): such a server cannot seal to a hybrid key.
// TestNoClassicKeyGeneration keeps it the only place that generates one.
func GenerateClassicKeypairForLegacyServer() (string, string, error) {
	//nolint:staticcheck // classic keys only for servers that predate hybrid keys
	id, err := age.GenerateX25519Identity()
	if err != nil {
		return "", "", fmt.Errorf("generate x25519 identity: %w", err)
	}

	return id.String(), id.Recipient().String(), nil
}

// KeyKind returns the kind of an age recipient: an `age1pq1` prefix is
// hybrid, any other `age1` is classic. The key is then parsed with the parser
// of its kind: a prefix match alone never validates.
func KeyKind(recipient string) (Kind, error) {
	_, kind, err := parseRecipient(recipient)

	return kind, err
}

// IdentityKind returns the kind of an age identity, parsed like KeyKind.
func IdentityKind(identity string) (Kind, error) {
	_, kind, err := parseIdentity(identity)

	return kind, err
}

// parseRecipient parses a recipient of either kind.
func parseRecipient(recipient string) (age.Recipient, Kind, error) {
	switch {
	case strings.HasPrefix(recipient, hybridRecipientPrefix):
		rec, err := age.ParseHybridRecipient(recipient)
		if err != nil {
			return nil, "", fmt.Errorf("%w: %w", ErrInvalidRecipient, err)
		}

		return rec, KindHybrid, nil
	case strings.HasPrefix(recipient, classicRecipientPrefix):
		//nolint:staticcheck // classic keys still open existing blobs
		rec, err := age.ParseX25519Recipient(recipient)
		if err != nil {
			return nil, "", fmt.Errorf("%w: %w", ErrInvalidRecipient, err)
		}

		return rec, KindClassic, nil
	default:
		return nil, "", fmt.Errorf("%w: not an age recipient (age1…)", ErrInvalidRecipient)
	}
}

// parseIdentity parses an identity of either kind.
func parseIdentity(identity string) (age.Identity, Kind, error) {
	switch {
	case strings.HasPrefix(identity, hybridIdentityPrefix):
		id, err := age.ParseHybridIdentity(identity)
		if err != nil {
			return nil, "", fmt.Errorf("%w: %w", ErrInvalidIdentity, err)
		}

		return id, KindHybrid, nil
	case strings.HasPrefix(identity, classicIdentityPrefix):
		id, err := age.ParseX25519Identity(identity)
		if err != nil {
			return nil, "", fmt.Errorf("%w: %w", ErrInvalidIdentity, err)
		}

		return id, KindClassic, nil
	default:
		return nil, "", fmt.Errorf("%w: not an age identity (AGE-SECRET-KEY-…)", ErrInvalidIdentity)
	}
}

// RecipientsKind returns the common kind of a recipient list, or
// ErrMixedRecipientKinds when it mixes kinds.
func RecipientsKind(recipients []string) (Kind, error) {
	var kind Kind

	for _, recipient := range recipients {
		recKind, err := KeyKind(recipient)
		if err != nil {
			return "", err
		}

		if kind != "" && recKind != kind {
			return "", ErrMixedRecipientKinds
		}

		kind = recKind
	}

	if kind == "" {
		return "", ErrNoRecipients
	}

	return kind, nil
}

// SealForRecipients seals a map of secret fields to one or more age X25519
// recipients (the public keys of every active agent of the check's private
// region). Any recipient with the matching identity can unseal; the server, which
// holds no identity, cannot. The recipient set must be non-empty.
func SealForRecipients(recipients []string, secrets map[string]any) (string, error) {
	if len(recipients) == 0 {
		return "", ErrNoRecipients
	}

	parsed := make([]age.Recipient, 0, len(recipients))
	fingerprints := make([]string, 0, len(recipients))

	var kind Kind

	for _, recipient := range recipients {
		rec, recKind, parseErr := parseRecipient(recipient)
		if parseErr != nil {
			return "", parseErr
		}

		if kind != "" && recKind != kind {
			return "", ErrMixedRecipientKinds
		}

		kind = recKind

		parsed = append(parsed, rec)
		fingerprints = append(fingerprints, RecipientFingerprint(recipient))
	}

	sort.Strings(fingerprints)

	body, err := json.Marshal(secrets)
	if err != nil {
		return "", fmt.Errorf("marshal secrets: %w", err)
	}

	var buf bytes.Buffer

	writer, err := age.Encrypt(&buf, parsed...)
	if err != nil {
		return "", fmt.Errorf("age encrypt: %w", err)
	}

	if _, writeErr := writer.Write(body); writeErr != nil {
		return "", fmt.Errorf("age write: %w", writeErr)
	}

	if closeErr := writer.Close(); closeErr != nil {
		return "", fmt.Errorf("age close: %w", closeErr)
	}

	if buf.Len() > MaxSealedCiphertextBytes {
		return "", fmt.Errorf("%w (%d recipients)", ErrSealedTooLargeForRecipients, len(recipients))
	}

	envelope := sealedEnvelopeJSON{
		Version:      sealedEnvelopeVersion,
		Alg:          kind.Alg(),
		Fingerprints: fingerprints,
		CT:           base64.StdEncoding.EncodeToString(buf.Bytes()),
		Origin:       SealOriginServer,
	}

	out, err := json.Marshal(envelope)
	if err != nil {
		return "", fmt.Errorf("marshal sealed envelope: %w", err)
	}

	return string(out), nil
}

// UnsealWithIdentity unseals a region-sealed envelope with an age identity
// string. Returns ErrNotSealedEnvelope when the blob is not a v2 age envelope
// (e.g. it is the v1 symmetric envelope); the caller can then fall back to the
// symmetric path. A wrong/removed identity yields a decrypt error — the agent
// surfaces this as a clear "credentials not sealed for this agent" job error.
func UnsealWithIdentity(identity, envelope string) (map[string]any, error) {
	return UnsealWithIdentities(envelope, identity)
}

// UnsealWithIdentities unseals a region-sealed envelope with any of several age
// identities of either kind: the agent's own keys and the shared region keys it holds
// (spec 2026-11-08-01 §2). age tries each identity against each stanza.
func UnsealWithIdentities(envelope string, identities ...string) (map[string]any, error) {
	env, err := parseSealedEnvelope(envelope)
	if err != nil {
		return nil, err
	}

	parsed := make([]age.Identity, 0, len(identities))

	for _, identity := range identities {
		id, _, parseErr := parseIdentity(identity)
		if parseErr != nil {
			return nil, parseErr
		}

		parsed = append(parsed, id)
	}

	if len(parsed) == 0 {
		return nil, ErrInvalidIdentity
	}

	raw, err := base64.StdEncoding.DecodeString(env.CT)
	if err != nil {
		return nil, fmt.Errorf("decode sealed ciphertext: %w", err)
	}

	if kindErr := checkStanzaKind(raw, env.kind()); kindErr != nil {
		return nil, kindErr
	}

	rdr, err := age.Decrypt(bytes.NewReader(raw), parsed...)
	if err != nil {
		return nil, fmt.Errorf("age decrypt: %w", err)
	}

	plain, err := io.ReadAll(rdr)
	if err != nil {
		return nil, fmt.Errorf("read sealed plaintext: %w", err)
	}

	out := map[string]any{}
	if err := json.Unmarshal(plain, &out); err != nil {
		return nil, fmt.Errorf("unmarshal sealed plaintext: %w", err)
	}

	return out, nil
}

// RecipientOf returns the public recipient ("age1…" or "age1pq1…") of an age
// identity string of either kind.
func RecipientOf(identity string) (string, error) {
	id, kind, err := parseIdentity(identity)
	if err != nil {
		return "", err
	}

	if kind == KindHybrid {
		hybrid, _ := id.(*age.HybridIdentity)

		return hybrid.Recipient().String(), nil
	}

	classic, _ := id.(*age.X25519Identity)

	return classic.Recipient().String(), nil
}

// ValidateRecipient reports whether recipient is a valid age recipient of a
// supported kind (classic or hybrid).
func ValidateRecipient(recipient string) error {
	_, _, err := parseRecipient(recipient)

	return err
}

// ValidateHybridRecipient reports whether recipient is a valid hybrid age
// recipient: the only kind a new key may be (enrollment, rotation, region key).
func ValidateHybridRecipient(recipient string) error {
	kind, err := KeyKind(recipient)
	if err != nil {
		return err
	}

	if kind != KindHybrid {
		return ErrClassicKey
	}

	return nil
}

// ErrClassicKey is a classic (X25519) key where only a hybrid one is accepted.
var ErrClassicKey = errors.New("classic age X25519 keys are no longer accepted: use a hybrid (age1pq1…) key")

// Sealing key strengths, ordered: a rotation never replaces a key by a weaker
// one (issue #1177 part B).
const (
	// SealingKeyClassic is an age X25519 recipient.
	SealingKeyClassic = 1
	// SealingKeyHybrid is an age ML-KEM-768 + X25519 recipient.
	SealingKeyHybrid = 2
)

// SealingKeyStrength returns the strength of a sealing recipient of a
// supported kind, or ErrInvalidRecipient.
func SealingKeyStrength(recipient string) (int, error) {
	kind, err := KeyKind(recipient)
	if err != nil {
		return 0, err
	}

	if kind == KindHybrid {
		return SealingKeyHybrid, nil
	}

	return SealingKeyClassic, nil
}

// ValidateSealedCiphertext sanity-checks a client-sealed age file before it is
// stored (spec 2026-11-08-01 §4.3): valid base64, at most 64 KiB, and an age
// header holding exactly wantStanzas stanzas, all of kind, and nothing else. age hides
// who a stanza is for, so this is a sanity check, not proof of the recipients.
func ValidateSealedCiphertext(ct string, kind Kind, wantStanzas int) error {
	raw, err := decodeSealedCiphertext(ct)
	if err != nil {
		return err
	}

	stanzas, err := headerStanzaTypes(raw)
	if err != nil {
		return err
	}

	for _, stanza := range stanzas {
		if stanza != kind.stanzaType() {
			return fmt.Errorf("%w: a %s stanza in a %s blob", ErrSealedCiphertextHeader, stanza, kind)
		}
	}

	if len(stanzas) != wantStanzas {
		return fmt.Errorf("%w: header has %d, fingerprints list %d", ErrSealedStanzaCount, len(stanzas), wantStanzas)
	}

	return nil
}

// CiphertextKind returns the kind of a client-sealed age file (base64): the
// kind of its stanzas, ErrSealedCiphertextHeader when they mix kinds or are
// of an unknown type.
func CiphertextKind(ct string) (Kind, error) {
	raw, err := decodeSealedCiphertext(ct)
	if err != nil {
		return "", err
	}

	stanzas, err := headerStanzaTypes(raw)
	if err != nil {
		return "", err
	}

	return stanzasKind(stanzas)
}

// stanzasKind returns the common kind of a list of stanza types.
func stanzasKind(stanzas []string) (Kind, error) {
	var kind Kind

	for _, stanza := range stanzas {
		var stanzaKind Kind

		switch stanza {
		case stanzaTypeClassic:
			stanzaKind = KindClassic
		case stanzaTypeHybrid:
			stanzaKind = KindHybrid
		default:
			return "", fmt.Errorf("%w: unknown stanza %q", ErrSealedCiphertextHeader, stanza)
		}

		if kind != "" && stanzaKind != kind {
			return "", fmt.Errorf("%w: stanzas mix classic and hybrid keys", ErrSealedCiphertextHeader)
		}

		kind = stanzaKind
	}

	if kind == "" {
		return "", fmt.Errorf("%w: no recipient stanza", ErrSealedCiphertextHeader)
	}

	return kind, nil
}

// checkStanzaKind refuses an age file whose stanzas are not all of kind (an
// envelope whose alg does not match its ciphertext).
func checkStanzaKind(raw []byte, kind Kind) error {
	stanzas, err := headerStanzaTypes(raw)
	if err != nil {
		return err
	}

	got, err := stanzasKind(stanzas)
	if err != nil {
		return err
	}

	if got != kind {
		return fmt.Errorf("%w: alg %s, stanzas %s", ErrSealedAlgMismatch, kind.Alg(), got)
	}

	return nil
}

// decodeSealedCiphertext decodes a base64 age file of at most 64 KiB.
func decodeSealedCiphertext(ct string) ([]byte, error) {
	if base64.StdEncoding.DecodedLen(len(ct)) > MaxSealedCiphertextBytes+3 {
		return nil, ErrSealedCiphertextTooLarge
	}

	raw, err := base64.StdEncoding.DecodeString(ct)
	if err != nil {
		return nil, ErrSealedCiphertextEncoding
	}

	if len(raw) > MaxSealedCiphertextBytes {
		return nil, ErrSealedCiphertextTooLarge
	}

	return raw, nil
}

// headerStanzaTypes returns the type of every recipient stanza of an age
// file's header.
func headerStanzaTypes(raw []byte) ([]string, error) {
	header, err := age.ExtractHeader(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrSealedCiphertextHeader, err)
	}

	var out []string

	for _, line := range strings.Split(string(header), "\n") {
		rest, ok := strings.CutPrefix(line, "-> ")
		if !ok {
			continue
		}

		stanza, _, _ := strings.Cut(rest, " ")
		out = append(out, stanza)
	}

	return out, nil
}

// BuildClientSealedEnvelope wraps a client-sealed age file into the stored v2
// envelope, with origin SealOriginBrowser. The fingerprints are sorted so the
// stored shape matches what SealForRecipients writes.
func BuildClientSealedEnvelope(kind Kind, fingerprints []string, ciphertext string) (string, error) {
	sorted := append([]string(nil), fingerprints...)
	sort.Strings(sorted)

	out, err := json.Marshal(sealedEnvelopeJSON{
		Version:      sealedEnvelopeVersion,
		Alg:          kind.Alg(),
		Fingerprints: sorted,
		CT:           ciphertext,
		Origin:       SealOriginBrowser,
	})
	if err != nil {
		return "", fmt.Errorf("marshal sealed envelope: %w", err)
	}

	return string(out), nil
}

// MarkSealedBound sets the display-only Bound flag of a sealed envelope, and
// the target list the client bound to (nil when it did not say).
func MarkSealedBound(envelope string, targetFields []string) (string, error) {
	env, err := parseSealedEnvelope(envelope)
	if err != nil {
		return "", err
	}

	env.Bound = true
	env.TargetFields = nil

	if len(targetFields) > 0 {
		fields := append([]string(nil), targetFields...)
		sort.Strings(fields)
		env.TargetFields = slices.Compact(fields)
	}

	out, err := json.Marshal(env)
	if err != nil {
		return "", fmt.Errorf("marshal sealed envelope: %w", err)
	}

	return string(out), nil
}

// IsSealedBound reports the display-only Bound flag of a sealed envelope.
func IsSealedBound(envelope string) bool {
	env, err := parseSealedEnvelope(envelope)

	return err == nil && env.Bound
}

// SealedBoundTargetFields returns the target list recorded on a bound
// envelope (MarkSealedBound), nil when none was recorded.
func SealedBoundTargetFields(envelope string) []string {
	env, err := parseSealedEnvelope(envelope)
	if err != nil {
		return nil
	}

	return env.TargetFields
}

// BindingStale reports whether the agents would refuse a bound blob for this
// public config because the type's target list grew since it was sealed (spec
// 2026-11-12-02): the digest over the list it was bound to (recorded, or the
// legacy list) differs from the digest over the current one. A blob whose new
// fields carry no value (a JS check with an empty env) is not stale.
func BindingStale(boundFields, currentFields []string, config map[string]any) bool {
	return CanonicalTarget(boundFields, config) != CanonicalTarget(currentFields, config)
}

// MarkSealedUnconfirmed sets the Unconfirmed flag of a sealed envelope: a
// peer re-wrap no second agent confirmed (spec 2026-11-11-02).
func MarkSealedUnconfirmed(envelope string) (string, error) {
	env, err := parseSealedEnvelope(envelope)
	if err != nil {
		return "", err
	}

	env.Unconfirmed = true

	out, err := json.Marshal(env)
	if err != nil {
		return "", fmt.Errorf("marshal sealed envelope: %w", err)
	}

	return string(out), nil
}

// IsSealedUnconfirmed reports the Unconfirmed flag of a sealed envelope.
func IsSealedUnconfirmed(envelope string) bool {
	env, err := parseSealedEnvelope(envelope)

	return err == nil && env.Unconfirmed
}

// SealedCiphertext returns the age file (base64) and the sorted fingerprints
// of a sealed envelope: what a client sends as sealedSecrets.ct and
// .fingerprints (spec 2026-11-10-03).
func SealedCiphertext(envelope string) (string, []string, error) {
	env, err := parseSealedEnvelope(envelope)
	if err != nil {
		return "", nil, err
	}

	fps := append([]string(nil), env.Fingerprints...)
	sort.Strings(fps)

	return env.CT, fps, nil
}

// SealForClient seals a secret map to recipients the way a client does and
// returns the parts of a sealedSecrets object: the sorted fingerprints and
// the base64 age file. Used by `solidping seal` and the agent's re-wrap.
func SealForClient(recipients []string, secrets map[string]any) ([]string, string, error) {
	envelope, err := SealForRecipients(recipients, secrets)
	if err != nil {
		return nil, "", err
	}

	ct, fps, err := SealedCiphertext(envelope)
	if err != nil {
		return nil, "", err
	}

	return fps, ct, nil
}

// RewrapSealedEnvelope replaces the ciphertext and fingerprints of a stored
// sealed envelope and keeps everything else (peer re-wrap, spec
// 2026-11-10-03): a blob re-sealed by an agent stays a browser blob when the
// browser sealed it. A server blob becomes an agent blob (spec 2026-11-12-03):
// its new plaintext came from an agent, not from the server.
func RewrapSealedEnvelope(envelope string, kind Kind, fingerprints []string, ciphertext string) (string, error) {
	env, err := parseSealedEnvelope(envelope)
	if err != nil {
		return "", err
	}

	if env.Origin != SealOriginBrowser {
		env.Origin = SealOriginAgent
	}

	sorted := append([]string(nil), fingerprints...)
	sort.Strings(sorted)

	env.Fingerprints = sorted
	env.CT = ciphertext
	// A re-wrap may move a classic blob to hybrid keys (region switch).
	env.Alg = kind.Alg()
	// A new ciphertext starts confirmed: the re-wrap marks it otherwise.
	env.Unconfirmed = false

	out, err := json.Marshal(env)
	if err != nil {
		return "", fmt.Errorf("marshal sealed envelope: %w", err)
	}

	return string(out), nil
}

// SealedOrigin returns who sealed a stored envelope: SealOriginBrowser,
// SealOriginAgent, SealOriginServer (also for a legacy blob without the
// field), or "" when the envelope is not a sealed blob.
func SealedOrigin(envelope string) string {
	env, err := parseSealedEnvelope(envelope)
	if err != nil {
		return ""
	}

	if env.Origin == SealOriginBrowser || env.Origin == SealOriginAgent {
		return env.Origin
	}

	return SealOriginServer
}

// IsSealedEnvelope reports whether a stored envelope string is a v2 age-x25519
// sealed blob (as opposed to the v1 symmetric envelope or plaintext).
func IsSealedEnvelope(envelope string) bool {
	env, err := parseSealedEnvelope(envelope)

	return err == nil && env.Version == sealedEnvelopeVersion
}

// SealedRecipientFingerprints returns the fingerprints a sealed blob was sealed
// to. Errors if the envelope is not a sealed blob.
func SealedRecipientFingerprints(envelope string) ([]string, error) {
	env, err := parseSealedEnvelope(envelope)
	if err != nil {
		return nil, err
	}

	return env.Fingerprints, nil
}

// NeedsReseal reports whether a sealed blob's recipient set differs from the
// currently-active one, in either direction:
//
//   - an active agent is MISSING from the blob (it joined the region after the
//     write and cannot decrypt it — availability problem), or
//   - the blob lists a recipient that is NO LONGER active (a revoked agent
//     could still decrypt this ciphertext — hygiene problem; the honest caveat
//     stands: a revoked agent already saw past credentials, rotate them).
//
// Either way the fix is the same: re-save the check's credentials so a fresh
// blob is sealed to exactly the active set.
//
// A blob re-sealed by an agent that no second agent confirmed (Unconfirmed,
// spec 2026-11-11-02) needs a re-seal too, whatever its recipients.
func NeedsReseal(envelope string, activeFingerprints []string) (bool, error) {
	env, err := parseSealedEnvelope(envelope)
	if err != nil {
		return false, err
	}

	if env.Unconfirmed {
		return true, nil
	}

	sealed := env.Fingerprints

	if len(sealed) != len(activeFingerprints) {
		return true, nil
	}

	have := make(map[string]struct{}, len(sealed))
	for _, f := range sealed {
		have[f] = struct{}{}
	}

	for _, f := range activeFingerprints {
		if _, ok := have[f]; !ok {
			return true, nil
		}
	}

	return false, nil
}

// parseSealedEnvelope decodes and validates the v2 sealed envelope shape.
func parseSealedEnvelope(envelope string) (*sealedEnvelopeJSON, error) {
	var env sealedEnvelopeJSON
	if err := json.Unmarshal([]byte(envelope), &env); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrNotSealedEnvelope, err)
	}

	if env.Version != sealedEnvelopeVersion {
		return nil, ErrNotSealedEnvelope
	}

	if _, ok := kindOfAlg(env.Alg); !ok {
		return nil, ErrNotSealedEnvelope
	}

	return &env, nil
}

// kind returns the kind of a parsed envelope (its alg).
func (e *sealedEnvelopeJSON) kind() Kind {
	kind, _ := kindOfAlg(e.Alg)

	return kind
}

// SealedKind returns the kind of a stored sealed envelope.
func SealedKind(envelope string) (Kind, error) {
	env, err := parseSealedEnvelope(envelope)
	if err != nil {
		return "", err
	}

	return env.kind(), nil
}
