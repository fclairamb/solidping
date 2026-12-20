package app

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/crypto/masterkey"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
)

func randKey(t *testing.T) []byte {
	t.Helper()

	key := make([]byte, 32)
	_, err := rand.Read(key)
	require.NoError(t, err)

	return key
}

func b64Key(key []byte) string { return base64.StdEncoding.EncodeToString(key) }

func TestDirectWorkerKEKGate(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	r := require.New(t)

	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	live := now.Add(-time.Minute)
	stale := now.Add(-time.Hour)
	fingerprint := "aaaabbbbccccdddd"

	workers := []*models.Worker{
		{Slug: "holds", Name: "holds", LastActiveAt: &live, Capabilities: []string{"kek-" + fingerprint}},
		{Slug: "other-key", Name: "other-key", LastActiveAt: &live, Capabilities: []string{"kek-0000"}},
		{Slug: "old-build", Name: "old-build", LastActiveAt: &live},
		{Slug: "gone", Name: "gone", LastActiveAt: &stale},
		{Slug: models.AgentWorkerSlugPrefix + "acme", Name: "agent:acme", LastActiveAt: &live},
		nil,
	}

	gate := directWorkerKEKGate(fakeWorkerLister{workers: workers}, func() time.Time { return now })
	blockers, err := gate(ctx, fingerprint)
	r.NoError(err)
	r.Equal([]string{"old-build", "other-key"}, blockers)

	_, err = directWorkerKEKGate(fakeWorkerLister{err: errListWorkers}, time.Now)(ctx, fingerprint)
	r.ErrorIs(err, errListWorkers)
}

type rotationFixture struct {
	raw      db.Service
	org      *models.Organization
	oldKey   []byte
	newKey   []byte
	envelope string
	sealed   string
}

func newRotationFixture(ctx context.Context, t *testing.T) *rotationFixture {
	t.Helper()
	r := require.New(t)

	raw, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(raw.Initialize(ctx))
	t.Cleanup(func() { _ = raw.Close() })

	fix := &rotationFixture{raw: raw, oldKey: randKey(t), newKey: randKey(t)}
	fix.org = models.NewOrganization("acme", "Acme")
	r.NoError(raw.CreateOrganization(ctx, fix.org))

	svc, err := credentials.NewService(fix.oldKey, credentials.NewParamStore(raw))
	r.NoError(err)

	fix.envelope, err = svc.EncryptForOrg(ctx, fix.org.UID, map[string]any{"password": "acme-pw"})
	r.NoError(err)

	sealer, err := credentials.NewSystemSealer(fix.oldKey, raw)
	r.NoError(err)

	fix.sealed, err = sealer.Seal(ctx, map[string]any{"v": "acme-system"})
	r.NoError(err)

	return fix
}

func (f *rotationFixture) server(t *testing.T, previous ...[]byte) *Server {
	t.Helper()

	ring, err := credentials.NewKeyRing(f.newKey, previous...)
	require.NoError(t, err)

	return &Server{config: &config.Config{}, dbService: f.raw, keyRing: ring}
}

func (f *rotationFixture) requireOpensWith(ctx context.Context, t *testing.T, key []byte) {
	t.Helper()
	r := require.New(t)

	svc, err := credentials.NewService(key, credentials.NewParamStore(f.raw))
	r.NoError(err)

	got, err := svc.DecryptForOrg(ctx, f.org.UID, f.envelope)
	r.NoError(err)
	r.Equal("acme-pw", got["password"])

	sealer, err := credentials.NewSystemSealer(key, f.raw)
	r.NoError(err)

	sys, err := sealer.Open(ctx, f.sealed)
	r.NoError(err)
	r.Equal("acme-system", sys["v"])
}

func statusOf(t *testing.T, srv *Server) EncryptionStatus {
	t.Helper()

	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/api/mgmt/encryption", http.NoBody)
	require.NoError(t, srv.getEncryption(rec, req))
	require.Equal(t, http.StatusOK, rec.Code)

	var status EncryptionStatus
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &status))

	return status
}

