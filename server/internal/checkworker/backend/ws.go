package backend

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/google/uuid"

	"github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/agents/capturecache"
	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkworker/checkjobsvc"
	"github.com/fclairamb/solidping/server/internal/checkworker/tasks"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/egress"
	"github.com/fclairamb/solidping/server/internal/integrations/tunnel"
	"github.com/fclairamb/solidping/server/internal/sealing"
	"github.com/fclairamb/solidping/server/internal/secretref"
	"github.com/fclairamb/solidping/server/internal/sysinfo"
	"github.com/fclairamb/solidping/server/internal/version"
)

// Errors returned by WSBackend.
var (
	ErrNotEnrolled   = errors.New("agent is not enrolled yet")
	ErrEnrollNoToken = errors.New("no enrollment token configured (SP_AGENT_ENROLLMENT_TOKEN)")
	// ErrAuthRefused is a 401 on the WebSocket handshake: the server refused the
	// enrollment token, or the persisted identity (deleted agent, bad signature).
	ErrAuthRefused        = errors.New("server refused the agent credentials")
	ErrRequestTimeout     = errors.New("agent request timed out")
	ErrServerError        = errors.New("server rejected the request")
	ErrPassiveUnsupported = errors.New("passive checks are not supported on deported agents")
	// ErrJobGone wraps a result the server dropped because its job no longer
	// exists: the check was deleted or reconciled while the agent ran it. A
	// normal race, not a failure: the worker drops the result quietly.
	ErrJobGone = errors.New("job no longer exists")
	// ErrLeaseReclaimed wraps a result the server stored after the job's lease
	// expired and another worker re-claimed it (the device was slow, or asleep,
	// e.g. a phone held back by Android). The result is not lost: the worker
	// logs it at INFO, not as a failed job.
	ErrLeaseReclaimed = errors.New("result recorded after the job was re-claimed")
	// ErrConnLost fails an in-flight request the moment its connection is
	// retired, instead of waiting out the full requestTimeout.
	ErrConnLost = errors.New("agent connection lost")
	// ErrSealedForOthers is surfaced as the job error when a sealed blob cannot
	// be decrypted by this agent — the fix is a credentials re-save.
	ErrSealedForOthers = errors.New(
		"credentials not sealed for this agent — re-save the check's credentials")
	// ErrTunnelSealedForOthers is surfaced as the job error when a tunnel block's
	// sealed envelope cannot be decrypted by this agent (spec 2026-07-18-07). The
	// SSH check is not, in fact, sealed to this agent's region.
	ErrTunnelSealedForOthers = errors.New(
		"ssh tunnel credentials not sealed for this agent — " +
			"allocate the SSH check to this agent's region and re-save its credentials")
	// ErrTunnelNoCredentials is surfaced when an unsealed tunnel block has no
	// usable auth material (no username, or no password/private_key).
	ErrTunnelNoCredentials = errors.New(
		"ssh tunnel check needs a username and a password or private_key")
)

const (
	// wsPath is the agent transport endpoint.
	wsPath = "/api/v1/agent/ws"
	// requestTimeout bounds one claim/result round-trip.
	requestTimeout = 30 * time.Second
	// reconnectBackoff is the base reconnect delay and the lazy-dial min-spacing.
	reconnectBackoff = 5 * time.Second
	// maxReconnectBackoff caps the exponential reconnect backoff.
	maxReconnectBackoff = 60 * time.Second
	// defaultPingInterval is the agent-side keepalive cadence (mirrors the
	// server's pingInterval); a failed ping means a half-open link.
	defaultPingInterval = 25 * time.Second
	// codeConnLost is the synthetic error-frame code retire delivers to in-flight
	// waiters so request() can fail fast on a dropped connection.
	codeConnLost = "AGENT_CONN_LOST"
	// codeJobGone is the error-frame code the server answers a result with
	// when the result's job no longer exists (base.ErrorCodeNotFound).
	codeJobGone = "NOT_FOUND"
	// codeLeaseReclaimed is the error-frame code the server answers a stored
	// result with when the job's lease was re-claimed (base.ErrorCodeConflict).
	codeLeaseReclaimed = "CONFLICT"
)

// Identity is the persisted agent identity: its two keypairs plus the
// server-assigned UID and bound region learned at enrollment.
type Identity struct {
	agents.AgentKeys
	AgentUID string `json:"agentUid,omitempty"`
	Region   string `json:"region,omitempty"`
}

