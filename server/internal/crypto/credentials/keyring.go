package credentials

// The master key ring (spec 2026-12-20-01): the KEK that wraps the data keys is
// one CURRENT key plus any number of PREVIOUS ones kept only to open data keys
// that were wrapped before a rotation. Wrapping always uses the current key and
// stamps the envelope with its fingerprint (`kid`); unwrapping tries the key
// the `kid` names, or every key when the envelope predates `kid`.

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"
)

// fingerprintLabel is the HMAC message that turns a key into its fingerprint.
const fingerprintLabel = "solidping-kek-fingerprint-v1"

// fingerprintBytes is how many bytes of the HMAC the fingerprint keeps.
const fingerprintBytes = 8

// Errors of the key ring.
var (
	// ErrKeyNotLoaded marks a data key wrapped by a master key this process does
	// not hold. The wrapped message names the fingerprint it needs.
	ErrKeyNotLoaded = errors.New("no loaded master key opens this data key")
	// ErrDuplicateKey marks a previous key that is the current key (or repeated).
	ErrDuplicateKey = errors.New("the same master key is configured twice")
	// ErrNoCurrentKey marks previous master keys configured without a current one.
	ErrNoCurrentKey = errors.New("previous master keys are set but no current master key is")
)

// Fingerprint identifies a master key without revealing it: the first 8 bytes,
// hex, of HMAC-SHA256(key, "solidping-kek-fingerprint-v1").
func Fingerprint(key []byte) string {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(fingerprintLabel))

	return hex.EncodeToString(mac.Sum(nil)[:fingerprintBytes])
}

// KeyRing is the current master key and the previous ones. The zero value (and
// nil) holds no key: encryption is disabled.
type KeyRing struct {
	current  []byte
	previous [][]byte
}

// NewKeyRing builds a ring. current may be empty (disabled), in which case
// previous keys are rejected: there would be nothing to wrap with.
func NewKeyRing(current []byte, previous ...[]byte) (*KeyRing, error) {
	ring := &KeyRing{}

	if len(current) == 0 {
		if len(previous) > 0 {
			return nil, ErrNoCurrentKey
		}

		return ring, nil
	}

	if len(current) != 32 {
		return nil, ErrInvalidKey
	}

	ring.current = bytes.Clone(current)
	seen := map[string]bool{Fingerprint(current): true}

	for _, key := range previous {
		if len(key) != 32 {
			return nil, ErrInvalidKey
		}

		fingerprint := Fingerprint(key)
		if seen[fingerprint] {
			return nil, fmt.Errorf("%w: %s", ErrDuplicateKey, fingerprint)
		}

		seen[fingerprint] = true

		ring.previous = append(ring.previous, bytes.Clone(key))
	}

	return ring, nil
}

// Enabled reports whether a current key is held.
func (r *KeyRing) Enabled() bool {
	return r != nil && r.current != nil
}

// CurrentFingerprint is the fingerprint of the key that wraps, "" when disabled.
func (r *KeyRing) CurrentFingerprint() string {
	if !r.Enabled() {
		return ""
	}

	return Fingerprint(r.current)
}

// Fingerprints lists every loaded key's fingerprint, current first.
func (r *KeyRing) Fingerprints() []string {
	if !r.Enabled() {
		return nil
	}

	out := []string{Fingerprint(r.current)}
	for _, key := range r.previous {
		out = append(out, Fingerprint(key))
	}

	return out
}

// CurrentOnly is a ring holding the current key alone, for the read-back check
// that proves a re-wrapped row no longer needs a previous key.
func (r *KeyRing) CurrentOnly() *KeyRing {
	if !r.Enabled() {
		return &KeyRing{}
	}

	return &KeyRing{current: r.current}
}

// candidates returns the keys to try for an envelope carrying kid ("" = none).
func (r *KeyRing) candidates(kid string) [][]byte {
	all := append([][]byte{r.current}, r.previous...)
	if kid == "" {
		return all
	}

	for _, key := range all {
		if Fingerprint(key) == kid {
			return [][]byte{key}
		}
	}

	return nil
}

// envelopeKID reads the optional `kid` of a wrapped data key.
func envelopeKID(raw []byte) string {
	var env envelopeJSON
	if err := jsonUnmarshal(raw, &env); err != nil {
		return ""
	}

	return env.KID
}