func TestMasterKeyStartupRewrapAndStatus(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	r := require.New(t)

	fix := newRotationFixture(ctx, t)
	srv := fix.server(t, fix.oldKey)

	r.NoError(srv.checkMasterKeys(ctx))

	// Before: everything under the old key, a re-wrap is pending.
	status := statusOf(t, srv)
	r.True(status.Enabled)
	r.True(status.Rewrap.Pending)
	r.False(status.Rewrap.Deferred)
	r.Len(status.Keys, 2)
	r.True(status.Keys[0].Current)
	r.Equal(0, status.Keys[0].DataKeys)
	r.Equal(2, status.Keys[1].DataKeys)

	// A live direct-DB worker without the new key defers the re-wrap.
	_, err := fix.raw.RegisterOrUpdateWorker(ctx, &models.Worker{
		UID: "0b7c1f7e-0000-4000-8000-000000000002", Slug: "eu-west-1", Name: "eu-west-1",
		Capabilities: []string{"kek-" + credentials.Fingerprint(fix.oldKey)},
	})
	r.NoError(err)
	r.NoError(fix.raw.UpdateWorkerHeartbeat(ctx, "0b7c1f7e-0000-4000-8000-000000000002", nil, ""))

	deferred, err := srv.maybeRewrapMasterKey(ctx, true)
	r.NoError(err)
	r.True(deferred)

	status = statusOf(t, srv)
	r.True(status.Rewrap.Pending)
	r.True(status.Rewrap.Deferred)
	r.Equal([]string{"eu-west-1"}, status.Rewrap.BlockedBy)

	// A retry while still blocked stays deferred (debug level, not boot).
	deferred, err = srv.maybeRewrapMasterKey(ctx, false)
	r.NoError(err)
	r.True(deferred)

	// The retry loop returns when its context ends.
	loopCtx, cancel := context.WithCancel(ctx)
	srv.startMasterKeyRewrapRetry(loopCtx)
	cancel()
	srv.workersWg.Wait()

	// The worker restarts with the new key: the retry loop re-wraps by itself.
	r.NoError(fix.raw.UpdateWorkerHeartbeat(ctx, "0b7c1f7e-0000-4000-8000-000000000002",
		[]string{"kek-" + credentials.Fingerprint(fix.newKey)}, ""))

	srv.masterKeyRetryEvery = 5 * time.Millisecond
	srv.startMasterKeyRewrapRetry(ctx)
	srv.workersWg.Wait() // the loop ends once nothing is deferred

	deferred, _ = srv.masterKeys.get()
	r.False(deferred)

	status = statusOf(t, srv)
	r.False(status.Rewrap.Pending)
	r.False(status.Rewrap.Deferred)
	r.Empty(status.Rewrap.BlockedBy)
	r.Equal(2, status.Keys[0].DataKeys)
	r.Equal(0, status.Keys[1].DataKeys)

	// Sealed values untouched, readable with the new key alone.
	fix.requireOpensWith(ctx, t, fix.newKey)

	// Nothing pending any more: a no-op.
	deferred, err = srv.maybeRewrapMasterKey(ctx, false)
	r.NoError(err)
	r.False(deferred)
}

func TestMasterKeyRewrapSkippedDuringGeneratedRotation(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	r := require.New(t)

	fix := newRotationFixture(ctx, t)
	srv := fix.server(t, fix.oldKey)

	// The rows already wrap with the .new key of another process's rotation.
	srv.rotatingNewFingerprint = credentials.Fingerprint(fix.newKey)

	_, err := (&masterkey.Rewrapper{DB: fix.raw.DB(), Ring: srv.keyRing}).Rewrap(ctx)
	r.NoError(err)

	// Put the rows back under the old key to make the ring's "current" differ.
	ringBack, err := credentials.NewKeyRing(fix.oldKey, fix.newKey)
	r.NoError(err)
	_, err = (&masterkey.Rewrapper{DB: fix.raw.DB(), Ring: ringBack}).Rewrap(ctx)
	r.NoError(err)
	// ... and wrap them with the new one again, as the other process did.
	_, err = (&masterkey.Rewrapper{DB: fix.raw.DB(), Ring: srv.keyRing}).Rewrap(ctx)
	r.NoError(err)

	// This server runs with the OLD key current and the new one previous.
	srv.keyRing = ringBack
	srv.rotatingNewFingerprint = credentials.Fingerprint(fix.newKey)

	deferred, err := srv.maybeRewrapMasterKey(ctx, true)
	r.NoError(err)
	r.False(deferred)

	// It did not undo the other rotation.
	report, err := srv.rewrapper().Inspect(ctx)
	r.NoError(err)
	r.Equal(2, report.Counts[credentials.Fingerprint(fix.newKey)])
}

