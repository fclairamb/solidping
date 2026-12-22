package app

// Master key rotation wiring (spec 2026-12-20-01): the key ring the server
// loads, the startup report and re-wrap, the fleet gate and the status endpoint.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/crypto/masterkey"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/regions"
)

// LoadEncryptionKeyRing builds the master key ring from the configuration.
func LoadEncryptionKeyRing(cfg *config.Config) (*credentials.KeyRing, error) {
	return masterkey.LoadRing(&cfg.Encryption)
}

// directWorkerKEKGate returns the gate that holds a re-wrap back while a live
// direct-DB worker does not hold the master key with the given fingerprint. A
// worker on a build that predates fingerprint reporting (it reports no `kek-*`
// capability, or no capability set at all) counts as not holding it.
func directWorkerKEKGate(
	store workerLister, now func() time.Time,
) func(ctx context.Context, fingerprint string) ([]string, error) {
	gate := directWorkerCapabilityGate(store, now)

	return func(ctx context.Context, fingerprint string) ([]string, error) {
		return gate(ctx, credentials.KEKCapabilityPrefix+fingerprint)
	}
}

// directWorkerCapabilityGate returns the gate that lists the live direct-DB
// workers that do not report a capability (enrolled agents are not part of it).
func directWorkerCapabilityGate(
	store workerLister, now func() time.Time,
) func(ctx context.Context, capability string) ([]string, error) {
	return func(ctx context.Context, capability string) ([]string, error) {
		workers, err := store.ListWorkers(ctx)
		if err != nil {
			return nil, fmt.Errorf("list workers: %w", err)
		}

		at := now()

		var blockers []string

		for _, worker := range workers {
			if worker == nil || !isLiveDirectWorker(worker, at) {
				continue
			}

			if worker.Capability(capability) == models.CapabilityStatePresent {
				continue
			}

			blockers = append(blockers, worker.Slug)
		}

		sort.Strings(blockers)

		return blockers, nil
	}
}

// masterKeyState is what the status endpoint says about a re-wrap.
type masterKeyState struct {
	mu        sync.Mutex
	deferred  bool
	blockedBy []string
}

func (m *masterKeyState) set(deferred bool, blockers []string) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.deferred, m.blockedBy = deferred, blockers
}

func (m *masterKeyState) get() (bool, []string) {
	m.mu.Lock()
	defer m.mu.Unlock()

	return m.deferred, slices.Clone(m.blockedBy)
}

// rewrapper is the re-wrapper of this server, nil without a master key.
func (s *Server) rewrapper() *masterkey.Rewrapper {
	if s.keyRing == nil || !s.keyRing.Enabled() || s.dbService == nil {
		return nil
	}

	return &masterkey.Rewrapper{DB: s.dbService.DB(), Ring: s.keyRing}
}

// errUnknownDataKeys marks data keys wrapped by a master key nobody loaded.
var errUnknownDataKeys = errors.New("data keys are wrapped by a master key that is not loaded")

// prepareMasterKeys is the startup step for the master keys: report them,
// refuse a data key nobody can open, and re-wrap under the current key when
// previous ones are loaded.
func (s *Server) prepareMasterKeys(ctx context.Context) error {
	if err := s.checkMasterKeys(ctx); err != nil {
		return err
	}

	_, err := s.maybeRewrapMasterKey(ctx, true)

	return err
}

// checkMasterKeys logs each loaded fingerprint with the number of data keys it
// wraps, and refuses to start when a data key is wrapped by a key nobody loaded.
func (s *Server) checkMasterKeys(ctx context.Context) error {
	rewrapper := s.rewrapper()
	if rewrapper == nil {
		return nil
	}

	report, err := rewrapper.Inspect(ctx)
	if err != nil {
		return fmt.Errorf("inspect data keys: %w", err)
	}

	for index, fingerprint := range s.keyRing.Fingerprints() {
		slog.InfoContext(ctx, "master key loaded",
			"fingerprint", fingerprint, "current", index == 0, "dataKeys", report.Counts[fingerprint])
	}

	if len(report.Unknown) > 0 {
		return fmt.Errorf("%w: %d data key(s) (%v): "+
			"set the missing key as SP_ENCRYPTION_MASTER_KEY, or as SP_ENCRYPTION_MASTER_KEY_PREVIOUS "+
			"when it is a former key", errUnknownDataKeys, len(report.Unknown), report.Unknown)
	}

	return nil
}

