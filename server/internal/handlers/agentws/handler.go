// Package agentws implements the WebSocket transport for deported check agents
// (spec 2026-07-16-02, generalized to platform-operated agents by
// 2026-07-27-01). It is the ONLY transport an agent has: outbound-only from the
// agent's network, authenticated BEFORE the upgrade (spe_ enrollment bearer on
// first connect; Ed25519 signed headers on every reconnect), and
// surface-limited to exactly claim/result — no config reads, no other entities,
// no org data.
//
// Two agent kinds share every byte of this protocol:
//
//   - org agents (tenant-private): claims are hard-scoped to the agent's org
//     AND exact private region; sealed credential blobs ship VERBATIM and are
//     never decrypted server-side.
//   - system agents (platform-operated, e.g. fly.io machines): claims are
//     scoped to a shared cloud region across every org — the same scope the
//     in-cluster worker claims with. Cloud checks have no sealed envelope, so
//     the server opens the job's server-side envelope and re-seals it to the
//     claiming agent's X25519 key AT CLAIM TIME, producing the very same
//     `configSealed` wire field the agent already knows how to open.
package agentws

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/google/uuid"

	agentcrypto "github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/audit"
	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	jsconfig "github.com/fclairamb/solidping/server/internal/checkers/checkjs/config"
	"github.com/fclairamb/solidping/server/internal/checkworker/checkjobsvc"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/entitlements"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/handlers/workers"
	"github.com/fclairamb/solidping/server/internal/integrations/tunnel"
	"github.com/fclairamb/solidping/server/internal/notifier"
	"github.com/fclairamb/solidping/server/internal/plugintypes"
	"github.com/fclairamb/solidping/server/internal/prommetrics"
	"github.com/fclairamb/solidping/server/internal/regions"
	"github.com/fclairamb/solidping/server/internal/sealing"
	"github.com/fclairamb/solidping/server/internal/version"
	"github.com/fclairamb/solidping/server/internal/workertasks"
)

// Close codes (mirroring the realtimews conventions).
const (
	// CloseAuthFailed signals invalid auth discovered after the upgrade.
	CloseAuthFailed websocket.StatusCode = 4401
	// CloseForbidden signals a revoked agent — terminal until re-enrolled.
	CloseForbidden websocket.StatusCode = 4403
	// CloseProtocolError signals a malformed or unexpected frame.
	CloseProtocolError websocket.StatusCode = 4400
)

const (
	// maxFrameBytes caps one inbound frame (everything an agent sends is
	// untrusted customer input).
	maxFrameBytes = 256 * 1024
	// maxPayloadBytes caps the serialized metrics/output of one result.
	maxPayloadBytes = 64 * 1024
	// maxClaimJobs caps how many jobs one claim frame may take.
	maxClaimJobs = 32
	// enrollTimeout bounds how long the server waits for the enroll frame.
	enrollTimeout = 30 * time.Second
	// defaultPingInterval drives keepalive probes and last_seen_at updates
	// (Handler.pingInterval; SetPingInterval overrides it for tests).
	defaultPingInterval = 25 * time.Second
	// claimMaxAhead is the claim-ahead window for agent claims.
	claimMaxAhead = 5 * time.Minute
	// nonceRetention is how long a consumed reconnect nonce stays remembered:
	// twice the accepted clock skew, so a replay is impossible across the whole
	// window a signature can be presented in.
	nonceRetention = 2 * agentcrypto.DefaultClockSkew
)

// defaultAgentName names an agent whose enroll frame carried no name.
const defaultAgentName = "agent"

// signed reconnect headers.
const (
	headerAgentUID  = "X-Sp-Agent-Uid"
	headerTimestamp = "X-Sp-Timestamp"
	headerNonce     = "X-Sp-Nonce"
	headerSignature = "X-Sp-Signature"
)

// ResealFunc re-seals a region's mixed-mode checks after agent membership
// changes (enroll). Optional; nil disables.
type ResealFunc func(ctx context.Context, orgUID, region string)

// Handler serves GET /api/v1/agent/ws.
type Handler struct {
	base.HandlerBase
	dbService    db.Service
	checkJobSvc  checkjobsvc.Service
	workersSvc   *workers.Service
	entitlements *entitlements.Service
	events       notifier.EventNotifier
	// creds opens a cloud job's server-side credential envelope so it can be
	// re-sealed to a claiming system agent (seal-at-claim). On the org-agent
	// path it only opens the MQTT integration an mqtt check names.
	creds credentials.Service
	// cfg carries the integration policy applied to the MQTT integration an
	// mqtt check names (issue #1410). nil allows every type.
	cfg     *config.Config
	regions *regions.Service
	// nonces is the reconnect-replay guard. It is the SHARED (database-backed)
	// one in production — see agentcrypto.NonceGuard for why a per-process
	// cache is not sound once the API tier or the agent fleet scales out.
	nonces agentcrypto.NonceGuard
	reseal ResealFunc
	// conns tracks live agent connections by worker uid so the incident
	// pipeline can push an unsolicited upload request down the socket a result
	// arrived on (spec 2026-08-21-05). In-process and best-effort — see
	// uploads.go.
	conns  *connRegistry
	logger *slog.Logger
	// outdated is the email side of the outdated-agent notice (outdated.go).
	outdated OutdatedNotifier
	// rotationRewrap re-wraps the blobs a sealing key rotation left on the
	// old key (rotate.go). Optional; nil skips it.
	rotationRewrap RotationRewrapper
	// regionSwitch evaluates the switch of a per-agent region to hybrid
	// sealing keys after an enrollment or a rotation (issue #1177 part C).
	// Nil (tests) skips it.
	regionSwitch RegionSwitcher
	// rotationTTL is how long a rotation challenge stays valid, and
	// keyStrength ranks sealing keys (fields so tests can tune them).
	rotationTTL time.Duration
	keyStrength func(recipient string) (int, error)
	// traceRounds / traceMaxHops / traceBudget are the path-trace settings the
	// server hands to an agent on a trace-request frame (spec 2026-08-21-10).
	// They live here rather than on the agent so an operator tunes them in one
	// config instead of on every deployed agent.
	traceRounds  int
	traceMaxHops int
	traceBudget  time.Duration
	// monitors re-ensures a private location's liveness monitor after an
	// enrollment (spec 2026-09-25-05). Optional; nil skips it.
	monitors LivenessMonitorEnsurer
	// workerTasks signals claimable worker tasks to the agents (task_signal.go).
	// Nil keeps them polling.
	workerTasks *workertasks.Service
	// pingInterval is the keepalive probe cadence (defaultPingInterval). A
	// field rather than a constant only so tests can run probe cycles in
	// milliseconds; see SetPingInterval.
	pingInterval time.Duration
	// maxIdleMin and maxIdleMax bound the idle window the pinger applies
	// (agentcrypto.ParamMaxIdleSeconds; MinMaxIdle and MaxMaxIdle). Fields
	// only so tests can run idle cycles in milliseconds; see SetMaxIdleBounds.
	maxIdleMin time.Duration
	maxIdleMax time.Duration
	// legacyWarn throttles the v1 reconnect deprecation WARN to one line per
	// agent per interval (nil: every reconnect logs).
	legacyWarn *agentcrypto.DeprecationThrottle
	// rejectWarn throttles the "result rejected" WARN to one line per agent
	// and reason per interval (never keyed on agent-supplied values). A rejected result is otherwise invisible
	// server-side: the check simply stops reporting and later goes stale.
	rejectWarn *agentcrypto.DeprecationThrottle
	// autoUpgrade, upgradeCheckInterval and upgradeTimeout drive the rolling
	// agent upgrade (upgrade.go, spec 2026-11-22-04).
	autoUpgrade          bool
	upgradeCheckInterval time.Duration
	upgradeTimeout       time.Duration

	// Shutdown machinery (spec 2026-09-28-03 §4). shutdownCtx is canceled by
	// Close and cancels every live connection's loop; connsWG counts live
	// connections (until their teardown, shutdown event included, is over);
	// eventsWG counts detached event writes. lifecycleMu orders
	// beginConnection's Add against Close so no Add can race a Wait.
	lifecycleMu sync.Mutex
	closed      bool
	shutdownCtx context.Context //nolint:containedctx // handler-lifetime cancellation, not a request context
	stopConns   context.CancelFunc
	connsWG     sync.WaitGroup
	eventsWG    sync.WaitGroup
}

// LivenessMonitorEnsurer is the one call this package makes into the checks
// service: after an org agent enrolls, its location's liveness monitor must
// exist (unless the org opted out). Idempotent.
type LivenessMonitorEnsurer interface {
	EnsurePrivateLocationMonitor(ctx context.Context, orgUID, slug string) (*models.Check, error)
}

// SetLivenessMonitors installs the post-enrollment liveness-monitor re-ensure.
func (h *Handler) SetLivenessMonitors(monitors LivenessMonitorEnsurer) {
	h.monitors = monitors
}

// connectionEventTimeout bounds the best-effort agent.connected /
// agent.disconnected write, which runs detached from the connection.
const connectionEventTimeout = 5 * time.Second

// NewHandler creates the agent WebSocket handler.
func NewHandler(
	cfg *config.Config,
	dbService db.Service,
	checkJobSvc checkjobsvc.Service,
	workersSvc *workers.Service,
	entSvc *entitlements.Service,
	events notifier.EventNotifier,
	creds credentials.Service,
	reseal ResealFunc,
) *Handler {
	shutdownCtx, stopConns := context.WithCancel(context.Background())

	return &Handler{
		shutdownCtx:  shutdownCtx,
		stopConns:    stopConns,
		HandlerBase:  base.NewHandlerBase(cfg),
		dbService:    dbService,
		checkJobSvc:  checkJobSvc,
		workersSvc:   workersSvc,
		entitlements: entSvc,
		events:       events,
		creds:        creds,
		cfg:          cfg,
		regions:      regions.NewService(dbService),
		nonces:       agentcrypto.NewStoredNonceGuard(dbService, db.ErrAgentNonceReplayed),
		reseal:       reseal,
		conns:        newConnRegistry(),
		logger:       slog.Default().With("component", "agent_ws"),
		pingInterval: defaultPingInterval,
		maxIdleMin:   agentcrypto.MinMaxIdle,
		maxIdleMax:   agentcrypto.MaxMaxIdle,
		rotationTTL:  agentcrypto.RotationChallengeTTL,
		keyStrength:  credentials.SealingKeyStrength,
		legacyWarn:   agentcrypto.NewDeprecationThrottle(agentcrypto.DefaultDeprecationLogInterval),
		rejectWarn:   agentcrypto.NewDeprecationThrottle(agentcrypto.DefaultDeprecationLogInterval),

		autoUpgrade:          cfg == nil || cfg.Agents.AutoUpgrade(),
		upgradeCheckInterval: defaultUpgradeCheckInterval,
		upgradeTimeout:       defaultUpgradeTimeout,
	}
}

// SetPingInterval overrides the keepalive probe cadence (default 25 s) for
// connections accepted afterwards. It mirrors the agent's WithPingInterval and
// exists for tests; production keeps the default, which the 5-minute liveness
// window (spec 2026-09-25-05) is sized against.
func (h *Handler) SetPingInterval(d time.Duration) {
	if d > 0 {
		h.pingInterval = d
	}
}

// SetMaxIdleBounds overrides the bounds of the idle window the pinger applies
// (agentcrypto.MinMaxIdle and MaxMaxIdle by default). The stored value keeps
// the protocol bounds. It exists for tests, which run idle cycles in
// milliseconds.
func (h *Handler) SetMaxIdleBounds(lo, hi time.Duration) {
	if lo > 0 && hi >= lo {
		h.maxIdleMin, h.maxIdleMax = lo, hi
	}
}