func TestMasterKeyCheckRefusesUnknownKey(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	r := require.New(t)

	fix := newRotationFixture(ctx, t)
	srv := fix.server(t) // the old key is NOT loaded

	err := srv.checkMasterKeys(ctx)
	r.Error(err)
	r.Contains(err.Error(), "SP_ENCRYPTION_MASTER_KEY")
	r.Contains(err.Error(), credentials.Fingerprint(fix.oldKey), "names the kid it needs")

	status := statusOf(t, srv)
	r.Equal(2, status.UnknownDataKeys)

	// A re-wrap with previous keys but no old key fails loudly.
	srv2 := fix.server(t, randKey(t))
	_, err = srv2.maybeRewrapMasterKey(ctx, true)
	r.Error(err)
}

func TestMasterKeyDisabled(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	r := require.New(t)

	srv := &Server{config: &config.Config{}}
	r.NoError(srv.checkMasterKeys(ctx))

	deferred, err := srv.maybeRewrapMasterKey(ctx, true)
	r.NoError(err)
	r.False(deferred)

	status := statusOf(t, srv)
	r.False(status.Enabled)
	r.Empty(status.Keys)

	srv.startMasterKeyRewrapRetry(ctx) // nothing deferred: no goroutine
}

func TestRotateMasterKeyEnvProcedure(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	r := require.New(t)

	fix := newRotationFixture(ctx, t)

	cfg := &config.Config{}
	cfg.Encryption.MasterKey = b64Key(fix.newKey)
	cfg.Encryption.MasterKeyPrevious = b64Key(fix.oldKey)

	result, err := RotateMasterKey(ctx, cfg, fix.raw, false, false)
	r.NoError(err)
	r.Equal(2, result.Rewrapped)
	r.Equal(credentials.Fingerprint(fix.newKey), result.NewFingerprint)
	r.Zero(result.Remaining[credentials.Fingerprint(fix.oldKey)])

	fix.requireOpensWith(ctx, t, fix.newKey)

	// Again: nothing to do.
	result, err = RotateMasterKey(ctx, cfg, fix.raw, false, false)
	r.NoError(err)
	r.Zero(result.Rewrapped)

	// Disabled, bad config, and the fleet gate.
	_, err = RotateMasterKey(ctx, &config.Config{}, fix.raw, false, false)
	r.ErrorIs(err, credentials.ErrDisabled)

	bad := &config.Config{}
	bad.Encryption.MasterKey = "!!!"
	_, err = RotateMasterKey(ctx, bad, fix.raw, false, false)
	r.Error(err)

	_, err = fix.raw.RegisterOrUpdateWorker(ctx, &models.Worker{
		UID: "0b7c1f7e-0000-4000-8000-000000000003", Slug: "w-old", Name: "w-old",
	})
	r.NoError(err)
	r.NoError(fix.raw.UpdateWorkerHeartbeat(ctx, "0b7c1f7e-0000-4000-8000-000000000003", nil, ""))

	_, err = RotateMasterKey(ctx, cfg, fix.raw, false, false)
	r.ErrorIs(err, masterkey.ErrFleetGate)

	_, err = RotateMasterKey(ctx, cfg, fix.raw, false, true)
	r.NoError(err, "--force skips the gate")

	// Wrong key for existing rows.
	other := &config.Config{}
	other.Encryption.MasterKey = b64Key(randKey(t))
	other.Encryption.MasterKeyPrevious = b64Key(randKey(t))
	_, err = RotateMasterKey(ctx, other, fix.raw, false, true)
	r.Error(err)
}

func TestRotateMasterKeyGenerate(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	r := require.New(t)

	fix := newRotationFixture(ctx, t)
	path := filepath.Join(t.TempDir(), "encryption.key")
	r.NoError(os.WriteFile(path, []byte(b64Key(fix.oldKey)+"\n"), 0o600))

	cfg := &config.Config{}
	cfg.Encryption.GenerateKey = true
	cfg.Encryption.MasterKeyFile = path

	result, err := RotateMasterKey(ctx, cfg, fix.raw, true, false)
	r.NoError(err)
	r.Equal(2, result.Rewrapped)
	r.FileExists(result.PreviousPath)
	r.Equal(credentials.Fingerprint(fix.oldKey), result.OldFingerprint)

	newKey, err := credentials.ReadKeyFile(path)
	r.NoError(err)
	fix.requireOpensWith(ctx, t, newKey)

	// The ring a restarted server loads holds the new key and the previous file.
	ring, err := LoadEncryptionKeyRing(cfg)
	r.NoError(err)
	r.Equal([]string{credentials.Fingerprint(newKey), credentials.Fingerprint(fix.oldKey)}, ring.Fingerprints())

	// A rotation fails outside the generated-key setup.
	_, err = RotateMasterKey(ctx, &config.Config{}, fix.raw, true, false)
	r.ErrorIs(err, errNoGenerateKey)

	// The fleet gate holds a generated rotation back.
	r.NoError(os.Remove(result.PreviousPath))
	_, err = fix.raw.RegisterOrUpdateWorker(ctx, &models.Worker{
		UID: "0b7c1f7e-0000-4000-8000-000000000004", Slug: "w-old", Name: "w-old",
	})
	r.NoError(err)
	r.NoError(fix.raw.UpdateWorkerHeartbeat(ctx, "0b7c1f7e-0000-4000-8000-000000000004", nil, ""))

	_, err = RotateMasterKey(ctx, cfg, fix.raw, true, false)
	r.ErrorIs(err, masterkey.ErrFleetGate)
}

