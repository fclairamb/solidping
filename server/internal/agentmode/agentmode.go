// Package agentmode runs the standard SolidPing binary as a deported
// (org-scoped) check agent (SP_NODE_ROLE=agent, spec 2026-07-16-02): no
// database, no migrations, no HTTP server — the check worker loop over an
// outbound WebSocket to the master. The one listener is the loopback health
// endpoint the image's HEALTHCHECK probes.
//
// Identity/keys lifecycle: on first run the agent generates its two keypairs
// (Ed25519 identity + X25519/age encryption), enrolls with the one-shot
// SP_AGENT_ENROLLMENT_TOKEN, and persists the resulting identity JSON to
// SP_AGENT_KEYS_FILE when writable. It NEVER logs that JSON or its base64: the
// file holds private key material (the Ed25519 key is the agent's whole
// authentication, the X25519 identity decrypts every credential sealed to it),
// and stdout is aggregated by fly/Kubernetes/Docker/journald log drains.
//
// Env-only deployments (k8s secrets) pin the identity via SP_AGENT_KEYS; the
// documented way to obtain that value is to read the file the agent already
// wrote (e.g. `base64 -w0 /data/agent-keys.json`). When there is no readable
// file at all, the operator can opt in — deliberately, once — with
// SP_AGENT_PRINT_KEYS=true, which prints the base64 to stdout inside a loud
// banner and logs a key-free WARN that it did so. That flag is honored on every
// start, not only at enrollment, so an already-running agent's value can be
// recovered without shell access.
package agentmode

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/agentupdate"
	"github.com/fclairamb/solidping/server/internal/checkers/checkkubernetes"
	"github.com/fclairamb/solidping/server/internal/checkworker"
	"github.com/fclairamb/solidping/server/internal/checkworker/backend"
	"github.com/fclairamb/solidping/server/internal/checkworker/tasks"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/healthcheck"
	integrationk8s "github.com/fclairamb/solidping/server/internal/integrations/kubernetes"
	"github.com/fclairamb/solidping/server/internal/integrations/tunnel"
	"github.com/fclairamb/solidping/server/internal/rewraptask"
	"github.com/fclairamb/solidping/server/internal/runtimeenv"
	"github.com/fclairamb/solidping/server/internal/sysinfo"
	"github.com/fclairamb/solidping/server/internal/version"
)

// ErrNoIdentityNoToken is returned when the agent has no persisted identity
// and no enrollment token to mint one with.
var ErrNoIdentityNoToken = errors.New(
	"agent has no persisted identity and no SP_AGENT_ENROLLMENT_TOKEN to enroll with",
)

// fallbackKeysFile is used when the configured keys file's directory is not
// writable (e.g. /data does not exist on a bare-metal run).
const fallbackKeysFile = "./agent-keys.json"

// agentTaskSlots is how many worker tasks an agent runs at once.
const agentTaskSlots = 1