// maybeRewrapMasterKey re-wraps the data keys under the current key when
// previous keys are loaded and some data key is not wrapped by it. It reports
// whether the re-wrap is still deferred by the fleet gate.
func (s *Server) maybeRewrapMasterKey(ctx context.Context, atBoot bool) (bool, error) {
	rewrapper := s.rewrapper()
	if rewrapper == nil || len(s.keyRing.Fingerprints()) <= 1 {
		return false, nil
	}

	report, err := rewrapper.Inspect(ctx)
	if err != nil {
		return false, fmt.Errorf("inspect data keys: %w", err)
	}

	if report.Pending == 0 {
		s.masterKeys.set(false, nil)

		return false, nil
	}

	// A rotation of the generated key file that wrote encryption.key.new and
	// re-wrapped is mid-flight on another process: do not undo it.
	if s.rotatingNewFingerprint != "" && report.Counts[s.rotatingNewFingerprint] > 0 {
		slog.WarnContext(ctx, "master key rotation of the generated key file is in progress, not re-wrapping")

		return false, nil
	}

	gate := directWorkerKEKGate(s.dbService, time.Now)

	blockers, err := gate(ctx, s.keyRing.CurrentFingerprint())
	if err != nil {
		return false, err
	}

	if len(blockers) > 0 {
		s.masterKeys.set(true, blockers)

		level := slog.LevelDebug
		if atBoot {
			level = slog.LevelWarn
		}

		slog.Log(ctx, level, "re-wrapping the data keys under the current master key deferred: "+
			"a live direct-DB worker does not hold it yet; restart it with the new key, the re-wrap is retried",
			"workers", blockers, "fingerprint", s.keyRing.CurrentFingerprint(),
			"retryEvery", regions.WorkerLivenessWindow.String())

		return true, nil
	}

	count, err := rewrapper.Rewrap(ctx)
	if err != nil {
		return false, fmt.Errorf("re-wrap data keys: %w", err)
	}

	s.masterKeys.set(false, nil)

	slog.InfoContext(ctx, "re-wrapped the data keys under the current master key",
		"dataKeysRewrapped", count, "fingerprint", s.keyRing.CurrentFingerprint(),
		"nextStep", "once no data key is left under a previous key, remove it from the configuration")

	return false, nil
}

// startMasterKeyRewrapRetry retries a deferred re-wrap every liveness window.
func (s *Server) startMasterKeyRewrapRetry(ctx context.Context) {
	if deferred, _ := s.masterKeys.get(); !deferred {
		return
	}

	s.workersWg.Add(1)

	go func() {
		defer s.workersWg.Done()

		every := s.masterKeyRetryEvery
		if every <= 0 {
			every = regions.WorkerLivenessWindow
		}

		ticker := time.NewTicker(every)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				still, err := s.maybeRewrapMasterKey(ctx, false)
				if err != nil {
					slog.WarnContext(ctx, "retrying the master key re-wrap failed", "error", err)

					continue
				}

				if !still {
					return
				}
			}
		}
	}()
}

// EncryptionKeyStatus is one loaded master key in the status response.
type EncryptionKeyStatus struct {
	Fingerprint string `json:"fingerprint"`
	Current     bool   `json:"current"`
	DataKeys    int    `json:"dataKeys"`
}

// EncryptionRewrapStatus is the re-wrap state in the status response.
type EncryptionRewrapStatus struct {
	Pending   bool     `json:"pending"`
	Deferred  bool     `json:"deferred"`
	BlockedBy []string `json:"blockedBy"`
}

