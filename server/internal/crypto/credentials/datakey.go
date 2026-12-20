package credentials

// Data key rotation (spec 2026-12-20-04). A scope (an organization, or the
// system) has one CURRENT data key and, while a rotation is unfinished, the
// PREVIOUS one. Every envelope a data key seals carries `dkid`, the id of that
// key, so a read opens it with the key it names; an envelope without `dkid`
// (written before the field existed) is tried against the current key, then the
// previous one.

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

// dekIDLabel is the HMAC message that turns a data key into its id.
const dekIDLabel = "solidping-dek-id-v1"

// DKIDCapability is the capability a direct-DB worker reports when its build
// understands `dkid` and the previous data key: the fleet gate of a data key
// rotation reads it.
const DKIDCapability = "dkid"

// Parameter keys of the previous (rotated-out) data keys. They hold a wrapped
// data key exactly like the current ones, so a master key rotation re-wraps them.
const (
	// OrgDEKPreviousParameterKey is the org parameter holding the previous org data key.
	OrgDEKPreviousParameterKey = OrgDEKParameterKey + ".previous"
	// SystemDEKPreviousParameterKey is the system parameter holding the previous system data key.
	SystemDEKPreviousParameterKey = SystemDEKParameterKey + ".previous"
)

// Errors of the data key set.
var (
	// ErrDataKeyNotHeld marks an envelope sealed by a data key the scope no longer holds.
	ErrDataKeyNotHeld = errors.New("no held data key opens this envelope")
	// ErrNotEnvelope marks a value that is not an AES-GCM envelope.
	ErrNotEnvelope = errors.New("value is not a sealed envelope")
)

// IsSystemDEKKey reports whether a system parameter key holds a (current or
// previous) wrapped system data key: such rows are never sealed nor edited.
func IsSystemDEKKey(key string) bool {
	return key == SystemDEKParameterKey || key == SystemDEKPreviousParameterKey
}

// DEKID identifies a data key without revealing it: the first 8 bytes, hex, of
// HMAC-SHA256(key, "solidping-dek-id-v1").
func DEKID(dek []byte) string {
	mac := hmac.New(sha256.New, dek)
	mac.Write([]byte(dekIDLabel))

	return hex.EncodeToString(mac.Sum(nil)[:fingerprintBytes])
}

// DEKSet is the data keys of one scope: the current one that seals, and the
// previous one that still opens what a rotation has not re-encrypted yet.
type DEKSet struct {
	current    []byte
	currentID  string
	previous   []byte
	previousID string
}

// NewDEKSet builds a set; previous may be nil.
func NewDEKSet(current, previous []byte) *DEKSet {
	set := &DEKSet{current: bytes.Clone(current), currentID: DEKID(current)}

	if len(previous) > 0 {
		set.previous = bytes.Clone(previous)
		set.previousID = DEKID(previous)
	}

	return set
}

// CurrentID is the id of the key that seals.
func (s *DEKSet) CurrentID() string { return s.currentID }

// PreviousID is the id of the previous key, "" when there is none.
func (s *DEKSet) PreviousID() string { return s.previousID }

// CurrentOnly is a set that holds the current key alone.
func (s *DEKSet) CurrentOnly() *DEKSet { return NewDEKSet(s.current, nil) }

// candidates lists the keys to try for an envelope carrying dkid ("" = none).
func (s *DEKSet) candidates(dkid string) [][]byte {
	all := [][]byte{s.current}
	if s.previous != nil {
		all = append(all, s.previous)
	}

	if dkid == "" {
		return all
	}

	switch dkid {
	case s.currentID:
		return [][]byte{s.current}
	case s.previousID:
		return [][]byte{s.previous}
	default:
		return nil
	}
}

// open decrypts a raw envelope with the key its `dkid` names.
func (s *DEKSet) open(raw []byte) ([]byte, error) {
	var env envelopeJSON
	if err := jsonUnmarshal(raw, &env); err != nil {
		return nil, fmt.Errorf("parse envelope: %w", err)
	}

	keys := s.candidates(env.DKID)
	if len(keys) == 0 {
		return nil, fmt.Errorf("%w: it was sealed by the data key %s", ErrDataKeyNotHeld, env.DKID)
	}

	var lastErr error

	for _, key := range keys {
		plain, err := decryptEnvelope(key, raw)
		if err == nil {
			return plain, nil
		}

		lastErr = err
	}

	return nil, lastErr
}

// seal encrypts plaintext under the current key and stamps its id.
func (s *DEKSet) seal(plaintext []byte) ([]byte, error) {
	return encryptEnvelopeDKID(s.current, plaintext, "", s.currentID)
}

// looksLikeEnvelope reports whether raw is a v1 AES-GCM envelope.
func looksLikeEnvelope(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if !strings.HasPrefix(trimmed, "{") {
		return false
	}

	var env envelopeJSON
	if err := jsonUnmarshal([]byte(trimmed), &env); err != nil {
		return false
	}

	return env.Version == envelopeVersion && env.Alg == envelopeAlg && env.CT != ""
}

// Reseal re-encrypts one envelope under the current key. changed is false when
// it already is (its `dkid` is the current one), or when it is a plaintext (v3)
// envelope, which holds nothing to re-encrypt. A value that is not an envelope
// at all is ErrNotEnvelope.
func (s *DEKSet) Reseal(envelope string) (string, bool, error) {
	if IsPlaintextEnvelope(envelope) {
		return envelope, false, nil
	}

	if !looksLikeEnvelope(envelope) {
		return "", false, ErrNotEnvelope
	}

	var env envelopeJSON
	if err := jsonUnmarshal([]byte(envelope), &env); err != nil {
		return "", false, fmt.Errorf("parse envelope: %w", err)
	}

	if env.DKID == s.currentID {
		return envelope, false, nil
	}

	plain, err := s.open([]byte(envelope))
	if err != nil {
		return "", false, err
	}

	sealed, err := s.seal(plain)
	if err != nil {
		return "", false, err
	}

	return string(sealed), true, nil
}

// EnvelopeDKID reads the `dkid` of a sealed envelope ("" when it has none).
func EnvelopeDKID(envelope string) string {
	var env envelopeJSON
	if err := jsonUnmarshal([]byte(envelope), &env); err != nil {
		return ""
	}

	return env.DKID
}

// IsDEKEnvelope reports whether a value is an AES-GCM envelope (not a
// plaintext v3 one).
func IsDEKEnvelope(value string) bool { return looksLikeEnvelope(value) }

// GenerateDEK returns a fresh random data key.
func GenerateDEK() ([]byte, error) {
	return generateDEK()
}

// WrapDEK wraps a data key under the ring's current master key.
func (r *KeyRing) WrapDEK(dek []byte) ([]byte, error) { return r.Wrap(dek) }

// UnwrapDEK opens a wrapped data key with the ring.
func (r *KeyRing) UnwrapDEK(wrapped []byte) ([]byte, error) {
	dek, _, err := r.Unwrap(wrapped)

	return dek, err
}