// Run starts agent mode and blocks until ctx is canceled.
func Run(ctx context.Context, cfg *config.Config) error {
	logger := slog.Default().With("component", "agent_mode")

	// Self-update (spec 2026-12-01-05), before anything else.
	agentRuntime, updater, selfUpdateOn := startSelfUpdate(ctx, cfg, logger)

	identity, fromEnv, err := loadIdentity(cfg)
	if err != nil {
		return err
	}

	if identity == nil {
		if cfg.Agent.EnrollmentToken == "" {
			return ErrNoIdentityNoToken
		}

		keys, genErr := agents.GenerateAgentKeys()
		if genErr != nil {
			return genErr
		}

		identity = &backend.Identity{AgentKeys: *keys}
		logger.InfoContext(ctx, "Generated fresh agent keypairs (Ed25519 identity + X25519 encryption)")
	} else if cfg.Agent.PrintKeys {
		// Honor the opt-in on every start, not only at enrollment, so an
		// operator can recover the value from an already-enrolled agent
		// without shell access. The enrollment path prints via persist below,
		// and the two are mutually exclusive (no double print).
		printIdentityKeys(ctx, cfg, identity, logger, os.Stdout)
	}

	name := cfg.Agent.Name
	if name == "" {
		if hostname, hostErr := os.Hostname(); hostErr == nil {
			name = hostname
		} else {
			name = "agent"
		}
	}

	regionIdentities, err := loadRegionIdentities(cfg)
	if err != nil {
		return err
	}

	logSealingFingerprints(ctx, logger, identity, regionIdentities)

	persist := func(id *backend.Identity) {
		persistIdentity(ctx, cfg, id, fromEnv, logger, os.Stdout)
	}

	opts := backendOptions(cfg, regionIdentities, agentRuntime, updater)
	// A writable keys file lets the agent rotate its sealing key (issue #1177
	// part B); with SP_AGENT_KEYS the operator runs `solidping agent keys rotate`.
	opts = append(opts, backend.WithKeysSaver(keysSaver(cfg, fromEnv)))

	wsBackend := backend.NewWSBackend(
		cfg.Agent.ServerURL, cfg.Agent.EnrollmentToken, name, identity, persist, opts...,
	)
	updater.Fetcher = wsBackend

	var upgrader selfUpdater
	if selfUpdateOn {
		upgrader = updater
	}

	wireResolvers(cfg, wsBackend)

	logger.InfoContext(ctx, "Starting deported agent",
		"server", cfg.Agent.ServerURL,
		"enrolled", identity.AgentUID != "",
		"region", identity.Region,
		// SP_AGENT_IGNORE_VERSION_DRIFT: the server will not ask it to upgrade.
		"version_pinned", cfg.Agent.IgnoreVersionDrift,
		"runtime", agentRuntime,
		"self_update", selfUpdateOn,
		"self_updated", updater.SelfUpdated(),
		"image_version", updater.ImageVersion)

	setUpRewrap(ctx, cfg, logger, wsBackend)

	healthcheck.StartLoopback(ctx, logger, cfg.Server.Listen, wsBackend.Connected)

	worker := checkworker.NewAgentCheckWorker(cfg, wsBackend)
	wsBackend.SetEgressGuard(worker.EgressGuard())

	// Worker tasks over signed HTTP, never the WebSocket (spec 2026-10-22-02).
	// One slot: an agent runs one long task at a time.
	worker.EnableTasks(wsBackend.TaskClient(), agentTaskSlots)

	return runUntilUpgrade(ctx, logger, worker, wsBackend, upgrader)
}

// wireResolvers installs the resolvers the checkers of an agent need. The server
// wires database-backed ones in app/server.go; an agent has no database.
func wireResolvers(cfg *config.Config, wsBackend *backend.WSBackend) {
	// Wire the SSH-tunnel resolver to this agent's in-memory unsealed snapshots.
	// The cloud dispatch path wires a DB-backed resolver in app/server.go; an
	// agent has no DB, so it resolves from the sealed tunnel blocks it unseals on
	// claim (spec 2026-07-18-07). Without this, tunneled jobs fail every
	// execution with "resolver is not configured".
	tunnel.SetResolver(wsBackend.ResolveTunnel)

	// An in-cluster kubernetes check reads the cluster this agent's pod runs in,
	// with its own service account, if this agent's operator opted in.
	integrationk8s.SetAllowInCluster(cfg.Kubernetes.AllowInCluster)
	checkkubernetes.SetClientsetResolver(integrationk8s.ResolveOnAgent)
}