// WSBackend implements WorkerBackend over the WebSocket agent protocol. It
// owns the connection lifecycle: enrollment on first run, signed-header
// reconnects afterwards, correlation-id request/response, jobs-available hint
// fan-out, and unsealing of region-sealed credentials (in memory only).
type WSBackend struct {
	serverURL       string
	enrollmentToken string
	name            string

	// bootID identifies this process to the server (spec 2026-11-14-03): it is
	// sent on enroll and on every reconnect, and a new value tells the server
	// the previous process is gone, so it frees that process's leases.
	bootID string

	// egressGuard is the agent's own egress policy (spec 2026-09-25-19),
	// consulted before a server-requested path trace. Nil allows everything.
	egressGuard *egress.Guard

	// envRefAllow is the agent's own `${env:}` allowlist (its
	// SP_CHECK_ENV_ALLOWLIST, spec 2026-10-16-03), consulted when a bastion
	// config is materialized. Nil denies every `${env:}` reference.
	envRefAllow secretref.EnvAllowFunc

	// regionIdentities are the shared region keys (age X25519 identities) this
	// agent holds, from SP_AGENT_REGION_KEYS(_FILE); regionKeyFingerprints are
	// their recipient fingerprints, advertised on claim (spec 2026-11-08-01).
	regionIdentities      []string
	regionKeyFingerprints []string

	// dialMu serializes dialing so only one connect runs at a time regardless
	// of which path triggers it (lazy request() vs. the reconnect supervisor).
	dialMu sync.Mutex

	mu          sync.Mutex
	identity    *Identity
	conn        *websocket.Conn
	connectedAt time.Time
	// upSince and downSince are when the current connection, or the current
	// outage, began. Only for the logs (elapsedAttrs).
	upSince, downSince moment
	// pluginsReportedFor is the connection (and loaded-types generation)
	// that already received this agent's plugin manifests (spec 2026-10-17-05
	// §18).
	pluginsReportedFor pluginReportKey
	// reportsOnce is the identity hello's flag: the server keeps this agent's
	// capability set and version per connection. capsReportedAt is the
	// connection (its connectedAt) that received them, capsReported the set it
	// received.
	reportsOnce    bool
	capsReportedAt time.Time
	capsReported   []string
	// describes is set when this connection got a describe frame: a changed
	// capability set goes out in another one, not on a claim.
	describes bool
	workerUID string
	// noWorkerTasks is the identity hello's flag: the server refuses this
	// agent worker tasks (a system agent).
	noWorkerTasks bool
	// signalsTasks is the identity hello's flag: the server sends
	// tasks-available frames, delivered to taskSignals.
	signalsTasks      bool
	taskSignals       *tasks.SignalQueue
	pending           map[string]chan agents.ServerFrame
	hints             []chan string
	lastDial          time.Time
	supervisorStarted bool
	// reconnectSignal wakes the reconnect supervisor after a drop (buffered so a
	// drop that races an in-progress reconnect is coalesced, never lost).
	reconnectSignal chan struct{}

	// now reads both clocks (overridable in tests, to simulate a suspension).
	now func() moment
	// pingInterval is the keepalive cadence (overridable in tests).
	pingInterval time.Duration
	// requestTimeout bounds one request round-trip (overridable in tests).
	requestTimeout time.Duration
	// maxIdle is the idle window this agent sets on every connection
	// (agents.ParamMaxIdleSeconds; SP_AGENT_MAX_IDLE). 0 sets none.
	maxIdle time.Duration
	// idleWindow is the window the server applies, from the identity hello,
	// then from the answer to set-parameter (0: legacy cadence, also against
	// an older server). Guarded by mu.
	idleWindow time.Duration
	// idleChanged wakes the ping loop when idleWindow changes (buffered 1).
	idleChanged chan struct{}
	// lastInbound is when the agent last heard from the server (unix nanos):
	// any frame, ping or pong. The idle-aware ping loop reads it.
	lastInbound atomic.Int64
	// lastOutbound is when the agent last wrote a frame (or a ping the server
	// answered) to the server (unix nanos). With lastInbound, it is logged on
	// a connection loss, so the operator sees how long the link was silent.
	lastOutbound atomic.Int64

	// upgradeRequested is closed (once, upgradeOnce) when the server sends an
	// upgrade frame (spec 2026-11-22-04, ws_upgrade.go).
	upgradeRequested chan struct{}
	upgradeOnce      sync.Once
	// ignoreVersionDrift pins the agent (SP_AGENT_IGNORE_VERSION_DRIFT): it
	// announces autoUpgrade: false and ignores upgrade frames.
	ignoreVersionDrift bool
	ignoredUpgradeOnce sync.Once
	// upgradeTarget is the server version of the upgrade frame that closed
	// upgradeRequested (the self-update downloads it).
	upgradeTarget string
	// runtimeInfo is reported with the version (spec 2026-12-01-05).
	runtimeInfo RuntimeInfo
	// pool is the worker's runner pool, given to Register and reported with
	// the version (spec 2026-12-08-01). Nil until Register; guarded by mu.
	pool *agents.PoolReport
	// onConnected runs after every successful (re)connection.
	onConnected func()

	// onIdentityChange persists the identity after enrollment.
	onIdentityChange func(*Identity)

	// sealingFingerprints are the agent's sealing keys as the server holds
	// them, from the last identity hello (nil from an older server). Guarded
	// by mu.
	sealingFingerprints *agents.SealingFingerprints
	// serverSealsHybrid reports that the last hello listed the hybrid kind
	// in sealingKinds (issue #1177 part C). Guarded by mu.
	serverSealsHybrid bool
	// classicKeyWarned throttles the read-only classic key ERROR to once
	// per process.
	classicKeyWarned bool
	// rotation is the sealing key rotation (ws_rotate.go).
	rotation rotation

	// tunnelMu guards the in-memory unsealed SSH-tunnel snapshots. They exist
	// ONLY in memory, keyed by tunnel check UID, lifecycle-bound to the claimed
	// jobs that carry them (registered on claim, released on result submission).
	tunnelMu sync.Mutex
	tunnels  map[string]*tunnelSnapshot

	// captures holds binary probe captures (today: browser screenshots) between
	// the result frame that advertises them and the server's upload request
	// (spec 2026-08-21-05). Bounded and TTL'd — see the capturecache package
	// doc for why losing one is the designed behavior, not a failure.
	captures *capturecache.Cache
	// httpClient performs the out-of-band capture upload. Separate from the WS
	// dial: this is a plain signed POST to the attachment endpoint.
	httpClient *http.Client
	// releaseHTTP downloads release assets (FetchRelease): longer timeout,
	// redirects followed without the signed headers.
	releaseHTTP *http.Client

	logger *slog.Logger
}

// tunnelSnapshot is one in-memory, unsealed SSH-tunnel endpoint. refs counts how
// many currently-claimed jobs reference this tunnel check so the plaintext is
// dropped as soon as the last one finishes.
type tunnelSnapshot struct {
	hops []tunnel.HopConfig
	refs int
}

// Option customizes a WSBackend at construction.
type Option func(*WSBackend)

// WithLogger overrides the default logger (used in tests to capture output).
func WithLogger(logger *slog.Logger) Option {
	return func(b *WSBackend) { b.logger = logger }
}

// WithMaxIdle sets an idle window of d on every connection, with a
// set-parameter frame (agents.ParamMaxIdleSeconds): the longest silence the
// agent accepts on its link. When the server applies it, the agent claims just
// inside the window, pings only after one and a half windows without hearing
// from the server, and polls worker tasks once per window. 0 keeps the legacy
// cadence (and clears a window stored by an earlier run).
func WithMaxIdle(d time.Duration) Option {
	return func(b *WSBackend) { b.maxIdle = d }
}

// WithPingInterval overrides the keepalive ping cadence (used in tests to force
// fast half-open detection).
func WithPingInterval(interval time.Duration) Option {
	return func(b *WSBackend) { b.pingInterval = interval }
}

// WithRequestTimeout overrides how long a request waits for its answer (used
// in tests to force a fast timeout).
func WithRequestTimeout(timeout time.Duration) Option {
	return func(b *WSBackend) { b.requestTimeout = timeout }
}

// WithEnvRefAllow sets the agent's `${env:}` allowlist (config.Config.EnvRefAllowed).
func WithEnvRefAllow(allow secretref.EnvAllowFunc) Option {
	return func(b *WSBackend) { b.envRefAllow = allow }
}

// WithIgnoreVersionDrift pins the agent to the image it runs (spec
// 2026-11-22-04): it tells the server it does not auto-upgrade and ignores
// any upgrade frame it still receives.
func WithIgnoreVersionDrift(ignore bool) Option {
	return func(b *WSBackend) { b.ignoreVersionDrift = ignore }
}

// RuntimeInfo is what the agent reports about where it runs and whether it
// updated its own binary (spec 2026-12-01-05).
type RuntimeInfo struct {
	Runtime      string
	SelfUpdated  bool
	ImageVersion string
	// System is the system info of the host, sent with the runtime report.
	System *sysinfo.Info
}

// WithRuntimeInfo sets the runtime report sent with the agent's version.
func WithRuntimeInfo(info RuntimeInfo) Option {
	return func(b *WSBackend) { b.runtimeInfo = info }
}

// WithOnConnected registers a callback run after each successful connection
// (enrollment or reconnect): the agent reached its server.
func WithOnConnected(callback func()) Option {
	return func(b *WSBackend) { b.onConnected = callback }
}