// pingerWindow is the idle window the pinger applies for a stored value
// (nil: none, the legacy cadence).
func (h *Handler) pingerWindow(maxIdleSeconds *int) time.Duration {
	return agentcrypto.ClampMaxIdle(agentcrypto.MaxIdleOf(maxIdleSeconds), h.maxIdleMin, h.maxIdleMax)
}

// SetNonceGuard swaps the reconnect-replay guard. It exists for tests and for
// embeddings with no `agent_nonces` table, which can install
// agentcrypto.NewNonceCache() — sound only with a single API replica. Production
// must keep the shared store NewHandler installs.
func (h *Handler) SetNonceGuard(guard agentcrypto.NonceGuard) {
	h.nonces = guard
}

// Serve authenticates (before the upgrade), upgrades, and runs the agent
// connection until it closes.
func (h *Handler) Serve(writer http.ResponseWriter, req *http.Request) error {
	ctx := req.Context()

	authHeader := req.Header.Get("Authorization")

	switch {
	case strings.HasPrefix(authHeader, "Bearer "+agentcrypto.EnrollmentTokenPrefix):
		return h.serveEnrollment(ctx, writer, req)
	case req.Header.Get(headerAgentUID) != "":
		return h.serveReconnect(ctx, writer, req)
	default:
		return h.WriteError(writer, http.StatusUnauthorized, base.ErrorCodeNoToken,
			"Provide an enrollment token (Authorization: Bearer spe_…) or signed agent headers")
	}
}

// serveEnrollment handles a first connection carrying a one-shot enrollment
// token. The token is validated (non-consuming) BEFORE the upgrade so a bad
// token gets a real HTTP 401; the atomic consume happens on the enroll frame.
func (h *Handler) serveEnrollment(
	ctx context.Context, writer http.ResponseWriter, req *http.Request,
) error {
	token := strings.TrimPrefix(req.Header.Get("Authorization"), "Bearer ")
	tokenHash := agentcrypto.HashEnrollmentToken(token)

	if _, err := h.dbService.GetAgentEnrollmentTokenByHash(ctx, tokenHash); err != nil {
		if !errors.Is(err, db.ErrEnrollmentTokenInvalid) {
			return h.writeAuthUnavailable(ctx, writer, "agent enrollment token lookup failed", err)
		}

		return h.WriteError(writer, http.StatusUnauthorized, base.ErrorCodeInvalidToken,
			"Enrollment token is invalid, expired, or already used")
	}

	live := newLiveness()

	conn, err := websocket.Accept(writer, req, live.acceptOptions())
	if err != nil {
		return nil //nolint:nilerr // the client never got a socket; nothing to answer
	}
	conn.SetReadLimit(maxFrameBytes)

	// Identity is unknown until the enroll frame lands.
	if writeErr := wsjson.Write(ctx, conn, agentcrypto.ServerFrame{
		Type:          agentcrypto.MsgTypeHello,
		Protocol:      agentcrypto.ProtocolVersion,
		ServerTime:    time.Now().UTC().Format(time.RFC3339),
		ServerVersion: version.Get().Version,

		MinAgentVersion: agentcrypto.MinAgentVersion,
		SealingKinds:    credentials.SupportedSealingKinds(),
	}); writeErr != nil {
		return nil //nolint:nilerr // client already gone; the socket is the response channel
	}

	agent, enrollReport, err := h.awaitEnroll(ctx, conn, tokenHash)
	if err != nil {
		h.logger.WarnContext(ctx, "agent enrollment failed", "error", err)
		_ = conn.Close(CloseAuthFailed, "enrollment failed")

		return nil
	}

	// New recipient in the region: re-seal what the server can (mixed-mode
	// checks) so the fresh agent can decrypt existing credentials. Only org
	// agents have sealed-at-save credentials — a system agent gets its
	// envelopes freshly sealed on every claim instead.
	if h.reseal != nil && !agent.IsSystem() {
		h.reseal(ctx, agent.OrgUID(), agent.Region)
	}

	h.ensureLivenessMonitor(ctx, agent)

	// versionChecked: true only when the enroll frame actually carried a
	// version to compare — an agent that omitted it (or predates the field)
	// leaves the drift check for the first claim to perform, same as a bare
	// reconnect.
	// The enroll path already recorded the boot ID (awaitEnroll).
	h.runAgentConnection(ctx, conn, live, agent, &enrollReport, "")

	return nil
}

// awaitEnroll reads the enroll frame, atomically consumes the token, creates
// the agent, and acknowledges with the agent identity.
//
// The second return is the version the enroll frame reported ("" when the
// agent omitted it), with its pin (autoUpgrade: false). Non-empty tells the caller this call already ran the
// version-drift comparison for real — as opposed to having nothing to compare
// because the agent omitted the field. The caller threads it into runAgentConnection's
// connState so a claim landing right after enrollment on the SAME connection
// warns again only if enrollment itself had nothing to check.
func (h *Handler) awaitEnroll(
	ctx context.Context, conn *websocket.Conn, tokenHash string,
) (*models.Agent, versionReport, error) {
	readCtx, cancel := context.WithTimeout(ctx, enrollTimeout)
	defer cancel()

	var frame agentcrypto.ClientFrame
	if err := wsjson.Read(readCtx, conn, &frame); err != nil {
		return nil, versionReport{}, fmt.Errorf("read enroll frame: %w", err)
	}

	if frame.Type != agentcrypto.MsgTypeEnroll {
		//nolint:err113 // protocol diagnostic
		return nil, versionReport{}, fmt.Errorf("expected enroll frame, got %q", frame.Type)
	}

	if _, err := agentcrypto.ParsePublicKey(frame.Ed25519PublicKey); err != nil {
		return nil, versionReport{}, err
	}

	if refuseErr := h.refuseClassicEnrollment(ctx, conn, &frame); refuseErr != nil {
		return nil, versionReport{}, refuseErr
	}

	token, err := h.dbService.GetAgentEnrollmentTokenByHash(ctx, tokenHash)
	if err != nil {
		return nil, versionReport{}, fmt.Errorf("lookup enrollment token: %w", err)
	}

	if enrollErr := h.validateEnrollmentScope(ctx, conn, token, frame.ID); enrollErr != nil {
		return nil, versionReport{}, enrollErr
	}

	if keyErr := h.refuseDuplicateKey(ctx, conn, token, &frame); keyErr != nil {
		return nil, versionReport{}, keyErr
	}

	name := frame.Name
	if name == "" {
		name = defaultAgentName
	}

	fingerprint := agentcrypto.KeyFingerprint(frame.Ed25519PublicKey)

	agent, err := h.dbService.EnrollAgent(
		ctx, tokenHash, name, frame.Ed25519PublicKey, frame.X25519PublicKey, fingerprint,
	)
	if err != nil {
		return nil, versionReport{}, err
	}

	// A hybrid key enrolled in a classic per-agent region waits for the
	// region's switch (issue #1177 part C).
	if deferErr := h.deferKeyInClassicRegion(ctx, agent); deferErr != nil {
		return nil, versionReport{}, deferErr
	}

	// The enroll frame is the agent's FIRST report of its build version — see
	// ws.go's dialEnroll — so it must not sit unused until the first claim
	// lands (claims are throttled at 50s; enroll-only connections would never
	// report at all). Both the write and the drift WARN happen here, once.
	workerUID, err := h.ensureWorkerRow(ctx, agent, frame.Version)
	if err != nil {
		return nil, versionReport{}, err
	}

	h.warnIfVersionDrift(ctx, agent.UID, frame.Version)

	// A fresh enrollment holds no leases yet; this stores the boot ID so the
	// next process of this agent is recognized as a new one.
	h.releaseOnNewBoot(ctx, agent, workerUID, frame.BootID)

	if err := wsjson.Write(ctx, conn, agentcrypto.ServerFrame{
		Type:        agentcrypto.MsgTypeEnrolled,
		ID:          frame.ID,
		AgentUID:    agent.UID,
		WorkerUID:   workerUID,
		Region:      agent.Region,
		Fingerprint: agent.Fingerprint,
	}); err != nil {
		return nil, versionReport{}, fmt.Errorf("write enrolled frame: %w", err)
	}

	return agent, versionReportOf(&frame), nil
}

// ErrDuplicateAgentKey refuses an enrollment whose X25519 key is another live
// agent's, or a region key of the org (spec 2026-11-11-02).
var ErrDuplicateAgentKey = errors.New(
	"x25519PublicKey is already the key of another agent or a region key of the organization: " +
		"generate a new agent identity")

// refuseDuplicateKey refuses an X25519 key equal to another live agent's key,
// or to a region key of the org, current or retired (spec 2026-11-11-02).
// That is never legitimate: an agent that registers a key it copied would be
// picked for blobs it cannot open. Checked before the token is consumed, so
// the operator can retry with a fresh identity.
func (h *Handler) refuseDuplicateKey(
	ctx context.Context, conn *websocket.Conn, token *models.AgentEnrollmentToken, frame *agentcrypto.ClientFrame,
) error {
	duplicate, err := h.isDuplicateKey(ctx, token, frame.X25519PublicKey)
	if err != nil {
		return err
	}

	if !duplicate {
		return nil
	}

	_ = wsjson.Write(ctx, conn, agentcrypto.ServerFrame{
		Type: agentcrypto.MsgTypeError, ID: frame.ID,
		Code: string(base.ErrorCodeValidationError), Title: ErrDuplicateAgentKey.Error(),
	})

	return ErrDuplicateAgentKey
}

func (h *Handler) isDuplicateKey(
	ctx context.Context, token *models.AgentEnrollmentToken, recipient string,
) (bool, error) {
	agents, err := h.dbService.ListAllAgents(ctx)
	if err != nil {
		return false, fmt.Errorf("list agents: %w", err)
	}

	for _, agent := range agents {
		if agent.Status != models.AgentStatusActive {
			continue
		}

		if agent.SealingPublicKey == recipient || agent.NextSealingKey() == recipient ||
			(agent.PreviousSealingPublicKey != nil && *agent.PreviousSealingPublicKey == recipient) {
			return true, nil
		}
	}

	if token.IsSystem() {
		return false, nil
	}

	known, err := sealing.KnownRegionRecipients(ctx, h.dbService, token.OrgUID())
	if err != nil {
		return false, err
	}

	for _, key := range known {
		if key == recipient {
			return true, nil
		}
	}

	return false, nil
}

// validateEnrollmentScope runs the per-kind admission checks BEFORE the token is
// consumed, so a rejected enrollment leaves a one-shot org token usable for a
// retry. Each rejection writes an `error` frame naming the cause (the operator
// sees it in agent logs).
//
// A system token is checked against the cloud region catalog exactly like an
// in-cluster worker's SP_REGION (server.go's ValidateWorkerRegion call): a
// platform agent may only serve a defined, non-private region, so a stale or
// mistyped seeded token can never mint an agent bound to nothing — or to
// somebody's private location.
//
// An org token is checked against the MaxDeportedAgents quota. This is not the
// correctness point (MintEnrollmentToken checks it too) but the enrollment-time
// re-check. A nil h.entitlements (disabled in some tests) skips it.
func (h *Handler) validateEnrollmentScope(
	ctx context.Context, conn *websocket.Conn, token *models.AgentEnrollmentToken, frameID string,
) error {
	if token.IsSystem() {
		if regionErr := h.regions.ValidateWorkerRegion(ctx, token.Region); regionErr != nil {
			_ = wsjson.Write(ctx, conn, agentcrypto.ServerFrame{
				Type: agentcrypto.MsgTypeError, ID: frameID,
				Code: string(base.ErrorCodeValidationError), Title: regionErr.Error(),
			})

			return fmt.Errorf("system agent region: %w", regionErr)
		}

		return nil
	}

	if h.entitlements == nil {
		return nil
	}

	quotaErr := h.entitlements.AgentCreateAllowed(ctx, token.OrgUID())
	if quotaErr == nil {
		return nil
	}

	_ = wsjson.Write(ctx, conn, agentcrypto.ServerFrame{
		Type: agentcrypto.MsgTypeError, ID: frameID,
		Code: string(base.ErrorCodeQuotaExceeded), Title: quotaErr.Error(),
	})

	return quotaErr
}