// setUpRewrap warns about a cleartext server and registers the peer re-wrap
// executors unless SP_AGENT_REWRAP_ENABLED=false.
func setUpRewrap(ctx context.Context, cfg *config.Config, logger *slog.Logger, wsBackend *backend.WSBackend) {
	// Peer re-wrap of sealed secrets (spec 2026-11-10-03): this agent opens a
	// blob with its keys and seals it to the list the server sends. Registered
	// before the worker, so the "rewrap" capability is reported from the start.
	// SP_AGENT_REWRAP_ENABLED=false keeps it off (spec 2026-11-10-04): the
	// agent then never re-seals for a list the server chose.
	if cfg.Agent.CleartextServer() {
		logger.WarnContext(ctx, "Agent server URL is cleartext (SP_AGENT_ALLOW_INSECURE_SERVER=true): "+
			"the server is not authenticated, anyone on the network path can impersonate it",
			"server", cfg.Agent.ServerURL)
	}

	if cfg.Agent.RewrapDisabled {
		logger.InfoContext(ctx, "Peer re-wrap of sealed secrets disabled (SP_AGENT_REWRAP_ENABLED=false)")
	} else {
		tasks.Register(rewraptask.NewExecutor(wsBackend.UnsealIdentities))
		// The confirmation of another agent's re-wrap (spec 2026-11-11-02).
		tasks.Register(rewraptask.NewVerifyExecutor(wsBackend.UnsealIdentities))
		logger.InfoContext(ctx, "Peer re-wrap of sealed secrets enabled")
	}
}

// backendOptions configures the agent's WS backend.
func backendOptions(
	cfg *config.Config, regionIdentities []string, agentRuntime runtimeenv.Runtime, updater *agentupdate.Updater,
) []backend.Option {
	system := sysinfo.Collect()
	applySystemOverrides(&system, cfg)

	// Validated at startup (config.Validate), so the error cannot happen here.
	maxIdle, _ := cfg.Agent.MaxIdleWindow()

	return []backend.Option{
		// The agent's OWN `${env:}` allowlist: per-region secrets resolve
		// only for names this agent's operator listed (spec 2026-10-16-03).
		backend.WithEnvRefAllow(cfg.EnvRefAllowed),
		// Shared region keys (spec 2026-11-08-01): opened next to the agent's
		// own key, advertised to the server by fingerprint only.
		backend.WithRegionIdentities(regionIdentities),
		// SP_AGENT_IGNORE_VERSION_DRIFT (spec 2026-11-22-04): stay on this image.
		backend.WithIgnoreVersionDrift(cfg.Agent.IgnoreVersionDrift),
		// Where it runs and whether it updated itself (spec 2026-12-01-05),
		// and on what host (spec 2026-12-09-01).
		backend.WithRuntimeInfo(backend.RuntimeInfo{
			Runtime:      string(agentRuntime),
			SelfUpdated:  updater.SelfUpdated(),
			ImageVersion: updater.ImageVersion,
			System:       &system,
		}),
		// A downloaded binary that reached its server is healthy: reset its
		// crash counter.
		backend.WithOnConnected(updater.MarkHealthy),
		// SP_AGENT_MAX_IDLE: as little traffic as possible on an idle link.
		backend.WithMaxIdle(maxIdle),
	}
}

// applySystemOverrides adds what a wrapping app told the agent about itself
// and its host (spec 2026-12-09-02): the app's name and version, and an OS
// name the binary cannot read on its own (Android has no /etc/os-release).
func applySystemOverrides(system *sysinfo.Info, cfg *config.Config) {
	if cfg.Agent.OSName != "" {
		system.OSName = cfg.Agent.OSName
	}

	system.Wrapper = sysinfo.Wrapper{Name: cfg.Agent.WrapperName, Version: cfg.Agent.WrapperVersion}
	sysinfo.Sanitize(system)
}

// startSelfUpdate detects the runtime and, when self-update applies, runs a
// binary this agent downloaded on an earlier upgrade request in place of the
// image's own, unless it failed to reach the server twice. It returns only
// when no such binary was started.
func startSelfUpdate(
	ctx context.Context, cfg *config.Config, logger *slog.Logger,
) (runtimeenv.Runtime, *agentupdate.Updater, bool) {
	agentRuntime := runtimeenv.Detect()
	enabled := agentupdate.Enabled(
		cfg.Agent.SelfUpdate, agentRuntime, cfg.Agent.IgnoreVersionDrift, version.Get().Version)

	updateDir := cfg.Agent.UpdateDir
	if updateDir == "" && enabled {
		updateDir = agentupdate.DefaultDir(identityFile(cfg))
		if updateDir == "" {
			logger.WarnContext(ctx, "No private directory for downloaded agent binaries; "+
				"set SP_AGENT_UPDATE_DIR. Upgrades fall back to a plain restart",
				"keys_file", cfg.Agent.KeysFile)
		}
	}

	updater := agentupdate.New(updateDir, nil, version.Get().Version)

	if enabled {
		if err := updater.SelectAtStartup(); err != nil {
			logger.WarnContext(ctx, "Could not start a downloaded agent binary", "error", err)
		}
	}

	return agentRuntime, updater, enabled
}