// WithRegionIdentities sets the shared region keys this agent unseals with.
// Each must be a valid age X25519 identity (see ParseRegionIdentities).
func WithRegionIdentities(identities []string) Option {
	return func(backend *WSBackend) {
		backend.regionIdentities = append([]string(nil), identities...)
		backend.regionKeyFingerprints = nil

		for _, identity := range identities {
			if recipient, err := credentials.RecipientOf(identity); err == nil {
				backend.regionKeyFingerprints = append(
					backend.regionKeyFingerprints, credentials.RecipientFingerprint(recipient))
			}
		}
	}
}

// WithCaptureCache overrides the local capture cache (tests use tighter bounds
// and a driven clock).
func WithCaptureCache(cache *capturecache.Cache) Option {
	return func(b *WSBackend) {
		if cache != nil {
			b.captures = cache
		}
	}
}

// NewWSBackend creates a WSBackend. identity must carry the agent's keypairs;
// AgentUID/Region may be empty (enrollment fills them, then onIdentityChange
// fires so the caller can persist).
func NewWSBackend(
	serverURL, enrollmentToken, name string,
	identity *Identity,
	onIdentityChange func(*Identity),
	opts ...Option,
) *WSBackend {
	backend := &WSBackend{
		serverURL:        serverURL,
		bootID:           uuid.NewString(),
		enrollmentToken:  enrollmentToken,
		name:             name,
		identity:         identity,
		pending:          map[string]chan agents.ServerFrame{},
		taskSignals:      tasks.NewSignalQueue(),
		reconnectSignal:  make(chan struct{}, 1),
		idleChanged:      make(chan struct{}, 1),
		upgradeRequested: make(chan struct{}),
		now:              currentMoment,
		pingInterval:     defaultPingInterval,
		requestTimeout:   requestTimeout,
		onIdentityChange: onIdentityChange,
		tunnels:          map[string]*tunnelSnapshot{},
		captures:         capturecache.NewDefault(),
		httpClient:       &http.Client{Timeout: uploadTimeout},
		releaseHTTP:      releaseClient(),
		logger:           slog.Default().With("component", "agent_ws_backend"),
	}

	for _, opt := range opts {
		opt(backend)
	}

	return backend
}

// Identity returns a copy of the current identity (for persistence/logging).
func (b *WSBackend) Identity() Identity {
	b.mu.Lock()
	defer b.mu.Unlock()

	return *b.identity
}

