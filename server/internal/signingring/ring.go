// Package signingring is the database-backed signing key ring (spec
// 2026-12-20-02): one active key signs, retired keys keep verifying until
// everything they signed has expired, then the maintenance job deletes them.
// There is one ring per key type (session, link), each with its own rotation
// and retention; Set groups them for the API, the CLI and the maintenance job.
// Secrets are sealed by the sysparamseal decorator of the db.Service it is
// given.
package signingring

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/signingkeys"
	"github.com/fclairamb/solidping/server/internal/utils/ctxerr"
)

const (
	kidBytes    = 6
	secretBytes = 32

	// legacyMarkerPrefix starts the key of the system parameters that remember
	// which pre-ring secrets were imported (legacyMarkerKey).
	legacyMarkerPrefix = "auth.legacy_jwt_imported."
	// legacyFingerprintBytes is how much of the hash names the secret there.
	legacyFingerprintBytes = 12

	// cacheTTL bounds how long a revocation or rotation done by another
	// instance goes unnoticed.
	cacheTTL = time.Minute
	// missReloadInterval throttles the reloads an unknown kid triggers, so a
	// client sending random kids cannot turn them into database reads.
	missReloadInterval = time.Second

	// LegacyRetention is how long the imported pre-ring secret keeps verifying
	// in the link ring: the longest lifetime of a link issued before the ring.
	// In the session ring it verifies for that ring's retention only.
	LegacyRetention = 365 * 24 * time.Hour
)

// Errors returned by the ring.
var (
	// ErrKeyNotFound means no key of the ring has that kid.
	ErrKeyNotFound = errors.New("signing key: not found")
	// ErrNoActiveKey means the ring has no active key and could not create one.
	ErrNoActiveKey = errors.New("signing key: no active key")
)

// Store is the part of db.Service the ring uses.
type Store interface {
	CreateSigningKey(ctx context.Context, key *models.SigningKey) error
	ListSigningKeys(ctx context.Context) ([]*models.SigningKey, error)
	RotateSigningKey(ctx context.Context, next *models.SigningKey, now, verifyUntil time.Time) error
	DeleteSigningKey(ctx context.Context, kid string) (bool, error)
	DeleteExpiredSigningKeys(ctx context.Context, now time.Time) (int, error)
	GetSystemParameter(ctx context.Context, key string) (*models.Parameter, error)
	GetOrCreateSystemParameter(
		ctx context.Context, key string, value any, secret bool,
	) (*models.Parameter, bool, error)
}

// Info describes a key for listings. It never carries the secret.
type Info struct {
	KID         string     `json:"kid"`
	Type        string     `json:"type"`
	Source      *string    `json:"source,omitempty"`
	Active      bool       `json:"active"`
	CreatedAt   time.Time  `json:"createdAt"`
	RetiredAt   *time.Time `json:"retiredAt,omitempty"`
	VerifyUntil *time.Time `json:"verifyUntil,omitempty"`
}

type entry struct {
	key         signingkeys.Key
	verifyUntil *time.Time
}

// Ring implements signingkeys.Source and signingkeys.Maintainer on top of a Store, for
// the keys of one type.
type Ring struct {
	store     Store
	keyType   models.SigningKeyType
	retention time.Duration
	now       func() time.Time

	// legacy supplies the pre-ring secret for the lazy import (SetLegacySource).
	legacy        func() string
	legacyChecked atomic.Bool

	mu         sync.RWMutex
	keys       map[string]entry
	activeKID  string
	legacyKID  string
	loadedAt   time.Time
	missReload time.Time
}

// New builds the ring of one key type. retention is how long a retired key
// keeps verifying: the longest lifetime of anything a key of that type can have
// signed.
func New(store Store, keyType models.SigningKeyType, retention time.Duration) *Ring {
	return &Ring{store: store, keyType: keyType, retention: retention, now: time.Now, keys: map[string]entry{}}
}

// Type returns the key type of the ring.
func (r *Ring) Type() models.SigningKeyType {
	return r.keyType
}

// listOwn lists the keys of the ring's type.
func (r *Ring) listOwn(ctx context.Context) ([]*models.SigningKey, error) {
	keys, err := r.store.ListSigningKeys(ctx)
	if err != nil {
		return nil, fmt.Errorf("list signing keys: %w", err)
	}

	own := make([]*models.SigningKey, 0, len(keys))

	for _, key := range keys {
		if key.Type == r.keyType {
			own = append(own, key)
		}
	}

	return own, nil
}