// authRetryAfterSec is the Retry-After of a 503 answered when the database
// cannot be reached while authenticating an agent.
const authRetryAfterSec = 5

// writeAuthUnavailable answers 503 when agent authentication cannot complete
// because the database or the nonce store failed. A 401 would read as a
// revoked or broken identity on the agent, while this is a server-side blip
// the agent retries.
func (h *Handler) writeAuthUnavailable(
	ctx context.Context, writer http.ResponseWriter, msg string, err error, attrs ...any,
) error {
	h.logger.WarnContext(ctx, msg, append([]any{"error", err}, attrs...)...)
	writer.Header().Set("Retry-After", strconv.Itoa(authRetryAfterSec))

	return h.WriteError(writer, http.StatusServiceUnavailable, base.ErrorCodeInternalError,
		"Agent authentication is temporarily unavailable, retry later")
}

// serveReconnect handles a returning agent authenticating with signed headers:
// Ed25519 over method|path|timestamp|nonce, ±5 min skew, replay-guarded.
func (h *Handler) serveReconnect(
	ctx context.Context, writer http.ResponseWriter, req *http.Request,
) error {
	agentUID := req.Header.Get(headerAgentUID)
	timestamp := req.Header.Get(headerTimestamp)
	nonce := req.Header.Get(headerNonce)
	signature := req.Header.Get(headerSignature)

	if timestamp == "" || nonce == "" || signature == "" {
		return h.WriteError(writer, http.StatusUnauthorized, base.ErrorCodeNoToken,
			"Missing signed agent headers")
	}

	// A malformed UID can't name an agent: answer 401 before the lookup, which
	// Postgres would fail as invalid uuid syntax (and so as a 503 below).
	if uuid.Validate(agentUID) != nil {
		return h.WriteError(writer, http.StatusUnauthorized, base.ErrorCodeInvalidToken, "Unknown agent")
	}

	agent, err := h.dbService.GetAgent(ctx, agentUID)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			return h.writeAuthUnavailable(ctx, writer, "agent lookup failed", err)
		}

		return h.WriteError(writer, http.StatusUnauthorized, base.ErrorCodeInvalidToken, "Unknown agent")
	}

	if agent.Status != models.AgentStatusActive {
		return h.WriteError(writer, http.StatusForbidden, base.ErrorCodeForbidden, "Agent has been revoked")
	}

	if tsErr := agentcrypto.ValidateTimestamp(timestamp, time.Now(), agentcrypto.DefaultClockSkew); tsErr != nil {
		return h.WriteError(writer, http.StatusUnauthorized, base.ErrorCodeInvalidToken,
			"Request timestamp outside the accepted clock skew")
	}

	// Cluster-wide replay guard (spec 2026-07-27-01): the nonce store lives in
	// the database, not in this replica's memory, because a multi-machine fly
	// fleet reconnects through a load balancer and a per-process cache would
	// let a captured signature be replayed against a different replica. Fails
	// CLOSED — a store error rejects the reconnect (503), which the agent retries.
	if nonceErr := h.nonces.CheckAndStore(
		ctx, agent.UID, nonce, time.Now(), nonceRetention,
	); nonceErr != nil {
		if !errors.Is(nonceErr, agentcrypto.ErrReplayedNonce) {
			return h.writeAuthUnavailable(ctx, writer, "agent nonce store failed", nonceErr, "agent", agent.UID)
		}

		return h.WriteError(writer, http.StatusUnauthorized, base.ErrorCodeInvalidToken, "Nonce already used")
	}

	if sigErr := h.verifyReconnectSignature(req, agent, timestamp, nonce, signature); sigErr != nil {
		return h.WriteError(writer, http.StatusUnauthorized, base.ErrorCodeInvalidToken, "Invalid signature")
	}

	live := newLiveness()

	conn, acceptErr := websocket.Accept(writer, req, live.acceptOptions())
	if acceptErr != nil {
		return nil //nolint:nilerr // the client never got a socket; nothing to answer
	}
	conn.SetReadLimit(maxFrameBytes)

	prommetrics.RecordAgentWSReconnect()

	// false: a bare reconnect carries no frame at all, so the version-drift
	// check has never had a chance to run yet — the first claim on this
	// connection does it.
	h.runAgentConnection(ctx, conn, live, agent, &versionReport{}, req.Header.Get(agentcrypto.HeaderBootID))

	return nil
}

// verifyReconnectSignature dispatches on the challenge version the agent
// advertises, exactly like agentauth does for the plain HTTP calls: v2 binds
// the full request URI (a reconnect carries no body, so the hash covers the
// empty slice), legacy v1 is accepted until the fleet has upgraded (counted
// in a metric, with a deprecation warning at most once per agent per hour),
// and any other version is refused.
func (h *Handler) verifyReconnectSignature(
	req *http.Request, agent *models.Agent, timestamp, nonce, signature string,
) error {
	switch req.Header.Get(agentcrypto.HeaderSignatureVersion) {
	case agentcrypto.SignatureVersionV2:
		return agentcrypto.VerifySignatureV2(
			agent.Ed25519PublicKey, req.Method, req.URL.RequestURI(), timestamp, nonce, nil, signature,
		)
	case "":
		if err := agentcrypto.VerifySignature(
			agent.Ed25519PublicKey, req.Method, req.URL.Path, timestamp, nonce, signature,
		); err != nil {
			return err
		}

		prommetrics.RecordAgentLegacySignature(prommetrics.AgentLegacySignatureReconnect)

		if ok, suppressed := h.legacyWarn.Allow(agent.UID); ok {
			h.logger.WarnContext(req.Context(),
				"DEPRECATED: agent reconnect authenticated with the legacy v1 signature (path only); "+
					"the agent should upgrade to the v2 challenge",
				"agent", agent.UID, "suppressed", suppressed)
		}

		return nil
	default:
		return agentcrypto.ErrBadSignature
	}
}

// releaseOnNewBoot frees the leases a previous process of this agent left
// behind, when bootID shows the agent restarted (spec 2026-11-14-03). A
// reconnect from the same process keeps its in-flight leases. A failure only
// costs the wait for lease expiry, so the connection goes on.
func (h *Handler) releaseOnNewBoot(ctx context.Context, agent *models.Agent, workerUID, bootID string) {
	if bootID == "" {
		return
	}

	released, err := h.checkJobSvc.ReleaseLeasesOnNewBoot(ctx, workerUID, bootID)
	if err != nil {
		h.logger.WarnContext(ctx, "failed to release the leases of a previous agent process",
			"error", err, "agent", agent.UID)

		return
	}

	if released > 0 {
		h.logger.InfoContext(ctx, "released the leases of a previous agent process",
			"agent", agent.UID, "worker", workerUID, "released", released)
	}
}

// ensureWorkerRow registers (idempotently, by deterministic slug) the workers
// row that carries the agent's leases and result attribution. Routing never
// goes through the workers row on the agent path — claims are hard-scoped by
// ClaimJobsForAgent — so an org agent's region stays NULL (the workers.region
// check constraint forbids the reserved `@` prefix anyway). A system agent
// serves a real cloud region, so its row records it for fleet observability.
//
// reportedVersion is the agent's self-reported build version, when this
// caller has one to give (the enroll frame carries it; a bare reconnect has
// no frame at all). Empty means "not reported" and leaves any previously
// stored version untouched — same "do not overwrite a known answer with a
// guess" rule UpdateWorkerHeartbeat follows for the claim path.
func (h *Handler) ensureWorkerRow(ctx context.Context, agent *models.Agent, reportedVersion string) (string, error) {
	slug := agentcrypto.WorkerSlug(agent.UID)

	row := &models.Worker{
		UID:  agent.UID, // used only on first insert; RegisterOrUpdateWorker matches by slug afterwards
		Slug: slug,
		Name: "agent:" + agent.Name,
	}

	if agent.IsSystem() {
		region := agent.Region
		row.Region = &region
	}

	if reportedVersion != "" {
		row.Version = &reportedVersion
	}

	worker, err := h.dbService.RegisterOrUpdateWorker(ctx, row)
	if err != nil {
		return "", fmt.Errorf("register agent worker row: %w", err)
	}

	return worker.UID, nil
}

// versionReport is what an agent frame said about its version: the version
// itself ("" when not reported) and whether the agent is pinned to it.
type versionReport struct {
	version string
	pinned  bool
	// legacy is set when the agent predates the rolling upgrade (no
	// autoUpgrade field): it cannot act on an upgrade frame.
	legacy bool
	// runtime is the agent's runtime report (spec 2026-12-01-05); its
	// Runtime is "" when the frame carried none.
	runtime runtimeReport
}

// versionReportOf reads the version fields of an enroll or claim frame.
func versionReportOf(frame *agentcrypto.ClientFrame) versionReport {
	return versionReport{
		version: frame.Version, pinned: frame.VersionPinned(), legacy: frame.PredatesAutoUpgrade(),
		runtime: runtimeReportOf(frame),
	}
}

// connState is the per-connection state threaded through the frame handlers.
// It is touched only from the connection's own read loop, so the throttle
// bookkeeping below needs no locking.
type connState struct {
	agent     *models.Agent
	workerUID string
	// egressWrittenAt throttles the workers-row refresh driven by claim frames
	// (see recordAgentEgress). Zero means "never written on this connection".
	egressWrittenAt time.Time
	// caps and version are the agent's last report on this connection. A
	// current agent sends them on its first claim (and the set again when it
	// changes), an older one on every claim; claims that omit them use these.
	// capsDirty and versionDirty mark a report the workers row has not stored
	// yet.
	caps []string
	// described is set once the agent described itself on this connection.
	described    bool
	version      string
	capsDirty    bool
	versionDirty bool
	// pluginsRecorded is set once this connection's plugin report is stored:
	// one report per connection, whatever the agent sends after it.
	pluginsRecorded bool
	// versionChecked guards warnOnVersionDrift so it logs AT MOST ONCE per
	// connection, independent of the egress throttle above — a chatty agent
	// must not spam the log once per claim.
	versionChecked bool
	// outdatedCheckedAt throttles the outdated-agent check (outdated.go).
	outdatedCheckedAt time.Time
	// closeReason is why the server ended the connection, when it did
	// (models.AgentDisconnectReason*). Empty means the socket itself failed.
	closeReason string
	// keepalive is the loop's side of the liveness state machine
	// (keepalive.go).
	keepalive keepalive
	// upgrade is this connection's side of the rolling upgrade (upgrade.go).
	upgrade upgradeState
	// runtimeStored is the runtime report the workers row holds, written
	// once per connection and again when it changes (runtime_info.go).
	runtimeStored *runtimeReport
	// poolStored is the pool report the workers row holds, written once per
	// connection and again when it changes (pool_report.go).
	poolStored *agentcrypto.PoolReport
	// rotation is the sealing key rotation waiting for its proof (rotate.go).
	rotation *pendingRotation
	// rotationRequested is set once a rotate-key-request went down this
	// connection: the rotation that follows is the admin's.
	rotationRequested bool
	// schedules hands the pinger a new schedule when the agent changes its
	// idle window (parameters.go). Buffered 1: the latest schedule wins.
	schedules chan pingerSchedule
}