// Register satisfies WorkerBackend. The server registers the worker row during
// the WS handshake; this just ensures a connection exists and returns the
// server-assigned identity.
func (b *WSBackend) Register(ctx context.Context, worker *models.Worker) (*models.Worker, error) {
	b.setPool(worker)

	if err := b.ensureConn(ctx); err != nil {
		return nil, err
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	region := b.identity.Region

	return &models.Worker{
		UID:    b.workerUID,
		Slug:   "agent",
		Name:   b.name,
		Region: &region,
	}, nil
}

// setPool keeps the runner pool the worker registers with, so the claims
// can report it: the server sizes the agent's region from it.
func (b *WSBackend) setPool(worker *models.Worker) {
	if worker == nil || worker.PoolSize == nil {
		return
	}

	pool := &agents.PoolReport{Size: *worker.PoolSize, MaxPoolHint: worker.MaxPoolHint}
	if worker.FastLaneReserved != nil {
		pool.FastLaneReserved = *worker.FastLaneReserved
	}

	b.mu.Lock()
	b.pool = pool
	b.mu.Unlock()
}

// ReleaseStaleLeases is a no-op: the server frees a previous process's leases
// itself, when this process connects with a new boot ID (spec 2026-11-14-03).
func (b *WSBackend) ReleaseStaleLeases(context.Context, string, time.Time) (int, error) {
	return 0, nil
}

// Heartbeat is a no-op: the server refreshes last_seen_at on pings and frames,
// and the agent's capability set and build version ride the claim frame (see
// claim) for the same reason.
func (b *WSBackend) Heartbeat(_ context.Context, _ string, _ []string, _ string) error {
	return nil
}

// ClaimJobs claims jobs over the WS transport: fastLimit is every free runner,
// slowLimit what the lane reservation leaves to slow checks, which the server
// claims first, as for an in-process worker.
// Sealed credentials are unsealed here with the agent's X25519 identity and
// merged into the job config, in memory only; a blob this agent cannot decrypt
// is reported as a clear job error and dropped from the batch.
func (b *WSBackend) ClaimJobs(
	ctx context.Context,
	_ string,
	_ *string,
	fastLimit int,
	slowLimit int,
	_ time.Duration,
) ([]*models.CheckJob, time.Duration, error) {
	return b.claim(ctx, fastLimit, &slowLimit, "")
}

// ClaimJobsForCheck is the agent express path: a claim pinned to one check.
// The next-eligible hint is dropped — the express goroutine doesn't poll.
func (b *WSBackend) ClaimJobsForCheck(
	ctx context.Context,
	_ string,
	_ *string,
	checkUID string,
) ([]*models.CheckJob, error) {
	jobs, _, err := b.claim(ctx, 4, nil, checkUID)

	return jobs, err
}

// claim sends one claim frame and converts/unseals the response. The second
// return is the server's next-eligible hint (0 when absent — e.g. an older
// server that predates retryInMs).
func (b *WSBackend) claim(
	ctx context.Context, maxJobs int, maxSlowJobs *int, checkUID string,
) ([]*models.CheckJob, time.Duration, error) {
	// The claim frame doubles as this agent's capability report: it is the only
	// frame an idle-but-connected agent sends regularly, and Heartbeat below is
	// a no-op. The set is computed on every claim (the probe behind Current()
	// is cached for well under a heartbeat), so a host that gains or loses IPv6
	// still converges without a restart; capabilityReport decides whether this
	// claim carries it.
	manifests, reportFor := b.pluginReport()
	// The worker put the plugin types its activation gate enables on ctx.
	caps := b.claimCapabilities(ctx)
	sendCaps, sendVersion, capsFor := b.capabilityReport(caps)

	if sendCaps != nil {
		redescribed, err := b.redescribe(ctx, caps)
		if err != nil {
			return nil, 0, err
		}

		if redescribed {
			sendCaps = nil
		}
	}

	claim := &agents.ClientFrame{
		Type:         agents.MsgTypeClaim,
		MaxJobs:      maxJobs,
		MaxSlowJobs:  maxSlowJobs,
		CheckUID:     checkUID,
		Capabilities: sendCaps,
		Version:      sendVersion,
		AutoUpgrade:  b.autoUpgrade(),
		Plugins:      manifests,
	}
	if sendVersion != "" {
		b.addRuntimeInfo(claim)

		b.mu.Lock()
		claim.Pool = b.pool
		b.mu.Unlock()
	}

	resp, err := b.request(ctx, claim)
	if err != nil {
		return nil, 0, err
	}

	b.mu.Lock()
	if manifests != nil && !reportFor.connectedAt.IsZero() {
		b.pluginsReportedFor = reportFor
	}

	if sendCaps != nil && !capsFor.IsZero() {
		b.capsReportedAt, b.capsReported = capsFor, caps
	}
	b.mu.Unlock()

	jobs := make([]*models.CheckJob, 0, len(resp.Jobs))

	for i := range resp.Jobs {
		wireJob := resp.Jobs[i]
		job := wireJob.ToCheckJob()

		if unsealErr := b.OpenSealedJob(ctx, job); unsealErr != nil {
			// The spec's decrypt-failure contract: a clear job error, not a
			// silent skip — the operator sees WHY the check failed and the
			// fix (re-save the credentials).
			if errors.Is(unsealErr, ErrSealedForOthers) {
				b.logger.WarnContext(ctx, "sealed credentials not addressed to this agent",
					"check_uid", job.CheckUID, "error", unsealErr)
				b.submitSealError(ctx, job, ErrSealedForOthers)
			} else {
				b.logger.WarnContext(ctx, "sealed credentials refused: not bound to this check's target",
					"check_uid", job.CheckUID, "error", unsealErr)
				b.submitSealError(ctx, job, unsealErr)
			}

			continue
		}

		// A tunneled job carries its SSH check's sealed endpoint: unseal it with
		// the agent identity next to the job's own envelope, keep the plaintext
		// snapshot in memory only, and register it so the worker loop's resolver
		// can find it. Unseal failure is reported like a job-envelope failure —
		// a clear error result, dropped from the batch, never run half-armed.
		if !b.armJobTunnel(ctx, job, &wireJob) {
			continue
		}

		jobs = append(jobs, job)
	}

	return jobs, time.Duration(resp.RetryInMs) * time.Millisecond, nil
}

// submitSealError reports a decrypt failure as an error result so the check's
// history shows the actionable message instead of silently never running.
func (b *WSBackend) submitSealError(ctx context.Context, job *models.CheckJob, cause error) {
	_, _ = b.request(ctx, &agents.ClientFrame{
		Type:     agents.MsgTypeResult,
		JobUID:   job.UID,
		Status:   int(models.ResultStatusError),
		Duration: 0,
		Output:   map[string]any{checkerdef.OutputKeyError: cause.Error()},
	})
}

// SubmitResult submits one result frame and waits for the ack. The server
// performs the save/incident/release sequence; the agent-side scheduling
// state is advisory only (the server recomputes the next tick itself).
func (b *WSBackend) SubmitResult(
	ctx context.Context,
	job *models.CheckJob,
	_ string,
	req *SubmitResultRequest,
) error {
	// Release the in-memory tunnel snapshot when a tunneled job finishes — its
	// lifecycle is bound to the job. Safe on non-tunneled jobs (no-op) and on a
	// tunnel that was never registered (a missing-block drop unregisters nothing).
	if tunnelUID, ok := checkerdef.TunnelCheckUIDFrom(job.Config); ok {
		defer b.unregisterTunnel(tunnelUID)
	}

	// execStart travels with the result so the SERVER can compute the delay
	// sample for its hoisted accounting (spec 2026-07-27-01): the agent-side
	// Sched block is deliberately not sent — the server recomputes the whole
	// scheduling state from the result it just persisted.
	frame := &agents.ClientFrame{
		Type:       agents.MsgTypeResult,
		JobUID:     job.UID,
		LeaseToken: checkjobsvc.LeaseOf(job, "").Token,
		Status:     req.Status,
		Duration:   req.Duration,
		Metrics:    req.Metrics,
		Output:     req.Output,
		// stashCapture is what keeps binary captures off this JSON channel: the
		// bytes move into the agent's local cache and the frame carries only
		// the `available`/`captureId` marker (spec 2026-08-21-05).
		Diagnostics: b.stashCapture(req.Diagnostics),
		ConfigPatch: req.ConfigPatch,
	}

	if !req.ExecStart.IsZero() {
		execStart := req.ExecStart
		frame.ExecStart = &execStart
	}

	_, err := b.request(ctx, frame)

	return err
}

// DeferRateLimited is unused agent-side (the entitlements gate is enforced at
// the server's dispatch, in agentws.handleClaim, which calls
// checkjobsvc.DeferLeaseRateLimited directly); a lease the agent abandons
// simply expires.
func (b *WSBackend) DeferRateLimited(_ context.Context, _ *models.CheckJob, _ string, _ time.Time) error {
	return nil
}

// LastSignals is unsupported: passive checks (heartbeat/email) are driven by
// inbound signals to the server and never dispatch to private regions' agents.
func (b *WSBackend) LastSignals(_ context.Context, _ string, _ []string) (map[string]*models.Result, error) {
	return nil, ErrPassiveUnsupported
}

// Hints returns a fresh subscription to jobs-available frames.
func (b *WSBackend) Hints() <-chan string {
	hintCh := make(chan string, 4)

	b.mu.Lock()
	b.hints = append(b.hints, hintCh)
	b.mu.Unlock()

	return hintCh
}

// OpenSealedJob opens a job's sealed envelope with this agent's identities
// and merges the secrets over its config, in memory only: the claim of a
// check run does it, and so does a listing of the check (spec 2026-12-19-02).
// A job without an envelope is left alone. An envelope not addressed to this
// agent is ErrSealedForOthers; secrets not bound to the check's target are
// refused with the binding's error.
func (b *WSBackend) OpenSealedJob(ctx context.Context, job *models.CheckJob) error {
	if job.ConfigSealed == nil || *job.ConfigSealed == "" {
		return nil
	}

	secrets, err := credentials.UnsealWithIdentities(*job.ConfigSealed, b.unsealIdentities()...)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrSealedForOthers, err)
	}

	// The binding (spec 2026-11-11-01): secrets sealed for another target, or
	// carrying a public key, are never used.
	secrets, err = openBoundSecrets(ctx, b.logger, job.CheckUID, job.Type, *job.ConfigSealed, job.Config, secrets)
	if err != nil {
		return err
	}

	job.StoredConfig = job.Config
	job.Config = models.JSONMap(credentials.MergeConfig(job.Config, secrets))
	job.ConfigSealed = nil // plaintext stays in memory only

	return nil
}

// UnsealIdentities returns every age identity this agent opens sealed blobs
// with: its own sealing keys, newest first (several during a rotation, issue
// #1177 part B), then the shared region keys it holds (spec 2026-11-08-01).
// The peer re-wrap executor opens blobs with them (spec 2026-11-10-03).
func (b *WSBackend) UnsealIdentities() []string {
	return b.unsealIdentities()
}

// unsealIdentities is UnsealIdentities.
func (b *WSBackend) unsealIdentities() []string {
	b.mu.Lock()
	defer b.mu.Unlock()

	return append(b.identity.SealingIdentityList(), b.regionIdentities...)
}