func TestRecoverGeneratedKeyFilesAtStart(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	r := require.New(t)

	fix := newRotationFixture(ctx, t)
	path := filepath.Join(t.TempDir(), "encryption.key")
	r.NoError(os.WriteFile(path, []byte(b64Key(fix.oldKey)+"\n"), 0o600))

	cfg := &config.EncryptionConfig{GenerateKey: true, MasterKeyFile: path}
	const stale = time.Nanosecond

	// Off, or an explicit key: nothing to do.
	r.NoError(recoverGeneratedKeyFiles(ctx, &config.EncryptionConfig{}, fix.raw, stale))
	r.NoError(recoverGeneratedKeyFiles(ctx, &config.EncryptionConfig{
		GenerateKey: true, MasterKeyFile: path, MasterKey: "x",
	}, fix.raw, stale))
	r.Empty(newKeyFileFingerprint(&config.EncryptionConfig{}))
	r.Empty(newKeyFileFingerprint(cfg))

	// An interrupted rotation (killed after the re-wrap) is completed at start.

	_, err := masterkey.Rotate(ctx, fix.raw.DB(), path, masterkey.Options{
		StaleNewAfter: stale,
		Hook: func(step string) error {
			if step == "rewrapped" {
				return os.ErrClosed
			}

			return nil
		},
	})
	r.ErrorIs(err, os.ErrClosed)
	r.NotEmpty(newKeyFileFingerprint(cfg))

	r.NoError(recoverGeneratedKeyFiles(ctx, cfg, fix.raw, stale))
	newKey, err := credentials.ReadKeyFile(path)
	r.NoError(err)
	fix.requireOpensWith(ctx, t, newKey)

	// A leftover .new that wraps nothing is deleted, and an unused previous too.
	r.NoError(os.WriteFile(path+".new", []byte(b64Key(randKey(t))+"\n"), 0o600))
	r.NoError(recoverGeneratedKeyFiles(ctx, cfg, fix.raw, stale))
	r.NoFileExists(path + ".new")
	r.NoFileExists(path + ".previous")

	// Unreadable key file: an error.
	r.NoError(os.WriteFile(path+".new", []byte("!!!"), 0o600))
	r.Error(recoverGeneratedKeyFiles(ctx, cfg, fix.raw, stale))
}

func TestEnsureGeneratedMasterKeyHintsPreviousFile(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	r := require.New(t)

	fix := newRotationFixture(ctx, t)
	path := filepath.Join(t.TempDir(), "encryption.key")
	r.NoError(os.WriteFile(path+".previous", []byte(b64Key(fix.oldKey)+"\n"), 0o600))

	err := ensureGeneratedMasterKey(ctx, &config.EncryptionConfig{GenerateKey: true, MasterKeyFile: path}, fix.raw)
	r.ErrorIs(err, errKeyFileLost)
	r.Contains(err.Error(), "interrupted rotation")
}

// TestMasterKeyClosedDatabase covers the error returns when the database is gone.
func TestMasterKeyClosedDatabase(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	r := require.New(t)

	fix := newRotationFixture(ctx, t)
	srv := fix.server(t, fix.oldKey)
	r.NoError(fix.raw.Close())

	r.Error(srv.checkMasterKeys(ctx))

	_, err := srv.maybeRewrapMasterKey(ctx, true)
	r.Error(err)

	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/mgmt/encryption", http.NoBody)
	r.Error(srv.getEncryption(rec, req))

	cfg := &config.Config{}
	cfg.Encryption.MasterKey = b64Key(fix.newKey)
	cfg.Encryption.MasterKeyPrevious = b64Key(fix.oldKey)

	_, err = RotateMasterKey(ctx, cfg, fix.raw, false, false)
	r.Error(err)

	_, err = RotateMasterKey(ctx, cfg, fix.raw, false, true)
	r.Error(err)
}