// agentEgressReportInterval bounds how often a claim frame refreshes the
// agent's workers row. Claims can arrive several times a second on a busy
// agent; the capability they carry changes approximately never, and the row's
// last_active_at only has to stay inside the region liveness window.
const agentEgressReportInterval = 50 * time.Second

// recordAgentEgress refreshes the agent's workers row from a claim frame: its
// last_active_at (which is what region aggregation reads as liveness) and its
// self-reported capability set.
//
// An agent predating the field sends nothing, the decoded slice is nil, and the
// column is left untouched — it stays NULL, i.e. "unknown", which must never be
// rendered as "this location has no IPv6". That is the whole reason the column
// is nullable, and it is what makes the agent/server rollout order irrelevant.
// An agent sending `[]` is a DIFFERENT statement — "I have none" — and is
// written as such.
// recordAgentPlugins stores the plugin types an org agent reported on this
// connection (spec 2026-10-17-05 §18), under the agent's own org: the frame
// cannot name another one. A system agent serves every org, so its plugin
// types are not stored for any. Best effort: a failure is logged and the
// claim goes on.
func (h *Handler) recordAgentPlugins(
	ctx context.Context, state *connState, frame *agentcrypto.ClientFrame,
) {
	if len(frame.Plugins) == 0 || state.pluginsRecorded || state.agent.IsSystem() {
		return
	}

	state.pluginsRecorded = true

	stored, err := plugintypes.New(h.dbService.DB()).Report(ctx, state.agent.OrgUID(), frame.Plugins)
	if err != nil {
		h.logger.WarnContext(ctx, "could not store the agent's plugin types",
			"error", err, "agent", state.agent.UID)

		return
	}

	h.logger.DebugContext(ctx, "stored the agent's plugin types", "agent", state.agent.UID, "count", stored)
}

func (h *Handler) recordAgentEgress(
	ctx context.Context, state *connState, frame *agentcrypto.ClientFrame,
) {
	// Independent of the throttle below: the WARN is about drift detection,
	// not liveness, and must fire once per connection whatever the claim
	// cadence is — a busy agent claiming several times a second must not spam
	// the log once per claim.
	h.warnOnVersionDrift(ctx, state, state.version)
	report := versionReport{
		version: state.version, pinned: frame.VersionPinned(), legacy: frame.PredatesAutoUpgrade(),
		runtime: runtimeReportOf(frame),
	}
	h.noteAgentVersion(ctx, state, &report)
	h.maybeNotifyOutdated(ctx, state, &report)

	now := time.Now()
	if !state.egressWrittenAt.IsZero() && now.Sub(state.egressWrittenAt) < agentEgressReportInterval {
		return
	}

	state.egressWrittenAt = now

	// The set is untrusted remote input and the column is CHECK-constrained, so
	// a malformed array would fail this UPDATE — and take last_active_at down
	// with it, quietly starving the region of liveness while the agent happily
	// keeps running checks. Drop the bad set instead and still write the
	// heartbeat: nil means "not reported", which leaves whatever is stored
	// exactly as it was.
	// Only what this connection has not stored yet: nil and "" leave the
	// stored values untouched.
	var capabilities []string
	if state.capsDirty {
		capabilities = state.caps
	}

	if err := models.ValidateCapabilitySet(capabilities); err != nil {
		h.logger.WarnContext(ctx, "agent reported an unstorable capability set; ignoring it",
			"error", err, "agent", state.agent.UID)

		capabilities = nil
	}

	// A system agent never runs worker tasks (the task routes refuse it), so
	// its report must not make a cloud region look able to (spec 2026-10-22-02).
	if state.agent.IsSystem() {
		capabilities = regions.StripTaskCapabilities(capabilities)
	}

	var reportedVersion string
	if state.versionDirty {
		reportedVersion = state.version
	}

	if err := h.dbService.UpdateWorkerHeartbeat(ctx, state.workerUID, capabilities, reportedVersion); err != nil {
		h.logger.WarnContext(ctx, "failed to refresh agent worker row",
			"error", err, "agent", state.agent.UID)

		return
	}

	// Stored (an unstorable set is dropped, not retried).
	state.capsDirty, state.versionDirty = false, false
}

// noteAgentReport keeps what a claim frame reported of the agent's capability
// set and version. A field the frame omits keeps the connection's last value.
// An agent's description wins over the capability set of its claims.
func noteAgentReport(state *connState, frame *agentcrypto.ClientFrame) {
	if frame.Capabilities != nil && state.agent.Description == nil {
		state.caps, state.capsDirty = frame.Capabilities, true
	}

	if frame.Version != "" {
		state.version, state.versionDirty = frame.Version, true
	}
}

// warnOnVersionDrift is the claim-path guard: it logs at most once per
// connection (state.versionChecked), independent of the egress throttle,
// then defers to warnIfVersionDrift for the actual comparison. The enroll
// path (awaitEnroll) calls warnIfVersionDrift directly instead — no connState
// exists that early — and tells runAgentConnection it already ran the check,
// so a claim immediately following enrollment on the same connection does
// not warn a second time (see the versionChecked param below).
func (h *Handler) warnOnVersionDrift(ctx context.Context, state *connState, reportedVersion string) {
	if state.versionChecked {
		return
	}

	state.versionChecked = true

	if !state.agent.FollowsServerVersion() {
		return
	}

	h.warnIfVersionDrift(ctx, state.agent.UID, reportedVersion)
}

// warnIfVersionDrift logs one WARN when the agent's self-reported build
// version differs from this server's own (spec 2026-08-19-07). Detection
// only — nothing here blocks, throttles or disconnects the agent. Callers
// are responsible for the "at most once per connection" guard (see
// warnOnVersionDrift and awaitEnroll); this function itself is a pure
// comparison-and-log with no dedup of its own.
//
// Skipped entirely, on either side, when the version looks like a dev/
// untagged build (version.Version's own zero value, "dev") — otherwise every
// local dev loop and CI run would warn on every agent connection, which
// trains operators to ignore the log line exactly when it would matter.
func (h *Handler) warnIfVersionDrift(ctx context.Context, agentUID, reportedVersion string) {
	if reportedVersion == "" {
		return
	}

	if !isDevBuild(reportedVersion) && !agentcrypto.VersionSupported(reportedVersion) {
		h.logger.WarnContext(ctx, "agent version is no longer supported, please upgrade it",
			"agent", agentUID, "agent_version", reportedVersion,
			"min_supported_version", agentcrypto.MinSupportedAgentVersion)

		return
	}

	serverVersion := version.Get().Version
	if isDevBuild(serverVersion) || isDevBuild(reportedVersion) {
		return
	}

	if reportedVersion != serverVersion {
		h.logger.WarnContext(ctx, "agent build version differs from this server",
			"agent", agentUID, "agent_version", reportedVersion, "server_version", serverVersion)
	}
}

// isDevBuild reports whether a version string looks like a local/CI build
// rather than a release tag — version.Version defaults to "dev" when ldflags
// were never set, and Get() never changes that default (it only strips a
// leading "v").
func isDevBuild(v string) bool {
	return v == "" || v == "dev"
}

// identityHello is the hello greeting an identified agent.
func (h *Handler) identityHello(agent *models.Agent, workerUID string) agentcrypto.ServerFrame {
	return agentcrypto.ServerFrame{
		Type:       agentcrypto.MsgTypeHello,
		Protocol:   agentcrypto.ProtocolVersion,
		ServerTime: time.Now().UTC().Format(time.RFC3339),
		AgentUID:   agent.UID,
		WorkerUID:  workerUID,
		Region:     agent.Region,
		// Same rule as the agenttasks routes, which answer a system agent 403.
		NoWorkerTasks: agent.IsSystem(),
		// The agent claims worker tasks only on tasks-available (task_signal.go).
		SignalsTasks:        h.signalsTasks(agent),
		ServerVersion:       version.Get().Version,
		MinAgentVersion:     agentcrypto.MinAgentVersion,
		ReportsOnce:         true,                         // connState keeps the agent's capability set and version.
		AcceptsDescription:  true,                         // describe.go
		Parameters:          connectionParameters(agent),  // parameters.go
		SealingFingerprints: sealingFingerprintsOf(agent), // rotate.go
		SealingKinds:        credentials.SupportedSealingKinds(),
	}
}

// newConnState is the state of a connection that starts. enrolledVersion is
// what the enroll frame reported, "" on a reconnect: ensureWorkerRow stored it
// already.
func newConnState(agent *models.Agent, workerUID, enrolledVersion string, live *liveness) *connState {
	return &connState{
		agent: agent, workerUID: workerUID, caps: agent.Description.CapabilitySet(),
		version: enrolledVersion, versionChecked: enrolledVersion != "",
		keepalive: keepalive{sensor: live},
		schedules: make(chan pingerSchedule, 1),
	}
}