// capabilityReport is what a claim carries of caps (the set just computed) and
// of the version. Against a server that keeps them per connection
// (reportsOnce), the first claim of a connection carries both, later claims
// the set only when it differs from the one this connection received, and
// never the version. Against an older server, every claim carries both. The
// returned time is the connection the report is for (zero when none).
func (b *WSBackend) capabilityReport(caps []string) ([]string, string, time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if !b.reportsOnce || b.connectedAt.IsZero() || !b.connectedAt.Equal(b.capsReportedAt) {
		return caps, version.Get().Version, b.connectedAt
	}

	if models.SameCapabilitySet(caps, b.capsReported) {
		return nil, "", b.connectedAt
	}

	return caps, "", b.connectedAt
}

// claimCapabilities is the capability report of a claim frame: the worker's
// own set plus one `region-key-<fp>` per region key held, so the server hands
// this agent the jobs sealed to those keys. Never the keys themselves.
func (b *WSBackend) claimCapabilities(ctx context.Context) []string {
	caps := Capabilities(ctx, checkjobsvc.PluginTypesFromContext(ctx))

	for _, fp := range b.regionKeyFingerprints {
		caps = append(caps, sealing.RegionKeyCapability(fp))
	}

	// A writable keys file: the server may ask this agent to rotate its
	// sealing key (issue #1177 part B).
	if b.CanRotateKey() {
		caps = append(caps, agents.RotateKeyCapability)
	}

	return caps
}

// request sends one frame and waits for its correlated response.
func (b *WSBackend) request(ctx context.Context, frame *agents.ClientFrame) (*agents.ServerFrame, error) {
	if err := b.ensureConn(ctx); err != nil {
		return nil, err
	}

	id, err := randomID()
	if err != nil {
		return nil, err
	}

	frame.ID = id
	respCh := make(chan agents.ServerFrame, 1)

	b.mu.Lock()
	conn := b.conn
	if conn == nil {
		b.mu.Unlock()

		return nil, ErrConnLost
	}
	b.pending[id] = respCh
	b.mu.Unlock()

	defer func() {
		b.mu.Lock()
		delete(b.pending, id)
		b.mu.Unlock()
	}()

	writeCtx, cancel := context.WithTimeout(ctx, b.requestTimeout)
	defer cancel()

	sentAt := time.Now()

	if err := wsjson.Write(writeCtx, conn, frame); err != nil {
		b.retire(ctx, conn, "write error", err)

		return nil, fmt.Errorf("agent ws write: %w", err)
	}

	b.noteOutbound()

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(b.requestTimeout):
		go b.probeSilentLink(context.WithoutCancel(ctx), conn, sentAt)

		return nil, ErrRequestTimeout
	case resp := <-respCh:
		if resp.Type == agents.MsgTypeError {
			if resp.Code == codeConnLost {
				return nil, ErrConnLost
			}

			if frame.Type == agents.MsgTypeResult && resp.Code == codeJobGone {
				return nil, fmt.Errorf("%w: %w: %s (%s)", ErrServerError, ErrJobGone, resp.Title, resp.Code)
			}

			if frame.Type == agents.MsgTypeResult && resp.Code == codeLeaseReclaimed {
				return nil, fmt.Errorf("%w: %w: %s (%s)", ErrServerError, ErrLeaseReclaimed, resp.Title, resp.Code)
			}

			return nil, fmt.Errorf("%w: %s (%s)", ErrServerError, resp.Title, resp.Code)
		}

		return &resp, nil
	}
}

// probeSilentLink runs after a request sent at sentAt got no answer. When
// nothing at all was heard from the server since, it pings at once and retires
// conn if the ping fails too. With an idle window the ping loop waits one and
// a half windows before it probes, so without this every request would time out
// on a half-open link (a phone that changed network) until the OS gives up on
// the TCP connection. A server that is merely slow answers the ping, and the
// connection is kept.
func (b *WSBackend) probeSilentLink(ctx context.Context, conn *websocket.Conn, sentAt time.Time) {
	if b.lastInboundAt().After(sentAt) {
		return
	}

	pingCtx, cancel := context.WithTimeout(ctx, b.requestTimeout/3)
	defer cancel()

	if err := conn.Ping(pingCtx); err != nil && !b.lastInboundAt().After(sentAt) {
		b.retire(ctx, conn, "request and ping unanswered", err)
	}
}

// ensureConn dials (enrolling if needed) when no live connection exists. The
// first call also starts the reconnect supervisor, capturing the long-lived
// worker ctx (Register is always the first caller) as a goroutine parameter so
// nothing needs to store a context on the struct.
func (b *WSBackend) ensureConn(ctx context.Context) error {
	b.mu.Lock()
	if !b.supervisorStarted {
		b.supervisorStarted = true

		go b.reconnectSupervisor(ctx)
	}

	conn := b.conn
	b.mu.Unlock()

	if conn != nil {
		return nil
	}

	return b.dialOnce(ctx, true)
}

// dialOnce establishes one connection under dialMu so only a single dial ever
// runs at a time, whichever path triggered it. When paced, it enforces the
// lastDial min-spacing (the lazy request() path); the reconnect supervisor
// passes paced=false because it owns its own backoff schedule.
func (b *WSBackend) dialOnce(ctx context.Context, paced bool) error {
	b.dialMu.Lock()
	defer b.dialMu.Unlock()

	b.mu.Lock()
	if b.conn != nil {
		b.mu.Unlock()

		return nil
	}

	lastDial := b.lastDial
	enrolled := b.identity.AgentUID != ""
	b.mu.Unlock()

	if paced {
		if since := time.Since(lastDial); since < reconnectBackoff {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(reconnectBackoff - since):
			}

			b.mu.Lock()
			connected := b.conn != nil
			b.mu.Unlock()

			if connected {
				return nil
			}
		}
	}

	b.mu.Lock()
	b.lastDial = time.Now()
	b.mu.Unlock()

	if enrolled {
		return b.dialReconnectOrEnroll(ctx)
	}

	return b.dialEnroll(ctx)
}

// dialReconnectOrEnroll reconnects with the persisted identity. When the server
// answers 401 (the agent was deleted, typically while its volume kept the old
// identity) and an enrollment token is configured, it enrolls again with it:
// that is what an operator who registered a new agent on the same volume
// expects. A 403 (revoked) never re-enrolls, so a multi-use token cannot undo a
// revocation. A refused enrollment leaves the persisted identity untouched.
func (b *WSBackend) dialReconnectOrEnroll(ctx context.Context) error {
	err := b.dialReconnect(ctx)
	if err == nil || !errors.Is(err, ErrAuthRefused) || b.enrollmentToken == "" {
		return err
	}

	b.mu.Lock()
	oldUID := b.identity.AgentUID
	b.mu.Unlock()

	b.logger.WarnContext(ctx,
		"Server refused the persisted agent identity, enrolling again with SP_AGENT_ENROLLMENT_TOKEN",
		"agent_uid", oldUID, "error", err)

	if enrollErr := b.dialEnroll(ctx); enrollErr != nil {
		return fmt.Errorf("%w; enrolling again failed: %w", err, enrollErr)
	}

	return nil
}