// Unwrap opens a wrapped data key with the key its `kid` names, or, without a
// `kid`, with the current key then each previous one. It returns the fingerprint
// of the key that opened it.
func (r *KeyRing) Unwrap(wrapped []byte) ([]byte, string, error) {
	if !r.Enabled() {
		return nil, "", ErrDisabled
	}

	kid := envelopeKID(wrapped)

	keys := r.candidates(kid)
	if len(keys) == 0 {
		return nil, "", fmt.Errorf("%w: it was wrapped by the master key %s; "+
			"set it as SP_ENCRYPTION_MASTER_KEY (or SP_ENCRYPTION_MASTER_KEY_PREVIOUS)", ErrKeyNotLoaded, kid)
	}

	var lastErr error

	for _, key := range keys {
		plain, openErr := decryptEnvelope(key, wrapped)
		if openErr == nil {
			return plain, Fingerprint(key), nil
		}

		lastErr = openErr
	}

	if kid == "" {
		return nil, "", fmt.Errorf("%w: none of the %d loaded master keys opens it: %w",
			ErrKeyNotLoaded, len(keys), lastErr)
	}

	return nil, "", lastErr
}

// Wrap seals a data key under the current key and stamps the envelope's kid.
func (r *KeyRing) Wrap(dek []byte) ([]byte, error) {
	if !r.Enabled() {
		return nil, ErrDisabled
	}

	return encryptEnvelope(r.current, dek, Fingerprint(r.current))
}

// Rewrap re-wraps a wrapped data key under the current key. changed is false
// when it already was, with a kid, and nothing needs writing.
func (r *KeyRing) Rewrap(wrapped []byte) ([]byte, bool, error) {
	dek, opener, err := r.Unwrap(wrapped)
	if err != nil {
		return nil, false, err
	}

	if opener == r.CurrentFingerprint() && envelopeKID(wrapped) == opener {
		return wrapped, false, nil
	}

	out, err := r.Wrap(dek)
	if err != nil {
		return nil, false, err
	}

	return out, true, nil
}

// LoadKeyRing builds the ring from the configuration strings. A file wins over
// its inline twin, like the current key always did. The previous file holds one
// base64 key per line (blank lines ignored); the inline value is comma
// separated.
func LoadKeyRing(current, currentFile, previous, previousFile string) (*KeyRing, error) {
	source := current

	if currentFile != "" {
		content, err := os.ReadFile(currentFile)
		if err != nil {
			return nil, fmt.Errorf("read master key file: %w", err)
		}

		source = strings.TrimSpace(string(content))
	}

	var currentKey []byte

	if source != "" {
		key, err := DecodeMasterKey(source)
		if err != nil {
			return nil, err
		}

		currentKey = key
	}

	previousSource := strings.ReplaceAll(previous, ",", "\n")

	if previousFile != "" {
		content, err := os.ReadFile(previousFile)
		if err != nil {
			return nil, fmt.Errorf("read previous master keys file: %w", err)
		}

		previousSource = string(content)
	}

	var previousKeys [][]byte

	for _, line := range strings.Split(previousSource, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}

		key, err := DecodeMasterKey(line)
		if err != nil {
			return nil, fmt.Errorf("previous master key: %w", err)
		}

		previousKeys = append(previousKeys, key)
	}

	return NewKeyRing(currentKey, previousKeys...)
}

// ParseDEKParameterValue exposes unwrapDEKParameterValue for the re-wrapper:
// it turns the stored `encryption.dek` parameter value into the raw envelope.
func ParseDEKParameterValue(value []byte) ([]byte, error) {
	return unwrapDEKParameterValue(value)
}

// With returns a ring with the same current key and extra previous keys added.
// A key the ring already holds is skipped, not an error.
func (r *KeyRing) With(extra ...[]byte) (*KeyRing, error) {
	if !r.Enabled() {
		return r, nil
	}

	held := map[string]bool{}
	for _, fingerprint := range r.Fingerprints() {
		held[fingerprint] = true
	}

	previous := append([][]byte{}, r.previous...)

	for _, key := range extra {
		fingerprint := Fingerprint(key)
		if held[fingerprint] {
			continue
		}

		held[fingerprint] = true

		previous = append(previous, key)
	}

	return NewKeyRing(r.current, previous...)
}

// ReadKeyFile reads a file holding one base64 master key.
func ReadKeyFile(path string) ([]byte, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read key file: %w", err)
	}

	return DecodeMasterKey(strings.TrimSpace(string(content)))
}

// KEKCapabilityPrefix is the capability a direct-DB worker reports for every
// master key it holds: `kek-<fingerprint>` (a lowercase slug, as capabilities
// must be). The fleet gate of a re-wrap reads it.
const KEKCapabilityPrefix = "kek-"

// KEKCapabilities lists the capabilities that report the master keys a ring holds.
func (r *KeyRing) KEKCapabilities() []string {
	fingerprints := r.Fingerprints()
	out := make([]string, 0, len(fingerprints))

	for _, fingerprint := range fingerprints {
		out = append(out, KEKCapabilityPrefix+fingerprint)
	}

	return out
}