// runAgentConnection sends hello (for reconnects) and serves frames until the
// connection ends.
//
// enrollReport is the version (and pin) the enroll frame reported. Non-empty means the
// caller (serveEnrollment, via awaitEnroll) already ran the version-drift WARN
// for this connection off the enroll frame; empty for a bare reconnect (serveReconnect), which carries no frame
// at all and so has never had the chance. Either way this function's own
// ensureWorkerRow call reports no version ("") — the enroll path already
// wrote it, and a reconnect has nothing new to report — so it can never
// clobber what the enroll frame (or a subsequent claim) already stored.
//
// bootID is the reconnecting agent's process ID (agents.HeaderBootID), empty
// on the enroll path, which already recorded it (spec 2026-11-14-03).
func (h *Handler) runAgentConnection(
	ctx context.Context, conn *websocket.Conn, live *liveness, agent *models.Agent, enrollReport *versionReport,
	bootID string,
) {
	if !h.beginConnection() {
		_ = conn.Close(websocket.StatusGoingAway, "server shutting down")

		return
	}
	defer h.connsWG.Done()

	workerUID, err := h.ensureWorkerRow(ctx, agent, "")
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to ensure agent worker row", "error", err)
		_ = conn.Close(websocket.StatusInternalError, "worker registration failed")

		return
	}

	// Before the hello frame: the agent claims as soon as it sees it, and a
	// restarted agent must find its predecessor's jobs claimable.
	h.releaseOnNewBoot(ctx, agent, workerUID, bootID)

	state := newConnState(agent, workerUID, enrollReport.version, live)

	// The worker row carries the agent's parameters too (liveness of the
	// row): a row recreated since the agent set them starts without them.
	h.syncWorkerParameters(ctx, agent, workerUID)

	// The enroll frame's version feeds the rolling upgrade (spec
	// 2026-11-22-04); a reconnect reports its version on the first claim.
	h.noteAgentVersion(ctx, state, enrollReport)
	h.maybeNotifyOutdated(ctx, state, enrollReport)

	// Publish the connection so the incident pipeline can reach this agent, and
	// retire it on the way out. The registration is identity-checked on removal
	// so a reconnect that overtakes this connection's teardown keeps its own.
	outbound := h.conns.add(workerUID)
	defer h.conns.remove(workerUID, outbound)

	// Subscribe BEFORE announcing the connection with the hello frame below.
	// An agent that has seen hello is, from the client's point of view, live —
	// so a check created the instant after must reach it. Subscribing after
	// the announcement left a window in which check.created fired against no
	// listener and the express hint was lost for good, dropping that agent to
	// poll latency (and making TestJobsAvailableHintFansOutAcrossOrgs flake
	// under load: it timed out rather than running slow, the signature of a
	// dropped notification rather than a late one). Listen's channel is
	// buffered and Notify's send is non-blocking, so subscribing this early
	// costs nothing while the loop below is not yet draining.
	hints := h.events.Listen("check.created")
	defer h.events.Unlisten("check.created", hints)

	// Same reason for the worker-task signals (task_signal.go).
	taskSignals, unsubscribeTasks := h.subscribeTaskSignals(agent)
	defer unsubscribeTasks()

	// Reconnects have not seen a hello-with-identity yet; enrollment
	// connections got theirs in the enrolled frame — a second hello echoing
	// the identity is harmless and keeps the protocol uniform.
	if err := wsjson.Write(ctx, conn, h.identityHello(agent, workerUID)); err != nil {
		return
	}

	_ = h.dbService.UpdateAgentLastSeen(ctx, agent.UID, time.Now())

	// One ID per connection, carried by both its agent.connected and its
	// agent.disconnected events, so the events page can tell which
	// connection closed when an agent reconnects before its previous
	// connection's teardown is recorded.
	connID := newConnectionID()

	h.recordConnectionEvent(ctx, agent, connID, models.EventTypeAgentConnected, "")

	loopCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	// Close (server shutdown) ends this connection like a canceled request.
	defer h.cancelOnClose(cancel)()

	go h.forwardTaskSignals(loopCtx, agent, taskSignals, outbound)

	// Buffered: see framesBufferSize — the reader must never park behind a
	// busy loop, because Read is where liveness is observed.
	frames := make(chan agentcrypto.ClientFrame, framesBufferSize)
	readErr := make(chan error, 1)

	go readFrames(loopCtx, conn, live, frames, readErr)

	probes := make(chan probeResult)
	// An agent that set an idle window is probed only after that much
	// silence; any other keeps the fixed legacy cadence. A set-parameter frame
	// changes the schedule through state.schedules.
	go runPinger(loopCtx, conn, live, h.pingerScheduleFor(agent.MaxIdleSeconds()), state.schedules, probes)

	upgradeTick, stopUpgradeTick := h.upgradeTicker()
	defer stopUpgradeTick()

	reason := h.serveConnEvents(loopCtx, conn, state, &connChannels{
		frames:   frames,
		readErr:  readErr,
		probes:   probes,
		observed: live.observed,
		outbound: outbound,
		hints:    hints,
		upgrade:  upgradeTick,
	})

	h.finishConnection(ctx, agent, connID, reason)
}

// newConnectionID returns a short random ID for one agent connection: 8 hex
// characters, enough to tell apart the connections of one agent on the
// events page (it is not a key anywhere).
func newConnectionID() string {
	return strings.ReplaceAll(uuid.NewString(), "-", "")[:connectionIDLen]
}

// connectionIDLen is the length of newConnectionID's IDs.
const connectionIDLen = 8

// finishConnection records why an agent connection ended.
func (h *Handler) finishConnection(ctx context.Context, agent *models.Agent, connID, reason string) {
	prommetrics.RecordAgentWSClosed(reason)

	if reason == models.AgentDisconnectReasonServerShutdown {
		// The process is going away: nothing would wait for a detached write,
		// and the connection path is ending anyway, so record synchronously
		// (still bounded by connectionEventTimeout).
		h.writeConnectionEvent(ctx, agent, connID, models.EventTypeAgentDisconnected, reason)

		return
	}

	h.recordConnectionEvent(ctx, agent, connID, models.EventTypeAgentDisconnected, reason)
}

// readFrames is the connection's reader: it decodes client frames and hands
// them to the event loop until the first read error (sent on readErr).
func readFrames(
	ctx context.Context, conn *websocket.Conn, live *liveness,
	frames chan<- agentcrypto.ClientFrame, readErr chan<- error,
) {
	for {
		var frame agentcrypto.ClientFrame
		if err := wsjson.Read(ctx, conn, &frame); err != nil {
			readErr <- err

			return
		}

		// Observed BEFORE the handoff: handling may lag, liveness never does.
		live.observe(observedFrame)
		live.handoffStarted()

		select {
		case frames <- frame:
			live.handoffDone()
		case <-ctx.Done():
			return
		}
	}
}

// recordConnectionEvent writes an org agent's agent.connected /
// agent.disconnected event (spec 2026-09-25-05). Best effort and detached: it
// runs on its own goroutine with its own deadline, from a context that
// survives the connection's (a disconnect at shutdown is exactly when the
// request context is already canceled), so it can never block or fail the
// connection path. System agents serve shared cloud regions and have no org
// to record into.
func (h *Handler) recordConnectionEvent(
	ctx context.Context, agent *models.Agent, connID string, eventType models.EventType, reason string,
) {
	if agent.IsSystem() || agent.OrgUID() == "" {
		return
	}

	// Tracked so WaitForEvents can join it before the process exits.
	h.eventsWG.Add(1)

	go func() {
		defer h.eventsWG.Done()

		h.writeConnectionEvent(ctx, agent, connID, eventType, reason)
	}()
}

// writeConnectionEvent is the synchronous write behind recordConnectionEvent,
// bounded by connectionEventTimeout on a context that survives ctx's
// cancellation.
func (h *Handler) writeConnectionEvent(
	ctx context.Context, agent *models.Agent, connID string, eventType models.EventType, reason string,
) {
	if agent.IsSystem() || agent.OrgUID() == "" {
		return
	}

	payload := models.JSONMap{models.AgentEventPayloadRegion: agent.Region}
	if connID != "" {
		payload[models.AgentEventPayloadConnectionID] = connID
	}

	if reason != "" {
		payload[models.AgentEventPayloadReason] = reason
	}

	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), connectionEventTimeout)
	defer cancel()

	audit.Record(writeCtx, h.dbService, agent.OrgUID(), eventType,
		audit.Target{Type: auditTargetAgent, UID: agent.UID, Name: agent.Name}, payload)
}

// ensureLivenessMonitor re-ensures, after an org agent enrolled, that its
// private location has its liveness monitor (spec 2026-09-25-05). Best effort:
// the startup backfill covers a failure.
func (h *Handler) ensureLivenessMonitor(ctx context.Context, agent *models.Agent) {
	if h.monitors == nil || agent.IsSystem() {
		return
	}

	slug, ok := regions.ParsePrivateRegion(agent.Region)
	if !ok {
		return
	}

	if _, err := h.monitors.EnsurePrivateLocationMonitor(ctx, agent.OrgUID(), slug); err != nil {
		h.logger.WarnContext(ctx, "failed to ensure the private location's liveness monitor",
			"agent", agent.UID, "region", agent.Region, "error", err)
	}
}

// connChannels bundles the event sources one agent connection's loop selects
// on. It exists so serveConnEvents can be a function rather than a seventh
// parameter list.
type connChannels struct {
	// frames carries decoded client frames from the read goroutine.
	frames <-chan agentcrypto.ClientFrame
	// readErr ends the connection on the first read failure.
	readErr <-chan error
	// probes carries each keepalive probe outcome from the pinger goroutine.
	probes <-chan probeResult
	// observed nudges the loop whenever the liveness sensor saw anything.
	observed <-chan struct{}
	// outbound carries UNSOLICITED server->agent frames (today: capture upload
	// requests). Drained here, from the connection's own goroutine, so such a
	// frame can never interleave with the responses handleFrame writes.
	outbound <-chan agentcrypto.ServerFrame
	// hints fans out the "a check was created" express hint.
	hints <-chan string
	// upgrade ticks the rolling agent upgrade (nil when it is off).
	upgrade <-chan time.Time
}

// serveConnEvents runs one connection's event loop until it ends, and returns
// why it ended (models.AgentDisconnectReason*).
func (h *Handler) serveConnEvents(
	ctx context.Context, conn *websocket.Conn, state *connState, chans *connChannels,
) string {
	for {
		select {
		case <-ctx.Done():
			return models.AgentDisconnectReasonServerShutdown
		case err := <-chans.readErr:
			h.logger.DebugContext(ctx, "agent connection closed", "agent", state.agent.UID, "error", err)

			return disconnectReason(ctx, state)
		case probe := <-chans.probes:
			if reason, done := stepConn(ctx, state, func() bool { return h.handleProbe(ctx, conn, state, probe) }); done {
				return reason
			}
		case <-chans.observed:
			h.handleObserved(ctx, state)
		case frame := <-chans.outbound:
			if frame.Type == agentcrypto.MsgTypeRotateKeyRequest {
				state.rotationRequested = true
			}

			if err := wsjson.Write(ctx, conn, frame); err != nil {
				return disconnectReason(ctx, state)
			}
		case <-chans.upgrade:
			if reason, done := stepConn(ctx, state, func() bool { return h.handleUpgradeTick(ctx, conn, state) }); done {
				return reason
			}
		case <-chans.hints:
			// Express hint: a check was created somewhere. The agent's claim is
			// hard-scoped, so forwarding unconditionally is safe — a claim for a
			// foreign check simply returns no jobs.
			_ = wsjson.Write(ctx, conn, agentcrypto.ServerFrame{Type: agentcrypto.MsgTypeJobsAvailable})
		case frame := <-chans.frames:
			// select picks among ready cases at random: a frame drained after
			// shutdown began must not be handled on a dead context (its
			// revocation lookup would fail and misreport the close as revoked).
			// stepConn checks that before handling.
			if reason, done := stepConn(ctx, state, func() bool { return h.handleFrame(ctx, conn, state, &frame) }); done {
				return reason
			}
		}
	}
}

// stepConn runs one event handler of the connection loop, unless shutdown began
// (select picks among ready cases at random, so an event drained after the
// context was canceled must not be handled on a dead context). It returns the
// disconnect reason and true when the connection is over.
func stepConn(ctx context.Context, state *connState, handle func() bool) (string, bool) {
	if ctx.Err() != nil {
		return models.AgentDisconnectReasonServerShutdown, true
	}

	if !handle() {
		return disconnectReason(ctx, state), true
	}

	return "", false
}

// disconnectReason is the reason the server recorded when it closed the
// connection itself, else `server_shutdown` when the loop's context was
// canceled (Close, or the request went away — the read that failed was merely
// aborted by it), else `error` (the socket failed, or the agent went away).
func disconnectReason(ctx context.Context, state *connState) string {
	if state.closeReason != "" {
		return state.closeReason
	}

	if ctx.Err() != nil {
		return models.AgentDisconnectReasonServerShutdown
	}

	return models.AgentDisconnectReasonError
}

// agentStillActive re-fetches the agent and closes the connection when it has
// been revoked (or deleted). Shared by the keepalive probe and every frame handler.
//
// A lookup that fails for any other reason (a database hiccup, a timeout) says
// nothing about revocation: the connection is kept and the next probe or frame
// checks again, so a transient error never kicks a healthy agent off as
// "agent revoked" (4403).
func (h *Handler) agentStillActive(ctx context.Context, conn *websocket.Conn, state *connState) bool {
	agent, err := h.dbService.GetAgent(ctx, state.agent.UID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		if ctx.Err() != nil {
			// Shutdown: disconnectReason reports server_shutdown.
			return false
		}

		h.logger.WarnContext(ctx, "agent revocation check failed, keeping the connection",
			"agent", state.agent.UID, "region", state.agent.Region, "error", err)

		return true
	}

	if err != nil || agent.Status != models.AgentStatusActive {
		state.closeReason = models.AgentDisconnectReasonRevoked
		_ = conn.Close(CloseForbidden, "agent revoked")

		return false
	}

	return true
}