// reconnectSupervisor is the single owner of proactive reconnection. It idles
// until a drop wakes it, then reconnects with backoff, and stops on ctx
// cancellation. A buffered reconnectSignal coalesces drops so one that races an
// in-progress reconnect is re-checked rather than lost.
func (b *WSBackend) reconnectSupervisor(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-b.reconnectSignal:
		}

		b.reconnectUntilConnected(ctx)
	}
}

// reconnectUntilConnected dials with exponential backoff (first attempt
// immediate) until the link is restored or ctx is canceled.
func (b *WSBackend) reconnectUntilConnected(ctx context.Context) {
	var delay time.Duration

	for {
		b.mu.Lock()
		connected := b.conn != nil
		b.mu.Unlock()

		if connected || ctx.Err() != nil {
			return
		}

		if delay > 0 {
			select {
			case <-ctx.Done():
				return
			case <-time.After(delay):
			}
		}

		err := b.dialOnce(ctx, false)
		if err == nil {
			return
		}

		delay = nextReconnectDelay(delay)
		b.logger.WarnContext(ctx, "agent reconnect attempt failed", append([]any{
			"error", err,
			"retry_in", delay,
			"last_received", formatActivity(b.lastInbound.Load()),
			"last_sent", formatActivity(b.lastOutbound.Load()),
		}, b.elapsedAttrs("offline_for", b.disconnectedSince())...)...)
	}
}

// nextReconnectDelay doubles the previous delay with a reconnectBackoff floor, a
// maxReconnectBackoff cap, and ±20% jitter.
func nextReconnectDelay(prev time.Duration) time.Duration {
	next := prev * 2
	if next < reconnectBackoff {
		next = reconnectBackoff
	}

	if next > maxReconnectBackoff {
		next = maxReconnectBackoff
	}

	return jitterDuration(next)
}

// jitterDuration applies ±20% jitter using the crypto/rand source already
// imported for correlation ids.
func jitterDuration(base time.Duration) time.Duration {
	span := int64(base) / 5
	if span <= 0 {
		return base
	}

	var buf [8]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return base
	}

	delta := int64(binary.BigEndian.Uint64(buf[:])%uint64(2*span)) - span

	return base + time.Duration(delta)
}

// readEnrollHello reads the hello of an enrollment connection (no identity
// yet). A server that does not announce hybrid keys cannot seal to one: a
// new agent enrolls there with a classic key (issue #1177 part C).
func (b *WSBackend) readEnrollHello(ctx context.Context, conn *websocket.Conn) error {
	var hello agents.ServerFrame
	if err := wsjson.Read(ctx, conn, &hello); err != nil {
		_ = conn.Close(websocket.StatusProtocolError, "no hello")

		return fmt.Errorf("read hello: %w", err)
	}

	if slices.Contains(hello.SealingKinds, agents.SealingKindHybrid) {
		return nil
	}

	if err := b.useClassicKeyForLegacyServer(ctx); err != nil {
		_ = conn.Close(websocket.StatusInternalError, "key generation failed")

		return err
	}

	return nil
}

// dialEnroll performs the first connection: enrollment bearer, keypair public
// halves in the enroll frame, identity persisted on success.
func (b *WSBackend) dialEnroll(ctx context.Context) error {
	if b.enrollmentToken == "" {
		return ErrEnrollNoToken
	}

	headers := http.Header{}
	headers.Set("Authorization", "Bearer "+b.enrollmentToken)

	conn, err := b.dial(ctx, headers)
	if err != nil {
		return err
	}

	if err := b.readEnrollHello(ctx, conn); err != nil {
		return err
	}

	// The newest sealing key: a re-enrollment registers the key a pending
	// rotation was for.
	b.mu.Lock()
	sealingKey, keyErr := b.identity.NewestSealingRecipient()
	b.mu.Unlock()

	if keyErr != nil {
		sealingKey = b.identity.X25519Recipient
	}

	enroll := agents.ClientFrame{
		Type:             agents.MsgTypeEnroll,
		Name:             b.name,
		Ed25519PublicKey: b.identity.Ed25519PublicKey,
		X25519PublicKey:  sealingKey,
		BootID:           b.bootID,
		Version:          version.Get().Version,
		AutoUpgrade:      b.autoUpgrade(),
	}
	b.addRuntimeInfo(&enroll)

	if err := wsjson.Write(ctx, conn, enroll); err != nil {
		_ = conn.Close(websocket.StatusProtocolError, "enroll write failed")

		return fmt.Errorf("write enroll: %w", err)
	}

	b.noteOutbound()

	var enrolled agents.ServerFrame
	if err := wsjson.Read(ctx, conn, &enrolled); err != nil || enrolled.Type != agents.MsgTypeEnrolled {
		_ = conn.Close(CloseProtocolError, "no enrolled ack")

		return fmt.Errorf("enrollment rejected: %w", err)
	}

	// Second hello carries the identity echo; consume it before the pump owns
	// the read side.
	var identityHello agents.ServerFrame
	if err := wsjson.Read(ctx, conn, &identityHello); err != nil {
		_ = conn.Close(websocket.StatusProtocolError, "no identity hello")

		return fmt.Errorf("read identity hello: %w", err)
	}

	b.mu.Lock()
	b.identity.AgentUID = enrolled.AgentUID
	b.identity.Region = enrolled.Region
	identityCopy := *b.identity
	b.mu.Unlock()

	// Saved first: the token is spent, whatever happens to this connection.
	if b.onIdentityChange != nil {
		b.onIdentityChange(&identityCopy)
	}

	if err := b.activateConn(ctx, conn, enrolled.WorkerUID, &identityHello); err != nil {
		return err
	}

	b.logger.InfoContext(ctx, "agent enrolled",
		"agent_uid", enrolled.AgentUID,
		"region", enrolled.Region,
		"fingerprint", enrolled.Fingerprint)

	return nil
}

// Connected reports whether the agent currently holds a live connection to the
// server. Agent mode's health listener answers with it.
func (b *WSBackend) Connected() bool {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.conn != nil
}

// warnIfBelowMinimum logs one ERROR when the server announced a minimum agent
// version and this agent is below it. Called once per connection, from
// activateConn. It never stops the agent.
func (b *WSBackend) warnIfBelowMinimum(ctx context.Context, minVersion string) {
	own := version.Get().Version
	if minVersion == "" || own == "" || own == "dev" || !agents.VersionOlder(own, minVersion) {
		return
	}

	b.logger.ErrorContext(ctx, "this agent is below the minimum version of the server: upgrade it",
		"agent_version", own, "min_agent_version", minVersion)
}