// SetClock replaces the clock (tests).
func (r *Ring) SetClock(now func() time.Time) {
	r.now = now
}

// SetLegacySource tells the ring where the pre-ring secret comes from, so that a
// process that never runs Bootstrap (a tool, a test server) still verifies the
// tokens and links issued before the ring: the first kid-less token imports it.
func (r *Ring) SetLegacySource(legacy func() string) {
	r.legacy = legacy
}

// Retention returns how long a retired key keeps verifying.
func (r *Ring) Retention() time.Duration {
	return r.retention
}

// Bootstrap makes the ring usable at startup: it imports the pre-ring secret
// (legacy: SP_AUTH_JWT_SECRET or the stored auth.jwt_secret) once, as a retired
// key, and creates the active key when there is none. Instances started
// together on an empty database converge on one key.
func (r *Ring) Bootstrap(ctx context.Context, legacy string) error {
	if err := r.reload(ctx); err != nil {
		return err
	}

	if legacy != "" {
		if err := r.importLegacy(ctx, legacy); err != nil {
			return err
		}
	}

	return r.ensureActive(ctx)
}

// importLegacy imports the pre-ring secret, at most once per secret and ring: a
// marker outlives the key, so neither its expiry nor its revocation lets a
// later start or a kid-less token bring it back.
func (r *Ring) importLegacy(ctx context.Context, legacy string) error {
	marker, err := r.store.GetSystemParameter(ctx, r.legacyMarkerKey(legacy))
	if err != nil {
		return fmt.Errorf("read legacy jwt secret marker: %w", err)
	}

	if marker != nil {
		return nil
	}

	infos, err := r.listOwn(ctx)
	if err != nil {
		return err
	}

	for _, key := range infos {
		// Imported by a version without the marker, or by a start that stopped
		// before writing it.
		if key.Secret == legacy {
			return r.markLegacyImported(ctx, legacy)
		}
	}

	now := r.now()
	verifyUntil := now.Add(min(LegacyRetention, r.retention))
	source := models.SigningKeySourceImportedEnv

	err = r.store.CreateSigningKey(ctx, &models.SigningKey{
		KID:         r.legacyKeyID(legacy),
		Type:        r.keyType,
		Secret:      legacy,
		CreatedAt:   now,
		RetiredAt:   &now,
		VerifyUntil: &verifyUntil,
		Source:      &source,
	})
	// The kid derives from the secret, so an instance importing at the same
	// moment conflicts instead of leaving a second copy to revoke.
	imported := err == nil
	if err != nil && !db.IsUniqueViolation(err) {
		return fmt.Errorf("import legacy jwt secret: %w", err)
	}

	if err = r.markLegacyImported(ctx, legacy); err != nil {
		return err
	}

	if imported {
		slog.InfoContext(ctx, "imported the pre-ring JWT secret as a retired signing key",
			"type", r.keyType, "verifyUntil", verifyUntil)
	}

	return r.reload(ctx)
}

// markLegacyImported records durably that the ring imported this secret.
func (r *Ring) markLegacyImported(ctx context.Context, legacy string) error {
	_, _, err := r.store.GetOrCreateSystemParameter(
		ctx, r.legacyMarkerKey(legacy), r.now().UTC().Format(time.RFC3339), false)
	if err != nil {
		return fmt.Errorf("mark legacy jwt secret as imported: %w", err)
	}

	return nil
}

// legacyFingerprint identifies a pre-ring secret in this ring without storing it.
func (r *Ring) legacyFingerprint(legacy string) string {
	sum := sha256.Sum256([]byte("solidping legacy jwt import\x00" + string(r.keyType) + "\x00" + legacy))

	return hex.EncodeToString(sum[:legacyFingerprintBytes])
}

func (r *Ring) legacyMarkerKey(legacy string) string {
	return legacyMarkerPrefix + string(r.keyType) + "." + r.legacyFingerprint(legacy)
}

func (r *Ring) legacyKeyID(legacy string) string {
	return r.legacyFingerprint(legacy)[:2*kidBytes]
}

// Active returns the key to sign with, creating one on a ring that has none.
func (r *Ring) Active(ctx context.Context) (signingkeys.Key, error) {
	if err := r.refreshIfStale(ctx); err != nil {
		return signingkeys.Key{}, err
	}

	if key, ok := r.activeKey(); ok {
		return key, nil
	}

	if err := r.ensureActive(ctx); err != nil {
		return signingkeys.Key{}, err
	}

	if key, ok := r.activeKey(); ok {
		return key, nil
	}

	return signingkeys.Key{}, ErrNoActiveKey
}