// identityFile is the keys file the agent's identity is kept in: the
// configured one, or the fallback next to the binary when only that exists.
func identityFile(cfg *config.Config) string {
	for _, path := range []string{cfg.Agent.KeysFile, fallbackKeysFile} {
		if path == "" {
			continue
		}

		if _, err := os.Stat(path); err == nil {
			if abs, absErr := filepath.Abs(path); absErr == nil {
				return abs
			}

			return path
		}
	}

	return cfg.Agent.KeysFile
}

// workerLoop is the part of the check worker runUntilUpgrade drives.
type workerLoop interface {
	Run(ctx context.Context) error
}

// upgradeSource is the part of the WS backend runUntilUpgrade watches.
type upgradeSource interface {
	UpgradeRequested() <-chan struct{}
	UpgradeTarget() string
	Close()
}

// selfUpdater downloads the server's release binary and execs it (spec
// 2026-12-01-05). Nil when self-update does not apply.
type selfUpdater interface {
	Download(ctx context.Context, target string) (string, error)
	Exec(path, version string) error
}

// downloadResult is the outcome of the download started on an upgrade request.
type downloadResult struct {
	path string
	err  error
}

// runUntilUpgrade runs the worker loop until ctx ends or the server asks this
// agent to upgrade (spec 2026-11-22-04). On an upgrade request it cancels the
// loop — which stops claiming and lets the in-flight jobs finish and submit
// their results, each bounded by its own timeout — and closes the socket.
//
// With self-update (spec 2026-12-01-05) the server's release binary is
// downloaded and verified while the worker drains, then exec'd in place. On
// any failure, or without self-update, it returns nil so the process exits 0
// and its supervisor starts it again on the server's image.
func runUntilUpgrade(
	ctx context.Context, logger *slog.Logger, worker workerLoop, source upgradeSource, updater selfUpdater,
) error {
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	downloaded := make(chan downloadResult, 1)

	go func() {
		select {
		case <-source.UpgradeRequested():
			cancel()

			if updater != nil {
				path, err := updater.Download(ctx, source.UpgradeTarget())
				downloaded <- downloadResult{path: path, err: err}
			}
		case <-runCtx.Done():
		}
	}()

	err := worker.Run(runCtx)

	select {
	case <-source.UpgradeRequested():
	default:
		return err
	}

	source.Close()

	if updater == nil {
		logger.InfoContext(ctx, "Agent drained for its upgrade; exiting so it restarts on the server's version")

		return nil
	}

	selfUpdate(ctx, logger, source.UpgradeTarget(), updater, downloaded)

	return nil
}

// selfUpdate waits for the download and execs the new binary. It returns only
// when that failed (or ctx ended first): the caller then exits 0.
func selfUpdate(
	ctx context.Context, logger *slog.Logger, target string, updater selfUpdater, downloaded <-chan downloadResult,
) {
	var result downloadResult

	select {
	case result = <-downloaded:
	case <-ctx.Done():
		logger.InfoContext(ctx, "Agent stopped while downloading its update; exiting")

		return
	}

	if result.err != nil {
		logger.WarnContext(ctx, "Agent could not download its update; exiting so its supervisor restarts it",
			"target_version", target, "error", result.err)

		return
	}

	logger.InfoContext(ctx, "Agent drained for its upgrade; starting the downloaded binary",
		"target_version", target, "path", result.path)

	if err := updater.Exec(result.path, target); err != nil {
		logger.WarnContext(ctx, "Agent could not start its downloaded binary; exiting so its supervisor restarts it",
			"target_version", target, "error", err)
	}
}

