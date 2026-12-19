package sysparamseal

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"strings"
)

// TLSSealedMarkerPrefix marks a tls_storage value sealed with the system DEK.
// It is followed by the SystemSealer envelope JSON. The prefix is ASCII and
// can never collide with the plaintext values certmagic stores: PEM blocks
// start with `-----BEGIN`, its metadata JSON with `{`, and its binary formats
// with neither.
const TLSSealedMarkerPrefix = "$sp_tls_sealed:"

// TLSSealGate reports what still prevents the TLS storage assets from being
// sealed: one description per live reader that cannot open sealed rows. An
// empty answer opens the gate. In production it lists the direct-DB workers
// older than the first version that opens sealed tls_storage rows.
type TLSSealGate func(ctx context.Context) ([]string, error)

// ErrTLSSealDeferred marks a seal of the TLS storage assets deferred by the
// gate. Plaintext rows keep working for every version, so deferring is always
// safe; the caller retries later.
var ErrTLSSealDeferred = errors.New("sealing TLS storage assets deferred")

// TLSSealDeferredError carries why the seal was deferred: the readers that
// block it, or the error the gate failed with.
type TLSSealDeferredError struct {
	Blockers []string
	Cause    error
}

func (e *TLSSealDeferredError) Error() string {
	if e.Cause != nil {
		return fmt.Sprintf("%s: %v", ErrTLSSealDeferred, e.Cause)
	}

	return fmt.Sprintf("%s: waiting for %s", ErrTLSSealDeferred, strings.Join(e.Blockers, ", "))
}

// Is makes errors.Is(err, ErrTLSSealDeferred) match.
func (e *TLSSealDeferredError) Is(target error) bool {
	return target == ErrTLSSealDeferred
}

// Unwrap returns the gate's own error, if any.
func (e *TLSSealDeferredError) Unwrap() error {
	return e.Cause
}

// SetTLSSealGate installs the TLS storage seal gate. Call it once at startup,
// before the service is shared; nil (the default) keeps the gate always open.
func (s *Service) SetTLSSealGate(gate TLSSealGate) {
	s.tlsSealGate = gate
}

// TLSSealPending reports whether a TLS storage asset was left in plaintext
// because the gate was closed (at the startup sweep or on a write), so a later
// sweep has work to do.
func (s *Service) TLSSealPending() bool {
	return s.tlsSealPending.Load()
}

// checkTLSSealGate returns nil when sealing may proceed, a
// *TLSSealDeferredError otherwise.
func (s *Service) checkTLSSealGate(ctx context.Context) error {
	if s.tlsSealGate == nil {
		return nil
	}

	blockers, err := s.tlsSealGate(ctx)
	if err != nil {
		return &TLSSealDeferredError{Cause: err}
	}

	if len(blockers) > 0 {
		return &TLSSealDeferredError{Blockers: blockers}
	}

	return nil
}

// TLSStorageStore puts value at key, sealing it with the system DEK when a
// master key is configured and the seal gate is open. Without a master key the
// value is written in plaintext (the documented fallback). While the gate is
// closed — a live direct-DB worker that cannot open sealed rows — the value is
// written in plaintext too, and the next sweep seals it.
func (s *Service) TLSStorageStore(ctx context.Context, key string, value []byte) error {
	stored := value

	if s.Enabled() {
		if gateErr := s.checkTLSSealGate(ctx); gateErr != nil {
			slog.DebugContext(ctx, "TLS storage asset written in plaintext until the seal gate opens",
				"key", key, "reason", gateErr)
			s.tlsSealPending.Store(true)
		} else {
			sealed, err := s.sealTLSValue(ctx, key, value)
			if err != nil {
				return err
			}

			stored = sealed
		}
	}

	return s.Service.TLSStorageStore(ctx, key, stored)
}

// TLSStorageLoad returns the stored bytes with a sealed value opened. A row
// without the marker is legacy plaintext and is returned unchanged — the
// marker prefix can never collide with a PEM block or certmagic metadata. A
// sealed row this process cannot open fails with ErrSealedUnavailable: it is
// never returned as raw ciphertext, which certmagic would treat as a corrupt
// asset and re-issue over.
func (s *Service) TLSStorageLoad(ctx context.Context, key string) ([]byte, error) {
	value, err := s.Service.TLSStorageLoad(ctx, key)
	if err != nil {
		return nil, err
	}

	envelope, isSealed := SealedTLSValue(value)
	if !isSealed {
		return value, nil
	}

	if !s.Enabled() {
		return nil, fmt.Errorf("%w: TLS storage asset %q: %s", ErrSealedUnavailable, key, hintNoKey)
	}

	plain, err := s.sealer.Open(ctx, envelope)
	if err != nil {
		slog.ErrorContext(ctx, "cannot open encrypted TLS storage asset", "key", key, "error", err)

		return nil, fmt.Errorf("%w: TLS storage asset %q: %s: %w",
			ErrSealedUnavailable, key, hintWrongKey, err)
	}

	encoded, ok := plain["value"].(string)
	if !ok {
		return nil, fmt.Errorf("%w: TLS storage asset %q: unexpected sealed content", ErrSealedUnavailable, key)
	}

	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, fmt.Errorf("%w: TLS storage asset %q: unexpected sealed content: %w",
			ErrSealedUnavailable, key, err)
	}

	return raw, nil
}