// handleFrame dispatches one agent frame. Returns false to end the connection.
func (h *Handler) handleFrame(
	ctx context.Context, conn *websocket.Conn, state *connState, frame *agentcrypto.ClientFrame,
) bool {
	if !h.agentStillActive(ctx, conn, state) {
		return false
	}

	switch frame.Type {
	case agentcrypto.MsgTypeClaim:
		h.handleClaim(ctx, conn, state, frame)

		return true
	case agentcrypto.MsgTypeDescribe:
		h.handleDescribe(ctx, conn, state, frame)

		return true
	case agentcrypto.MsgTypeResult:
		h.handleResult(ctx, conn, state, frame)

		return true
	case agentcrypto.MsgTypeRotateKey:
		h.handleRotateKey(ctx, conn, state, frame)

		return true
	case agentcrypto.MsgTypeRotateKeyProof:
		h.handleRotateKeyProof(ctx, conn, state, frame)

		return true
	case agentcrypto.MsgTypeSetParameter:
		h.handleSetParameter(ctx, conn, state, frame)

		return true
	default:
		_ = conn.Close(CloseProtocolError, "unknown frame type")

		return false
	}
}

// agentClaimScope maps an enrolled agent to its claim scope: an org agent is
// pinned to its organization AND its exact private region; a system agent is
// scoped to its shared cloud region alone, across every org. The explicit
// System flag is what makes the widening auditable — checkjobsvc rejects an
// org-less scope that does not set it.
func agentClaimScope(agent *models.Agent) checkjobsvc.AgentScope {
	if agent.IsSystem() {
		return checkjobsvc.AgentScope{Region: agent.Region, System: true}
	}

	return checkjobsvc.AgentScope{OrgUID: agent.OrgUID(), Region: agent.Region}
}

// claimScope is the scope of one claim: the agent's own, narrowed to what it
// reported it can run, with its slow-lane budget.
func claimScope(
	state *connState, frame *agentcrypto.ClientFrame, maxJobs int,
) checkjobsvc.AgentScope {
	// A plugin-type job only goes to an agent that reports the type among
	// its capabilities (spec 2026-10-17-05 §17).
	scope := agentClaimScope(state.agent)
	scope.Described = state.agent.Description != nil
	scope.PluginTypes = checkjobsvc.PluginTypesFromCapabilities(state.caps)
	scope.CheckTypes = checkjobsvc.CheckTypesFromCapabilities(state.caps)
	scope.NoICMP = checkjobsvc.NoICMPFromCapabilities(state.caps)

	// The agent's slow-lane budget, as LaneLimits gives an in-process worker.
	if frame.MaxSlowJobs != nil {
		slowLimit := min(max(*frame.MaxSlowJobs, 0), maxJobs)
		scope.SlowLimit = &slowLimit
	}

	return scope
}

// handleClaim claims jobs hard-scoped by the agent's scope, applies the per-org
// execution rate limit, and dispatches the wire jobs.
func (h *Handler) handleClaim(
	ctx context.Context, conn *websocket.Conn, state *connState, frame *agentcrypto.ClientFrame,
) {
	h.dropStaleDescription(ctx, state, frame)
	noteAgentReport(state, frame)
	h.recordAgentReport(ctx, state, frame)

	maxJobs := frame.MaxJobs
	if maxJobs <= 0 {
		maxJobs = 5
	}

	if maxJobs > maxClaimJobs {
		maxJobs = maxClaimJobs
	}

	scope := claimScope(state, frame, maxJobs)

	jobs, nextIn, err := h.checkJobSvc.ClaimJobsForAgent(
		withAgentSealFingerprints(ctx, state.agent, state.caps), state.workerUID, scope,
		frame.CheckUID, maxJobs, claimMaxAhead,
	)
	if err != nil {
		_ = wsjson.Write(ctx, conn, agentcrypto.ServerFrame{
			Type: agentcrypto.MsgTypeError, ID: frame.ID,
			Code: string(base.ErrorCodeInternalError), Title: "claim failed",
		})

		return
	}

	dispatched := make([]agentcrypto.AgentJob, 0, len(jobs))

	for _, job := range jobs {
		// Per-org MaxChecksPerMinute gate — the agent-side worker loop has no
		// in-process entitlements service, so the cap is enforced here, at
		// dispatch. Drained buckets defer the job to its next aligned tick.
		//
		// DeferLeaseRateLimited, not ReleaseLease: the deferral must preserve
		// effective_scheduled_at so this job outranks its on-time org siblings
		// in the next claim, exactly as on the in-process worker path. Otherwise
		// an over-cap org starves whichever checks happen to sort late, forever
		// (spec 2026-08-26-02).
		//
		// Internal (server-created) checks are exempt, exactly as on the
		// in-process worker gate (spec 2026-08-27-01): they cost the org no
		// MaxChecks slot and are absent from its demand figure, so they must
		// not spend its per-minute budget or tick its skipped-today counter.
		if h.entitlements != nil && !job.IsInternal() {
			if rateErr := h.entitlements.ReserveJobExecution(ctx, job); rateErr != nil {
				var quotaErr *entitlements.QuotaError
				if errors.As(rateErr, &quotaErr) {
					// Same daily per-org tally as the in-process worker gate:
					// an org must see its skipped executions whichever path
					// dropped them (spec 2026-08-26-03).
					h.entitlements.RecordRateLimitedSkip(ctx, job.OrganizationUID)

					next := checkjobsvc.NextAgentScheduledAt(job, job.Check, time.Now())
					_ = h.checkJobSvc.DeferLeaseRateLimited(ctx, checkjobsvc.LeaseOf(job, state.workerUID), next)

					continue
				}
			}
		}

		if h.dropUnsupportedJob(ctx, state, job) { // allowedHosts needs a capable agent (spec 2026-12-17-33)
			continue
		}

		wireJob := agentcrypto.ToAgentJob(job)
		wireJob.LeaseToken = job.LeaseToken

		// Seal-at-claim (spec 2026-07-27-01): a cloud job's secrets live in the
		// server-side envelope, which a system agent holds no key for. Open it
		// here and re-seal to this agent's X25519 key so the wire carries the
		// SAME sealed envelope the agent already knows how to open — never a
		// plaintext config. Org agents keep the zero-decrypt path untouched.
		if state.agent.IsSystem() {
			if sealErr := h.sealJobForSystemAgent(ctx, state.agent, job, &wireJob); sealErr != nil {
				h.dropUnsealableJob(ctx, state, job, sealErr)

				continue
			}
		} else if sealErr := h.sealConnectionForOrgAgent(ctx, state.agent, job, &wireJob); sealErr != nil {
			h.dropUnsealableJob(ctx, state, job, sealErr)

			continue
		}

		// A tunneled job (`tunnelCheckUid` in its config) needs every hop of
		// its tunnel route (ssh / socks5 checks) attached, snapshotted from the live row at claim time.
		// If the block cannot be built the job is dropped from the batch and an
		// explicit error result is recorded (decision 6) — never dispatched
		// half-armed, never silently skipped.
		if !h.attachTunnel(ctx, state, job, &wireJob) {
			continue
		}

		dispatched = append(dispatched, wireJob)
	}

	_ = h.dbService.UpdateAgentLastSeen(ctx, state.agent.UID, time.Now())
	_ = wsjson.Write(ctx, conn, agentcrypto.ServerFrame{
		Type: agentcrypto.MsgTypeJobs, ID: frame.ID, Jobs: dispatched,
		RetryInMs: retryInMs(nextIn),
	})
}

// retryInMs converts the next-eligible hint to wire milliseconds, rounding UP
// so the agent never wakes before the job is actually claimable.
func retryInMs(d time.Duration) int64 {
	if d <= 0 {
		return 0
	}

	return int64((d + time.Millisecond - 1) / time.Millisecond)
}

// attachTunnel attaches the tunnel route of a tunneled job to its wire form (a
// no-op for an untunneled job). It returns false when the route cannot be
// built: the job was then dropped with an error result.
func (h *Handler) attachTunnel(
	ctx context.Context, state *connState, job *models.CheckJob, wireJob *agentcrypto.AgentJob,
) bool {
	tunnelUID, tunneled := checkerdef.TunnelCheckUIDFrom(job.Config)
	if !tunneled {
		return true
	}

	hops, err := h.buildTunnelHops(ctx, state.agent, job, tunnelUID)
	if err != nil {
		h.dropTunnelJob(ctx, state, job, err)

		return false
	}

	wireJob.TunnelHops = hops

	// Agents predating TunnelHops only know the single ssh block: keep filling
	// it when that is the whole route.
	if len(hops) == 1 && hops[0].Type == string(checkerdef.CheckTypeSSH) {
		single := hops[0]
		wireJob.Tunnel = &single
	}

	return true
}

// buildTunnelHops loads every hop of the job's tunnel route from the live rows
// and RE-ASSERTS every tunnel-eligibility rule at CLAIM time — not just at the
// dependent's validation time, since a hop's region set, fingerprint, type or
// own `tunnelCheckUid` could have changed since. It walks the chain from the
// job's `tunnelCheckUid` (cycle refused, at most tunnel.MaxHops hops) and ships
// each hop's PUBLIC config plus its region-sealed envelope VERBATIM, in dial
// order; config_private is never read here (the server never decrypts on the
// agent path). Returns an error naming the fix when the route cannot be built,
// which the caller turns into a dropped job + error result.
func (h *Handler) buildTunnelHops(
	ctx context.Context, agent *models.Agent, job *models.CheckJob, tunnelUID string,
) ([]agentcrypto.AgentJobTunnel, error) {
	checks := map[string]*models.Check{}

	uids, err := tunnel.WalkChain(tunnelUID, []string{job.CheckUID}, func(uid string) (string, error) {
		hopCheck, hopErr := h.tunnelHopCheck(ctx, job, uid)
		if hopErr != nil {
			return "", hopErr
		}

		checks[uid] = hopCheck
		parent, _ := checkerdef.TunnelCheckUIDFrom(hopCheck.Config)

		return parent, nil
	})
	if err != nil {
		return nil, err
	}

	hops := make([]agentcrypto.AgentJobTunnel, 0, len(uids))

	for _, uid := range uids {
		hopCheck := checks[uid]
		block := agentcrypto.AgentJobTunnel{
			Type:         hopCheck.Type,
			CheckUID:     hopCheck.UID,
			Config:       map[string]any(hopCheck.Config),
			ConfigSealed: hopCheck.ConfigSealed,
		}

		// A system agent is not a recipient of any sealed-at-save envelope
		// (cloud checks have none), so each hop's credentials are re-sealed to
		// it here exactly like the job's own — otherwise every tunneled cloud
		// check would fail on a platform region with "not sealed for this
		// agent".
		if agent.IsSystem() {
			sealed, sealErr := h.sealSecretsFor(ctx, agent, hopCheck.OrganizationUID, hopCheck.ConfigPrivate, nil,
				hopCheck.Type+" tunnel check", hopCheck.UID)
			if sealErr != nil {
				return nil, sealErr
			}

			block.ConfigSealed = sealed
		}

		hops = append(hops, block)
	}

	return hops, nil
}