// loadIdentity loads the persisted identity: SP_AGENT_KEYS (base64 JSON) wins,
// then the keys file. Returns (nil, …) when neither exists yet.
func loadIdentity(cfg *config.Config) (*backend.Identity, bool, error) {
	if cfg.Agent.Keys != "" {
		raw, err := base64.StdEncoding.DecodeString(cfg.Agent.Keys)
		if err != nil {
			return nil, false, fmt.Errorf("decode SP_AGENT_KEYS: %w", err)
		}

		var identity backend.Identity
		if err := json.Unmarshal(raw, &identity); err != nil {
			return nil, false, fmt.Errorf("parse SP_AGENT_KEYS: %w", err)
		}

		identity.NormalizeSealing()

		return &identity, true, nil
	}

	for _, path := range []string{cfg.Agent.KeysFile, fallbackKeysFile} {
		raw, err := os.ReadFile(path)
		if err != nil {
			continue
		}

		var identity backend.Identity
		if err := json.Unmarshal(raw, &identity); err != nil {
			return nil, false, fmt.Errorf("parse %s: %w", path, err)
		}

		// A file written before sealing identities existed: its one key.
		identity.NormalizeSealing()

		return &identity, false, nil
	}

	return nil, false, nil
}

// keyMaterialBanner delimits the SP_AGENT_PRINT_KEYS output so an operator
// cannot mistake private key material for routine startup noise.
const keyMaterialBanner = "!!! PRIVATE KEY MATERIAL — this will be captured by your log aggregator !!!"

// persistIdentity writes the identity JSON to the keys file (best effort,
// falling back next to the binary). It never logs the identity or its base64;
// the base64 is printed to out only when SP_AGENT_PRINT_KEYS is set.
func persistIdentity(
	ctx context.Context,
	cfg *config.Config,
	identity *backend.Identity,
	fromEnv bool,
	logger *slog.Logger,
	out io.Writer,
) {
	raw, err := json.MarshalIndent(identity, "", "  ")
	if err != nil {
		logger.ErrorContext(ctx, "Failed to serialize agent identity", "error", err)

		return
	}

	if !fromEnv {
		if path, writeErr := writeKeysFile(cfg, raw); writeErr == nil {
			logger.InfoContext(ctx, "Agent identity persisted", "path", path)
		} else {
			logger.WarnContext(ctx,
				"Could not write the agent keys file anywhere — this identity will be lost on restart. "+
					"Mount a writable volume, or start once with SP_AGENT_PRINT_KEYS=true to print the "+
					"SP_AGENT_KEYS value and store it as a secret")
		}
	}

	printKeyMaterial(ctx, cfg, raw, logger, out)
}

// keysFilePaths are where the keys file is written, in order. Never empty:
// the fallback location is always listed.
func keysFilePaths(cfg *config.Config) []string {
	out := make([]string, 0, 2)

	for _, path := range []string{cfg.Agent.KeysFile, fallbackKeysFile} {
		if path != "" {
			out = append(out, path)
		}
	}

	return out
}

// writeKeysFile writes the identity JSON atomically to the first writable
// keys file location and returns it.
func writeKeysFile(cfg *config.Config, raw []byte) (string, error) {
	var lastErr error

	for _, path := range keysFilePaths(cfg) {
		_ = os.MkdirAll(filepath.Dir(path), 0o700)

		if lastErr = agents.WriteFileAtomic(path, raw); lastErr == nil {
			return path, nil
		}
	}

	return "", lastErr
}

// keysFileWritable reports whether a keys file location accepts a new file:
// the condition to report the rotate-key capability.
func keysFileWritable(cfg *config.Config) bool {
	for _, path := range keysFilePaths(cfg) {
		_ = os.MkdirAll(filepath.Dir(path), 0o700)

		probe, err := os.CreateTemp(filepath.Dir(path), ".agent-keys-probe-*")
		if err != nil {
			continue
		}

		_ = probe.Close()
		_ = os.Remove(probe.Name())

		return true
	}

	return false
}