// SealPlaintextTLSStorageRows seals every tls_storage row still stored in
// plaintext: the certificates, their private keys and the ACME account
// material certmagic keeps. The values do not change once opened, so issuances
// in flight keep working. Idempotent; a no-op without a master key.
//
// While the seal gate is closed it seals nothing and returns a
// *TLSSealDeferredError (errors.Is ErrTLSSealDeferred): the caller logs it and
// retries later.
func (s *Service) SealPlaintextTLSStorageRows(ctx context.Context) (int, error) {
	if !s.Enabled() {
		return 0, nil
	}

	if gateErr := s.checkTLSSealGate(ctx); gateErr != nil {
		s.tlsSealPending.Store(true)

		return 0, gateErr
	}

	// Cleared before the sweep: a gated write racing it sets the flag again.
	s.tlsSealPending.Store(false)

	raw := s.Service
	infos, err := raw.TLSStorageList(ctx, "")
	if err != nil {
		s.tlsSealPending.Store(true)

		return 0, fmt.Errorf("list TLS storage: %w", err)
	}

	sealed := 0

	for i := range infos {
		info := &infos[i]
		value, loadErr := raw.TLSStorageLoad(ctx, info.Key)
		if loadErr != nil {
			s.tlsSealPending.Store(true)

			return sealed, fmt.Errorf("load TLS storage asset %q: %w", info.Key, loadErr)
		}

		if _, isSealed := SealedTLSValue(value); isSealed {
			continue
		}

		stored, sealErr := s.sealTLSValue(ctx, info.Key, value)
		if sealErr != nil {
			s.tlsSealPending.Store(true)

			return sealed, sealErr
		}

		if storeErr := raw.TLSStorageStore(ctx, info.Key, stored); storeErr != nil {
			s.tlsSealPending.Store(true)

			return sealed, fmt.Errorf("store sealed TLS storage asset %q: %w", info.Key, storeErr)
		}

		sealed++
	}

	return sealed, nil
}

// SealedTLSRowCount counts the tls_storage rows stored sealed. It reads the
// raw rows, so it answers even when encryption is disabled — for the startup
// warning about rows this process cannot open.
func (s *Service) SealedTLSRowCount(ctx context.Context) (int, error) {
	return s.countTLSRows(ctx, func(_ string, _ []byte, sealed bool) bool {
		return sealed
	})
}

// PlaintextTLSKeyCount counts the tls_storage rows still in plaintext whose
// key holds private-key material (certmagic's `.key` files). It feeds the
// no-master-key startup warning: certificates and metadata in plaintext are
// public material, private keys are not.
func (s *Service) PlaintextTLSKeyCount(ctx context.Context) (int, error) {
	return s.countTLSRows(ctx, func(key string, _ []byte, sealed bool) bool {
		return !sealed && strings.HasSuffix(key, ".key")
	})
}

// countTLSRows loads every raw row and counts the ones the predicate picks.
func (s *Service) countTLSRows(
	ctx context.Context, pick func(key string, raw []byte, sealed bool) bool,
) (int, error) {
	rawSvc := s.Service
	infos, err := rawSvc.TLSStorageList(ctx, "")
	if err != nil {
		return 0, fmt.Errorf("list TLS storage: %w", err)
	}

	count := 0

	for i := range infos {
		info := &infos[i]
		value, loadErr := rawSvc.TLSStorageLoad(ctx, info.Key)
		if loadErr != nil {
			return count, fmt.Errorf("load TLS storage asset %q: %w", info.Key, loadErr)
		}

		_, sealed := SealedTLSValue(value)
		if pick(info.Key, value, sealed) {
			count++
		}
	}

	return count, nil
}

// sealTLSValue returns what to hand the raw service: the marker prefix and the
// envelope of the base64-encoded value, so arbitrary binary is safe.
func (s *Service) sealTLSValue(ctx context.Context, key string, value []byte) ([]byte, error) {
	envelope, err := s.sealer.Seal(ctx, map[string]any{
		"value": base64.StdEncoding.EncodeToString(value),
	})
	if err != nil {
		return nil, fmt.Errorf("seal TLS storage asset %q: %w", key, err)
	}

	return []byte(TLSSealedMarkerPrefix + envelope), nil
}

// SealedTLSValue returns the envelope of a sealed tls_storage value.
func SealedTLSValue(value []byte) (string, bool) {
	trimmed := strings.TrimPrefix(string(value), TLSSealedMarkerPrefix)
	if len(trimmed) == len(value) {
		return "", false
	}

	if trimmed == "" {
		return "", false
	}

	return trimmed, true
}