// Lookup returns the key a token names ("" is the pre-ring key). Unknown
// keys and keys past verify_until are signingkeys.ErrUnknownKey; only the named
// key is ever tried.
func (r *Ring) Lookup(ctx context.Context, kid string) (signingkeys.Key, error) {
	if err := r.refreshIfStale(ctx); err != nil {
		return signingkeys.Key{}, err
	}

	found, ok := r.find(kid)
	if !ok && kid == "" && r.importLegacyLazily(ctx) {
		found, ok = r.find(kid)
	}

	if !ok && r.reloadOnMiss(ctx) {
		found, ok = r.find(kid)
	}

	if !ok {
		return signingkeys.Key{}, signingkeys.ErrUnknownKey
	}

	if found.verifyUntil != nil && r.now().After(*found.verifyUntil) {
		return signingkeys.Key{}, signingkeys.ErrUnknownKey
	}

	return found.key, nil
}

// List returns every key of the ring, read from the database, never the secret.
func (r *Ring) List(ctx context.Context) ([]Info, error) {
	keys, err := r.listOwn(ctx)
	if err != nil {
		return nil, err
	}

	infos := make([]Info, 0, len(keys))
	for _, key := range keys {
		infos = append(infos, Info{
			KID: key.KID, Type: string(key.Type), Source: key.Source, Active: key.Active(),
			CreatedAt: key.CreatedAt, RetiredAt: key.RetiredAt, VerifyUntil: key.VerifyUntil,
		})
	}

	return infos, nil
}

// Rotate retires the active key (it keeps verifying for the retention) and
// makes a new one active. It returns the new kid. When another instance rotated
// at the same moment, that rotation stands and its kid is returned.
func (r *Ring) Rotate(ctx context.Context) (string, error) {
	now := r.now()

	next, err := generate(r.keyType, now)
	if err != nil {
		return "", err
	}

	err = r.store.RotateSigningKey(ctx, next, now, now.Add(r.retention))
	if err != nil && !db.IsUniqueViolation(err) {
		return "", fmt.Errorf("rotate signing key: %w", err)
	}

	if reloadErr := r.reload(ctx); reloadErr != nil {
		return "", reloadErr
	}

	r.mu.RLock()
	defer r.mu.RUnlock()

	return r.activeKID, nil
}

// Revoke deletes a key at once: everything it signed stops verifying. Revoking
// the active key creates its successor first. A key of another type is
// ErrKeyNotFound.
func (r *Ring) Revoke(ctx context.Context, kid string) error {
	keys, err := r.listOwn(ctx)
	if err != nil {
		return err
	}

	var target *models.SigningKey

	for _, key := range keys {
		if key.KID == kid {
			target = key
		}
	}

	if target == nil {
		return ErrKeyNotFound
	}

	if target.Active() {
		if _, rotateErr := r.Rotate(ctx); rotateErr != nil {
			return rotateErr
		}
	}

	// Marked before the delete: a key imported by a version without the marker
	// would otherwise come back at the next start.
	if target.Imported() {
		if markErr := r.markLegacyImported(ctx, target.Secret); markErr != nil {
			return markErr
		}
	}

	if _, delErr := r.store.DeleteSigningKey(ctx, kid); delErr != nil {
		return fmt.Errorf("delete signing key: %w", delErr)
	}

	return r.reload(ctx)
}

// Maintain implements signingkeys.Maintainer.
func (r *Ring) Maintain(ctx context.Context, interval time.Duration) (bool, int, error) {
	rotated := false

	if interval > 0 {
		due, err := r.rotationDue(ctx, interval)
		if err != nil {
			return false, 0, err
		}

		if due {
			if _, err = r.Rotate(ctx); err != nil {
				return false, 0, err
			}

			rotated = true
		}
	}

	deleted, err := r.store.DeleteExpiredSigningKeys(ctx, r.now())
	if err != nil {
		return rotated, 0, fmt.Errorf("delete expired signing keys: %w", err)
	}

	if deleted > 0 {
		if err = r.reload(ctx); err != nil {
			return rotated, deleted, err
		}
	}

	return rotated, deleted, nil
}