// keysSaver returns the function a rotation saves the identity with, or nil
// when the identity comes from SP_AGENT_KEYS or no keys file is writable.
func keysSaver(cfg *config.Config, fromEnv bool) func(*backend.Identity) error {
	if fromEnv || !keysFileWritable(cfg) {
		return nil
	}

	return func(identity *backend.Identity) error {
		raw, err := json.MarshalIndent(identity, "", "  ")
		if err != nil {
			return fmt.Errorf("serialize agent identity: %w", err)
		}

		_, err = writeKeysFile(cfg, raw)

		return err
	}
}

// printIdentityKeys serializes an already-loaded identity and hands it to
// printKeyMaterial (which no-ops unless SP_AGENT_PRINT_KEYS is set).
func printIdentityKeys(
	ctx context.Context, cfg *config.Config, identity *backend.Identity, logger *slog.Logger, out io.Writer,
) {
	raw, err := json.MarshalIndent(identity, "", "  ")
	if err != nil {
		logger.ErrorContext(ctx, "Failed to serialize agent identity", "error", err)

		return
	}

	printKeyMaterial(ctx, cfg, raw, logger, out)
}

// printKeyMaterial emits the base64 identity to out — and only to out, never
// through slog — when the operator explicitly opted in with
// SP_AGENT_PRINT_KEYS. The accompanying WARN carries no key material.
func printKeyMaterial(
	ctx context.Context, cfg *config.Config, raw []byte, logger *slog.Logger, out io.Writer,
) {
	if !cfg.Agent.PrintKeys {
		return
	}

	logger.WarnContext(ctx,
		"SP_AGENT_PRINT_KEYS is set: this agent's private key material was printed to stdout. "+
			"Store it as a secret, then unset the variable and rotate this agent if the output was "+
			"captured by a log aggregator")

	if out == nil {
		return
	}

	encoded := base64.StdEncoding.EncodeToString(raw)

	// Best effort: a failed write to stdout is not worth failing the agent for.
	_, _ = fmt.Fprintf(out, "\n%s\nSP_AGENT_KEYS=%s\n%s\n\n", keyMaterialBanner, encoded, keyMaterialBanner)
}

// loadRegionIdentities reads the shared region keys from SP_AGENT_REGION_KEYS
// and SP_AGENT_REGION_KEYS_FILE (one identity per line, `#` comments). An
// invalid identity fails the start: an agent that silently drops a region key
// would claim nothing sealed to it.
func loadRegionIdentities(cfg *config.Config) ([]string, error) {
	identities := append([]string(nil), cfg.Agent.RegionKeys...)

	if cfg.Agent.RegionKeysFile != "" {
		raw, err := os.ReadFile(cfg.Agent.RegionKeysFile)
		if err != nil {
			return nil, fmt.Errorf("read SP_AGENT_REGION_KEYS_FILE: %w", err)
		}

		for _, line := range strings.Split(string(raw), "\n") {
			if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
				identities = append(identities, line)
			}
		}
	}

	for i, identity := range identities {
		if _, err := credentials.RecipientOf(identity); err != nil {
			return nil, fmt.Errorf("region key #%d is not an age identity: %w", i+1, err)
		}
	}

	return identities, nil
}

// logSealingFingerprints logs the fingerprints of the keys sealed check
// secrets are addressed to, so an operator can compare them with dash0 out of
// band. Fingerprints only: never key material.
func logSealingFingerprints(
	ctx context.Context, logger *slog.Logger, identity *backend.Identity, regionIdentities []string,
) {
	if recipient, err := credentials.RecipientOf(identity.X25519Identity); err == nil {
		logger.InfoContext(ctx, "Agent sealing key",
			"recipientFingerprint", credentials.RecipientFingerprint(recipient))
	}

	for _, regionIdentity := range regionIdentities {
		if recipient, err := credentials.RecipientOf(regionIdentity); err == nil {
			logger.InfoContext(ctx, "Region sealing key loaded",
				"regionKeyFingerprint", credentials.RecipientFingerprint(recipient))
		}
	}
}