// activateConn publishes a freshly dialed connection and starts its read pump
// and keepalive ping loop. Both loops run on WithoutCancel so a per-request ctx
// cancellation cannot tear down the shared connection; they end when the conn
// is retired (read error, ping failure, or an explicit drop).
func (b *WSBackend) activateConn(
	ctx context.Context, conn *websocket.Conn, workerUID string, hello *agents.ServerFrame,
) error {
	// Before the connection is published, so that nothing precedes it.
	described, err := b.describe(ctx, conn, hello)
	if err != nil {
		return err
	}

	pumpCtx := context.WithoutCancel(ctx)

	b.mu.Lock()
	b.workerUID = workerUID
	b.noWorkerTasks = hello.NoWorkerTasks
	b.signalsTasks = hello.SignalsTasks
	b.reportsOnce = hello.ReportsOnce
	b.idleWindow = storedIdleWindow(hello)
	b.conn = conn
	b.connectedAt = time.Now()
	b.describes = described != nil

	if described != nil {
		b.capsReportedAt, b.capsReported = b.connectedAt, described
	}

	b.upSince, b.downSince = b.now(), moment{}
	b.sealingFingerprints = hello.SealingFingerprints
	b.serverSealsHybrid = slices.Contains(hello.SealingKinds, agents.SealingKindHybrid)
	b.mu.Unlock()

	b.noteInbound()
	b.warnIfBelowMinimum(ctx, hello.MinAgentVersion)

	go b.readPump(pumpCtx, conn)
	go b.pingLoop(pumpCtx, conn)

	// Set the configured idle window when the server stores another one. Off
	// this goroutine: it talks to the server over the connection just
	// published.
	go b.syncIdleWindow(pumpCtx, hello)

	// Complete a pending sealing key rotation, or drop the identities the
	// server no longer names (issue #1177 part B). Off this goroutine: it
	// talks to the server over the connection just published.
	if hello.SealingFingerprints != nil {
		go b.syncSealingKey(pumpCtx)
	}

	if b.onConnected != nil {
		b.onConnected()
	}

	return nil
}

// addRuntimeInfo puts the runtime report on an enroll or claim frame.
func (b *WSBackend) addRuntimeInfo(frame *agents.ClientFrame) {
	frame.Runtime = b.runtimeInfo.Runtime
	frame.SelfUpdated = b.runtimeInfo.SelfUpdated
	frame.System = b.runtimeInfo.System

	if b.runtimeInfo.SelfUpdated {
		frame.ImageVersion = b.runtimeInfo.ImageVersion
	}
}

// dialReconnect performs a signed-header reconnect.
func (b *WSBackend) dialReconnect(ctx context.Context) error {
	b.mu.Lock()
	identity := *b.identity
	b.mu.Unlock()

	timestamp := time.Now().UTC().Format(time.RFC3339)

	nonce, err := randomID()
	if err != nil {
		return err
	}

	signature, err := identity.SignV2(http.MethodGet, wsPath, timestamp, nonce, nil)
	if err != nil {
		return fmt.Errorf("sign reconnect: %w", err)
	}

	headers := http.Header{}
	headers.Set("X-Sp-Agent-Uid", identity.AgentUID)
	headers.Set("X-Sp-Timestamp", timestamp)
	headers.Set("X-Sp-Nonce", nonce)
	headers.Set("X-Sp-Signature", signature)
	headers.Set(agents.HeaderSignatureVersion, agents.SignatureVersionV2)
	headers.Set(agents.HeaderBootID, b.bootID)

	conn, err := b.dial(ctx, headers)
	if err != nil {
		return err
	}

	var hello agents.ServerFrame
	if err := wsjson.Read(ctx, conn, &hello); err != nil || hello.Type != agents.MsgTypeHello {
		_ = conn.Close(websocket.StatusProtocolError, "no hello")

		return fmt.Errorf("read hello: %w", err)
	}

	// Read before activateConn, which ends the outage.
	outage := b.elapsedAttrs("offline_for", b.disconnectedSince())

	if err := b.activateConn(ctx, conn, hello.WorkerUID, &hello); err != nil {
		return err
	}

	b.logger.InfoContext(ctx, "agent reconnected", append([]any{
		"agent_uid", identity.AgentUID, "region", hello.Region,
	}, outage...)...)

	return nil
}

// dial opens the raw WebSocket.
func (b *WSBackend) dial(ctx context.Context, headers http.Header) (*websocket.Conn, error) {
	dialCtx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()

	conn, resp, err := websocket.Dial(dialCtx, b.serverURL+wsPath, &websocket.DialOptions{
		HTTPHeader: headers,
		// The server's pings and pongs are proof it is there: the idle-aware
		// ping loop (pingLoop) only pings a server it has not heard from.
		OnPingReceived: func(context.Context, []byte) bool {
			b.noteInbound()

			return true // keep the automatic pong
		},
		OnPongReceived: func(context.Context, []byte) { b.noteInbound() },
	})
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}

	if err != nil {
		status := 0
		if resp != nil {
			status = resp.StatusCode
		}

		// No answer at all (no network, no DNS, the server is down) or a 5xx
		// (a server-side blip: its database is unreachable, say) is not a
		// refused identity: report it as a lost connection, which the worker
		// logs once at WARN and recovers from. The reconnect supervisor logs
		// every attempt with its error.
		if resp == nil || status >= http.StatusInternalServerError {
			return nil, fmt.Errorf("dial %s (status %d): %w: %w", wsPath, status, ErrConnLost, err)
		}

		if status == http.StatusUnauthorized {
			return nil, fmt.Errorf("dial %s (status %d): %w: %w", wsPath, status, ErrAuthRefused, err)
		}

		return nil, fmt.Errorf("dial %s (status %d): %w", wsPath, status, err)
	}

	conn.SetReadLimit(maxFrameBytes)

	return conn, nil
}

// maxFrameBytes mirrors the server-side inbound cap for symmetric limits.
const maxFrameBytes = 256 * 1024

// CloseProtocolError mirrors the server's protocol-error close code.
const CloseProtocolError websocket.StatusCode = 4400

// readPump dispatches inbound frames: correlated responses to their waiters,
// jobs-available to every hint subscriber, tasks-available to the task loop. Ends (and retires the connection) on
// the first read error.
func (b *WSBackend) readPump(ctx context.Context, conn *websocket.Conn) {
	for {
		var frame agents.ServerFrame
		if err := wsjson.Read(ctx, conn, &frame); err != nil {
			b.retire(ctx, conn, "read error", err)

			return
		}

		b.noteInbound()

		switch {
		case frame.Type == agents.MsgTypeJobsAvailable:
			b.mu.Lock()
			for _, hintCh := range b.hints {
				select {
				case hintCh <- "{}":
				default: // slow consumer: drop, the periodic poll catches up
				}
			}
			b.mu.Unlock()
		case frame.Type == agents.MsgTypeTasksAvailable:
			// Worker tasks became claimable: wake the task loop, never the
			// check fetcher.
			b.taskSignals.Push(frame.Kinds)
		case b.dispatchUnsolicited(ctx, &frame):
		case frame.ID != "":
			b.mu.Lock()
			waiter, ok := b.pending[frame.ID]
			b.mu.Unlock()

			if ok {
				select {
				case waiter <- frame:
				default:
				}
			}
		default:
			// Unsolicited frame without correlation (e.g. hello echo) — ignore.
		}
	}
}