// tunnelHopCheck loads one hop of a job's tunnel route and asserts it can serve
// as a tunnel for this job.
func (h *Handler) tunnelHopCheck(ctx context.Context, job *models.CheckJob, uid string) (*models.Check, error) {
	hopCheck, err := h.dbService.GetCheck(ctx, job.OrganizationUID, uid)
	if err != nil || hopCheck == nil {
		return nil, fmt.Errorf( //nolint:err113 // dispatch-time diagnostic surfaced to the check's history
			"tunnel check %s no longer exists in this organization", uid)
	}

	if !tunnel.IsTunnelType(hopCheck.Type) {
		return nil, fmt.Errorf( //nolint:err113 // dispatch-time diagnostic
			"tunnel check %s is a %q check, only ssh and socks5 checks can be used as a tunnel", uid, hopCheck.Type)
	}

	if hopCheck.Type == string(checkerdef.CheckTypeSSH) {
		if fingerprint, _ := hopCheck.Config["expected_fingerprint"].(string); fingerprint == "" {
			return nil, fmt.Errorf( //nolint:err113 // dispatch-time diagnostic
				"ssh tunnel check %s must set expected_fingerprint to be used as a tunnel", uid)
		}
	}

	// Region re-assertion (decision 5): an agent job runs in a private region,
	// and that region MUST be one every hop is allocated to — that is what
	// guarantees the hop's secrets are already sealed to this agent.
	if job.Region != nil && regions.IsPrivateRegion(*job.Region) && !containsRegion(hopCheck.Regions, *job.Region) {
		return nil, fmt.Errorf( //nolint:err113 // dispatch-time diagnostic
			"tunnel check %s is not allocated to region %s; allocate it there to use it as a tunnel",
			uid, *job.Region)
	}

	return hopCheck, nil
}

// sealJobForSystemAgent replaces the wire job's sealed envelope with one this
// system agent can actually open: the server-side envelope is decrypted here
// (the server holds the master key for cloud checks) and re-sealed to the
// agent's X25519 recipient. A job with no secrets ships with no envelope at all.
//
// The wire field is always overwritten, never merged: whatever `config_sealed`
// the row happened to carry was addressed to some private region's agents and
// is meaningless — and unopenable — here.
func (h *Handler) sealJobForSystemAgent(
	ctx context.Context, agent *models.Agent, job *models.CheckJob, wireJob *agentcrypto.AgentJob,
) error {
	// ${param:…} in the PUBLIC config is resolved here and shipped inside the
	// sealed envelope rather than in the wire config (spec 2026-09-11-03): the
	// agent merges the envelope over its config, so the resolved value lands
	// exactly where the reference was — and never travels in the clear. The
	// reference itself stays in wireJob.Config, which is what a dump of the
	// wire, or the agent's own logs, should show.
	overlay, refErr := checkjobsvc.ParamOverlay(ctx, h.dbService, job.OrganizationUID, wireJob.Config)
	if refErr != nil {
		return refErr
	}

	// An mqtt check's connectionUid travels the same way (issue #1410): the
	// broker settings of its integration go in the envelope, the reference
	// stays in the wire config.
	connOverlay, connErr := h.connectionOverlay(ctx, job)
	if connErr != nil {
		return connErr
	}

	for key, value := range connOverlay {
		overlay[key] = value
	}

	sealed, err := h.sealSecretsFor(
		ctx, agent, job.OrganizationUID, job.ConfigPrivate, overlay, "check", job.CheckUID)
	if err != nil {
		return err
	}

	wireJob.ConfigSealed = sealed

	return nil
}

// connectionSource is what resolving an mqtt check's connectionUid reads.
func (h *Handler) connectionSource() checkjobsvc.ConnectionSource {
	return checkjobsvc.ConnectionSource{Store: h.dbService, Creds: h.creds, Config: h.cfg}
}

// connectionOverlay resolves the connectionUid of a job's config into the
// broker settings of its MQTT integration (issue #1410). Empty for any job
// without one.
func (h *Handler) connectionOverlay(ctx context.Context, job *models.CheckJob) (map[string]any, error) {
	return checkjobsvc.ConnectionOverlay(ctx, h.connectionSource(), job.OrganizationUID, job.Type, job.Config)
}

var (
	// errConnectionWithSealedSecrets is a job that both names an MQTT
	// integration and carries an envelope sealed at save: the server cannot
	// add the integration's settings to an envelope it cannot open.
	errConnectionWithSealedSecrets = errors.New(
		"MQTT integration cannot be combined with credentials sealed for agents: remove them from the check")
	// errConnectionNoAgentKey is an org agent with no sealing key to ship the
	// integration's settings to.
	errConnectionNoAgentKey = errors.New(
		"MQTT integration settings cannot be sent to this agent: it has no sealing key, upgrade it")
)

// sealConnectionForOrgAgent ships the broker settings of an mqtt check's
// integration to an organization's own agent (issue #1410). Such an agent
// opens envelopes sealed to its own key, and the job of a check that takes its
// broker from an integration carries no envelope of its own (its password is
// the integration's), so the resolved settings are sealed to the agent here,
// exactly as for a system agent. A job without connectionUid is untouched:
// the zero-decrypt path of org agents stays as it is.
func (h *Handler) sealConnectionForOrgAgent(
	ctx context.Context, agent *models.Agent, job *models.CheckJob, wireJob *agentcrypto.AgentJob,
) error {
	overlay, err := h.connectionOverlay(ctx, job)
	if err != nil {
		return err
	}

	if len(overlay) == 0 {
		return nil
	}

	if wireJob.ConfigSealed != nil && *wireJob.ConfigSealed != "" {
		return errConnectionWithSealedSecrets
	}

	recipient := agent.SingleRecipientKey()
	if recipient == "" {
		return errConnectionNoAgentKey
	}

	sealed, sealErr := credentials.SealForRecipients([]string{recipient}, overlay)
	if sealErr != nil {
		h.logger.ErrorContext(ctx, "failed to seal MQTT integration settings for agent",
			"error", sealErr, "check_uid", job.CheckUID, "agent", agent.UID)

		return checkjobsvc.ErrSecretsUndecryptable
	}

	wireJob.ConfigSealed = &sealed

	return nil
}

// sealSecretsFor opens one server-side credential envelope and re-seals it to a
// single agent's X25519 key. It returns nil (no envelope) when there are no
// secrets to ship. Failures return the STATIC actionable reason — the cause,
// which can carry cryptographic detail, is only logged.
//
// `extra` is folded in on top of whatever the envelope held: it carries the
// values resolved from ${param:…} references, which have no envelope of their
// own but must reach the agent the same sealed way.
func (h *Handler) sealSecretsFor(
	ctx context.Context, agent *models.Agent, orgUID string, envelope *string,
	extra map[string]any, kind, uid string,
) (*string, error) {
	secrets, outcome, openErr := checkjobsvc.OpenSecretsEnvelope(ctx, h.creds, orgUID, envelope)

	switch outcome {
	case checkjobsvc.SecretMergeNoop:
		if len(extra) == 0 {
			return nil, nil //nolint:nilnil // "no envelope to ship" is genuinely (nil, nil)
		}

		secrets = make(map[string]any, len(extra))
	case checkjobsvc.SecretMergeMerged:
		// fall through to sealing
	case checkjobsvc.SecretMergeUnavailable:
		h.logger.ErrorContext(ctx, "cannot seal credentials for system agent: no master key",
			"kind", kind, "uid", uid, "agent", agent.UID)

		return nil, checkjobsvc.ErrSecretsUnavailable
	case checkjobsvc.SecretMergeFailed:
		fallthrough
	default:
		h.logger.ErrorContext(ctx, "cannot seal credentials for system agent",
			"error", openErr, "kind", kind, "uid", uid, "agent", agent.UID)

		return nil, checkjobsvc.ResultReason(outcome, openErr)
	}

	// A secret FIELD can hold a reference too (`password: "${param:x}"`), and
	// it is opened here for the first time — so resolve inside the envelope as
	// well, not only in the public half.
	secretOverlay, refErr := checkjobsvc.ParamOverlay(ctx, h.dbService, orgUID, secrets)
	if refErr != nil {
		h.logger.ErrorContext(ctx, "cannot resolve parameter reference for system agent",
			"error", refErr, "kind", kind, "uid", uid, "agent", agent.UID)

		return nil, refErr
	}

	for key, value := range secretOverlay {
		secrets[key] = value
	}

	for key, value := range extra {
		secrets[key] = value
	}

	sealed, sealErr := credentials.SealForRecipients([]string{agent.SingleRecipientKey()}, secrets)
	if sealErr != nil {
		h.logger.ErrorContext(ctx, "failed to seal credentials for system agent",
			"error", sealErr, "kind", kind, "uid", uid, "agent", agent.UID)

		return nil, checkjobsvc.ErrSecretsUndecryptable
	}

	return &sealed, nil
}

// dropUnsealableJob applies the established never-dispatch-half-armed contract
// to a job whose credentials could not be sealed for this agent: drop it from
// the batch and record an explicit error result naming the fix (which also
// releases the lease), instead of running the check without its credentials or
// wedging it silently until lease expiry. Mirrors
// DirectBackend.submitSecretsError.
func (h *Handler) dropUnsealableJob(
	ctx context.Context, state *connState, job *models.CheckJob, reason error,
) {
	if _, err := h.workersSvc.SubmitResult(ctx, &workers.SubmitResultRequest{
		JobUID:     job.UID,
		WorkerUID:  state.workerUID,
		LeaseToken: checkjobsvc.LeaseOf(job, state.workerUID).Token,
		Status:     int(models.ResultStatusError),
		Output:     map[string]any{checkerdef.OutputKeyError: reason.Error()},
	}); err != nil {
		h.logger.ErrorContext(ctx, "failed to record credential sealing error",
			"error", err, "job_uid", job.UID)
	}
}

// errAgentLacksAllowedHosts is the result of a js job with allowedHosts
// claimed by an agent too old to hold a script to it.
const errAgentLacksAllowedHosts = "this agent does not support allowedHosts: " +
	"upgrade it to run a JavaScript check that declares its allowed hosts"

// agentRunsJob reports whether an agent reporting caps can run job as it is
// configured.
func agentRunsJob(caps []string, job *models.CheckJob) bool {
	if job.Type != string(checkerdef.CheckTypeJS) || !jsconfig.HasAllowedHosts(job.Config) {
		return true
	}

	return slices.Contains(caps, models.CapabilityJSAllowedHosts)
}

// dropUnsupportedJob records an explicit error result for a job the agent
// cannot run as configured (which also releases the lease), instead of
// dispatching it to run with less protection than it declares. It reports
// whether the job was dropped.
func (h *Handler) dropUnsupportedJob(ctx context.Context, state *connState, job *models.CheckJob) bool {
	if agentRunsJob(state.caps, job) {
		return false
	}

	h.logger.WarnContext(ctx, "not dispatching a js job with allowedHosts to an agent without the capability",
		"check_uid", job.CheckUID, "job_uid", job.UID)

	if _, err := h.workersSvc.SubmitResult(ctx, &workers.SubmitResultRequest{
		JobUID:     job.UID,
		WorkerUID:  state.workerUID,
		LeaseToken: checkjobsvc.LeaseOf(job, state.workerUID).Token,
		Status:     int(models.ResultStatusError),
		Output:     map[string]any{checkerdef.OutputKeyError: errAgentLacksAllowedHosts},
	}); err != nil {
		h.logger.ErrorContext(ctx, "failed to record an undispatchable job", "error", err, "job_uid", job.UID)
	}

	return true
}