// EncryptionStatus is the body of GET /api/mgmt/encryption.
type EncryptionStatus struct {
	Enabled         bool                   `json:"enabled"`
	Keys            []EncryptionKeyStatus  `json:"keys"`
	UnknownDataKeys int                    `json:"unknownDataKeys"`
	Rewrap          EncryptionRewrapStatus `json:"rewrap"`
}

// getEncryption is GET /api/mgmt/encryption (super admin).
func (s *Server) getEncryption(writer http.ResponseWriter, req *http.Request) error {
	status := EncryptionStatus{Keys: []EncryptionKeyStatus{}}

	rewrapper := s.rewrapper()
	if rewrapper != nil {
		status.Enabled = true

		report, err := rewrapper.Inspect(req.Context())
		if err != nil {
			return fmt.Errorf("inspect data keys: %w", err)
		}

		for index, fingerprint := range s.keyRing.Fingerprints() {
			status.Keys = append(status.Keys, EncryptionKeyStatus{
				Fingerprint: fingerprint, Current: index == 0, DataKeys: report.Counts[fingerprint],
			})
		}

		status.UnknownDataKeys = report.Counts[masterkey.UnknownFingerprint]
		status.Rewrap.Pending = report.Pending > 0
		status.Rewrap.Deferred, status.Rewrap.BlockedBy = s.masterKeys.get()
	}

	if status.Rewrap.BlockedBy == nil {
		status.Rewrap.BlockedBy = []string{}
	}

	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(http.StatusOK)

	return json.NewEncoder(writer).Encode(status)
}

// errNoGenerateKey is returned by RotateMasterKey --generate outside the generated-key setup.
var errNoGenerateKey = errors.New("--generate needs SP_ENCRYPTION_GENERATE_KEY=true and SP_ENCRYPTION_MASTER_KEY_FILE")

// RotateMasterKeyResult is what `solidping rotate-master-key` did.
type RotateMasterKeyResult struct {
	Rewrapped      int
	NewFingerprint string
	OldFingerprint string
	PreviousPath   string
	Remaining      map[string]int
}

// RotateMasterKey is `solidping rotate-master-key`. Without generate it
// re-wraps the data keys under the current configured key (the previous ones
// must be configured); with generate it rotates the server-generated key file.
// force skips the fleet gate.
func RotateMasterKey(
	ctx context.Context, cfg *config.Config, dbService db.Service, generate, force bool,
) (*RotateMasterKeyResult, error) {
	gate := directWorkerKEKGate(dbService, time.Now)
	if force {
		gate = func(context.Context, string) ([]string, error) { return nil, nil }
	}

	if generate {
		enc := &cfg.Encryption
		if !enc.GenerateKey || enc.MasterKeyFile == "" || enc.MasterKey != "" {
			return nil, errNoGenerateKey
		}

		result, err := masterkey.Rotate(ctx, dbService.DB(), enc.MasterKeyFile, masterkey.Options{Gate: gate})
		if err != nil {
			return nil, err
		}

		return &RotateMasterKeyResult{
			Rewrapped: result.Rewrapped, NewFingerprint: result.NewFingerprint,
			OldFingerprint: result.OldFingerprint, PreviousPath: result.PreviousPath,
		}, nil
	}

	ring, err := LoadEncryptionKeyRing(cfg)
	if err != nil {
		return nil, err
	}

	if !ring.Enabled() {
		return nil, credentials.ErrDisabled
	}

	rewrapper := &masterkey.Rewrapper{DB: dbService.DB(), Ring: ring}

	blockers, err := gate(ctx, ring.CurrentFingerprint())
	if err != nil {
		return nil, err
	}

	if len(blockers) > 0 {
		return nil, fmt.Errorf("%w: %v (use --force to re-wrap anyway)", masterkey.ErrFleetGate, blockers)
	}

	count, err := rewrapper.Rewrap(ctx)
	if err != nil {
		return nil, err
	}

	report, err := rewrapper.Inspect(ctx)
	if err != nil {
		return nil, err
	}

	return &RotateMasterKeyResult{
		Rewrapped: count, NewFingerprint: ring.CurrentFingerprint(), Remaining: report.Counts,
	}, nil
}