// importLegacyLazily imports the pre-ring secret on the first kid-less lookup,
// and reports whether it did.
func (r *Ring) importLegacyLazily(ctx context.Context) bool {
	if r.legacy == nil || r.legacyChecked.Load() {
		return false
	}

	secret := r.legacy()
	if secret == "" {
		return false
	}

	if err := r.importLegacy(ctx, secret); err != nil {
		slog.WarnContext(ctx, "cannot import the pre-ring JWT secret", "error", err)

		return false
	}

	r.legacyChecked.Store(true)

	return true
}

func (r *Ring) rotationDue(ctx context.Context, interval time.Duration) (bool, error) {
	keys, err := r.listOwn(ctx)
	if err != nil {
		return false, err
	}

	for _, key := range keys {
		if key.Active() {
			return !r.now().Before(key.CreatedAt.Add(interval)), nil
		}
	}

	return true, nil
}

func (r *Ring) ensureActive(ctx context.Context) error {
	r.mu.RLock()
	hasActive := r.activeKID != ""
	r.mu.RUnlock()

	if hasActive {
		return nil
	}

	now := r.now()

	next, err := generate(r.keyType, now)
	if err != nil {
		return err
	}

	if err = r.store.CreateSigningKey(ctx, next); err != nil && !db.IsUniqueViolation(err) {
		return fmt.Errorf("create signing key: %w", err)
	}

	return r.reload(ctx)
}

func (r *Ring) refreshIfStale(ctx context.Context) error {
	r.mu.RLock()
	loaded := r.loadedAt
	r.mu.RUnlock()

	if !loaded.IsZero() && r.now().Sub(loaded) < cacheTTL {
		return nil
	}

	if err := r.reload(ctx); err != nil {
		if loaded.IsZero() {
			return err
		}

		// A client that went away is not a fault: the next request refreshes.
		if !ctxerr.CallerCanceled(ctx, err) {
			slog.WarnContext(ctx, "cannot refresh the signing key ring, using the cached keys", "error", err)
		}
	}

	return nil
}

// reloadOnMiss reloads the ring for an unknown kid, at most once per
// missReloadInterval, and reports whether it did.
func (r *Ring) reloadOnMiss(ctx context.Context) bool {
	r.mu.Lock()
	if r.now().Sub(r.missReload) < missReloadInterval {
		r.mu.Unlock()

		return false
	}

	r.missReload = r.now()
	r.mu.Unlock()

	return r.reload(ctx) == nil
}

func (r *Ring) reload(ctx context.Context) error {
	keys, err := r.listOwn(ctx)
	if err != nil {
		return fmt.Errorf("load signing keys: %w", err)
	}

	loaded := make(map[string]entry, len(keys))
	active, legacy := "", ""

	var legacyCreated time.Time

	for _, key := range keys {
		loaded[key.KID] = entry{key: signingkeys.Key{KID: key.KID, Secret: []byte(key.Secret)}, verifyUntil: key.VerifyUntil}

		if key.Active() {
			active = key.KID
		}

		if key.Imported() && (legacy == "" || key.CreatedAt.Before(legacyCreated)) {
			legacy, legacyCreated = key.KID, key.CreatedAt
		}
	}

	r.mu.Lock()
	r.keys, r.activeKID, r.legacyKID, r.loadedAt = loaded, active, legacy, r.now()
	r.mu.Unlock()

	return nil
}

func (r *Ring) activeKey() (signingkeys.Key, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	found, ok := r.keys[r.activeKID]

	return found.key, ok && r.activeKID != ""
}

func (r *Ring) find(kid string) (entry, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	if kid == "" {
		kid = r.legacyKID
		if kid == "" {
			return entry{}, false
		}
	}

	found, ok := r.keys[kid]

	return found, ok
}

func newKID() string {
	buf := make([]byte, kidBytes)
	_, _ = rand.Read(buf) // crypto/rand.Read never fails on supported platforms

	return hex.EncodeToString(buf)
}

func generate(keyType models.SigningKeyType, now time.Time) (*models.SigningKey, error) {
	buf := make([]byte, secretBytes)
	if _, err := rand.Read(buf); err != nil {
		return nil, fmt.Errorf("generate signing key: %w", err)
	}

	return &models.SigningKey{
		KID:       newKID(),
		Type:      keyType,
		Secret:    base64.StdEncoding.EncodeToString(buf),
		CreatedAt: now,
	}, nil
}