// dispatchUnsolicited runs the server's unsolicited, uncorrelated requests
// (upload, upgrade, trace, sealing key rotation) and reports whether frame
// was one.
func (b *WSBackend) dispatchUnsolicited(ctx context.Context, frame *agents.ServerFrame) bool {
	switch frame.Type {
	case agents.MsgTypeUploadRequest:
		// Unsolicited and uncorrelated: the server is asking for a capture
		// this agent advertised. Off the pump's goroutine so a slow upload
		// cannot stall claim/result frame dispatch, and with the pump's
		// (uncancellable) context so it outlives the request that produced
		// the capture.
		go b.handleUploadRequest(ctx, frame)
	case agents.MsgTypeUpgrade:
		// The server wants this agent on its version: drain and exit
		// (agentmode.Run watches UpgradeRequested).
		b.handleUpgradeRequest(ctx, frame)
	case agents.MsgTypeTraceRequest:
		// The server wants a path trace run FROM HERE — this agent's route
		// to the target is the one that failed. Same posture as the upload
		// request: off the pump's goroutine, best-effort, never retried.
		go b.handleTraceRequest(ctx, frame)
	case agents.MsgTypeRotateKeyRequest:
		// An admin asked this agent to rotate its sealing key.
		go b.handleRotateKeyRequest(ctx)
	default:
		return false
	}

	return true
}

// pingLoop keepalives one connection. A failed ping means a half-open link:
// retire the conn and let the supervisor reconnect. Bounds detection latency
// to seconds instead of the OS TCP timeout. Ends when the conn is no longer
// the active one.
//
// Legacy cadence: a ping every pingInterval with a pingInterval/2 timeout.
// With an idle window: a ping only after one and a half windows without
// hearing from the server (the server probes a silent agent after one window,
// and the agent's own claims are answered inside it, so a healthy link never
// gets there), with a timeout of half a window capped at requestTimeout. The
// window can change during the connection (set-parameter): the loop then
// re-reads it at once. A request left unanswered probes the link sooner
// (probeSilentLink).
func (b *WSBackend) pingLoop(ctx context.Context, conn *websocket.Conn) {
	interval, timeout, idleAware := b.pingCadence()

	timer := time.NewTimer(interval)
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-b.idleChanged:
			interval, timeout, idleAware = b.pingCadence()

			timer.Stop()
			timer.Reset(interval)

			continue
		case <-timer.C:
		}

		// Checked before the quiet test: lastInbound is shared with the
		// connection that replaced this one, whose traffic would otherwise
		// keep this loop waiting forever.
		b.mu.Lock()
		current := b.conn == conn
		b.mu.Unlock()

		if !current {
			return
		}

		if idleAware {
			if quiet := time.Since(b.lastInboundAt()); quiet < interval {
				timer.Reset(interval - quiet)

				continue
			}
		}

		timer.Reset(interval)

		pingCtx, cancel := context.WithTimeout(ctx, timeout)
		err := conn.Ping(pingCtx)

		cancel()

		if err != nil {
			b.retire(ctx, conn, "ping failed", err)

			return
		}

		b.noteOutbound()
	}
}

// pingCadence is the ping loop's interval and timeout for the current idle
// window, and whether it pings only a silent server.
func (b *WSBackend) pingCadence() (time.Duration, time.Duration, bool) {
	window := b.IdleWindow()
	if window <= 0 {
		return b.pingInterval, b.pingInterval / 2, false
	}

	return window + window/2, min(window/2, requestTimeout), true
}

// noteInbound records that the server was just heard from.
func (b *WSBackend) noteInbound() {
	b.lastInbound.Store(time.Now().UnixNano())
}

// noteOutbound records that a frame was just sent to the server.
func (b *WSBackend) noteOutbound() {
	b.lastOutbound.Store(time.Now().UnixNano())
}

// formatActivity renders a lastInbound/lastOutbound value for the logs: a UTC
// timestamp with the time elapsed since, or "never".
func formatActivity(unixNanos int64) string {
	if unixNanos == 0 {
		return "never"
	}

	at := time.Unix(0, unixNanos)

	return at.UTC().Format("2006-01-02T15:04:05.000Z") +
		" (" + time.Since(at).Round(time.Millisecond).String() + " ago)"
}

// lastInboundAt is when the server was last heard from.
func (b *WSBackend) lastInboundAt() time.Time {
	return time.Unix(0, b.lastInbound.Load())
}

// IdleWindow is the idle window the server applies to the current
// connection, 0 when none (legacy cadence).
func (b *WSBackend) IdleWindow() time.Duration {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.idleWindow
}

// FallbackPollInterval is how long the check fetcher may sleep without a
// next-eligible hint: just inside the idle window, so that the claim is what
// keeps an idle link observed and the server never needs to ping it. 0 (no
// window) leaves the fetcher's default. Never under that default, a minute:
// a shorter window is kept alive by the cheaper pings.
func (b *WSBackend) FallbackPollInterval() time.Duration {
	window := b.IdleWindow()
	if window <= 0 {
		return 0
	}

	return max(window-window/10, defaultFallbackPoll)
}

// defaultFallbackPoll mirrors the check fetcher's own fallback poll.
const defaultFallbackPoll = time.Minute

// retire tears down conn: it is idempotent per connection (it acts only while
// conn is still the active one). It logs the loss at Warn with the uptime, wakes
// every in-flight waiter with a CONN_LOST error so requests fail fast instead of
// waiting out requestTimeout, and signals the reconnect supervisor.
func (b *WSBackend) retire(ctx context.Context, conn *websocket.Conn, reason string, cause error) {
	// Close asynchronously: on a half-open link (exactly the case the liveness
	// ping exists to catch) the peer never answers the close handshake, and the
	// library blocks for several seconds waiting for it. Backgrounding the
	// close keeps marking the conn dead, waking waiters, and kicking the
	// reconnect supervisor immediate regardless of whether the peer replies.
	go func() { _ = conn.Close(websocket.StatusNormalClosure, "") }()

	b.mu.Lock()
	if b.conn != conn {
		b.mu.Unlock()

		return
	}

	b.conn = nil
	upSince := b.upSince
	b.downSince = b.now()

	waiters := make([]chan agents.ServerFrame, 0, len(b.pending))
	for _, waiter := range b.pending {
		waiters = append(waiters, waiter)
	}

	b.pending = map[string]chan agents.ServerFrame{}
	signal := b.reconnectSignal
	b.mu.Unlock()

	b.logger.WarnContext(ctx, "agent connection lost", append([]any{
		"reason", reason,
		"error", cause,
		"last_received", formatActivity(b.lastInbound.Load()),
		"last_sent", formatActivity(b.lastOutbound.Load()),
	}, b.elapsedAttrs("uptime", upSince)...)...)

	for _, waiter := range waiters {
		select {
		case waiter <- agents.ServerFrame{Type: agents.MsgTypeError, Code: codeConnLost}:
		default:
		}
	}

	if signal != nil {
		select {
		case signal <- struct{}{}:
		default:
		}
	}
}

// randomID returns a 16-hex-char correlation id / nonce.
func randomID() (string, error) {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("random id: %w", err)
	}

	return hex.EncodeToString(buf), nil
}