// dropTunnelJob records the decision-6 contract for a tunneled job whose tunnel
// block could not be built: an explicit StatusError result naming the fix
// (which also releases the lease via SubmitResult) instead of a half-armed
// dispatch or a silent skip. Mirrors the sealed-envelope drop documented in
// server/AGENTS.md.
func (h *Handler) dropTunnelJob(ctx context.Context, state *connState, job *models.CheckJob, cause error) {
	h.logger.WarnContext(ctx, "dropping tunneled job: cannot build tunnel block",
		"check_uid", job.CheckUID, "job_uid", job.UID, "error", cause)

	if _, err := h.workersSvc.SubmitResult(ctx, &workers.SubmitResultRequest{
		JobUID:     job.UID,
		WorkerUID:  state.workerUID,
		LeaseToken: checkjobsvc.LeaseOf(job, state.workerUID).Token,
		Status:     int(models.ResultStatusError),
		Output: map[string]any{
			checkerdef.OutputKeyError:        "tunnel failed: " + cause.Error(),
			checkerdef.OutputKeyTunnelFailed: true,
			checkerdef.TunnelCheckUIDConfigKey: func() string {
				if uid, ok := checkerdef.TunnelCheckUIDFrom(job.Config); ok {
					return uid
				}

				return ""
			}(),
		},
	}); err != nil {
		h.logger.ErrorContext(ctx, "failed to record tunnel dispatch error", "error", err, "job_uid", job.UID)
	}
}

// containsRegion reports whether want is in the region set.
func containsRegion(regionSet []string, want string) bool {
	for _, region := range regionSet {
		if region == want {
			return true
		}
	}

	return false
}

// handleResult validates and persists one result: lease-ownership guard,
// result row write, and incident processing — identical to the historical
// SubmitResult path, all server-side.
func (h *Handler) handleResult(
	ctx context.Context, conn *websocket.Conn, state *connState, frame *agentcrypto.ClientFrame,
) {
	if reason := validateResultFrame(frame); reason != "" {
		h.rejectResult(ctx, conn, state, frame, base.ErrorCodeValidationError, reason, nil)

		return
	}

	// The job must be inside this agent's scope — an agent can never write
	// results into someone else's. Both kinds require the EXACT region; an org
	// agent additionally requires its own org, while a system agent's shared
	// cloud region legitimately spans every org (the same jobs it may claim).
	job, err := h.dbService.GetCheckJobByUID(ctx, frame.JobUID)
	if errors.Is(err, sql.ErrNoRows) {
		h.rejectGoneJobResult(ctx, conn, state, frame)

		return
	}

	if err != nil || !agentOwnsJob(state.agent, job) {
		h.rejectResult(ctx, conn, state, frame, base.ErrorCodeForbidden, "job is outside this agent's scope", err)

		return
	}

	output, metrics, diagnostics := h.maskAgentResult(ctx, job, frame)

	resp, err := h.workersSvc.SubmitResult(ctx, &workers.SubmitResultRequest{
		JobUID:     frame.JobUID,
		WorkerUID:  state.workerUID,
		LeaseToken: frame.LeaseToken,
		Status:     frame.Status,
		Duration:   frame.Duration,
		Metrics:    metrics,
		Output:     output,
		// The opt-in failure capture (spec 2026-08-20-01). Absent on agents
		// predating the field, which simply contribute no capture.
		Diagnostics: diagnostics,
		// A result frame is by definition a probe outcome, so the server-side
		// accounting folds its cost/delay samples into the job's EWMAs and lane
		// (spec 2026-07-27-01 item 4). ExecStart is the agent's wall-clock probe
		// start; nil on an agent predating the field, which then contributes no
		// delay sample.
		ExecStart:   frame.ExecStart,
		FromProbe:   true,
		ConfigPatch: frame.ConfigPatch,
		AgentUID:    state.agent.UID,
	})
	if errors.Is(err, checkjobsvc.ErrJobClaimedByAnother) {
		// SubmitResult already logged this one as a late agent result, with
		// the agent and how late it was: answer the agent without a second
		// WARN for the same event. The result is stored; only the lease went
		// to a peer, so the agent gets CONFLICT, not INTERNAL_ERROR, and can
		// tell this normal race from a server failure.
		h.logger.DebugContext(ctx, "agent result answered: lease already re-claimed",
			"agent", state.agent.UID, "job_uid", logPrefix(frame.JobUID))
		_ = wsjson.Write(ctx, conn, agentcrypto.ServerFrame{
			Type: agentcrypto.MsgTypeError, ID: frame.ID,
			Code: string(base.ErrorCodeConflict), Title: leaseReclaimedReason,
		})

		return
	}

	if err != nil {
		h.rejectResult(ctx, conn, state, frame, base.ErrorCodeInternalError, "result submission failed", err)

		return
	}

	_ = h.dbService.UpdateAgentLastSeen(ctx, state.agent.UID, time.Now())
	_ = wsjson.Write(ctx, conn, agentcrypto.ServerFrame{
		Type: agentcrypto.MsgTypeAck, ID: frame.ID, NextScheduledAt: &resp.NextScheduledAt,
	})
}

// agentOwnsJob reports whether a job is inside an agent's scope, mirroring
// exactly what agentClaimScope allows it to claim.
func agentOwnsJob(agent *models.Agent, job *models.CheckJob) bool {
	if job == nil || job.Region == nil || *job.Region != agent.Region {
		return false
	}

	if agent.IsSystem() {
		return true
	}

	return job.OrganizationUID == agent.OrgUID()
}

// rejectResult answers a refused result frame with an error frame and logs it.
// Without the log a refusal is invisible server-side: no result row is
// written, the job's lease runs out, the next claim is refused the same way,
// and the check ends up stale with nothing explaining why.
func (h *Handler) rejectResult(
	ctx context.Context, conn *websocket.Conn, state *connState, frame *agentcrypto.ClientFrame,
	code base.ErrorCode, reason string, cause error,
) {
	// The key is server-chosen only (agent uid and a fixed reason): keying on
	// the agent's jobUid let one agent grow the map and the logs at will.
	if ok, suppressed := h.rejectWarn.Allow(state.agent.UID + "|" + reason); ok {
		h.logger.WarnContext(ctx, "agent result rejected",
			"agent", state.agent.UID, "job_uid", logPrefix(frame.JobUID), "status", frame.Status,
			"code", string(code), "reason", reason, "error", cause, "suppressed", suppressed)
	}

	_ = wsjson.Write(ctx, conn, agentcrypto.ServerFrame{
		Type: agentcrypto.MsgTypeError, ID: frame.ID,
		Code: string(code), Title: reason,
	})
}

// leaseReclaimedReason is the title of the error frame answering a result
// that was stored after its lease expired and another worker re-claimed the job.
const leaseReclaimedReason = "result recorded, but the job lease was re-claimed"

// jobGoneReason is the title of the error frame answering a result whose job
// no longer exists.
const jobGoneReason = "job no longer exists"

// rejectGoneJobResult answers a result whose job row is gone: the check was
// deleted, or reconciled (disabled, moved to other regions) while the agent
// ran it. That is a normal race, not a scope violation, so it gets its own
// NOT_FOUND code and a DEBUG line, keeping FORBIDDEN and its WARN for a job
// that exists but lies outside the agent's scope. Telling the two apart leaks
// nothing usable: job UIDs are random server-minted UUIDs.
func (h *Handler) rejectGoneJobResult(
	ctx context.Context, conn *websocket.Conn, state *connState, frame *agentcrypto.ClientFrame,
) {
	h.logger.DebugContext(ctx, "agent result dropped: job no longer exists",
		"agent", state.agent.UID, "job_uid", logPrefix(frame.JobUID), "status", frame.Status)

	_ = wsjson.Write(ctx, conn, agentcrypto.ServerFrame{
		Type: agentcrypto.MsgTypeError, ID: frame.ID,
		Code: string(base.ErrorCodeNotFound), Title: jobGoneReason,
	})
}

// maxLoggedJobUIDBytes caps the agent-supplied job UID written in a log line.
const maxLoggedJobUIDBytes = 64

// logPrefix truncates an agent-supplied value to maxLoggedJobUIDBytes, so one
// log line stays small whatever the agent sent.
func logPrefix(value string) string {
	if len(value) <= maxLoggedJobUIDBytes {
		return value
	}

	return strings.ToValidUTF8(value[:maxLoggedJobUIDBytes], "") + "…"
}

// validJobUID reports whether uid is a canonical job UID: a server-minted
// UUID in its 36-character form. Checked before the job lookup so an
// arbitrary (up to frame-sized) string never reaches the database.
func validJobUID(uid string) bool {
	if len(uid) != uuidCanonicalLen {
		return false
	}

	_, err := uuid.Parse(uid)

	return err == nil
}

// uuidCanonicalLen is the length of a UUID in its canonical
// xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx form.
const uuidCanonicalLen = 36

// agentMayReport reports whether a deported agent may report status: every
// probe outcome its checkers can return. Degraded and Warning are probe
// outcomes too (an expiring certificate, a slow browser journey), and
// refusing them silenced every such check run on a private location.
// ResultStatusAbandoned stays out: only the server's reaper mints it.
func agentMayReport(status models.ResultStatus) bool {
	switch status {
	case models.ResultStatusCreated, models.ResultStatusRunning, models.ResultStatusUp,
		models.ResultStatusDown, models.ResultStatusTimeout, models.ResultStatusError,
		models.ResultStatusDegraded, models.ResultStatusWarning:
		return true
	case models.ResultStatusAbandoned:
		return false
	default:
		return false
	}
}

// validateResultFrame applies the untrusted-input checks on a result frame.
// Returns a human-readable rejection reason, or "" when valid.
func validateResultFrame(frame *agentcrypto.ClientFrame) string {
	if frame.JobUID == "" {
		return "jobUid is required"
	}

	if !validJobUID(frame.JobUID) {
		return "jobUid is not a job UID"
	}

	if !agentMayReport(models.ResultStatus(frame.Status)) {
		return "status out of range"
	}

	if frame.Duration < 0 {
		return "duration must be non-negative"
	}

	if oversized(frame.Metrics) || oversized(frame.Output) || oversized(frame.ConfigPatch) {
		return "metrics/output payload too large"
	}

	return ""
}

// oversized reports whether a payload map serializes past maxPayloadBytes.
func oversized(payload map[string]any) bool {
	if payload == nil {
		return false
	}

	raw, err := json.Marshal(payload)

	return err != nil || len(raw) > maxPayloadBytes
}

// withAgentSealFingerprints scopes a claim to the sealed jobs an org agent can
// open: its own X25519 key or a region key it advertises (spec 2026-11-08-01
// §7). A system agent gets a per-claim re-seal instead (sealJobForSystemAgent).
func withAgentSealFingerprints(ctx context.Context, agent *models.Agent, capabilities []string) context.Context {
	if !agent.Can(models.CapabilityStoredCredentials) {
		return checkjobsvc.WithSealFingerprints(ctx, []string{})
	}

	if agent.IsSystem() || (agent.SealingPublicKey == "" && agent.PreviousSealingPublicKey == nil &&
		agent.NextSealingKey() == "") {
		return ctx
	}

	var fingerprints []string
	if agent.SealingPublicKey != "" {
		fingerprints = append(fingerprints, credentials.RecipientFingerprint(agent.SealingPublicKey))
	}

	// The next key (issue #1177 part C) opens what is sealed to it once the
	// region switched, before this connection reloaded the agent.
	if next := agent.NextSealingKey(); next != "" {
		fingerprints = append(fingerprints, credentials.RecipientFingerprint(next))
	}

	// During the re-wrap window after a rotation the agent still holds the old
	// identity, so it keeps claiming jobs sealed to it.
	if agent.PreviousSealingPublicKey != nil && *agent.PreviousSealingPublicKey != "" {
		fingerprints = append(fingerprints, credentials.RecipientFingerprint(*agent.PreviousSealingPublicKey))
	}

	return checkjobsvc.WithSealFingerprints(ctx, append(fingerprints, sealing.RegionKeyFingerprints(capabilities)...))
}
