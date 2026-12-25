// Package app provides the HTTP server and application setup.
package app

import (
	"compress/gzip"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/getsentry/sentry-go"
	"github.com/klauspost/compress/gzhttp"
	"github.com/prometheus/client_golang/prometheus"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	k8sclient "k8s.io/client-go/kubernetes"

	agentcrypto "github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/aiagents"
	"github.com/fclairamb/solidping/server/internal/aichecks"
	"github.com/fclairamb/solidping/server/internal/analytics"
	"github.com/fclairamb/solidping/server/internal/app/services"
	"github.com/fclairamb/solidping/server/internal/audit"
	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkers/checkfreeboxline"
	"github.com/fclairamb/solidping/server/internal/checkers/checkkubernetes"
	"github.com/fclairamb/solidping/server/internal/checkworker"
	"github.com/fclairamb/solidping/server/internal/checkworker/checkjobsvc"
	"github.com/fclairamb/solidping/server/internal/checkworker/scheduling"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/crawltask"
	"github.com/fclairamb/solidping/server/internal/credmigrate"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/crypto/masterkey"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/dbfault"
	"github.com/fclairamb/solidping/server/internal/db/dblock"
	"github.com/fclairamb/solidping/server/internal/db/migrationguard"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/postgres"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/db/sysparamseal"
	"github.com/fclairamb/solidping/server/internal/egress"
	"github.com/fclairamb/solidping/server/internal/email"
	entitlementsapi "github.com/fclairamb/solidping/server/internal/entitlements"
	"github.com/fclairamb/solidping/server/internal/handlers/accessreview"
	"github.com/fclairamb/solidping/server/internal/handlers/agentreleases"
	agentsadmin "github.com/fclairamb/solidping/server/internal/handlers/agents"
	"github.com/fclairamb/solidping/server/internal/handlers/agenttasks"
	"github.com/fclairamb/solidping/server/internal/handlers/agentws"
	aichecksapi "github.com/fclairamb/solidping/server/internal/handlers/aichecks"
	"github.com/fclairamb/solidping/server/internal/handlers/apnsrelay"
	"github.com/fclairamb/solidping/server/internal/handlers/attachments"
	"github.com/fclairamb/solidping/server/internal/handlers/auth"
	"github.com/fclairamb/solidping/server/internal/handlers/availability"
	"github.com/fclairamb/solidping/server/internal/handlers/badges"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/handlers/checkchannels"
	"github.com/fclairamb/solidping/server/internal/handlers/checkdependencies"
	"github.com/fclairamb/solidping/server/internal/handlers/checkgroups"
	"github.com/fclairamb/solidping/server/internal/handlers/checkjobs"
	"github.com/fclairamb/solidping/server/internal/handlers/checkrunnow"
	"github.com/fclairamb/solidping/server/internal/handlers/checkruns"
	"github.com/fclairamb/solidping/server/internal/handlers/checks"
	"github.com/fclairamb/solidping/server/internal/handlers/checks/importers"
	"github.com/fclairamb/solidping/server/internal/handlers/checkscreenshots"
	"github.com/fclairamb/solidping/server/internal/handlers/checktestrun"
	"github.com/fclairamb/solidping/server/internal/handlers/checktypes"
	"github.com/fclairamb/solidping/server/internal/handlers/coveragereport"
	"github.com/fclairamb/solidping/server/internal/handlers/degradedeval"
	"github.com/fclairamb/solidping/server/internal/handlers/discovery"
	"github.com/fclairamb/solidping/server/internal/handlers/emailcheck"
	"github.com/fclairamb/solidping/server/internal/handlers/emailpreview"
	"github.com/fclairamb/solidping/server/internal/handlers/emailsuppressions"
	"github.com/fclairamb/solidping/server/internal/handlers/entitlements"
	"github.com/fclairamb/solidping/server/internal/handlers/escalationpolicies"
	"github.com/fclairamb/solidping/server/internal/handlers/eventfeeds"
	"github.com/fclairamb/solidping/server/internal/handlers/events"
	"github.com/fclairamb/solidping/server/internal/handlers/evidencepack"
	"github.com/fclairamb/solidping/server/internal/handlers/feedback"
	"github.com/fclairamb/solidping/server/internal/handlers/files"
	"github.com/fclairamb/solidping/server/internal/handlers/filestorage/localfs"
	"github.com/fclairamb/solidping/server/internal/handlers/filestorage/s3fs"
	"github.com/fclairamb/solidping/server/internal/handlers/freshness"
	"github.com/fclairamb/solidping/server/internal/handlers/heartbeat"
	"github.com/fclairamb/solidping/server/internal/handlers/incidentnotifications"
	"github.com/fclairamb/solidping/server/internal/handlers/incidentpublications"
	"github.com/fclairamb/solidping/server/internal/handlers/incidents"
	"github.com/fclairamb/solidping/server/internal/handlers/integrations"
	"github.com/fclairamb/solidping/server/internal/handlers/jobs"
	"github.com/fclairamb/solidping/server/internal/handlers/jobsadmin"
	knowledgehandlers "github.com/fclairamb/solidping/server/internal/handlers/knowledge"
	"github.com/fclairamb/solidping/server/internal/handlers/labels"
	"github.com/fclairamb/solidping/server/internal/handlers/maintenancewindows"
	"github.com/fclairamb/solidping/server/internal/handlers/manifestapply"
	"github.com/fclairamb/solidping/server/internal/handlers/mattermost"
	"github.com/fclairamb/solidping/server/internal/handlers/members"
	"github.com/fclairamb/solidping/server/internal/handlers/onboarding"
	"github.com/fclairamb/solidping/server/internal/handlers/oncallschedules"
	"github.com/fclairamb/solidping/server/internal/handlers/orglogo"
	"github.com/fclairamb/solidping/server/internal/handlers/orgparams"
	"github.com/fclairamb/solidping/server/internal/handlers/ovhsmscb"
	"github.com/fclairamb/solidping/server/internal/handlers/publicconfig"
	"github.com/fclairamb/solidping/server/internal/handlers/realtimews"
	regionshandler "github.com/fclairamb/solidping/server/internal/handlers/regions"
	"github.com/fclairamb/solidping/server/internal/handlers/reportschedules"
	"github.com/fclairamb/solidping/server/internal/handlers/results"
	"github.com/fclairamb/solidping/server/internal/handlers/severities"
	"github.com/fclairamb/solidping/server/internal/handlers/sloalerts"
	"github.com/fclairamb/solidping/server/internal/handlers/slos"
	"github.com/fclairamb/solidping/server/internal/handlers/statuspageassets"
	"github.com/fclairamb/solidping/server/internal/handlers/statuspages"
	"github.com/fclairamb/solidping/server/internal/handlers/statussubscribers"
	"github.com/fclairamb/solidping/server/internal/handlers/statusupdates"
	"github.com/fclairamb/solidping/server/internal/handlers/supportinbox"
	"github.com/fclairamb/solidping/server/internal/handlers/system"
	"github.com/fclairamb/solidping/server/internal/handlers/systemauditstreams"
	"github.com/fclairamb/solidping/server/internal/handlers/teams"
	"github.com/fclairamb/solidping/server/internal/handlers/telegramcb"
	"github.com/fclairamb/solidping/server/internal/handlers/testapi"
	"github.com/fclairamb/solidping/server/internal/handlers/tools"
	"github.com/fclairamb/solidping/server/internal/handlers/tracediag"
	"github.com/fclairamb/solidping/server/internal/handlers/twiliocb"
	"github.com/fclairamb/solidping/server/internal/handlers/uistate"
	"github.com/fclairamb/solidping/server/internal/handlers/unsubscribe"
	"github.com/fclairamb/solidping/server/internal/handlers/usernotifications"
	webpushhandler "github.com/fclairamb/solidping/server/internal/handlers/webpush"
	"github.com/fclairamb/solidping/server/internal/handlers/whatsappcb"
	"github.com/fclairamb/solidping/server/internal/handlers/workers"
	"github.com/fclairamb/solidping/server/internal/healthcheck"
	"github.com/fclairamb/solidping/server/internal/heartbeatpush"
	"github.com/fclairamb/solidping/server/internal/httpx"
	"github.com/fclairamb/solidping/server/internal/integrations/discord"
	"github.com/fclairamb/solidping/server/internal/integrations/freebox"
	integrationk8s "github.com/fclairamb/solidping/server/internal/integrations/kubernetes"
	"github.com/fclairamb/solidping/server/internal/integrations/msteams"
	"github.com/fclairamb/solidping/server/internal/integrations/slack"
	smssvc "github.com/fclairamb/solidping/server/internal/integrations/sms"
	"github.com/fclairamb/solidping/server/internal/integrations/tunnel"
	"github.com/fclairamb/solidping/server/internal/jmap"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
	"github.com/fclairamb/solidping/server/internal/jobs/jobsvc"
	"github.com/fclairamb/solidping/server/internal/jobs/jobtypes"
	"github.com/fclairamb/solidping/server/internal/jobs/jobworker"
	"github.com/fclairamb/solidping/server/internal/listingtask"
	"github.com/fclairamb/solidping/server/internal/maintenance"
	"github.com/fclairamb/solidping/server/internal/mcp"
	"github.com/fclairamb/solidping/server/internal/memlimit"
	"github.com/fclairamb/solidping/server/internal/middleware"
	"github.com/fclairamb/solidping/server/internal/notifications"
	"github.com/fclairamb/solidping/server/internal/notifier"
	"github.com/fclairamb/solidping/server/internal/oauth"
	"github.com/fclairamb/solidping/server/internal/plugintypes"
	"github.com/fclairamb/solidping/server/internal/profiler"
	"github.com/fclairamb/solidping/server/internal/prommetrics"
	"github.com/fclairamb/solidping/server/internal/realtime"
	"github.com/fclairamb/solidping/server/internal/regions"
	"github.com/fclairamb/solidping/server/internal/rewraptask"
	"github.com/fclairamb/solidping/server/internal/sealingswitch"
	"github.com/fclairamb/solidping/server/internal/securityheaders"
	"github.com/fclairamb/solidping/server/internal/signingring"
	"github.com/fclairamb/solidping/server/internal/statuspagecache"
	"github.com/fclairamb/solidping/server/internal/statuspagekiosk"
	"github.com/fclairamb/solidping/server/internal/statuspagelock"
	"github.com/fclairamb/solidping/server/internal/support"
	"github.com/fclairamb/solidping/server/internal/systemconfig"
	"github.com/fclairamb/solidping/server/internal/testruns"
	"github.com/fclairamb/solidping/server/internal/tlsedge"
	"github.com/fclairamb/solidping/server/internal/uptimereport"
	"github.com/fclairamb/solidping/server/internal/utils/clock"
	"github.com/fclairamb/solidping/server/internal/utils/passwords"
	"github.com/fclairamb/solidping/server/internal/version"
	webpushpkg "github.com/fclairamb/solidping/server/internal/webpush"
	"github.com/fclairamb/solidping/server/internal/workertasks"
	"github.com/fclairamb/solidping/server/test/testdata"
)

const (

	// Content type constants for static file serving.
	contentTypeCSS  = "text/css"
	contentTypeJS   = "application/javascript"
	contentTypeSVG  = "image/svg+xml"
	contentTypeHTML = "text/html"
	contentTypePNG  = "image/png"
	contentTypeICO  = "image/x-icon"
)

// dbTypeSQLiteMemory is the config value selecting the ephemeral in-memory
// SQLite backend — the database every server-level test runs against.
const dbTypeSQLiteMemory = "sqlite-memory"

// runModeTest is the RunMode value that gates the /test/* fixture routes and
// InitializeTestData — see SetupRoutes (spec 2026-08-23-07) and
// InitializeTestData below.
const runModeTest = "test"

// ErrUnsupportedDatabaseType is returned when an unsupported database type is specified.
var ErrUnsupportedDatabaseType = errors.New("unsupported database type")

//go:embed all:dash0res
var dash0Files embed.FS

//go:embed all:status0res
var status0Files embed.FS

//go:embed openapi/*
var openAPIFiles embed.FS

// Server is the HTTP server for the SolidPing application.
type Server struct {
	dbService db.Service
	// sysParams is dbService's sealing decorator for the secret system
	// parameters (spec 2026-11-25-04); kept for the startup sweep and warning.
	sysParams *sysparamseal.Service
	// signingKeyRing holds the session and link signing key rings (spec
	// 2026-12-20-02), installed on cfg.Auth.Keys and cfg.Auth.LinkKeys so every
	// signer and verifier reaches them through KeySource and LinkKeySource.
	signingKeyRing *signingring.Set
	// keyRing is the master key ring (current + previous keys) and masterKeys
	// the state of its re-wrap (spec 2026-12-20-01).
	keyRing    *credentials.KeyRing
	masterKeys masterKeyState
	// masterKeyRetryEvery overrides the re-wrap retry interval (tests).
	masterKeyRetryEvery time.Duration
	// rotatingNewFingerprint is the fingerprint of an encryption.key.new found
	// at start: data keys wrapped by it belong to a rotation in flight.
	rotatingNewFingerprint string
	jobSvc                 jobsvc.Service
	services               *services.Registry
	// aiChecks authors and repairs AI-written js checks (spec 2026-10-03-07).
	aiChecks *aichecks.Service
	// testRunLimiter is the admission control shared by every on-demand run
	// of this process: REST test runs, MCP probes and the AI authoring loop
	// (spec 2026-11-19-03).
	testRunLimiter *testruns.Limiter
	router         *httpx.Router
	// handler is s.router, optionally wrapped by compressionWrapper (see
	// SetupRoutes). It is the outermost handler: Server.Handler() and
	// handlerWithCustomDomains' fallthrough both serve this, never s.router
	// directly, so every caller gets compression on the same terms.
	handler http.Handler
	config  *config.Config
	// toolsOptions tune the public tools service (tests only: a fake DNS).
	toolsOptions []tools.Option
	// instanceSMSSender is the instance-level SMS sender; kept so the OVH
	// delivery callback can be registered once the config overlay is final.
	instanceSMSSender        smssvc.Sender
	authService              *auth.Service
	mcpHandler               *mcp.Handler
	profilerSrv              *profiler.Server
	jmapManager              *jmap.Manager
	slackSocketSupervisor    *slack.SlackSocketSupervisor
	discordGatewaySupervisor *discord.GatewaySupervisor
	rateLimiter              *middleware.RateLimiter // For the /api/mgmt/limits introspection handler
	realtimeHub              *realtime.Hub           // Live hint stream fan-out (nil when realtime disabled)
	// agentWS serves the private-location agent WebSocket. Kept so shutdown
	// can end its hijacked connections and wait for their disconnect events
	// (spec 2026-09-28-03 §4); nil until the routes are registered.
	agentWS            *agentws.Handler
	statusPagesService *statuspages.Service // Public status-page lookups for status0 OG-metadata injection
	customDomainCache  *customDomainCache   // host -> status-page resolution cache for custom-domain routing
	tlsEdge            *tlsedge.Edge        // in-server ACME/TLS listeners (nil unless acme.enabled)
	// heartbeatPush serves the embedded TCP/UDP beat listeners (spec
	// 2026-09-01-06). Non-nil once SetupRoutes has run, but binds nothing
	// unless heartbeat.tcp_listen / heartbeat.udp_listen are set.
	heartbeatPush *heartbeatpush.Server
	// securityHeaders renders the per-surface CSP / X-Frame-Options /
	// Referrer-Policy (spec 2026-09-25-28). Built in SetupRoutes; a nil
	// builder still renders the shipped defaults, so a test Server that never
	// ran SetupRoutes serves the same headers minus operator extras.
	securityHeaders *securityheaders.Builder
	// embedOrigins caches org slug -> statuspage.allowed_embed_origins for the
	// status-page shell. Nil-safe (no caching).
	embedOrigins *embedOriginsCache
	// status0HashesOnce / status0Hashes memoize the inline-script hashes of
	// the untouched embedded status0 shell (see status0ShellScriptHashes).
	status0HashesOnce sync.Once
	status0Hashes     []string
	status0FS         fs.FS // overridden in tests; nil means use the real embedded status0Files
	cancelCtx         context.CancelFunc
	workersWg         sync.WaitGroup // Tracks workers

	// headless makes this process run everything `serve` runs except what the
	// api role exposes to inbound traffic: no HTTP/TLS listener, no heartbeat
	// beat listeners, no Telegram webhook self-heal, no Slack Socket Mode or
	// Discord Gateway consumer. Set by `solidping mcp --stdio` (spec
	// 2026-09-26-05) through SetHeadless, before SetupRoutes.
	headless bool
	// ready is closed by Start once the startup job has run and the workers
	// are up, i.e. when the default org exists on a fresh database. Lazily
	// created so a test Server literal needs no constructor.
	readyOnce  sync.Once
	ready      chan struct{}
	readyClose sync.Once

	// dbFault latches the first structural database fault (the schema this
	// process needs is gone). Armed in Start to trigger a graceful shutdown:
	// no retry can bring a missing table back, and exiting lets the supervisor
	// restart us, which re-runs migrations and may fix it outright. Also flips
	// /api/mgmt/health to 503 for the shutdown window, so an orchestrator sees
	// the state even before the process is gone. See spec 2026-08-12-05.
	dbFault *dbfault.Latch
}

// NewServer creates a new HTTP server instance.
//
//nolint:funlen,cyclop // Server setup requires multiple service initializations
func NewServer(ctx context.Context, cfg *config.Config) (*Server, error) {
	var (
		dbService db.Service
		err       error
	)

	// Install the process-wide password-hashing policy from config. Parameters
	// are already validated by cfg.Validate() at startup, so a failure here is a
	// genuinely unknown algorithm and must abort (never silently fall back).
	pwPolicy, err := passwords.PolicyFromConfig(&cfg.Auth, passwordPolicyOptions(cfg)...)
	if err != nil {
		return nil, fmt.Errorf("failed to resolve password hashing policy: %w", err)
	}
	passwords.SetDefaultPolicy(pwPolicy)
	logSmallHostPasswordProfile(ctx, slog.Default(), pwPolicy)

	// Initialize database service based on configuration

	switch cfg.Database.Type {
	case "postgres":
		dbService, err = postgres.New(ctx, &postgres.Config{
			DSN:                cfg.Database.URL,
			Embedded:           false,
			LogSQL:             cfg.Database.LogSQL,
			RunMode:            cfg.RunMode,
			Reset:              cfg.Database.Reset,
			GuardMode:          migrationguard.Mode(cfg.Database.MigrationGuardMode),
			MaxOpenConns:       cfg.Database.MaxOpenConns,
			MaxIdleConns:       cfg.Database.MaxIdleConns,
			ConnMaxLifetime:    cfg.Database.ConnMaxLifetime,
			ConnMaxIdleTime:    cfg.Database.ConnMaxIdleTime,
			ReadTimeout:        cfg.Database.ReadTimeout,
			SlowQueryThreshold: cfg.Database.SlowQueryThreshold,
		})
		if err != nil {
			return nil, fmt.Errorf("failed to create PostgreSQL service: %w", err)
		}
	case "sqlite":
		dbService, err = sqlite.New(ctx, sqlite.Config{
			DataDir:            cfg.Database.Dir,
			InMemory:           false,
			LogSQL:             cfg.Database.LogSQL,
			RunMode:            cfg.RunMode,
			Reset:              cfg.Database.Reset,
			GuardMode:          migrationguard.Mode(cfg.Database.MigrationGuardMode),
			SlowQueryThreshold: cfg.Database.SlowQueryThreshold,
			QueryHooks:         cfg.Database.QueryHooks,
		})
		if err != nil {
			return nil, fmt.Errorf("failed to create SQLite service: %w", err)
		}
	case dbTypeSQLiteMemory:
		dbService, err = sqlite.New(ctx, sqlite.Config{
			InMemory:           true,
			LogSQL:             cfg.Database.LogSQL,
			GuardMode:          migrationguard.Mode(cfg.Database.MigrationGuardMode),
			SlowQueryThreshold: cfg.Database.SlowQueryThreshold,
			QueryHooks:         cfg.Database.QueryHooks,
		})
		if err != nil {
			return nil, fmt.Errorf("failed to create SQLite in-memory service: %w", err)
		}
	default:
		return nil, fmt.Errorf("%w: %s", ErrUnsupportedDatabaseType, cfg.Database.Type)
	}

	// Finish or undo a key file rotation a crash interrupted (spec
	// 2026-12-20-01), before anything reads the key file.
	if err = recoverGeneratedKeyFiles(ctx, &cfg.Encryption, dbService, masterkey.DefaultStaleNewAfter); err != nil {
		return nil, fmt.Errorf("recover master key files: %w", err)
	}

	// Create the master key file first when SP_ENCRYPTION_GENERATE_KEY asks for it.
	if err = ensureGeneratedMasterKey(ctx, &cfg.Encryption, dbService); err != nil {
		return nil, fmt.Errorf("init master key: %w", err)
	}

	// Seal the secret system parameters at rest (spec 2026-11-25-04). The
	// decorator is installed before anything else holds the service, so every
	// reader sees plaintext and every secret write is sealed. Installed even
	// without a master key: a sealed row must then fail loudly, never read as
	// missing.
	keyRing, err := LoadEncryptionKeyRing(cfg)
	if err != nil {
		return nil, fmt.Errorf("init system parameter encryption: load master keys: %w", err)
	}

	sysParams, err := BuildSystemParamSealer(cfg, dbService)
	if err != nil {
		return nil, fmt.Errorf("init system parameter encryption: %w", err)
	}
	// A direct-DB worker older than the first version that opens sealed org
	// parameters resolves `${param:…}` itself: keep them in plaintext while
	// one is live (spec 2026-11-28-01).
	sysParams.SetOrgSealGate(directWorkerOrgSealGate(dbService, version.Get().Version, time.Now))
	// The TLS storage assets behind in-server ACME stay in plaintext while a
	// live direct-DB worker cannot open sealed tls_storage rows.
	sysParams.SetTLSSealGate(directWorkerTLSSealGate(dbService, version.Get().Version, time.Now))
	dbService = sysParams

	signingKeyRing := NewSigningKeyRing(cfg, dbService)
	installSigningKeyRings(cfg, signingKeyRing)

	// Initialize services
	svcList := services.NewRegistry()
	svcList.Clock = clock.Real{}

	// One maintenance resolver for the whole process (issue #1615): every
	// incidents.Service below tags results and suppresses incidents through
	// it, and the maintenance-window write paths invalidate it, so a window
	// create/edit/delete reaches every ingest path on its NEXT result instead
	// of up to maintenance.CacheTTL later. Nil in tests — services then keep
	// the per-instance resolver incidents.NewService builds.
	svcList.MaintenanceResolver = maintenance.NewResolver(dbService, svcList.Clock)

	// svcList.EgressGuard (notification sender URLs, spec 2026-09-25-20) is
	// deliberately NOT built here: cfg.EgressAllowsPrivateTargets reads
	// cfg.Egress.AllowPrivateTargets, and the DB-stored egress.allow_private_targets
	// system parameter only overlays that field in InitializeSystemConfig,
	// which runs AFTER NewServer (see main.go). Building the guard this early
	// would permanently freeze it at the pre-overlay value — the same mistake
	// the check worker's own guard avoids by building itself inside Start(),
	// later still. installEgressGuard (called from InitializeSystemConfig) is
	// where this is actually built, exactly once, after the overlay has run.

	// Create check notifier based on database type — must be created before the
	// job service so its LISTEN channel can wake up GetJobWait immediately on
	// Postgres when a job is inserted via NOTIFY jobs.
	var connString string
	switch cfg.Database.Type {
	case "postgres":
		// lib/pq wants a Unix socket's directory, pgdriver its file: see postgres.ListenerDSN.
		connString = postgres.ListenerDSN(cfg.Database.URL)
	default:
		// SQLite and others will use LocalEventNotifier, connection string not needed
		connString = ""
	}

	eventNotifier, err := notifier.New(dbService.DB(), cfg.Database.Type, connString, slog.Default())
	if err != nil {
		return nil, fmt.Errorf("failed to create event notifier: %w", err)
	}
	svcList.EventNotifier = eventNotifier
	// Issue #1627: the maintenance resolver listens on the same event bus, so a
	// window write / membership move handled by another replica drops this
	// process's cached definitions too (and resyncs on reconnect).
	svcList.MaintenanceResolver.SetEventNotifier(ctx, eventNotifier)

	// Realtime hint publisher: write paths (results, incidents, jobs) publish
	// org-scoped dirty hints through it onto the notifier bus. Left nil when
	// the feature is disabled — every publish site is nil-safe.
	if cfg.Realtime.Enabled {
		svcList.Realtime = realtime.NewPublisher(ctx, eventNotifier, cfg.Realtime.FlushInterval, slog.Default())
	}

	// GetJobWait subscribes internally via notifier.Listen("job.created") on each
	// call (and Unlistens on return, so subscriptions do not leak), so no external
	// wakeup channel is needed here.
	jobService := jobsvc.NewService(dbService.DB(), dbService, eventNotifier, svcList.Realtime)
	svcList.Jobs = jobService

	checkJobService := checkjobsvc.NewService(dbService.DB(),
		checkjobsvc.WithLeaseMargin(cfg.Checkers.Lease.Margin),
		checkjobsvc.WithCheckTimeout(cfg.Server.Scheduling.CheckTimeout()),
	)
	svcList.CheckJobs = checkJobService
	svcList.WorkerTasks = workertasks.NewService(dbService.DB())
	// Claimable worker tasks are announced on the event bus (spec
	// 2026-12-19-01); every replica's watcher relays them to its workers.
	svcList.WorkerTasks.SetNotifier(eventNotifier)

	// No email to the seeded admin address, except on SaaS (issue #1726).
	email.SetDeploymentMode(cfg.Deployment.Mode)

	// Create email services
	// The sender resolves the effective email config (env over DB) on every
	// send, so a saved SMTP setting applies without a restart.
	emailSender := email.NewDynamicSender(&cfg.Email, func(ctx context.Context) (*config.EmailConfig, error) {
		return systemconfig.EffectiveEmailConfig(ctx, dbService, &cfg.Email)
	}, slog.Default())
	svcList.EmailSender = emailSender

	// The base URL is what makes the logo <img> in base.html absolute — the
	// same base DashboardURL / DocsURL are built from, so an email never mixes
	// two origins. It is resolved LATE (per render) rather than captured here:
	// the systemconfig overlay that applies SP_BASE_URL and the DB-stored
	// `server.base_url` parameter runs after this wiring, so capturing the
	// value now would pin every email to the pre-overlay default.
	emailFormatter, err := email.NewFormatter(
		email.WithBaseURLFunc(func() string { return cfg.Server.BaseURL }),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to create email formatter: %w", err)
	}
	svcList.EmailFormatter = emailFormatter

	// Credentials encryption service. The master key comes from env (or a
	// file mount) — never persisted server-side. With no key configured,
	// .Enabled() is false and write paths fall back to plaintext storage.
	credSvc, err := BuildCredentialsService(cfg, dbService)
	if err != nil {
		return nil, fmt.Errorf("init credentials service: %w", err)
	}
	svcList.Credentials = credSvc
	// One-time links of the auth emails are sealed in the email job's config
	// (spec 2026-12-18-14): system DEK for org-less jobs, org DEK otherwise.
	svcList.JobSecrets = credentials.NewJobSecrets(credSvc, sysParams.Sealer())

	if !credSvc.Enabled() {
		// Plaintext-fallback warning at startup so an unconfigured prod
		// install can be spotted in logs.
		//
		//nolint:sloglint // startup-only, no request context
		slog.Warn("credentials encryption disabled — secrets stored in plaintext",
			"how_to_fix", "set SP_ENCRYPTION_MASTER_KEY (or SP_ENCRYPTION_MASTER_KEY_FILE)")
	}

	// Wire the freebox_line checker's connection resolver. The resolver
	// owns the DB lookup + app_token decrypt so the checker package stays
	// importable from unit tests without a live database. Mirrors the
	// checkjs.ResolveChecker indirection pattern set up by the registry.
	checkfreeboxline.SetConnectionResolver(newFreeboxConnectionResolver(dbService, credSvc, cfg))

	// Wire the kubernetes checker's clientset resolver. Same indirection: the
	// resolver owns the DB lookup + credential decrypt (via the integrations
	// kubernetes package's single chokepoint) so the checker package stays
	// importable from unit tests without a live database or cluster.
	// In-cluster mode reads this pod's own service-account token, so it is
	// an operator opt-in (SP_K8S_ALLOW_IN_CLUSTER, spec 2026-10-16-05).
	integrationk8s.SetAllowInCluster(cfg.Kubernetes.AllowInCluster)

	checkkubernetes.SetClientsetResolver(newKubernetesClientsetResolver(dbService, credSvc, cfg))

	// Wire the tunnel resolver used by tunnel-capable checks (`tunnelCheckUid`
	// in their config): ssh and socks5 hops, chained. Same indirection again:
	// it owns the check lookups + credential decrypt so the checkers only ever
	// consume a dialer from their context.
	tunnel.SetResolver(tunnel.NewResolver(dbService, credSvc, cfg.EnvRefAllowed))

	// Initialize Sentry error tracking
	if sentryErr := initSentry(cfg.Sentry); sentryErr != nil {
		return nil, fmt.Errorf("failed to initialize Sentry: %w", sentryErr)
	}

	// Entitlements service. Defaults are deployment-mode dependent
	// (self-hosted caps SSO; SaaS caps check rate). Stale-after of zero
	// disables billing-service stale fallback — fine for both deployment
	// modes today, the billing integration can flip it later via system
	// parameters.
	entitlementsService := entitlementsapi.NewService(
		dbService, entitlementsapi.DefaultsFor(cfg.Deployment.Mode), 0,
		entitlementsapi.WithRunawayCaps(
			cfg.Entitlements.SMSRunawayPerHour, cfg.Entitlements.CallRunawayPerHour,
		),
		entitlementsapi.WithWhatsAppRunawayCap(cfg.Entitlements.WhatsAppRunawayPerHour),
		entitlementsapi.WithTelegramRunawayCap(cfg.Entitlements.TelegramRunawayPerHour),
		// Instance-SPEND guards. Unlike the per-org caps above, these two apply
		// only to sends made on the server's own SMS credentials: they exist to
		// bound this instance's bill, and a bring-your-own send is billed to the
		// customer's own account.
		entitlementsapi.WithInstanceSMSGuards(
			cfg.SMS.ResolvedGlobalRunawayPerHour(), cfg.SMS.AllowedCountryCodes(),
		),
		// Repeated allow-list refusals from one org: tell an operator.
		entitlementsapi.WithSMSProbingNotifier(smsProbingNotifier(dbService)),
	)
	svcList.Entitlements = entitlementsService

	// The check write path, exposed to background jobs that must delete a
	// check the way a user's DELETE does. Registered HERE rather than in
	// SetupRoutes because a worker-only process runs the job scheduler and
	// never builds a router — the demo cleanup sweep must work there too
	// (spec 2026-09-06-02).
	checksSvc := checks.NewService(
		dbService, svcList.EventNotifier, credSvc, entitlementsService)
	// Issue #1627: a check moved into/out of a group re-resolves its
	// maintenance windows on the next probe.
	checksSvc.SetMaintenanceCacheInvalidator(svcList.MaintenanceResolver)
	checksSvc.SetDeploymentMode(cfg.Deployment.Mode)
	checksSvc.SetActivationResolver(checkerdef.NewLiveActivationResolver(cfg))
	checksSvc.SetEnvRefAllow(cfg.EnvRefAllowed)
	checksSvc.SetLocalSocketAllowlist(cfg.Checkers.UnixSocketPaths)
	checksSvc.SetDockerSocketAllowlist(cfg.Checkers.DockerSocketPaths)
	checksSvc.SetTaskCanceler(svcList.WorkerTasks)
	// The demo cleanup and private-location monitor deletes notify like a
	// user's DELETE does (spec 2026-10-08-02).
	backgroundIncidents := incidents.NewService(dbService, jobService, svcList.Clock, svcList.Realtime)
	// Issue #1615: share the process-wide resolver so window writes reach this
	// path immediately.
	backgroundIncidents.SetMaintenanceResolver(svcList.MaintenanceResolver)
	// Those deletes resolve incidents, so they must also close the status-page
	// entries hanging off them. No subscriber notifier: the egress guard it
	// needs is only built later, in InitializeSystemConfig.
	backgroundPublications := incidentpublications.NewService(dbService, svcList.Clock, svcList.Realtime)
	backgroundPublications.SetJobsService(jobService)
	backgroundIncidents.SetPublicationHook(backgroundPublications)
	checksSvc.SetCheckDeletedIncidentNotifier(backgroundIncidents)
	// The A2A sender and the a2a_task_poll job record the AI agent's replies
	// on the incident timeline (spec 2026-10-18-02).
	svcList.A2AComments = backgroundIncidents
	svcList.Checks = checksSvc
	svcList.PrivateLocationMonitors = checksSvc
	aiChecksSvc := buildAIChecks(cfg, dbService, checksSvc, entitlementsService, credSvc, svcList)

	// Instance-level SMS/voice providers, built ONCE here and shared by every
	// org that has not brought its own account. A misconfiguration (unknown
	// provider, bad region, unreachable OVH endpoint) must surface as a startup
	// error rather than as a failed page during the first incident.
	instanceSMSSender, err := smssvc.NewInstanceSender(ctx, &cfg.SMS)
	if err != nil {
		return nil, fmt.Errorf("build instance SMS sender: %w", err)
	}

	instanceVoiceCaller, err := smssvc.NewInstanceVoiceCaller(&cfg.Voice)
	if err != nil {
		return nil, fmt.Errorf("build instance voice caller: %w", err)
	}

	svcList.SMS = smssvc.NewResolver(
		dbService, credSvc, instanceSMSSender, instanceVoiceCaller, cfg.SMS.Sender,
	)

	// Create auth service. The entitlements service gates SSO membership
	// caps inside JoinOrgViaLogin (every OAuth/SAML/LDAP callback) and inside
	// autoJoinMatchingOrgs.
	authService := auth.NewService(dbService, cfg.Auth, cfg, jobService, entitlementsService)
	authService.SetCredentialsEncryption(credSvc.Enabled())
	authService.SetJobSecrets(svcList.JobSecrets)
	// TOTP seeds are sealed with the same system DEK when a master key is
	// configured; nil/disabled keeps the legacy base32 plaintext at rest.
	authService.SetSystemSealer(sysParams.Sealer())
	// PAT revocations are broadcast so every replica evicts its cache.
	authService.SetEventNotifier(ctx, eventNotifier)

	// Register file storage backends. Idempotent — safe to call once at startup.
	localfs.Register()
	s3fs.Register()

	// The VAPID keys for Web Push are not loaded here: they live in
	// app_settings, which does not exist before the migrations. Initialize
	// loads them (InitializeWebPush).

	// One limiter for every on-demand run of the process (spec 2026-11-19-03).
	testRunLimiter := testruns.New()
	aiChecksSvc.SetRunLimiter(testRunLimiter)

	server := &Server{
		dbService:              dbService,
		sysParams:              sysParams,
		signingKeyRing:         signingKeyRing,
		keyRing:                keyRing,
		rotatingNewFingerprint: newKeyFileFingerprint(&cfg.Encryption),
		jobSvc:                 jobService,
		services:               svcList,
		aiChecks:               aiChecksSvc,
		testRunLimiter:         testRunLimiter,
		config:                 cfg,
		instanceSMSSender:      instanceSMSSender,
		authService:            authService,
		profilerSrv:            profiler.New(&cfg.Profiler),
		customDomainCache:      newCustomDomainCache(customDomainCacheTTL),
		embedOrigins:           newEmbedOriginsCache(embedOriginsCacheTTL),
		dbFault:                dbfault.NewLatch(slog.Default()),
	}

	return server, nil
}

// registerSubsystemMetrics wires the A2 subsystem-size collector to the live
// services (DEK cache, event listeners) and rate limiter. Reads are taken at
// scrape time via closures, so the collector holds no copies and costs nothing
// at idle. Guards each source for nil so a partially-initialized server (or a
// future role that skips a subsystem) degrades to 0 rather than panicking.
func (s *Server) registerSubsystemMetrics(reg prometheus.Registerer) {
	sizes := prommetrics.SubsystemSizes{}

	if s.services != nil {
		if cred := s.services.Credentials; cred != nil {
			sizes.DEKCacheEntries = cred.DEKCacheLen
		}
		if ev := s.services.EventNotifier; ev != nil {
			sizes.EventListeners = func() int { return notifier.ListenerCount(ev) }
		}
	}
	if s.rateLimiter != nil {
		sizes.RateLimitEntries = s.rateLimiter.EntryCount
	}

	prommetrics.RegisterSubsystems(reg, sizes)
}

// deviceConsentRequestsPerMinute is the per-caller allowance for the RFC 8628
// consent endpoints. A human approving a device login makes a handful of
// requests; anything beyond this is someone walking the user-code space.
const deviceConsentRequestsPerMinute = 20

// deviceConsentRateLimitConfig derives a much stricter limiter config from the
// server's own, keeping deployment-specific knobs (trusted proxy hops, token
// bucket keying) while collapsing the allowance. RateQueue is left at zero so
// an over-eager caller is rejected outright rather than parked in a waiting
// room, and the concurrency limiter is disabled (the global one already
// applies).
func deviceConsentRateLimitConfig(base config.RateLimitConfig) config.RateLimitConfig {
	return config.RateLimitConfig{
		RequestsPerMinute: deviceConsentRequestsPerMinute,
		Burst:             deviceConsentRequestsPerMinute / 2,
		TrustedProxies:    base.TrustedProxies,
		TokenBucketsPerIP: base.TokenBucketsPerIP,
	}
}

// toolsRunsPerMinute is the per-IP allowance for POST /api/v1/tools/run (spec
// 2026-10-14-02). Each run makes a request to a third party on a visitor's
// behalf, so the budget is small: it keeps port scanning through us slow.
const toolsRunsPerMinute = 10

// toolsRateLimitConfig derives the tools limiter from the server's own,
// keeping the trusted proxy hops. Burst equals the minute's allowance, so the
// 11th run inside a minute is refused. TokenBucketsPerIP stays 0: the route
// is anonymous, so a made-up bearer must not buy a fresh bucket.
func toolsRateLimitConfig(base config.RateLimitConfig) config.RateLimitConfig {
	return config.RateLimitConfig{
		RequestsPerMinute: toolsRunsPerMinute,
		Burst:             toolsRunsPerMinute,
		TrustedProxies:    base.TrustedProxies,
	}
}

// testRunsPerMinute is the per-org allowance for POST
// /api/v1/orgs/:org/checks/test-run (spec 2026-11-18-01). Fixed, not
// plan-based. Counted by the shared testruns.Limiter (spec 2026-11-19-03).
const testRunsPerMinute = testruns.RunsPerMinute

// toolsRegion is the region reported on tool runs: the node's, else the
// check worker's.
func (s *Server) toolsRegion() string {
	if s.config.Node.Region != "" {
		return s.config.Node.Region
	}

	return s.config.Server.CheckWorker.Region
}

// reportRequestsPerMinute is the per-IP allowance for POST /api/mgmt/report
// (spec 2026-09-25-26). The endpoint is deliberately anonymous (no auth, no
// org required) and sits outside limitedPrefix (it's under /api/mgmt, not
// /api/v1/), so without a dedicated limiter it has no rate limit at all —
// repeated multipart posts could fill storage and spam the wired GitHub repo
// token indefinitely. Submitting an in-app bug report is a human action, not
// a polling client, so this is deliberately much stricter than the general
// per-IP budget.
const reportRequestsPerMinute = 5

// reportRateLimitConfig derives the /api/mgmt/report limiter from the
// server's own, keeping deployment-specific knobs (trusted proxy hops) while
// collapsing the allowance. Burst is a little above one minute's allowance so
// a user who double-submits (e.g. retries after a slow upload) isn't
// immediately punished. RateQueue is left at zero so an over-eager caller is
// rejected outright (429) rather than parked in a waiting room.
func reportRateLimitConfig(base config.RateLimitConfig) config.RateLimitConfig {
	return config.RateLimitConfig{
		RequestsPerMinute: reportRequestsPerMinute,
		Burst:             10,
		TrustedProxies:    base.TrustedProxies,
	}
}

// fakeAPIRequestsPerMinute bounds the public /fake self-test fixture (spec
// 2026-08-23-07). Unlike the dashboard, /fake has no legitimate
// high-frequency caller pattern — a check pointed at it polls at most every
// few seconds — and its delay/slowResponse params can each hold a connection
// open for seconds, so it gets its own, much stricter limiter than the
// general per-IP budget rather than riding on dashboard-sized traffic
// assumptions.
const fakeAPIRequestsPerMinute = 60

// fakeAPIRateLimitConfig derives the /fake limiter from the server's own,
// keeping deployment-specific knobs (trusted proxy hops) while collapsing the
// allowance and adding a small per-IP concurrency cap — MaxConcurrent matters
// here specifically because slowResponse/delay hold the connection, unlike
// the device-consent limiter above. RateQueue and ConcurrencyQueue are left
// at zero so an over-eager caller is rejected outright (429) rather than
// parked in a waiting room, which would only prolong the connection-holding
// it exists to bound.
func fakeAPIRateLimitConfig(base config.RateLimitConfig) config.RateLimitConfig {
	return config.RateLimitConfig{
		RequestsPerMinute: fakeAPIRequestsPerMinute,
		Burst:             fakeAPIRequestsPerMinute / 5,
		MaxConcurrent:     5,
		TrustedProxies:    base.TrustedProxies,
	}
}

// apnsRelayRequestsPerMinute leaves room for a self-hosted server that pages a
// whole team at once.
const apnsRelayRequestsPerMinute = 120

// apnsRelayRateLimitConfig derives the push relay's per-IP limiter from the
// server's own.
func apnsRelayRateLimitConfig(base config.RateLimitConfig) config.RateLimitConfig {
	return config.RateLimitConfig{
		RequestsPerMinute: apnsRelayRequestsPerMinute,
		Burst:             apnsRelayRequestsPerMinute,
		TrustedProxies:    base.TrustedProxies,
	}
}

// buildMainGroup installs the process-wide middleware chain and returns the
// root group every route below hangs off.
//
// It is a function of its own so the order is testable: this is the SINGLE
// place the global chain is defined, and internal/app's Sentry chain test
// drives a panicking route through this very call rather than through a
// hand-copied imitation of it. Reorder anything here and that test moves.
//
// Order is load-bearing (spec 2026-08-20-10). Recoverer sits:
//   - inside SentryMiddleware, so the panic reports on the request hub carrying
//     the user/org RequireAuth attached, and is reported exactly once;
//   - inside logging + HTTPMetrics, so a panicking handler is logged and
//     counted as an ordinary 500 instead of dropping the connection;
//   - inside timeoutMW, which runs the handler on its OWN goroutine —
//     recover() only catches panics on the goroutine it runs on, so a recoverer
//     above the timeout would let every handler panic take the whole process
//     down.
func (s *Server) buildMainGroup(ctx context.Context, router *httpx.Router) *httpx.Group {
	rateLimiter := middleware.NewRateLimiter(s.config.Server.RateLimiting, ctx)
	s.rateLimiter = rateLimiter

	// ctx for RequestTimeout is taken from each request's context inside the
	// middleware closure, not threaded through here; the contextcheck linter
	// can't see that.
	timeoutMW := middleware.RequestTimeout(s.config.Server.MaxRequestDuration)

	return router.Use(
		s.corsMiddleware,
		middleware.SentryMiddleware(),
		s.loggingMiddleware,
		middleware.HTTPMetrics,
		timeoutMW,
		middleware.Recoverer,
		rateLimiter.RateLimit,
		rateLimiter.ConcurrencyLimit,
		// Capture-only: parks the client address and user agent on the context
		// for the audit trail (spec 2026-08-21-09). It emits nothing — audit
		// events are minted by the services that perform the change. Placed
		// last so it runs for every request, including the unauthenticated
		// login attempts whose source IP matters most.
		middleware.AuditRequestMeta,
	)
}

// SetupRoutes builds the HTTP router and registers every handler. It must
// be called after InitializeSystemConfig so handlers see the post-overlay
// config (e.g. PasskeyService deriving its RP ID from cfg.Server.BaseURL,
// which the system-parameters table can override at runtime).
//
//nolint:funlen,cyclop // Route registration function naturally grows with new routes
func (s *Server) SetupRoutes(ctx context.Context) {
	// Install the process-wide product-analytics client (spec 2026-08-02-08).
	// Done here rather than in NewServer because SetupRoutes runs *after*
	// InitializeSystemConfig, so DB-stored posthog.* parameters are already
	// overlaid onto cfg. When PostHog is not configured this installs a genuine
	// no-op: no client, no goroutine, no network.
	// Apply the audit-trail knobs (spec 2026-08-21-09) before any route
	// exists, so no request can be served with the default settings while the
	// operator's `audit.capture_ip: false` is still in flight. Like the
	// analytics client below, this runs after InitializeSystemConfig so
	// DB-stored parameters have already been overlaid onto cfg.
	audit.SetCaptureIP(s.config.Audit.CaptureIP)
	audit.ConfigureDefaultFolder(
		time.Duration(s.config.Audit.FailedLoginFoldWindowMinutes)*time.Minute,
		s.config.Audit.FailedLoginMaxPerOrgPerHour,
	)

	analytics.SetDefault(analytics.New(s.config.PostHog))
	if analytics.Default().Enabled() {
		slog.InfoContext(ctx, "Product analytics enabled", "host", s.config.PostHog.ResolvedHost())
	}

	// Derive the Telegram bot username and webhook secret the operator did not
	// have to supply. SYNCHRONOUS and here on purpose: it WRITES cfg.Telegram,
	// which every handler below reads concurrently, so it must complete before
	// a single route exists — doing it from the async bootstrapTelegram
	// goroutine would be a real data race. It also has to precede that
	// goroutine's setWebhook, or Telegram could end up holding a secret no pod
	// in the fleet knows. No-op unless Telegram is configured.
	resolveTelegramSettings(ctx, s.dbService, s.config)

	// Security headers for the HTML surfaces (spec 2026-09-25-28). After
	// InitializeSystemConfig for the same reason as the analytics client
	// above: headers.csp_extra_sources and posthog.host may come from the
	// database.
	s.setupSecurityHeaders(ctx)

	router := httpx.New()
	mainGroup := s.buildMainGroup(ctx, router)

	// API routes
	api := mainGroup.NewGroup("/api/v1")
	api.OPTIONS("/*path", func(_ http.ResponseWriter, req *http.Request) error {
		slog.InfoContext(req.Context(), "OPTIONS request", "path", req.URL.Path)
		return nil
	})

	// Create auth handler and middleware
	authHandler := auth.NewHandler(s.authService, s.config)
	passkeyService := auth.NewPasskeyService(s.authService, s.dbService)
	passkeyHandler := auth.NewPasskeyHandler(passkeyService, base.NewHandlerBase(s.config))
	authMiddleware := middleware.NewAuthMiddleware(s.authService, s.dbService, s.config)

	// Root-level auth routes (public, no authentication required)
	rootAuth := api.NewGroup("/auth")
	rootAuth.POST("/login", authHandler.Login)
	rootAuth.POST("/refresh", authHandler.Refresh)
	rootAuth.POST("/register", authHandler.Register)
	rootAuth.POST("/resend-confirmation", authHandler.ResendConfirmation)
	rootAuth.POST("/confirm-registration", authHandler.ConfirmRegistration)
	rootAuth.POST("/request-password-reset", authHandler.RequestPasswordReset)
	rootAuth.POST("/reset-password", authHandler.ResetPassword)
	rootAuth.GET("/invite/:token", authHandler.GetInviteInfo)
	// Optional authentication (spec 2026-10-16-06): an invitation for an
	// existing account is accepted only by that account, so a credential, when
	// presented, must be validated; a new invitee has none.
	rootAuth.POST("/accept-invite", authMiddleware.AuthIfPresented(authHandler.AcceptInvite))
	rootAuth.POST("/2fa/verify", authHandler.Verify2FA)
	rootAuth.POST("/2fa/recovery", authHandler.Recovery2FA)
	rootAuth.POST("/passkeys/login/begin", passkeyHandler.LoginBegin)
	rootAuth.POST("/passkeys/login/finish", passkeyHandler.LoginFinish)
	// Federated-login handoff (spec 2026-09-25-12): every provider callback
	// redirects to /d/auth/complete with a single-use code instead of the
	// session tokens, and the dashboard redeems it here. Public: the code
	// (32 random bytes, 60 s, single use) is the credential.
	rootAuth.POST("/handoff/exchange", authHandler.ExchangeHandoff)
	// Confirmation of a sign-in started by a mobile app (spec 2026-12-22-01).
	// Public: the credential is the HttpOnly cookie the provider callback set in
	// the browser that signed in.
	rootAuth.GET("/app-sign-in", authHandler.GetAppSignIn)
	rootAuth.POST("/app-sign-in/confirm", authHandler.ConfirmAppSignIn)
	rootAuth.POST("/app-sign-in/cancel", authHandler.CancelAppSignIn)

	// OAuth 2.0 Device Authorization Grant, RFC 8628 (spec 2026-08-08-02).
	// Both endpoints below are public: opening a request grants nothing until
	// a logged-in human approves it, and the token endpoint is guarded by the
	// device_code's 32 bytes of entropy plus its own slow_down interval — a
	// legitimate client polls it every few seconds for the request's TTL, so a
	// stricter per-IP limit would break the flow rather than protect it.
	rootAuth.POST("/device", authHandler.StartDeviceAuthorization)
	rootAuth.POST("/device/token", authHandler.PollDeviceToken)

	// Root-level auth routes (protected, authentication required)
	rootAuthProtected := rootAuth.Use(authMiddleware.RequireAuth)
	rootAuthProtected.POST("/logout", authHandler.Logout)
	rootAuthProtected.POST("/switch-org", authHandler.SwitchOrg)
	rootAuthProtected.GET("/me", authHandler.Me)
	rootAuthProtected.PATCH("/me", authHandler.UpdateMe)
	// Self-service GDPR rights: delete one's own account (art. 17) and
	// download one's personal data (art. 15/20).
	rootAuthProtected.DELETE("/me", authHandler.DeleteMe)
	rootAuthProtected.GET("/me/export", authHandler.ExportMe)
	// Authenticated password rotation (and the SSO-only "set a password"
	// case). The unauthenticated /reset-password above stays for the
	// forgotten-password flow; this one needs no email round-trip.
	rootAuthProtected.POST("/change-password", authHandler.ChangePassword)
	rootAuthProtected.GET("/tokens", authHandler.GetAllUserTokens)
	rootAuthProtected.POST("/2fa/setup", authHandler.Setup2FA)
	rootAuthProtected.POST("/2fa/confirm", authHandler.Confirm2FA)
	rootAuthProtected.DELETE("/2fa", authHandler.Disable2FA)
	// Static /tokens/current is registered ahead of the /tokens/:tokenUid param
	// route; chi matches the static segment first (as with
	// /passkeys/register/begin vs /passkeys/:uid). It revokes the caller's own
	// grant (Claims.RefreshUID) — the bearer-only self-revocation for a client
	// that no longer holds its refresh token.
	rootAuthProtected.DELETE("/tokens/current", authHandler.RevokeCurrentToken)
	rootAuthProtected.DELETE("/tokens/:tokenUid", authHandler.RevokeToken)
	rootAuthProtected.POST("/passkeys/register/begin", passkeyHandler.RegisterBegin)
	rootAuthProtected.POST("/passkeys/register/finish", passkeyHandler.RegisterFinish)
	// The passkey step-up of the org two-factor requirement (spec
	// 2026-12-20-02): a session opened without the member's passkey proves it.
	rootAuthProtected.POST("/passkeys/step-up/begin", passkeyHandler.StepUpBegin)
	rootAuthProtected.POST("/passkeys/step-up/finish", passkeyHandler.StepUpFinish)
	rootAuthProtected.GET("/passkeys", passkeyHandler.List)
	rootAuthProtected.PATCH("/passkeys/:uid", passkeyHandler.Rename)
	rootAuthProtected.DELETE("/passkeys/:uid", passkeyHandler.Delete)
	// Device-authorization consent (RFC 8628 §3.3). Unlike the two public
	// device endpoints, these are keyed by the SHORT user code — the
	// brute-forceable surface — so they get a dedicated, much stricter
	// instance of the same rate-limit middleware on top of the global one.
	deviceConsentLimiter := middleware.NewRateLimiter(deviceConsentRateLimitConfig(s.config.Server.RateLimiting), ctx)
	deviceConsent := rootAuthProtected.Use(deviceConsentLimiter.RateLimit)
	deviceConsent.GET("/device/consent", authHandler.GetDeviceConsent)
	deviceConsent.POST("/device/consent", authHandler.RespondToDeviceConsent)

	rootAuthProtected.POST("/membership-requests", authHandler.CreateMembershipRequestHandler)
	rootAuthProtected.GET("/membership-requests", authHandler.ListOwnMembershipRequestsHandler)
	rootAuthProtected.DELETE("/membership-requests/:uid", authHandler.CancelMembershipRequestHandler)

	// Per-user UI preferences (spec 2026-08-28-17). Deliberately NOT under
	// /orgs/:org: the entry belongs to the authenticated user, and the
	// organization it is about is part of the key. The key allowlist and the
	// value size cap live in the service, so the store cannot grow into a
	// general-purpose per-user blob dump.
	uiStateHandler := uistate.NewHandler(uistate.NewService(s.dbService), s.config)
	meUIState := api.NewGroup("/me/ui-state").Use(authMiddleware.RequireAuth)
	meUIState.GET("/:key", uiStateHandler.Get)
	meUIState.PUT("/:key", uiStateHandler.Put)
	meUIState.DELETE("/:key", uiStateHandler.Delete)

	// orgGroup builds an org-scoped route group guarded by RequireAuth +
	// RequireOrgAccess. Every /orgs/:org/* group MUST be created through this
	// helper rather than api.NewGroup(...).Use(RequireAuth): org authorization
	// is then structural, so a new org route can't silently ship without the
	// membership check the way ~30 groups did before spec 2026-07-15-01 (a
	// cross-tenant leak — RequireAuth never reads :org, so any authenticated
	// user could read any other org's checks, incidents and member emails).
	//
	// Intentionally public /orgs/:org/* routes (status-page badges, the
	// magic-link incident ack, the realtime WS, the public status-page
	// subscribe) are registered directly on `api` and deliberately do NOT go
	// through here; the service-token entitlements group keeps its own
	// ServiceTokenBypass -> RequireAuth -> RequireOrgAccess chain.
	//
	// orgSlugRedirect runs FIRST in the chain: a request to an organization's
	// previous slug (after a rename) is answered with a permanent redirect to
	// the current slug before the token-scope check in AuthorizeOrgAccess can
	// turn it into a 403 (spec 2026-08-08-12).
	//
	// A handful of /orgs/:org/* groups cannot use this helper because they need
	// an extra gate (RequireOrgAdmin) or a different auth chain entirely (the
	// entitlements service-signature chain). Those MUST still list
	// orgSlugRedirect.Middleware first in their own Use(...) — forgetting it is
	// invisible in review and only ever breaks API/CLI clients holding an old
	// slug, since dash0's own SPA redirect masks it. That is not left to
	// discipline: TestEveryOrgScopedAPIRouteRedirectsOnAPreviousSlug walks the
	// real route table and fails on any org-scoped route that does not redirect
	// (the realtime WS is the single documented exception).
	orgSlugRedirect := middleware.NewOrgSlugRedirect(s.dbService)

	// orgGroupSelf is the org chain WITHOUT the read-only floor: authenticated
	// membership, nothing more. It exists for the handful of routes where a
	// `viewer` legitimately writes, because what it writes is only ever their
	// OWN row:
	//
	//   - /orgs/:org/users/me/*  — the member's own notification contacts,
	//     routes, verification round-trips and Telegram link. Nothing here
	//     touches anyone else's configuration. (Web push subscriptions arrive
	//     through the same notification-contact routes, so they need no entry
	//     of their own; /orgs/:org/webpush is GET-only.)
	//   - /orgs/:org/tokens      — the member's own PAT. The token authenticates
	//     AS the member, so it is bound by this very gate on every request it
	//     makes: a viewer can automate reading, and nothing more.
	//
	// The exemption is expressed here, at registration, rather than as a path
	// matcher inside the middleware: the exception is then visible in review
	// next to the routes it covers, and TestEveryOrgScopedWriteRouteRefusesViewers
	// enforces the boundary by walking the real route table.
	orgGroupSelf := func(path string) *httpx.Group {
		return api.NewGroup(path).
			Use(orgSlugRedirect.Middleware, authMiddleware.RequireAuth, authMiddleware.RequireOrgAccess)
	}

	// orgGroup adds RequireOrgWrite: every non-GET route registered through it
	// requires at least the `user` role, so the `viewer` role documented as
	// read-only actually is. Structural for the same reason the redirect above
	// is — a new org route cannot silently ship without the floor.
	orgGroup := func(path string) *httpx.Group {
		return orgGroupSelf(path).Use(authMiddleware.RequireOrgWrite)
	}

	// orgTeamGroup is orgGroup where a team right can stand in for the user
	// role (spec 2026-12-08-03): a viewer whose team has the edit right on a
	// check group writes there, and only there. Every route registered through
	// it checks the object it changes against the request's teamaccess.Scope
	// (checks create/update/delete/clone, check groups). Any other route stays
	// on orgGroup: TestViewerTeamRightRoutes lists the routes allowed here.
	orgTeamGroup := func(path string) *httpx.Group {
		return orgGroupSelf(path).Use(authMiddleware.RequireOrgWriteOrTeam)
	}

	// publicOrgAPI carries the previous-slug redirect for the intentionally
	// public /orgs/:org/... and /status-pages/:org/... routes, which bypass
	// orgGroup by design. These are exactly the URLs customers paste into
	// their own sites (status pages, SVG badges, the /embed/v1 widget's
	// summary endpoint), so they are the ones a rename must not break.
	publicOrgAPI := api.Use(orgSlugRedirect.Middleware, statusPageUnlockGrant, statusPageKioskGrant)

	// Org creation (protected). Any authenticated user may create an org; the
	// creator becomes its owner (spec 2026-08-08-11).
	orgsGroup := api.NewGroup("/orgs").Use(authMiddleware.RequireAuth)
	orgsGroup.POST("", authHandler.CreateOrg)

	// Org deletion — owner only, enforced server-side by RequireOrgOwner (an
	// admin is refused with the standard 403 shape, not merely denied the
	// button in the dashboard).
	orgOwnerGroup := api.NewGroup("/orgs/:org").
		Use(orgSlugRedirect.Middleware,
			authMiddleware.RequireAuth, authMiddleware.RequireOrgAccess, authMiddleware.RequireOrgOwner)
	orgOwnerGroup.DELETE("", authHandler.DeleteOrg)

	// Org profile (name / slug / logo) — owner only, same rationale as delete:
	// renaming the slug moves every URL of the organization (spec 2026-08-08-12).
	orgOwnerGroup.PATCH("", authHandler.UpdateOrgProfile)

	// Org-scoped token management (protected). orgGroupSelf, not orgGroup: a
	// PAT is the member's OWN credential and inherits their membership role,
	// so a viewer minting one gains nothing beyond automating the reads they
	// already have — every request that token makes still meets the write
	// floor.
	orgTokens := orgGroupSelf("/orgs/:org/tokens")
	orgTokens.GET("", authHandler.GetOrgTokens)
	orgTokens.POST("", authHandler.CreateToken)

	// Org invitations (protected, admin-only checked in handler)
	orgInvitations := orgGroup("/orgs/:org/invitations")
	orgInvitations.GET("", authHandler.ListInvitations)
	orgInvitations.POST("", authHandler.CreateInvitation)
	orgInvitations.DELETE("/:uid", authHandler.RevokeInvitation)

	// Org settings (protected, admin-only checked in handler)
	orgSettings := orgGroup("/orgs/:org/settings")
	orgSettings.GET("", authHandler.GetOrgSettings)
	orgSettings.PATCH("", authHandler.UpdateOrgSettings)

	// Org parameters (spec 2026-09-11-03) — org ADMIN only, structurally, the
	// same chain orgChecksAdmin uses. These are the values a config-as-code
	// manifest references as ${param:KEY}; a secret one is write-only, so there
	// is no route here that returns a stored secret value.
	orgParamsHandler := orgparams.NewHandler(orgparams.NewService(s.dbService), s.config)
	orgParams := api.NewGroup("/orgs/:org/parameters").
		Use(orgSlugRedirect.Middleware,
			authMiddleware.RequireAuth, authMiddleware.RequireOrgAccess, authMiddleware.RequireOrgAdmin)
	orgParams.GET("", orgParamsHandler.List)
	orgParams.GET("/:key", orgParamsHandler.Get)
	orgParams.PUT("/:key", orgParamsHandler.Set)
	orgParams.DELETE("/:key", orgParamsHandler.Delete)

	// Teams (spec 2026-12-08-03): named lists of members with rights on check
	// groups. Managing them is admin-only, like the parameters above; what a
	// team right lets a member do is enforced on the routes of orgTeamGroup.
	teamsHandler := teams.NewHandler(teams.NewService(s.dbService), s.config)
	orgTeams := api.NewGroup("/orgs/:org/teams").
		Use(orgSlugRedirect.Middleware,
			authMiddleware.RequireAuth, authMiddleware.RequireOrgAccess, authMiddleware.RequireOrgAdmin)
	orgTeams.GET("", teamsHandler.List)
	orgTeams.POST("", teamsHandler.Create)
	orgTeams.GET("/:team", teamsHandler.Get)
	orgTeams.PATCH("/:team", teamsHandler.Update)
	orgTeams.DELETE("/:team", teamsHandler.Delete)
	orgTeams.PUT("/:team/members/:userUid", teamsHandler.AddMember)
	orgTeams.DELETE("/:team/members/:userUid", teamsHandler.RemoveMember)
	orgTeams.PUT("/:team/links", teamsHandler.SetLink)
	orgTeams.DELETE("/:team/links/:entityType/:entityUid", teamsHandler.RemoveLink)

	// Org membership requests (protected, admin-only checked in handler)
	orgMembershipRequests := orgGroup("/orgs/:org/membership-requests")
	orgMembershipRequests.GET("", authHandler.ListOrgMembershipRequestsHandler)
	orgMembershipRequests.POST("/:uid/approve", authHandler.ApproveMembershipRequestHandler)
	orgMembershipRequests.POST("/:uid/reject", authHandler.RejectMembershipRequestHandler)

	// Sign-in provider routes (public): always mounted, gated per request on
	// the live SSO snapshot (spec 2026-11-25-02).
	s.mountSSORoutes(api)

	s.mountTelegramLoginRoutes(api)

	// Auth providers endpoint (public)
	providersHandler := auth.NewProvidersHandler(s.config, passkeyService.Enabled)
	providersHandler.SetLocalLoginResolver(s.authService.LocalLoginEnabled)
	api.GET("/auth/providers", providersHandler.ListProviders)

	// Public, unauthenticated config blob the SPA reads at boot (spec
	// 2026-08-02-08). Non-secret values only — see the publicconfig package doc.
	publicConfigHandler := publicconfig.NewHandler(s.config)
	api.GET("/config", publicConfigHandler.GetConfig)

	// Check types service (constructed early so MCP can use it too).
	//
	// This resolver answers the metadata endpoints (what the dashboard and MCP
	// list_check_types render). ENFORCEMENT at execution time lives elsewhere:
	// checkworker.newCheckWorker builds its own resolver from the same
	// cfg.Checkers and installs it with checkjs.SetTypeEnabled — an org-aware
	// gate that reads the job's org off the execution context — because this route
	// setup is never reached by a standalone agent process. Same constructor,
	// same pure input, so the two cannot diverge — keep them in step.
	activationResolver := checkerdef.NewLiveActivationResolver(s.config)
	checkTypesService := checktypes.NewService(activationResolver, s.config.Server.BaseURL)

	// MCP endpoint (auth via PAT token, org derived from token)
	s.mcpHandler = mcp.NewHandler(
		s.dbService, s.services.EventNotifier, s.jobSvc, checkTypesService,
		s.services.Credentials, s.services.Entitlements, s.services.Realtime,
		s.config,
	)
	s.mcpHandler.SetScriptRunner(s.aiChecks.Runner())
	s.mcpHandler.SetProbeLimiter(s.testRunLimiter)
	// Issue #1615: the MCP surface builds its own incidents.Service and
	// maintenance-window service — share the process-wide resolver with both
	// so window writes reach it and MCP-created windows invalidate it.
	s.mcpHandler.SetMaintenanceResolver(s.services.MaintenanceResolver)
	s.mcpHandler.SetMaintenanceCacheInvalidator(s.services.MaintenanceResolver)
	mcpGroup := api.NewGroup("/mcp")
	// GET is deliberately outside RequireMCPAuth: a browser opening the
	// endpoint has no token and gets a helpful redirect to the dashboard MCP
	// page, while an MCP client probing with Accept: text/event-stream gets
	// the spec-mandated 405 (we don't serve server-initiated SSE streams).
	mcpGroup.GET("", s.mcpHandler.HandleGet)
	mcpAuthed := mcpGroup.Use(authMiddleware.RequireMCPAuth)
	// POST is behind the same RequireMCPAuth, with one hole punched in it:
	// a credential-free `initialize` / `notifications/initialized` is served
	// so MCP directories can introspect the server (spec 2026-09-16-15).
	// Every other method — tools/list, resources/list, every tools/call —
	// still answers 401 NO_TOKEN. See mcp.AllowAnonymousHandshake.
	mcpGroup.Use(mcp.AllowAnonymousHandshake(authMiddleware.RequireMCPAuth)).
		POST("", s.mcpHandler.Handle)
	mcpAuthed.DELETE("", s.mcpHandler.HandleDelete)
	// Static MCP server card for directories that cannot introspect the
	// OAuth-gated endpoint (Smithery). Public by design, served on every host.
	mainGroup.GET(mcp.ServerCardPath, s.mcpHandler.HandleServerCard)

	// OAuth 2.1 authorization server for the MCP resource (spec
	// 2026-06-20-03). Discovery docs are served at the site root where MCP
	// clients expect them; the flow endpoints live under /api/v1/oauth so the
	// existing per-IP rate limiter (limitedPrefix = /api/v1/) covers them.
	oauthService := oauth.NewService(s.dbService, s.authService, s.config)
	oauthHandler := oauth.NewHandler(oauthService, s.config)
	mainGroup.GET(oauth.PathProtectedResourceMetadata, oauthHandler.ProtectedResourceMetadata)
	mainGroup.GET(oauth.PathAuthorizationServerMetadata, oauthHandler.AuthorizationServerMetadata)
	mainGroup.GET(oauth.PathOpenIDConfiguration, oauthHandler.AuthorizationServerMetadata)
	mainGroup.GET(oauth.PathJWKS, oauthHandler.JWKS)
	oauthGroup := api.NewGroup("/oauth")
	oauthGroup.GET("/authorize", oauthHandler.Authorize)
	oauthGroup.POST("/authorize", oauthHandler.ApproveAuthorize)
	oauthGroup.POST("/token", oauthHandler.Token)
	oauthGroup.POST("/register", oauthHandler.Register)
	oauthGroup.POST("/revoke", oauthHandler.Revoke)

	// Job routes. GET/DELETE are membership-gated; POST additionally requires
	// org admin and only accepts allowlisted job types (spec 2026-08-15-04).
	// The route table itself lives in the handler so the tests exercise this
	// exact wiring rather than a parallel copy of it.
	jobHandler := jobs.NewHandler(s.jobSvc)
	jobHandler.RegisterRoutes(api, jobs.RouteMiddleware{
		Shared: []httpx.Middleware{
			orgSlugRedirect.Middleware, authMiddleware.RequireAuth, authMiddleware.RequireOrgAccess,
			// Canceling a job is a write; a viewer may list and read one, and
			// RequireOrgWrite passes GET through untouched.
			authMiddleware.RequireOrgWrite,
		},
		CreateOnly: []httpx.Middleware{authMiddleware.RequireOrgAdmin},
	})

	// Admin Jobs observability (spec 2026-06-15-05). Read-only views over the
	// background-jobs queue and the check-schedule (check_jobs) table. Org
	// endpoints require org admin; /system endpoints require super admin.
	checkJobsSvc := checkjobs.NewService(s.dbService.DB())
	checkJobsHandler := checkjobs.NewHandler(checkJobsSvc, s.config)
	jobsAdminSvc := jobsadmin.NewService(s.dbService.DB())
	jobsAdminHandler := jobsadmin.NewHandler(jobsAdminSvc, s.config)

	orgJobsAdmin := api.NewGroup("/orgs/:org").
		Use(orgSlugRedirect.Middleware,
			authMiddleware.RequireAuth, authMiddleware.RequireOrgAccess, authMiddleware.RequireOrgAdmin)
	orgJobsAdmin.GET("/jobs/stats", checkJobsHandler.Stats)
	orgJobsAdmin.GET("/admin/jobs", jobsAdminHandler.ListOrgJobs)
	orgJobsAdmin.GET("/admin/jobs/:uid", jobsAdminHandler.GetOrgJob)
	orgJobsAdmin.GET("/admin/jobs/:uid/chain", jobsAdminHandler.GetOrgJobChain)
	orgJobsAdmin.GET("/check-jobs", checkJobsHandler.ListCheckJobs)
	orgJobsAdmin.GET("/check-jobs/:uid", checkJobsHandler.GetCheckJob)

	systemJobsGroup := api.NewGroup("/system").
		Use(authMiddleware.RequireAuth, authMiddleware.RequireSuperAdmin)
	systemJobsGroup.GET("/jobs/stats", checkJobsHandler.SystemStats)
	systemJobsGroup.GET("/jobs", jobsAdminHandler.ListSystemJobs)
	systemJobsGroup.GET("/jobs/:uid", jobsAdminHandler.GetSystemJob)
	systemJobsGroup.GET("/jobs/:uid/chain", jobsAdminHandler.GetSystemJobChain)
	systemJobsGroup.GET("/check-jobs", checkJobsHandler.ListSystemCheckJobs)
	systemJobsGroup.GET("/check-jobs/:uid", checkJobsHandler.GetSystemCheckJob)

	// Server-wide audit streams (spec 2026-12-16-07): read-only status and a
	// retry, super admin only. Configured by the environment.
	systemAuditStreams := systemauditstreams.NewHandler(systemauditstreams.NewService(s.dbService), s.config)
	systemJobsGroup.GET("/audit-streams", systemAuditStreams.List)
	systemJobsGroup.POST("/audit-streams/:sink/retry", systemAuditStreams.Retry)

	// Public check tools (spec 2026-10-14-02): anonymous "run a check once"
	// for www.solidping.io/tools. 404 unless tools.enabled. Its own strict
	// per-IP limiter (10/min) on top of the global one; the handler adds the
	// daily cap, and the service the egress guard (always enforcing), the
	// concurrency cap and the per-target cache.
	toolsLimiter := middleware.NewRateLimiter(toolsRateLimitConfig(s.config.Server.RateLimiting), ctx)
	toolsHandler := tools.NewHandler(s.config, tools.NewService(tools.Params{
		DeniedHosts: s.config.ToolsDeniedHosts(),
		Region:      s.toolsRegion(),
	}, s.toolsOptions...), toolsLimiter.ExtractIP)
	api.NewGroup("/tools").Use(toolsLimiter.RateLimitRoute).POST("/run", toolsHandler.Run)

	// Check types routes
	checkTypesHandler := checktypes.NewHandler(checkTypesService, s.config)
	api.GET("/check-types", checkTypesHandler.ListServerCheckTypes)                          // Public, no auth
	api.GET("/check-types/samples", checkTypesHandler.ListSampleConfigs)                     // Public, no auth
	api.GET("/check-types/vendor-status/catalog", checkTypesHandler.ListVendorStatusCatalog) // Public, no auth
	checkTypesHandler.SetEgressGuard(func() *egress.Guard { return s.services.EgressGuard })
	// Generated JSON Schemas for each check type's `config` object — public and
	// auth-free like /check-types, because they describe this build rather than
	// any organization's data. Read-only, and DESCRIPTIVE ONLY: validation stays
	// with the Go Validate() reached through /checks/validate (spec 2026-09-22-02).
	api.GET("/checks/schema", checkTypesHandler.ListConfigSchemas)
	api.GET("/checks/schema/:type", checkTypesHandler.GetConfigSchema)
	orgCheckTypes := orgGroup("/orgs/:org/check-types")
	orgCheckTypes.GET("", checkTypesHandler.ListOrgCheckTypes)
	// The schema of a server type, or of a plugin type this org's agents
	// reported (spec 2026-10-17-05 §18). Org-scoped, unlike /checks/schema.
	orgCheckTypes.GET("/:type/schema", checkTypesHandler.GetOrgConfigSchema)
	checkTypesHandler.SetOrgPluginTypes(plugintypes.New(s.dbService.DB()))

	// Check routes (authentication required)
	checksService := checks.NewService(
		s.dbService, s.services.EventNotifier, s.services.Credentials, s.services.Entitlements)
	// Issue #1627: a check moved into/out of a group re-resolves its
	// maintenance windows on the next probe.
	checksService.SetMaintenanceCacheInvalidator(s.services.MaintenanceResolver)
	checksService.SetDeploymentMode(s.config.Deployment.Mode)
	checksService.SetActivationResolver(activationResolver)
	checksService.SetEnvRefAllow(s.config.EnvRefAllowed)
	checksService.SetLocalSocketAllowlist(s.config.Checkers.UnixSocketPaths)
	checksService.SetDockerSocketAllowlist(s.config.Checkers.DockerSocketPaths)
	checksService.SetTaskCanceler(s.services.WorkerTasks)
	// Sharing check templates (spec 2026-12-17-32): the operator switch, and
	// the egress policy a template URL is fetched under (installed after
	// NewServer, hence the provider).
	checksService.SetTemplateSharing(s.config.TemplateSharing())
	checksService.SetEgressGuard(func() *egress.Guard { return s.services.EgressGuard })
	checksHandler := checks.NewHandler(checksService, s.config)
	orgChecks := orgGroup("/orgs/:org/checks")
	// The routes a team right opens to a viewer (spec 2026-12-08-03).
	orgTeamChecks := orgTeamGroup("/orgs/:org/checks")
	orgTeamChecks.GET("", checksHandler.ListChecks)
	// Aggregate counters for the org dashboard (spec 2026-08-02-06). Registered
	// here, ahead of the "/:checkUid" routes below, so the literal "stats"
	// segment is never captured as a check UID.
	orgChecks.GET("/stats", checksHandler.GetCheckStats)
	// One row per check with a failed run (spec 2026-12-24-01), here for the
	// same reason.
	orgChecks.GET("/recent-failures", checksHandler.GetRecentFailures)
	orgTeamChecks.POST("", checksHandler.CreateCheck)
	// A literal segment, ahead of the "/:checkUid" routes (spec 2026-12-17-30).
	orgTeamChecks.POST("/from-template", checksHandler.CreateCheckFromTemplate)
	// Components of a vendor status page, for the check form. Behind the same
	// global rate limiter as /checks/validate (neither has a dedicated one).
	orgChecks.POST("/vendor-status/components", checkTypesHandler.ListVendorStatusComponents)
	// Bulk update: one PATCH body applied to many checks (spec 2026-11-05-01).
	orgChecks.PATCH("", checksHandler.BulkUpdateChecks)
	// Bulk delete: a list of check UIDs, per-check skips.
	orgChecks.DELETE("", checksHandler.BulkDeleteChecks)
	// Bulk "Switch to automatic placement" (spec 2026-09-25-06). A literal
	// segment, registered ahead of the "/:checkUid" routes. Deprecated by the
	// bulk PATCH above, removed after 2026-12-15.
	orgChecks.POST("/auto-placement", checksHandler.SwitchToAutoPlacement)

	// Config-as-code surface (export/import/apply) is admin-only: import and
	// apply mutate the whole check set, and apply can delete-by-absence.
	// Export is gated alongside them (it was RequireAuth-only — a latent gap;
	// see specs/todos/2026-06-20-05-config-as-code.md). Apply is the reconcile
	// sibling of import with dry-run/prune/deletion-cap guardrails.
	orgChecksAdmin := api.NewGroup("/orgs/:org/checks").
		Use(orgSlugRedirect.Middleware,
			authMiddleware.RequireAuth, authMiddleware.RequireOrgAccess, authMiddleware.RequireOrgAdmin)
	orgChecksAdmin.GET("/export", checksHandler.ExportChecks)

	// Browser-sealed check secrets (spec 2026-11-08-01). The recipients are
	// public keys: any org member who edits checks reads them. The list of
	// checks a `required` org still has to fix is for admins.
	orgGroup("/orgs/:org/sealing-recipients").GET("", checksHandler.SealingRecipients)
	orgSealingAdmin := api.NewGroup("/orgs/:org/sealing").
		Use(orgSlugRedirect.Middleware,
			authMiddleware.RequireAuth, authMiddleware.RequireOrgAccess, authMiddleware.RequireOrgAdmin)
	orgSealingAdmin.GET("/noncompliant-checks", checksHandler.NonCompliantChecks)
	orgSealingAdmin.GET("/reseal-checks", checksHandler.ResealChecks)
	// Peer re-wrap (spec 2026-11-10-03): an agent that can open a flagged
	// blob re-seals it for the current recipients; the server relays
	// ciphertext only.
	orgSealingAdmin.POST("/rewrap", checksHandler.StartRewrap)
	orgSealingAdmin.GET("/rewrap", checksHandler.RewrapStatus)
	orgChecksAdmin.POST("/import", checksHandler.ImportChecks)
	// Apply reconciles every kind (checks, channels, maintenance windows,
	// status pages — spec 2026-11-21-01). `/checks/apply` keeps working; the
	// kind-neutral alias is POST /orgs/:org/apply. The service behind it is
	// wired once the later-built services exist (see manifestApplyHandler below).
	manifestApplyHandler := manifestapply.NewHandler(s.config)
	orgChecksAdmin.POST("/apply", manifestApplyHandler.Apply)
	orgManifestAdmin := api.NewGroup("/orgs/:org").
		Use(orgSlugRedirect.Middleware,
			authMiddleware.RequireAuth, authMiddleware.RequireOrgAccess, authMiddleware.RequireOrgAdmin)
	orgManifestAdmin.POST("/apply", manifestApplyHandler.Apply)
	orgManifestAdmin.GET("/export", manifestApplyHandler.Export)

	// Third-party importers (Gatus / Better Stack / Uptime Kuma) convert a
	// foreign config into the canonical export document and then reuse the very
	// same ApplyChecks path above — no second import pipeline.
	importersHandler := importers.NewHandler(checksService, s.config)
	importersHandler.RegisterRoutes(orgChecksAdmin)

	// /checks/validate is registered on the READ-level chain (spec
	// 2026-09-11-04): posting a whole config-as-code document to it writes
	// nothing, and a CI job that only asks "is this file valid?" must not need
	// a write-capable token. The single-check form of the same route keeps the
	// write floor, enforced inline in the handler (which answers with
	// middleware.ViewerWriteMessage, so TestEveryOrgScopedWriteRouteRefusesViewers
	// still recognizes the gate), and `?plan=true` needs admin.
	//
	// Import, apply and export are deliberately NOT relaxed: they mutate, and
	// apply can delete by absence.
	orgGroupSelf("/orgs/:org/checks").POST("/validate", checksHandler.ValidateCheck)
	// AI authoring of js checks (spec 2026-10-03-07): literal segments,
	// registered ahead of the "/:checkUid" routes. 404 when no AI provider
	// is configured.
	aiChecksHandler := aichecksapi.NewHandler(s.aiChecks, s.dbService, s.config)
	orgChecks.POST("/ai/contract", aiChecksHandler.Contract)
	orgChecks.POST("/ai/generate", aiChecksHandler.Generate)
	// Test run of an unsaved check (spec 2026-11-17-04): runs once, stores
	// and notifies nothing. A literal segment, ahead of "/:checkUid"; a write
	// route, so orgGroup's floor refuses viewers.
	// Per-org limits (specs 2026-11-18-01, 2026-11-19-03): the handler applies
	// s.testRunLimiter's runs-per-minute allowance and concurrency caps, the
	// same per-org budget the MCP probes spend. It runs after
	// RequireOrgAccess and RequireOrgWrite, so a viewer still gets 403.
	testRunHandler := checktestrun.NewHandlerWithLimiter(s.aiChecks.Runner(), s.config, s.testRunLimiter)
	orgChecks.POST("/test-run", testRunHandler.TestRun)
	// The allowedHosts a js script needs (spec 2026-12-17-33): nothing runs.
	orgChecks.POST("/js/allowed-hosts", testRunHandler.SuggestAllowedHosts)
	orgTeamChecks.GET("/:checkUid", checksHandler.GetCheck)
	orgChecks.PUT("/:slug", checksHandler.UpsertCheck)
	orgTeamChecks.PATCH("/:checkUid", checksHandler.UpdateCheck)
	orgTeamChecks.DELETE("/:checkUid", checksHandler.DeleteCheck)
	orgTeamChecks.POST("/:checkUid/clone", checksHandler.CloneCheck)
	// Check templates (spec 2026-12-17-30): save a check as a template, and
	// create a check from one.
	orgTeamChecks.POST("/:checkUid/template", checksHandler.SaveAsTemplate)
	// Keep linked checks in sync with their template (spec 2026-12-17-31):
	// list them, plan and apply an update, detach one.
	orgChecks.GET("/:checkUid/template/linked", checksHandler.ListTemplateLinkedChecks)
	orgTeamChecks.POST("/:checkUid/template/propagate", checksHandler.PropagateTemplate)
	orgTeamChecks.DELETE("/:checkUid/template-link", checksHandler.DetachTemplateLink)
	// Share a template by link (spec 2026-12-17-32): the download of its
	// document (any member, any visibility), its visibility (admin; `listed`
	// is checked against super admin in the handler), the public read and
	// list (no auth, CORS open), and the resolve of a template address or a
	// pasted document for review.
	orgChecks.GET("/:checkUid/template/document", checksHandler.DownloadTemplateDocument)
	api.NewGroup("/orgs/:org/checks").
		Use(orgSlugRedirect.Middleware,
			authMiddleware.RequireAuth, authMiddleware.RequireOrgAccess, authMiddleware.RequireOrgAdmin).
		PUT("/:checkUid/template/visibility", checksHandler.SetTemplateVisibility)
	publicOrgAPI.GET("/orgs/:org/check-templates/:slug", checksHandler.GetSharedTemplate)
	api.GET("/check-templates", checksHandler.ListSharedTemplates)
	orgTeamGroup("/orgs/:org/check-templates").POST("/resolve", checksHandler.ResolveTemplate)
	// Heartbeat-only: mints a fresh ping token, invalidating every existing
	// ping URL immediately (400 for non-heartbeat checks).
	orgChecks.POST("/:checkUid/rotate-token", checksHandler.RotateHeartbeatToken)

	// Check version history (spec 2026-10-03-06): list, read, diff, restore,
	// and the decision on proposed versions.
	orgChecks.GET("/:checkUid/versions", checksHandler.ListCheckVersions)
	orgChecks.GET("/:checkUid/versions/:version", checksHandler.GetCheckVersion)
	orgChecks.GET("/:checkUid/versions/:version/diff", checksHandler.DiffCheckVersion)
	orgChecks.POST("/:checkUid/versions/:version/restore", checksHandler.RestoreCheckVersion)
	orgChecks.POST("/:checkUid/versions/:version/approve", checksHandler.ApproveCheckVersion)
	orgChecks.POST("/:checkUid/versions/:version/reject", checksHandler.RejectCheckVersion)

	// Network discovery routes. Registered through orgGroup (rather than a
	// bare api.NewGroup, as before spec 2026-09-16-09) so the viewer-role
	// write floor (RequireOrgWrite) applies structurally here too, same as
	// every other org route — the in-handler isAdmin() checks on the write
	// endpoints stay on top of it unchanged.
	discoverySvc := discovery.NewService(s.dbService.DB(), s.dbService, checksService)
	// A check with discovery on lists what its target holds, as worker tasks
	// of the check (spec 2026-12-19-02).
	listingServer := listingtask.Register(listingtask.Deps{
		DB:          s.dbService,
		Tasks:       s.services.WorkerTasks,
		Agents:      regions.NewService(s.dbService),
		Credentials: s.services.Credentials,
		// Promoted checks follow their source (spec 2026-12-19-03).
		Updater: checksService,
		// A source with autoCreate on creates its checks (spec 2026-12-22-01).
		Promoter: discoverySvc,
		// LAN listings draw the daily address entitlement (spec 2026-12-19-05).
		Quota: lanAddressQuota(s.services.Entitlements),
	})
	discoverySvc.SetListings(listingServer)
	rewrapServer := rewraptask.Register(rewraptask.Deps{DB: s.dbService, Tasks: s.services.WorkerTasks})
	checksService.SetRewrapper(rewrapServer)

	discoveryHandler := discovery.NewHandler(discoverySvc, s.config)
	orgDiscovery := orgGroup("/orgs/:org/discovery")
	discoveryHandler.RegisterRoutes(orgDiscovery)
	discoveryHandler.RegisterCheckRoutes(orgGroup("/orgs/:org/checks"))

	// Label autocomplete routes
	labelsService := labels.NewService(s.dbService)
	labelsHandler := labels.NewHandler(labelsService, s.config)
	orgLabels := orgGroup("/orgs/:org/labels")
	orgLabels.GET("", labelsHandler.ListLabels)

	// Region routes
	regionsService := regionshandler.NewService(s.dbService)
	regionsHandler := regionshandler.NewHandler(regionsService, s.config)
	api.GET("/regions", regionsHandler.ListGlobalRegions) // Public, no auth
	orgRegions := orgGroup("/orgs/:org/regions")
	orgRegions.GET("", regionsHandler.ListOrgRegions)
	// Default regions of an org (spec 2026-12-14-01): org admin only.
	orgRegionsAdmin := api.NewGroup("/orgs/:org/regions/defaults").
		Use(orgSlugRedirect.Middleware,
			authMiddleware.RequireAuth, authMiddleware.RequireOrgAccess, authMiddleware.RequireOrgAdmin)
	orgRegionsAdmin.GET("", regionsHandler.GetOrgDefaultRegions)
	orgRegionsAdmin.PUT("", regionsHandler.SetOrgDefaultRegions)

	// Check group routes (authentication required)
	checkGroupsService := checkgroups.NewService(s.dbService)
	// Issue #1627: a group move/delete changes which maintenance windows cover
	// its member checks.
	checkGroupsService.SetMaintenanceCacheInvalidator(s.services.MaintenanceResolver)
	checkGroupsHandler := checkgroups.NewHandler(checkGroupsService, s.config)
	orgCheckGroups := orgTeamGroup("/orgs/:org/check-groups")
	orgCheckGroups.GET("", checkGroupsHandler.ListCheckGroups)
	orgCheckGroups.POST("", checkGroupsHandler.CreateCheckGroup)
	orgCheckGroups.POST("/slug-suggestion", checkGroupsHandler.SuggestSlug)
	orgCheckGroups.GET("/:uid", checkGroupsHandler.GetCheckGroup)
	orgCheckGroups.PATCH("/:uid", checkGroupsHandler.UpdateCheckGroup)
	orgCheckGroups.DELETE("/:uid", checkGroupsHandler.DeleteCheckGroup)
	// The teams with a right on the group, its own and its parents' (spec
	// 2026-12-08-03). Readable by every member, so they know who edits what.
	orgCheckGroups.GET("/:uid/teams", checkGroupsHandler.ListCheckGroupTeams)

	// Severity routes (authentication required). Per-org channel-set
	// primitive consumed by escalation step fan-out — spec 2026-05-08-03.
	severitiesService := severities.NewService(s.dbService)
	severitiesHandler := severities.NewHandler(severitiesService, s.config)
	orgSeverities := orgGroup("/orgs/:org/severities")
	orgSeverities.GET("", severitiesHandler.ListSeverities)
	orgSeverities.POST("", severitiesHandler.CreateSeverity)
	orgSeverities.GET("/:uid", severitiesHandler.GetSeverity)
	orgSeverities.PATCH("/:uid", severitiesHandler.UpdateSeverity)
	orgSeverities.DELETE("/:uid", severitiesHandler.DeleteSeverity)

	// Check dependency routes (authentication required)
	depsService := checkdependencies.NewService(s.dbService, s.defaultCheckTimeout())
	depsHandler := checkdependencies.NewHandler(depsService, s.config)
	orgChecks.GET("/:check/dependencies", depsHandler.ListForCheck)
	orgChecks.POST("/:check/dependencies", depsHandler.Create)
	orgChecks.PATCH("/:check/dependencies/:uid", depsHandler.Update)
	orgChecks.DELETE("/:check/dependencies/:uid", depsHandler.Delete)
	orgDeps := orgGroup("/orgs/:org/dependencies")
	orgDeps.GET("", depsHandler.Graph)

	// Knowledge routes (spec 2026-12-11-11): the context and notes of the org,
	// a check group or a check. orgTeamGroup: a team with the edit right on a
	// group writes the knowledge of that group and its checks; the service
	// checks the scope, and only an admin writes the org's own knowledge.
	knowledgeHandler := knowledgehandlers.NewHandler(knowledgehandlers.NewService(s.dbService), s.config)
	orgKnowledge := orgTeamGroup("/orgs/:org/knowledge")
	orgKnowledge.GET("", knowledgeHandler.List)
	orgKnowledge.POST("", knowledgeHandler.Create)
	orgKnowledge.GET("/:uid", knowledgeHandler.Get)
	orgKnowledge.PATCH("/:uid", knowledgeHandler.Update)
	orgKnowledge.DELETE("/:uid", knowledgeHandler.Delete)
	orgKnowledge.GET("/:uid/versions", knowledgeHandler.Versions)
	orgKnowledge.POST("/:uid/revert", knowledgeHandler.Revert)
	// Spec 2026-12-11-12: a person who can edit the scope validates a note an
	// AI agent wrote; the runbook editor previews which checks a trigger matches.
	orgKnowledge.POST("/:uid/validate", knowledgeHandler.Validate)
	orgKnowledge.POST("/trigger-matches", knowledgeHandler.TriggerMatches)
	orgChecks.GET("/:check/context", knowledgeHandler.CheckContext)

	// Check-channel binding routes (authentication required). Same alias
	// pattern as the org-level integrations block: `/integrations` is canonical
	// going forward, `/channels` is the prior name (the notify role). The legacy
	// `/connections` path was dropped in PR-E.
	checkChannelsService := checkchannels.NewService(s.dbService)
	checkChannelsHandler := checkchannels.NewHandler(checkChannelsService, s.config)
	for _, suffix := range []string{"/integrations", "/channels"} {
		orgChecks.GET("/:check"+suffix, checkChannelsHandler.ListChannels)
		orgChecks.PUT("/:check"+suffix, checkChannelsHandler.SetChannels)
		orgChecks.POST("/:check"+suffix+"/:connection", checkChannelsHandler.AddChannel)
		orgChecks.DELETE("/:check"+suffix+"/:connection", checkChannelsHandler.RemoveConnection)
		orgChecks.GET("/:check"+suffix+"/:connection", checkChannelsHandler.GetConnectionSettings)
		orgChecks.PATCH("/:check"+suffix+"/:connection", checkChannelsHandler.UpdateConnectionSettings)
	}

	// Badge routes (public, no authentication required)
	badgesService := badges.NewService(s.dbService, s.config)
	badgesHandler := badges.NewHandler(badgesService, s.config)
	publicOrgAPI.GET("/orgs/:org/checks/:check/badges/:components", badgesHandler.GetBadge)

	// The status-page publication overlay (spec 2026-08-19-08) is built HERE,
	// ahead of every incidents.Service, because there are several of them —
	// the main one, the agent-workers one, heartbeat and email checks — and
	// each is a path real results arrive on. An instance without the hook
	// silently never auto-publishes, which is invisible until someone notices
	// their outage never reached the status page. One instance, wired into all
	// of them, is the only arrangement where that cannot happen by omission.
	statusSubscriberNotifier := statussubscribers.NewNotifier(
		s.dbService, s.services.EmailSender, s.services.EmailFormatter,
		s.config.Server.BaseURL, slog.Default(), s.services.Credentials, s.services.EgressGuard,
		s.config.Auth.LinkKeySource())

	incidentPublicationsService := incidentpublications.NewService(
		s.dbService, s.services.Clock, s.services.Realtime)
	incidentPublicationsService.SetSubscriberNotifier(statusSubscriberNotifier)
	incidentPublicationsService.SetJobsService(s.services.Jobs)
	incidentPublicationsService.SetScheduler(jobtypes.NewIncidentPublishScheduler(s.services.Jobs))

	// Heartbeat ingestion routes (public, token-based auth)
	heartbeatService := heartbeat.NewService(
		s.dbService, s.jobSvc, s.services.Realtime, incidentPublicationsService,
		s.defaultCheckTimeout())
	heartbeatService.SetPushTimestampWindow(s.config.Heartbeat.TimestampWindow)
	// Issue #1615: share the process-wide resolver so window writes reach the
	// heartbeat ingest on the next beat.
	heartbeatService.SetMaintenanceResolver(s.services.MaintenanceResolver)
	heartbeatHandler := heartbeat.NewHandler(heartbeatService, s.config)
	publicOrgAPI.POST("/heartbeat/:org/:identifier", heartbeatHandler.ReceiveHeartbeat)
	publicOrgAPI.GET("/heartbeat/:org/:identifier", heartbeatHandler.ReceiveHeartbeat)

	// The embedded push transports (spec 2026-09-01-06) are a second door into
	// the SAME heartbeatService, so a beat that arrives as a UDP datagram is
	// recorded exactly like one that arrives as an HTTPS request — same
	// maintenance tagging, same incident/recovery semantics, same configured
	// check timeout. Off unless an operator sets a listen address; opening the
	// ports on the Service / load balancer stays a deployment decision.
	s.heartbeatPush = heartbeatpush.NewServer(&s.config.Heartbeat, heartbeatService)

	// The HTTP edge-worker API (/workers/{register,heartbeat,claim-jobs,
	// submit-result}) was removed with spec 2026-07-16-02: it had no production
	// client and its auth was a plaintext spw_ bearer token stored verbatim.
	// Deported agents now connect outbound over the WebSocket agent transport,
	// which authenticates by Ed25519 signature and never persists a usable
	// credential. The claim/submit service logic lives on and is reused by that
	// handler; the in-process worker keeps talking to checkjobsvc directly.

	// Private locations (org-private regions) + deported agents admin API.
	// Org-admin only: minting an enrollment token grants the ability to run
	// checks inside the customer's network, and revoking an agent is
	// security-relevant.
	agentsAdminSvc := agentsadmin.NewService(s.dbService, s.services.Credentials, s.services.Entitlements)
	// Each private location owns a liveness monitor (spec 2026-09-25-05).
	agentsAdminSvc.SetLivenessMonitors(checksService)
	agentsAdminHandler := agentsadmin.NewHandler(agentsAdminSvc, s.config)
	orgAgentsAdmin := api.NewGroup("/orgs/:org").
		Use(orgSlugRedirect.Middleware,
			authMiddleware.RequireAuth, authMiddleware.RequireOrgAccess, authMiddleware.RequireOrgAdmin)
	orgAgentsAdmin.GET("/private-regions", agentsAdminHandler.ListPrivateRegions)
	orgAgentsAdmin.POST("/private-regions", agentsAdminHandler.CreatePrivateRegion)
	orgAgentsAdmin.PATCH("/private-regions/:slug", agentsAdminHandler.UpdatePrivateRegion)
	orgAgentsAdmin.DELETE("/private-regions/:slug", agentsAdminHandler.DeletePrivateRegion)
	orgAgentsAdmin.POST("/private-regions/:slug/liveness-monitor", agentsAdminHandler.EnableLivenessMonitor)
	// Shared region key (spec 2026-11-08-01 §2): only the public recipient.
	orgAgentsAdmin.PUT("/private-regions/:slug/region-key", agentsAdminHandler.SetRegionKey)
	orgAgentsAdmin.DELETE("/private-regions/:slug/region-key", agentsAdminHandler.DeleteRegionKey)
	orgAgentsAdmin.GET("/agent-enrollment-tokens", agentsAdminHandler.ListEnrollmentTokens)
	orgAgentsAdmin.POST("/agent-enrollment-tokens", agentsAdminHandler.MintEnrollmentToken)
	orgAgentsAdmin.DELETE("/agent-enrollment-tokens/:uid", agentsAdminHandler.DeleteEnrollmentToken)
	orgAgentsAdmin.GET("/agents", agentsAdminHandler.ListAgents)
	orgAgentsAdmin.PATCH("/agents/:uid", agentsAdminHandler.UpdateAgent)
	orgAgentsAdmin.DELETE("/agents/:uid", agentsAdminHandler.RevokeAgent)
	orgAgentsAdmin.POST("/agents/:uid/rotate-sealing-key", agentsAdminHandler.RotateSealingKey)

	// Files + attachments. Created HERE rather than next to the /files routes
	// below because three later blocks need them: the agent upload endpoint,
	// the agent-path incident pipeline, and the dashboard-path one.
	filesService := files.NewService(s.dbService, s.config)
	attachmentsService := attachments.NewService(filesService, s.dbService, s.config)

	// Deported-agent WebSocket transport (spec 2026-07-16-02). Registered
	// directly on `api` — it carries its own auth, performed BEFORE the
	// upgrade: a one-shot spe_ enrollment bearer on first connect, Ed25519
	// signed headers on every reconnect. The claim/submit service logic is the
	// same code the historical HTTP worker API used; incidents always process
	// server-side.
	// Deported agents submit their results through this service, so its
	// incident pipeline needs the publication hook just as much as the
	// in-process one does.
	agentWorkerIncidents := incidents.NewService(
		s.dbService, s.jobSvc, s.services.Clock, s.services.Realtime)
	agentWorkerIncidents.SetPublicationHook(incidentPublicationsService)
	agentWorkerIncidents.SetDefaultCheckTimeout(s.defaultCheckTimeout())
	// Issue #1615: share the process-wide resolver so window writes reach the
	// agent result ingest on the next result.
	agentWorkerIncidents.SetMaintenanceResolver(s.services.MaintenanceResolver)

	agentWorkersSvc := workers.NewService(
		s.dbService,
		s.services.CheckJobs,
		agentWorkerIncidents,
		scheduling.ParamsFromConfig(&s.config.Server.Scheduling),
	)
	agentWSHandler := agentws.NewHandler(
		s.config,
		s.dbService,
		s.services.CheckJobs,
		agentWorkersSvc,
		s.services.Entitlements,
		s.services.EventNotifier,
		s.services.Credentials,
		agentsAdminSvc.ResealRegion,
	)
	agentWSHandler.SetLivenessMonitors(checksService)
	// Agents claim worker tasks only on the server's signal (spec 2026-12-19-01).
	agentWSHandler.SetWorkerTasks(s.services.WorkerTasks)
	// Sealing key rotation (issue #1177 part B): the re-wrap of the blobs left
	// on the old key, and the admin's rotation request down the socket.
	agentWSHandler.SetRotationRewrapper(rewrapServer)
	agentsAdminSvc.SetRotationRequester(agentWSHandler)
	// Hybrid sealing keys (issue #1177 part C): the switch of per-agent
	// regions, evaluated on enrollments, rotations, revocations and hourly.
	sealingSwitch := sealingswitch.New(s.dbService, rewrapServer, s.services.Jobs, s.config.Server.BaseURL)
	agentWSHandler.SetRegionSwitcher(sealingSwitch)
	agentsAdminSvc.SetRegionSwitcher(sealingSwitch)
	s.services.SealingSwitch = sealingSwitch
	agentWSHandler.SetOutdatedNotifier(agentws.OutdatedNotifier{Jobs: s.services.Jobs, BaseURL: s.config.Server.BaseURL})
	api.GET("/agent/ws", agentWSHandler.Serve)
	// A device asks whether its code was approved, signed with its own key.
	api.POST("/agent/enroll-device", agentWSHandler.EnrollDevice)
	s.agentWS = agentWSHandler

	// Agent attachment upload (spec 2026-08-21-01) — the WS route's sibling,
	// and its counterpart: the socket is the JSON control channel, this is the
	// only way binary bytes get in. It carries the SAME Ed25519 signed-header
	// auth performed inline, so it is registered on `api` and never on an
	// authenticated group.
	agentAttachmentsHandler := attachments.NewHandler(attachmentsService, s.dbService, s.config)
	api.POST("/agent/attachments", agentAttachmentsHandler.Upload)

	// Worker tasks (spec 2026-10-22-02): the agent pulls multi-slice work over
	// signed HTTP, never the WebSocket. Same inline auth as the upload above.
	// The task state lives on the attachment rail, written by the server only.
	s.services.WorkerTasks.SetStateStore(attachmentsService)
	agenttasks.NewHandler(s.services.WorkerTasks, s.dbService, s.config).Register(api)

	// Release downloads for the agent self-update (spec 2026-12-01-05): a
	// signed GET answered with a 307 to the GitHub release asset. Same inline
	// auth as above, so the route is not an open redirector.
	agentreleases.NewHandler(
		s.config, s.dbService, agentcrypto.NewStoredNonceGuard(s.dbService, db.ErrAgentNonceReplayed),
	).Register(api)

	// The website crawl runs on worker tasks (spec 2026-10-22-03), for cloud
	// workers and agents alike: its result goes through the agents' submit
	// path, its report to the attachment rail.
	crawltask.Register(crawltask.Deps{
		DB:           s.dbService,
		Tasks:        s.services.WorkerTasks,
		Results:      agentWorkersSvc,
		Reports:      attachmentsService,
		Entitlements: s.services.Entitlements,
		SliceBudget:  scheduling.ParamsFromConfig(&s.config.Server.Scheduling).EffectiveBulkSliceBudget(),
	})

	agentWorkerIncidents.SetAttachmentStore(attachmentsService)

	// A check's screenshots on the check page (spec 2026-09-25-34): the listing
	// is read-level (viewers see captures like they see incidents), "Capture
	// now" is a write (orgGroup's RequireOrgWrite refuses viewers) and is rate
	// limited in the service, per check and per org, across replicas.
	checkScreenshotsHandler := checkscreenshots.NewHandler(
		checkscreenshots.NewService(s.dbService, attachmentsService, s.services.EventNotifier, s.services.Clock),
		s.config,
	)
	orgCheckScreenshots := orgGroup("/orgs/:org/checks/:checkUid/screenshots")
	orgCheckScreenshots.GET("", checkScreenshotsHandler.List)
	orgCheckScreenshots.POST("/capture", checkScreenshotsHandler.Capture)

	// Multi-step runs (spec 2026-10-03-03): the run in progress (read), its
	// cancellation (write: orgGroup refuses viewers) and the crawl reports.
	checkRunsHandler := checkruns.NewHandler(
		checkruns.NewService(s.dbService, attachmentsService, s.services.WorkerTasks), s.config)
	orgCheckRuns := orgGroup("/orgs/:org/checks/:checkUid")
	orgCheckRuns.GET("/run", checkRunsHandler.GetRun)
	orgCheckRuns.DELETE("/run", checkRunsHandler.CancelRun)
	orgCheckRuns.GET("/crawl-reports", checkRunsHandler.ListCrawlReports)

	// "Run now" (spec 2026-10-04-01): any check, once, in every region. An
	// action path, deliberately not a POST on /run (the multi-step run
	// resource, which a run-now request does not create). A write, rate
	// limited in the service.
	checkRunNowHandler := checkrunnow.NewHandler(
		checkrunnow.NewService(s.dbService, s.services.EventNotifier, s.services.Clock), s.config,
	)
	orgCheckRuns.POST("/run-now", checkRunNowHandler.RunNow)

	// …and its counterpart for DEPORTED agents (spec 2026-08-21-05): an agent
	// cannot put image bytes on the JSON socket, so a result that opens or reopens an
	// incident makes the pipeline ask that agent's live connection to upload the
	// capture it advertised. Wired only on the agent-path incident service —
	// the in-process worker already has the bytes in memory.
	agentWorkerIncidents.SetAgentUploadRequester(agentWSHandler)

	// Path diagnostics for DEPORTED agents (spec 2026-08-21-10). The trace has
	// to run on the agent — its route to the target is the one that failed, and
	// a sweep from this process would describe a path the probe never took — so
	// this dispatcher gets the agent sender and NO local resolver. A result from
	// a worker with no live connection here is simply not traced.
	agentTraceSettings := s.config.Checkers.TraceroutePolicy()
	agentWSHandler.SetTraceSettings(
		agentTraceSettings.Rounds, agentTraceSettings.Hops, agentTraceSettings.Budget)

	agentTraces := tracediag.New(agentTraceSettings, attachmentsService, slog.Default())
	agentTraces.SetAgentSender(agentWSHandler)
	agentWorkerIncidents.SetTraceRequester(agentTraces)

	// Results routes (authentication required)
	resultsService := results.NewService(s.dbService, s.config)
	resultsHandler := results.NewHandler(resultsService, s.config)
	orgResults := orgGroup("/orgs/:org/results")
	orgResults.GET("", resultsHandler.ListResults)

	// Per-check single result fetch (with fallback to covering aggregation)
	orgChecksResults := orgGroup("/orgs/:org/checks/:check/results")
	orgChecksResults.GET("/:uid", resultsHandler.GetResult)

	// Reset the history of a check before a date (issue #1211): org admins
	// only, structurally, like the other destructive check routes.
	orgChecksAdmin.DELETE("/:checkUid/results", resultsHandler.ResetHistory)

	// Per-check availability statistics (real per-period probe-ratio + incidents)
	availabilityService := availability.NewService(s.dbService, s.config)
	availabilityHandler := availability.NewHandler(availabilityService, s.config)
	orgChecksAvail := orgGroup("/orgs/:org/checks/:check/availability")
	orgChecksAvail.GET("", availabilityHandler.GetAvailability)
	// Bucketed availability for an ARBITRARY window (the chart's availability
	// strip). Deliberately a separate route rather than a mode on the one above:
	// that one speaks trailing-window calendar tokens with a tz and no from/to at
	// all, and is capped at 12 periods (spec 2026-08-26-10).
	orgChecksAvail.GET("/buckets", availabilityHandler.GetAvailabilityBuckets)
	// Org-level bucketed availability for several checks at once (the dashboard
	// glance card's 24h strips; spec 2026-11-09-02).
	orgGroup("/orgs/:org/availability").GET("/buckets", availabilityHandler.GetOrgAvailabilityBuckets)

	// Incidents routes (authentication required)
	incidentsService := incidents.NewService(s.dbService, s.jobSvc, s.services.Clock, s.services.Realtime)
	incidentsService.SetPublicationHook(incidentPublicationsService)
	incidentsService.SetDefaultCheckTimeout(s.defaultCheckTimeout())
	incidentsService.SetAttachmentStore(attachmentsService)
	// Issue #1615: share the process-wide resolver so window writes reach this
	// path immediately.
	incidentsService.SetMaintenanceResolver(s.services.MaintenanceResolver)
	incidentsHandler := incidents.NewHandler(incidentsService, s.config)
	orgIncidents := orgGroup("/orgs/:org/incidents")
	orgIncidents.GET("", incidentsHandler.ListIncidents)
	orgIncidents.POST("", incidentsHandler.DeclareIncident)
	// Registered before "/:uid" so "insights" is not read as an incident uid.
	orgIncidents.GET("/insights", incidentsHandler.GetInsights)
	orgIncidents.GET("/:uid", incidentsHandler.GetIncident)
	orgIncidents.GET("/:uid/context", knowledgeHandler.IncidentContext)
	orgIncidents.POST("/:uid/ack", incidentsHandler.AcknowledgeIncident)
	orgIncidents.POST("/:uid/unack", incidentsHandler.UnacknowledgeIncident)
	orgIncidents.POST("/:uid/snooze", incidentsHandler.SnoozeIncident)
	orgIncidents.POST("/:uid/unsnooze", incidentsHandler.UnsnoozeIncident)
	orgIncidents.POST("/:uid/resolve", incidentsHandler.ResolveIncident)
	orgIncidents.POST("/:uid/comments", incidentsHandler.AddComment)
	orgIncidents.POST("/:uid/targets", incidentsHandler.AddIncidentTargets)
	orgIncidents.DELETE("/:uid/targets/:targetUid", incidentsHandler.RemoveIncidentTarget)
	orgIncidents.PUT("/:uid/postmortem", incidentsHandler.UpdatePostmortem)
	orgIncidents.POST("/:uid/postmortem/draft", incidentsHandler.DraftPostmortem)

	// Magic-link ack — public route (the signed token authenticates).
	// Returns text/html so it renders in a browser opened from a mail client.
	publicOrgAPI.GET("/orgs/:org/incidents/:uid/ack", incidentsHandler.AcknowledgeIncidentByLink)

	// Per-recipient email unsubscribe (spec 2026-07-05-10, D4) — public,
	// top-level routes (not under /api/v1: these are browser pages and a
	// mail-client-submitted one-click POST, not JSON API calls). The signed
	// unsubscribe token authenticates; org is embedded in the token, not the
	// URL path, since a recipient's unsubscribe link has no other org
	// context to carry it in.
	unsubscribeService := unsubscribe.NewService(s.dbService, s.config.Auth.LinkKeySource())
	unsubscribeHandler := unsubscribe.NewHandler(unsubscribeService, s.config)
	mainGroup.POST("/unsubscribe", unsubscribeHandler.OneClickUnsubscribe)
	mainGroup.GET("/unsubscribe", unsubscribeHandler.ConfirmationPage)
	mainGroup.GET("/unsubscribe/undo", unsubscribeHandler.Undo)

	// Incident notifications read API (authentication required)
	incidentNotifService := incidentnotifications.NewService(s.dbService)
	incidentNotifHandler := incidentnotifications.NewHandler(incidentNotifService, s.config)
	orgIncidents.GET("/:uid/notifications", incidentNotifHandler.ListForIncident)
	orgIncidents.GET("/:uid/notifications/:notifUid", incidentNotifHandler.GetForIncident)
	orgGroup("/orgs/:org/users").
		GET("/:uid/notifications", incidentNotifHandler.ListForUser)
	orgGroup("/orgs/:org/me").
		GET("/notifications", incidentNotifHandler.ListForMe)
	// Org-level notification endpoints (flat, no incident required)
	orgNotifs := orgGroup("/orgs/:org/notifications")
	orgNotifs.GET("", incidentNotifHandler.ListByOrg)
	orgNotifs.GET("/:notifUid", incidentNotifHandler.GetByOrg)

	// On-call schedules (authentication required)
	onCallService := oncallschedules.NewService(s.dbService)
	onCallHandler := oncallschedules.NewHandler(onCallService, s.dbService, s.config)
	orgOnCall := orgGroup("/orgs/:org/on-call-schedules")
	orgOnCall.GET("", onCallHandler.ListSchedules)
	orgOnCall.POST("", onCallHandler.CreateSchedule)
	orgOnCall.GET("/:uid", onCallHandler.GetSchedule)
	orgOnCall.PATCH("/:uid", onCallHandler.UpdateSchedule)
	orgOnCall.DELETE("/:uid", onCallHandler.DeleteSchedule)
	orgOnCall.GET("/:uid/preview", onCallHandler.PreviewSchedule)
	orgOnCall.GET("/:uid/overrides", onCallHandler.ListOverrides)
	orgOnCall.POST("/:uid/overrides", onCallHandler.CreateOverride)
	orgOnCall.DELETE("/:uid/overrides/:overrideUid", onCallHandler.DeleteOverride)
	orgOnCall.POST("/:uid/ical-feed/enable", onCallHandler.EnableICalFeed)
	orgOnCall.POST("/:uid/ical-feed/disable", onCallHandler.DisableICalFeed)
	orgOnCall.POST("/:uid/ical-feed/rotate", onCallHandler.RotateICalFeed)

	// Public iCal feed — the secret in the URL authorizes access. No auth
	// middleware: clients are calendar apps that can't bear tokens.
	api.GET("/on-call-schedules/:secret/feed.ics", onCallHandler.ServeICalFeed)

	// Wire the on-call resolver into the escalation step job so
	// schedule-target steps can find who is paged at fire time. The
	// indirection avoids an import cycle between jobtypes and
	// oncallschedules; jobtypes only knows the function shape.
	jobtypes.SetOnCallResolver(func(
		ctx context.Context, _ *jobdef.JobContext, scheduleUID string, at time.Time,
	) (*models.User, error) {
		return onCallService.Resolve(ctx, scheduleUID, at)
	})

	// Escalation policies (authentication required)
	escalationService := escalationpolicies.NewService(s.dbService)
	escalationHandler := escalationpolicies.NewHandler(escalationService, s.config)
	orgEscalation := orgGroup("/orgs/:org/escalation-policies")
	orgEscalation.GET("", escalationHandler.ListPolicies)
	orgEscalation.POST("", escalationHandler.CreatePolicy)
	orgEscalation.GET("/:uid", escalationHandler.GetPolicy)
	orgEscalation.PATCH("/:uid", escalationHandler.UpdatePolicy)
	orgEscalation.DELETE("/:uid", escalationHandler.DeletePolicy)

	// User notification routes (authentication required)
	userNotifService := usernotifications.NewService(
		s.dbService, s.services.Credentials,
		// Instance-level WhatsApp credentials power the contact-verification
		// authentication template. Off by default; NewService keeps the feature
		// dark when the config is inactive.
		usernotifications.WithWhatsAppConfig(&s.config.WhatsApp),
		// Instance-level Telegram credentials power the connect-link flow. Off
		// by default; CreateTelegramLink refuses while the config is inactive.
		usernotifications.WithTelegramConfig(&s.config.Telegram),
		// The INSTANCE Discord bot DMs a `discord` contact, the way the instance
		// Telegram bot does — a DM contact needs no org integration. Off by
		// default; every Discord path refuses while the bot is unconfigured.
		usernotifications.WithDiscordConfig(&s.config.Discord),
		usernotifications.WithServerBaseURL(s.config.Server.BaseURL),
		// Two-mode SMS: the org's own Twilio integration when it has one, the
		// instance provider otherwise.
		usernotifications.WithSMSResolver(s.services.SMS),
		// Verification codes and the test button are outbound SMS on the same
		// bill as an escalation page, so the instance-spend guards apply to
		// them too — otherwise they would be the unguarded way to spend the
		// instance's money on a premium-rate destination.
		usernotifications.WithEntitlements(s.services.Entitlements),
		// A Discord link binds an identity that signs in, so it asks the same
		// re-authentication as a new TOTP or passkey (spec 2026-11-01-03).
		usernotifications.WithFactorReauthenticator(s.authService),
		// An email contact for another address confirms an emailed code, and
		// the owner is told when a contact is added (spec 2026-11-19-02).
		usernotifications.WithContactMailer(s.authService),
	)
	emailAdapter := usernotifications.NewEmailSenderAdapter(s.services.EmailSender, s.services.EmailFormatter)
	slackAdapter := usernotifications.NewSlackDMSenderAdapter()
	userNotifHandler := usernotifications.NewHandler(
		userNotifService, s.config, emailAdapter, slackAdapter, s.services.WebPushOptions,
	)
	// orgGroupSelf, not orgGroup: everything under users/me is the member's own
	// notification configuration. A viewer choosing where THEY get paged
	// changes nothing for anybody else.
	orgUserNotif := orgGroupSelf("/orgs/:org/users/me")
	orgUserNotif.GET("/notification-routes", userNotifHandler.ListRoutes)
	orgUserNotif.POST("/notification-contacts", userNotifHandler.CreateContact)
	orgUserNotif.PATCH("/notification-routes/:routeUid", userNotifHandler.PatchRoute)
	orgUserNotif.DELETE("/notification-contacts/:contactUid", userNotifHandler.DeleteContact)
	orgUserNotif.POST("/notification-routes/:routeUid/test", userNotifHandler.TestRoute)
	orgUserNotif.POST("/notification-contacts/:contactUid/verify", userNotifHandler.VerifyContact)
	orgUserNotif.POST("/notification-contacts/:contactUid/verify/confirm", userNotifHandler.ConfirmVerify)
	// Telegram connect link. Always registered (it answers a clean
	// VALIDATION_ERROR when the instance has no bot) so the dashboard gets a
	// meaningful message rather than a 404 it would have to guess about.
	orgUserNotif.POST("/telegram/link", userNotifHandler.CreateTelegramLink)
	// Discord DM contact. Two verified sources, and a typed snowflake is never
	// one of them (POST /notification-contacts rejects type=discord outright):
	// `connect` binds a Discord sign-in already on file, `link-start` sends
	// everyone else through the OAuth round trip. Always registered so a
	// dashboard on an instance without the bot gets a VALIDATION_ERROR it can
	// display rather than a 404 it would have to guess about.
	orgUserNotif.POST("/discord/connect", userNotifHandler.ConnectDiscord)
	orgUserNotif.POST("/discord/link-start", userNotifHandler.CreateDiscordLink)

	// Events routes (authentication required)
	eventsService := events.NewService(s.dbService)
	eventsHandler := events.NewHandler(eventsService, s.config)
	orgEvents := orgGroup("/orgs/:org/events")
	orgEvents.GET("", eventsHandler.ListEvents)
	orgEvents.GET("/export", eventsHandler.ExportEvents)

	// Private org event feeds (spec 2026-11-24-12). Management is org ADMIN
	// only, structurally: a feed URL exposes every in-scope event of the org
	// to whoever holds it. The feed itself is outside the auth middleware —
	// feed readers cannot bear tokens, the secret in the URL is the
	// credential — and rate limited per secret on top of the per-IP budget.
	eventFeedsHandler := eventfeeds.NewHandler(eventfeeds.NewService(s.dbService, eventsService), s.config)
	orgEventFeeds := api.NewGroup("/orgs/:org/event-feeds").
		Use(orgSlugRedirect.Middleware,
			authMiddleware.RequireAuth, authMiddleware.RequireOrgAccess, authMiddleware.RequireOrgAdmin)
	orgEventFeeds.GET("", eventFeedsHandler.List)
	orgEventFeeds.POST("", eventFeedsHandler.Create)
	orgEventFeeds.POST("/:uid/rotate", eventFeedsHandler.Rotate)
	orgEventFeeds.DELETE("/:uid", eventFeedsHandler.Revoke)

	eventFeedLimiter := middleware.NewRateLimiter(eventFeedRateLimitConfig(s.config.Server.RateLimiting), ctx)
	api.Use(eventFeedLimiter.RateLimitRouteBy(eventFeedRateLimitKey)).
		GET("/org-feeds/:secret/feed.xml", eventFeedsHandler.ServeFeed)

	// Realtime hint WebSocket. The hub/handler are always constructed and the
	// route is always registered — even when SP_REALTIME_ENABLED=false — so a
	// disabled feature still accepts the upgrade and immediately closes with
	// 4404 (browsers cannot see HTTP status at upgrade time, only close
	// codes; see handlers/realtimews). Registered OUTSIDE
	// RequireAuth/RequireOrgAccess: browsers cannot present credentials at
	// WebSocket-upgrade time, so the handler performs the exact same
	// validation in-band and closes 4401/4403 otherwise. The path is
	// excluded from the request timeout and rate limits
	// (middleware.isExcluded) — the hub's max_connections and
	// max_subscriptions_per_connection guards bound it instead.
	s.realtimeHub = realtime.NewHubWithSubscriptionCap(
		s.services.EventNotifier, s.config.Realtime.MaxConnections,
		s.config.Realtime.MaxSubscriptionsPerConnection, slog.Default())
	wsHandler := realtimews.NewHandler(s.realtimeHub, s.authService, s.dbService, s.config)
	api.GET("/orgs/:org/events/ws", wsHandler.Serve)

	// Files routes (authentication required for org-scoped, plus public signed-URL route)
	filesHandler := files.NewHandler(filesService, s.config)
	orgFiles := orgGroup("/orgs/:org/files")
	orgFiles.GET("", filesHandler.List)
	orgFiles.GET("/:uid", filesHandler.Get)
	orgFiles.GET("/:uid/content", filesHandler.GetContent)
	orgFiles.DELETE("/:uid", filesHandler.Delete)
	pubFiles := mainGroup.NewGroup("/pub/files")
	pubFiles.GET("/:uid", filesHandler.PublicGet)

	// The ONE unsigned public-asset route (spec 2026-08-22-03). It serves any
	// file whose attachment topic is on files.IsPublicTopic's closed allowlist
	// — status-page logos and favicons, organization logos — instead of one
	// bespoke handler with its own state query per asset kind.
	//
	// `/pub/status-page-assets/:uid` is the same handler on a second path: the
	// status-page payload pins that exact string in `logoUrl`/`faviconUrl`, and
	// this change is a storage-and-authorization refactor, not a URL change.
	pubAssets := mainGroup.NewGroup(strings.TrimSuffix(files.PublicAssetPathPrefix, "/"))
	pubAssets.GET("/:uid", filesHandler.PublicAssetGet)
	pubStatusPageAssets := mainGroup.NewGroup(strings.TrimSuffix(statuspageassets.PublicPathPrefix, "/"))
	pubStatusPageAssets.GET("/:uid", filesHandler.PublicAssetGet)

	// Organization logo (spec 2026-08-08-12). Upload/clear are owner-gated. The
	// uploaded blob is served by the generic public-asset route registered
	// above — this package has no public route of its own since the bespoke
	// /pub/org-logos/:uid handler was retired (spec 2026-08-22-03).
	orgLogoService := orglogo.NewService(s.dbService, filesService)
	orgLogoHandler := orglogo.NewHandler(orgLogoService, s.config)
	orgOwnerGroup.POST("/logo", orgLogoHandler.Upload)
	orgOwnerGroup.DELETE("/logo", orgLogoHandler.Delete)

	// Bug report (public POST under /api/mgmt)
	feedbackService := feedback.NewService(s.dbService, filesService, s.config, nil)
	feedbackHandler := feedback.NewHandler(feedbackService, s.authService, s.config)

	// Members routes (authentication required).
	//
	// Reads stay open to any member of the org — the escalation-policy editor
	// and the member picker read this list as a plain user.
	//
	// Writes are admin-only (spec 2026-08-09-03). `members.Service`
	// additionally requires *owner* to touch an owner or to grant ownership
	// (spec 2026-08-08-11); this gate is the floor beneath that, not a
	// replacement for it.
	membersService := members.NewService(s.dbService,
		// Powers the admin "set up your paging" nudge email (spec 2026-08-12-03).
		members.WithEmailSender(s.services.EmailSender),
		members.WithEmailFormatter(s.services.EmailFormatter),
		members.WithAppBaseURL(s.config.Server.BaseURL))
	membersHandler := members.NewHandler(membersService, s.config)
	orgMembers := orgGroup("/orgs/:org/members")
	orgMembers.GET("", membersHandler.ListMembers)
	orgMembers.GET("/:uid", membersHandler.GetMember)

	// Access review (spec 2026-12-13-11): a security view of the members,
	// admin-only. Reading it records nothing; only /complete writes an event.
	accessReviewHandler := accessreview.NewHandler(accessreview.NewService(s.dbService), s.config)
	orgAccessReview := api.NewGroup("/orgs/:org/access-review").
		Use(orgSlugRedirect.Middleware,
			authMiddleware.RequireAuth, authMiddleware.RequireOrgAccess, authMiddleware.RequireOrgAdmin)
	orgAccessReview.GET("", accessReviewHandler.Get)
	orgAccessReview.POST("/complete", accessReviewHandler.Complete)

	// Evidence pack (spec 2026-12-13-12): one zip of a period for auditors,
	// admin-only, streamed, no entitlement.
	// Same builder inputs as the scheduled uptime report job, so the numbers match.
	evidencePackService := evidencepack.NewService(
		s.dbService, eventsService, accessreview.NewService(s.dbService),
		uptimereport.NewBuilder(s.dbService, s.config, slos.NewService(s.dbService, s.config, nil))).
		WithConfig(s.config)
	orgEvidencePack := api.NewGroup("/orgs/:org/evidence-pack").
		Use(orgSlugRedirect.Middleware,
			authMiddleware.RequireAuth, authMiddleware.RequireOrgAccess, authMiddleware.RequireOrgAdmin)
	evidencePackHandler := evidencepack.NewHandler(evidencePackService, s.config)
	orgEvidencePack.GET("", evidencePackHandler.Get)

	// Evidence API (spec 2026-12-16-33): the pack, file by file, as JSON.
	// Admin-only, same chain as the access review; the read-only evidence
	// token reaches these routes (but not /tokens) through its allowlist in
	// RequireAuth. Reading records nothing.
	orgEvidence := api.NewGroup("/orgs/:org/evidence").
		Use(orgSlugRedirect.Middleware,
			authMiddleware.RequireAuth, authMiddleware.RequireOrgAccess, authMiddleware.RequireOrgAdmin)
	orgEvidence.GET("", evidencePackHandler.Index)
	orgEvidence.GET("/inventory", evidencePackHandler.Inventory)
	orgEvidence.GET("/incidents", evidencePackHandler.Incidents)
	orgEvidence.GET("/changes", evidencePackHandler.Changes)
	orgEvidence.GET("/availability", evidencePackHandler.Availability)
	orgEvidence.GET("/tokens", evidencePackHandler.Tokens)

	// Monitoring coverage (spec 2026-12-16-30): which checks alert nobody,
	// admin-only, same chain as the access review. Reading it records nothing.
	orgMonitoringCoverage := api.NewGroup("/orgs/:org/monitoring-coverage").
		Use(orgSlugRedirect.Middleware,
			authMiddleware.RequireAuth, authMiddleware.RequireOrgAccess, authMiddleware.RequireOrgAdmin)
	orgMonitoringCoverage.GET("",
		coveragereport.NewHandler(coveragereport.NewService(s.dbService), s.config).Get)

	orgMembersAdmin := api.NewGroup("/orgs/:org/members").
		Use(orgSlugRedirect.Middleware,
			authMiddleware.RequireAuth, authMiddleware.RequireOrgAccess, authMiddleware.RequireOrgAdmin)
	// Paging coverage (spec 2026-08-12-03). Admin-only and type-level only:
	// per-user routes are otherwise `users/me`-scoped, and this view exposes
	// channel types + verified/enabled flags, never a phone number or chat id.
	orgMembersAdmin.GET("/coverage", membersHandler.ListCoverage)
	orgMembersAdmin.POST("", membersHandler.AddMember)
	orgMembersAdmin.PATCH("/:uid", membersHandler.UpdateMember)
	orgMembersAdmin.DELETE("/:uid", membersHandler.RemoveMember)
	// Admin pre-provisioning (spec 2026-08-12-03, phase 3). An admin may add a
	// phone/WhatsApp contact for a colleague, but ONLY unverified: it becomes
	// pageable when its owner completes the normal verification round-trip. The
	// nudge simply asks them to do that.
	orgMembersAdmin.POST("/:uid/contacts", membersHandler.AddMemberContact)
	orgMembersAdmin.POST("/:uid/paging-nudge", membersHandler.SendPagingNudge)

	// System parameters routes (super admin only)
	systemService := system.NewService(s.dbService)
	systemService.SetAppConfig(s.config)
	systemService.SetEmailFormatter(s.services.EmailFormatter)
	systemService.SetEmailConfigProvider(func(ctx context.Context) (*config.EmailConfig, error) {
		return systemconfig.EffectiveEmailConfig(ctx, s.dbService, &s.config.Email)
	})

	// JMAP inbox manager: long-running supervisor that connects to the
	// configured JMAP server and dispatches incoming emails to handlers.
	// The supervisor is started from Server.Start() once we have a real
	// cancellable context.
	s.jmapManager = jmap.NewManager(s.dbService)
	emailCheckHandler := emailcheck.NewHandler(
		s.dbService, s.jobSvc, s.services.Realtime, incidentPublicationsService, slog.Default(),
		s.defaultCheckTimeout())
	emailCheckHandler.SetBlobFetcher(s.jmapManager.DownloadBlob)
	// Issue #1615: share the process-wide resolver so window writes reach the
	// email-check ingest on the next result.
	emailCheckHandler.SetMaintenanceResolver(s.services.MaintenanceResolver)
	s.jmapManager.RegisterHandler(emailCheckHandler)
	systemService.SetEmailInboxManager(s.jmapManager)

	// The synchronous transport behind "Send me a test": the button's whole
	// value is the answer, so that one path does not go through the queue.
	systemService.SetOperatorNoticeDeps(s.operatorNoticeDeps())
	// And the asynchronous hook every event raiser uses. Installed here, once,
	// for the whole process.
	s.installOperatorNoticeDispatcher()

	systemHandler := system.NewHandler(systemService, s.config)
	systemGroup := api.NewGroup("/system/parameters").
		Use(authMiddleware.RequireAuth).
		Use(authMiddleware.RequireSuperAdmin)
	systemGroup.GET("", systemHandler.ListParameters)
	systemGroup.GET("/:key", systemHandler.GetParameter)
	systemGroup.PUT("/:key", systemHandler.SetParameter)
	systemGroup.DELETE("/:key", systemHandler.DeleteParameter)

	// Public projection of email_inbox: any authenticated user can read
	// addressDomain so per-check email addresses can be rendered without
	// surfacing the rest of the JMAP credentials.
	api.NewGroup("/system/parameters").
		Use(authMiddleware.RequireAuth).
		GET("/email_inbox/public", systemHandler.EmailInboxPublic)

	// System actions routes (super admin only)
	systemActions := api.NewGroup("/system").
		Use(authMiddleware.RequireAuth).
		Use(authMiddleware.RequireSuperAdmin)
	systemActions.POST("/test-email", systemHandler.TestEmail)
	// The signing key ring (spec 2026-12-20-02).
	systemActions.GET("/signing-keys", s.listSigningKeys)
	systemActions.POST("/signing-keys/rotate", s.rotateSigningKey)
	systemActions.DELETE("/signing-keys/:kid", s.revokeSigningKey)
	// Operator notifications (spec 2026-09-03-01). A dedicated GET/PUT pair
	// rather than the raw parameter CRUD so the document is validated as a
	// whole — an unknown event or a non-super-admin recipient is refused while
	// the operator is still looking at the form — and so the page can render
	// each candidate's actual routes without N extra calls.
	systemActions.GET("/operator-notifications", systemHandler.GetOperatorNotifications)
	systemActions.PUT("/operator-notifications", systemHandler.SetOperatorNotifications)
	systemActions.POST("/operator-notifications/test", systemHandler.SendOperatorNoticeTest)
	systemActions.GET("/email-inbox/config", systemHandler.EmailInboxConfig)
	systemActions.GET("/email-inbox/status", systemHandler.EmailInboxStatus)
	systemActions.POST("/email-inbox/test", systemHandler.EmailInboxTest)
	systemActions.POST("/email-inbox/sync", systemHandler.EmailInboxSync)
	systemActions.GET("/activation", systemHandler.ListActivationFunnel)
	// The exact payload of the daily anonymous usage ping and its schedule
	// (spec 2026-12-04-02).
	systemActions.GET("/usage", systemHandler.GetUsage)
	systemActions.GET("/discord-setup", systemHandler.DiscordSetup)
	systemActions.GET("/scheduling/lane-load", systemHandler.LaneLoad)
	// Global user directory (spec 2026-09-19-04): search/page every user
	// account across every org, read-only. The only prior consumer of
	// ListUsers was the operator-notifications job; this is the first HTTP
	// exposure.
	systemActions.GET("/users", systemHandler.ListUsers)
	// Super-admin impersonation (spec 2026-09-29-03): a 30-minute access token
	// acting as the user, with their real role, no refresh token and no
	// session row. Refusals (super-admin target, self, chaining, demo user,
	// non-member) and the auth.impersonation_enabled kill switch live in
	// auth.Service.Impersonate; what the token may not do is enforced in
	// RequireAuth (auth.IsImpersonationAllowed) and in startSession.
	systemActions.POST("/users/:uid/impersonate", authHandler.Impersonate)
	// Super-admin user edit (spec 2026-09-30-08): today only the email, which
	// is how the seeded admin@solidping.io gets a real address.
	systemActions.GET("/users/:uid", systemHandler.GetUser)
	systemActions.PATCH("/users/:uid", authHandler.AdminUpdateUser)
	// Fleet-wide worker view (specs 2026-08-05-01, 2026-12-21-03): built-in
	// workers of every server node plus system and org agents, with versions.
	systemActions.GET("/workers", agentsAdminHandler.ListSystemWorkers)
	// Region migration (spec 2026-08-24-08): renaming a worker region strands
	// every check_job materialized under the old slug, in every org at once.
	// Recovering is a deployment-level operation, so it lives here rather than
	// behind per-org admin credentials.
	systemActions.POST("/regions/migrate", checksHandler.MigrateRegion)
	// Ghost-region detection (spec 2026-08-24-09): the read-side companion of
	// the migration above — one row per region slug seen anywhere, so an
	// operator knows which `from` slugs to migrate before ever running one.
	systemActions.GET("/regions/health", checksHandler.RegionHealth)
	// Cloud region list + system default regions (spec 2026-12-14-01).
	systemActions.GET("/regions", checksHandler.GetRegionConfig)
	systemActions.PUT("/regions", checksHandler.SetRegionConfig)

	// Org entitlements routes. The handler does its own auth gating
	// (trusted service preferred for the SaaS billing service; admin user
	// fallback gated by entitlements.admin_writes_enabled).
	//
	// The billing service proves identity by SIGNING the request
	// (X-SP-Signature over <timestamp>.<method>.<path>.<sha256 body>, keys in
	// entitlements.service_signing_keys) — ServiceSignature verifies it.
	// ServiceTokenBypass stays behind it for the legacy static bearer, gated
	// by entitlements.allow_legacy_service_token (default true) so the
	// cross-repo migration is a parameter flip rather than a lockstep restart.
	// Either one marks the request as a trusted service, so the following
	// RequireAuth + RequireOrgAccess become no-ops (cross-org writes); every
	// other caller authenticates normally.
	entitlementsHandler := entitlements.NewHandler(s.services.Entitlements, s.dbService, s.config)
	orgEntitlements := api.NewGroup("/orgs/:org/entitlements").
		Use(orgSlugRedirect.Middleware).
		Use(authMiddleware.ServiceSignature(entitlements.ParamServiceSigningKeys)).
		Use(authMiddleware.ServiceTokenBypass(
			entitlements.ParamServiceToken, entitlements.ParamAllowLegacyServiceToken)).
		Use(authMiddleware.RequireAuth).
		Use(authMiddleware.RequireOrgAccess).
		// The write floor applies to the admin-user fallback too. The signed /
		// bearer service path is untouched: RequireOrgWrite short-circuits on
		// isServiceAuthorized, exactly as RequireOrgAccess above does.
		Use(authMiddleware.RequireOrgWrite)
	orgEntitlements.GET("", entitlementsHandler.Get)
	orgEntitlements.PUT("", entitlementsHandler.Put)
	orgEntitlements.PATCH("", entitlementsHandler.Patch)
	orgEntitlements.GET("/audits", entitlementsHandler.ListAudits)

	// Superadmin entitlements editor (spec 2026-08-26-06). Deliberately NOT
	// under /orgs/:org: that chain runs RequireOrgAccess, which would pin a
	// superadmin to the org they happen to be signed into, and the entire
	// point of this surface is raising SOMEBODY ELSE's limits without a
	// billing deploy. The gate lives in the handler package next to the
	// handlers it protects.
	entitlements.RegisterAdminRoutes(api, authMiddleware, entitlementsHandler)

	// Web Push routes (authentication required).
	webpushHandler := webpushhandler.NewHandler(s.config)
	orgWebPush := orgGroup("/orgs/:org/webpush")
	orgWebPush.GET("/vapid-public-key", webpushHandler.GetVAPIDPublicKey)

	// Push relay of the iPhone app (public). A device token is an unguessable
	// capability URL, like a browser's push endpoint; the limiter keeps made-up
	// tokens from reaching Apple in bulk.
	apnsRelay := apnsrelay.NewHandler(ctx, s.config)
	apnsLimiter := middleware.NewRateLimiter(apnsRelayRateLimitConfig(s.config.Server.RateLimiting), ctx)
	api.Use(apnsLimiter.RateLimit).POST("/push/apns/:environment/:token", apnsRelay.Push)
	mainGroup.GET("/.well-known/apple-app-site-association", apnsRelay.SiteAssociation)

	// Integration routes (authentication required).
	//
	// `/integrations` is canonical (the umbrella entity operators see in the
	// UI); `/channels` is kept as a one-cycle alias (the prior name — "channel"
	// now means the notify role). The original legacy `/connections` path was
	// dropped in PR-E; a follow-up drops `/channels`.
	integrationsService := integrations.NewService(
		s.dbService, s.services.Credentials, s.services, s.config)
	integrationsHandler := integrations.NewHandler(integrationsService, s.config)
	// AI agent (A2A) identity (spec 2026-12-11-12): its service-account user
	// and scoped tokens, deleted with the integration.
	agentsService := aiagents.NewService(s.dbService, s.authService, s.config.Server.BaseURL)
	integrationsService.SetAgentRemover(agentsService)
	agentsHandler := aiagents.NewHandler(agentsService, s.config)
	//
	// Every write is admin-only (GHSA-jccr-gw48-wq9m): a `user` who could
	// edit a channel could point the org's alerts at a destination they
	// control, or disable alerting so an outage goes unnoticed. Reading
	// (private settings masked) and the test button stay open to `user`.
	for _, prefix := range []string{
		"/orgs/:org/integrations",
		"/orgs/:org/channels",
	} {
		group := orgGroup(prefix)
		group.GET("", integrationsHandler.ListIntegrations)
		group.GET("/:uid", integrationsHandler.GetIntegration)
		// Send a sample notification through any notifiable integration to
		// verify it's wired correctly (400 for data-source-only types).
		group.POST("/:uid/test", integrationsHandler.TestIntegration)

		admin := api.NewGroup(prefix).
			Use(orgSlugRedirect.Middleware,
				authMiddleware.RequireAuth, authMiddleware.RequireOrgAccess, authMiddleware.RequireOrgAdmin)
		admin.POST("", integrationsHandler.CreateIntegration)
		admin.PATCH("/:uid", integrationsHandler.UpdateIntegration)
		admin.DELETE("/:uid", integrationsHandler.DeleteIntegration)
		// Standard Webhooks: rotate the per-integration signing secret
		// (webhook-only, 400 otherwise).
		admin.POST("/:uid/rotate-secret", integrationsHandler.RotateWebhookSecret)
		// Audit stream (spec 2026-12-16-02): send a synthetic event, retry
		// now, or skip the backlog (recorded in the trail).
		admin.POST("/:uid/audit-stream/test", integrationsHandler.TestAuditStream)
		admin.POST("/:uid/audit-stream/retry", integrationsHandler.RetryAuditStream)
		admin.POST("/:uid/audit-stream/skip", integrationsHandler.SkipAuditStream)
		// AI agent tokens (spec 2026-12-11-12): an admin mints the MCP
		// token of an A2A integration's agent, shown once.
		admin.GET("/:uid/agent-tokens", agentsHandler.List)
		admin.POST("/:uid/agent-tokens", agentsHandler.Create)
		admin.DELETE("/:uid/agent-tokens/:tokenUid", agentsHandler.Revoke)
	}

	// Per-integration member identity mapping (spec 2026-08-12-03) — "who is
	// this org member on this Slack workspace", used to mention the on-call
	// person in channel alerts. Reading the mapping is open to any member (the
	// Slack panel renders it); every write is admin-only, because a wrong
	// mapping makes an alert ping the wrong human.
	orgIntegrationIdentities := orgGroup("/orgs/:org/integrations/:uid/identities")
	orgIntegrationIdentities.GET("", integrationsHandler.ListIdentities)

	orgIntegrationIdentitiesAdmin := api.NewGroup("/orgs/:org/integrations/:uid/identities").
		Use(orgSlugRedirect.Middleware,
			authMiddleware.RequireAuth, authMiddleware.RequireOrgAccess, authMiddleware.RequireOrgAdmin)
	orgIntegrationIdentitiesAdmin.POST("/sync", integrationsHandler.SyncIdentities)
	orgIntegrationIdentitiesAdmin.PUT("/:userUid", integrationsHandler.SetIdentity)
	orgIntegrationIdentitiesAdmin.DELETE("/:userUid", integrationsHandler.DeleteIdentity)

	// Freebox pairing endpoints — separate from the generic CRUD because
	// they wrap the multi-step LCD-approval handshake. POST creates the
	// integration in `pairing` status and asks the Freebox for an
	// app_token; GET polls until the user approves the prompt.
	// AI agent (A2A): resolve an Agent Card before saving, so the form can
	// show the agent name, skills and protocol version (spec 2026-10-18-02).
	orgGroup("/orgs/:org/integrations/a2a").POST("/resolve-card", integrationsHandler.ResolveA2ACard)

	// Telegram bot: "Find my chat" returns the names of private chats the bot
	// heard from, so it is admin-only like the writes.
	api.NewGroup("/orgs/:org/integrations/telegram-bot").
		Use(orgSlugRedirect.Middleware,
			authMiddleware.RequireAuth, authMiddleware.RequireOrgAccess, authMiddleware.RequireOrgAdmin).
		POST("/find-chats", integrationsHandler.FindTelegramChats)

	orgFreebox := orgGroup("/orgs/:org/integrations/freebox")
	// Pairing creates the integration row: admin-only, like every other
	// integration write (GHSA-jccr-gw48-wq9m).
	api.NewGroup("/orgs/:org/integrations/freebox").
		Use(orgSlugRedirect.Middleware,
			authMiddleware.RequireAuth, authMiddleware.RequireOrgAccess, authMiddleware.RequireOrgAdmin).
		POST("/pair", integrationsHandler.StartFreeboxPairing)
	orgFreebox.GET("/pair/:uid/status", integrationsHandler.GetFreeboxPairingStatus)
	// LAN discovery: returns the list of hosts currently visible to the
	// Freebox so the dashboard can pre-fill ICMP checks without typing.
	// Requires a `granted` integration — see Service.ListFreeboxLanHosts.
	orgFreebox.GET("/:uid/lan-hosts", integrationsHandler.LanHostsHandler)

	// Email unsubscribe list (spec 2026-07-05-10, D4). Read+delete only —
	// creation is always recipient-initiated via the public
	// handlers/unsubscribe surface, never through this authenticated API.
	emailSuppressionsService := emailsuppressions.NewService(s.dbService)
	emailSuppressionsHandler := emailsuppressions.NewHandler(emailSuppressionsService, s.config)
	//
	// Admin only (spec 2026-11-17-07): each row is a recipient's email address
	// (mostly third parties) and what they opted out of, and DELETE overrides
	// that recipient's own opt-out. orgGroup's write floor lets every GET
	// through, so both routes get their own admin chain, like the status page
	// subscriber list.
	orgEmailSuppressions := api.NewGroup("/orgs/:org/email-suppressions").
		Use(orgSlugRedirect.Middleware,
			authMiddleware.RequireAuth, authMiddleware.RequireOrgAccess, authMiddleware.RequireOrgAdmin)
	orgEmailSuppressions.GET("", emailSuppressionsHandler.ListSuppressions)
	orgEmailSuppressions.DELETE("/:uid", emailSuppressionsHandler.DeleteSuppression)

	// Status updates routes (authentication required)
	statusUpdatesService := statusupdates.NewService(s.dbService)
	// Fan published status updates out to confirmed status-page subscribers by
	// email. The notifier runs detached (fire-and-forget) inside the service;
	// it is the same instance the publication overlay uses, built above.
	statusUpdatesService.SetSubscriberNotifier(statusSubscriberNotifier)
	statusUpdatesHandler := statusupdates.NewHandler(statusUpdatesService, s.config)
	orgStatusUpdates := orgGroup("/orgs/:org/status-updates")
	orgStatusUpdates.GET("", statusUpdatesHandler.ListStatusUpdates)
	orgStatusUpdates.POST("", statusUpdatesHandler.CreateStatusUpdate)
	orgStatusUpdates.GET("/:uid", statusUpdatesHandler.GetStatusUpdate)
	orgStatusUpdates.PATCH("/:uid", statusUpdatesHandler.UpdateStatusUpdate)
	orgStatusUpdates.DELETE("/:uid", statusUpdatesHandler.DeleteStatusUpdate)

	// The publication service itself was built far earlier (see the comment
	// there): every incidents.Service in this file shares that one instance.
	incidentPublicationsHandler := incidentpublications.NewHandler(incidentPublicationsService, s.config)

	// Status pages routes (authentication required)
	statusPagesService := statuspages.NewService(s.dbService, s.config, s.services.Entitlements)
	statusPagesService.SetPublicIncidentProvider(publicIncidentAdapter{svc: incidentPublicationsService})
	// The other side of the same seam (spec 2026-09-22-09): the public page read
	// memoizes its computed body for statuspagecache.PageMemoTTL, so every write
	// path in another package that changes that body has to be able to evict it.
	// Injected exactly like the provider above, and for the same reason — the
	// dependency only ever points one way at compile time.
	//
	// A service that is NOT wired here simply never evicts, which is a stale
	// status page rather than a crash. The invalidation table
	// (statuspages.PageMemoWritePaths) is the list these three lines have to
	// keep up with.
	incidentPublicationsService.SetPageMemoInvalidator(statusPagesService)
	statusUpdatesService.SetPageMemoInvalidator(statusPagesService)
	orgLogoService.SetPageMemoInvalidator(statusPagesService)
	s.authService.SetPageMemoInvalidator(statusPagesService)
	// A hard demotion reached through the synchronous Verify button alerts the
	// org exactly like one the periodic sweep reaches (spec 2026-08-23-03, R4).
	statusPagesService.SetJobsService(s.services.Jobs)
	// Selector-driven status page sections (spec 2026-08-29-11) re-materialize
	// after any check write. Best-effort by construction — ReconcileOrgSelectors
	// returns nothing, so a status page can never fail a check create — with the
	// page-view backstop as the safety net.
	checksService.SetStatusPageReconciler(statusPagesService)
	checkGroupsService.SetStatusPageReconciler(statusPagesService)
	// Turning a check's degraded detection off closes its open degraded
	// incident in the same request (spec 2026-09-24-08): the evaluator only
	// sweeps checks with it on, so nothing else ever would.
	checksService.SetDegradedIncidentResolver(incidentsService)
	// Deleting a check resolves its open incidents (the DB layer does that);
	// this tells whoever was paged, once, that it closed (spec 2026-10-08-02).
	checksService.SetCheckDeletedIncidentNotifier(incidentsService)
	checksService.SetCheckDisableIncidentResolver(incidentsService)
	// The MCP surface builds its OWN statuspages.Service (mcp.NewHandler runs
	// far earlier in this function), and every NewService starts with its own
	// view memo. Point it at this one's, or an MCP-driven page edit evicts a map
	// nobody reads and the public page serves the pre-edit body for up to
	// statuspagecache.PageMemoTTL (spec 2026-09-22-09).
	if s.mcpHandler != nil {
		s.mcpHandler.ShareStatusPageMemo(statusPagesService)
		s.mcpHandler.WireMaintenancePublication(statusSubscriberNotifier, statusPagesService)
	}

	// Retained on the server so serveStatus0Static can resolve pages for
	// per-page Open Graph / Twitter Card metadata injection.
	s.statusPagesService = statusPagesService
	statusPagesHandler := statuspages.NewHandler(statusPagesService, s.config)
	orgStatusPages := orgGroup("/orgs/:org/status-pages")
	orgStatusPages.GET("", statusPagesHandler.ListStatusPages)
	orgStatusPages.POST("", statusPagesHandler.CreateStatusPage)
	orgStatusPages.GET("/:statusPageUid", statusPagesHandler.GetStatusPage)
	orgStatusPages.PATCH("/:statusPageUid", statusPagesHandler.UpdateStatusPage)
	orgStatusPages.DELETE("/:statusPageUid", statusPagesHandler.DeleteStatusPage)
	// Custom-domain verify-now (authenticated): runs the DNS checks synchronously.
	orgStatusPages.POST("/:statusPageUid/custom-domain/verify", statusPagesHandler.VerifyCustomDomain)

	// Per-page brand assets (spec 2026-08-21-07). Upload/clear are admin-gated
	// by the org group's own chain; the uploaded blob is served by the generic
	// public-asset route registered further up, authorized by the file's topic
	// (spec 2026-08-22-03).
	statusPageAssetsService := statuspageassets.NewService(s.dbService, filesService)
	statusPageAssetsService.SetPageMemoInvalidator(statusPagesService)
	statusPageAssetsHandler := statuspageassets.NewHandler(statusPageAssetsService, s.config)
	orgStatusPages.POST("/:statusPageUid/logo", statusPageAssetsHandler.UploadLogo)
	orgStatusPages.DELETE("/:statusPageUid/logo", statusPageAssetsHandler.DeleteLogo)
	orgStatusPages.POST("/:statusPageUid/favicon", statusPageAssetsHandler.UploadFavicon)
	orgStatusPages.DELETE("/:statusPageUid/favicon", statusPageAssetsHandler.DeleteFavicon)
	// Kiosk token for wallboard/TV mode (spec 2026-08-29-08). POST mints or
	// regenerates (invalidating the previous one), DELETE revokes. The
	// plaintext token exists only in the POST response.
	orgStatusPages.POST("/:statusPageUid/kiosk-token", statusPagesHandler.GenerateKioskToken)
	orgStatusPages.DELETE("/:statusPageUid/kiosk-token", statusPagesHandler.RevokeKioskToken)
	orgStatusPages.GET("/:statusPageUid/sections", statusPagesHandler.ListSections)
	orgStatusPages.POST("/:statusPageUid/sections", statusPagesHandler.CreateSection)
	orgStatusPages.POST("/:statusPageUid/sections/reorder", statusPagesHandler.ReorderSections)
	orgStatusPages.GET("/:statusPageUid/sections/:sectionUid", statusPagesHandler.GetSection)
	orgStatusPages.PATCH("/:statusPageUid/sections/:sectionUid", statusPagesHandler.UpdateSection)
	orgStatusPages.DELETE("/:statusPageUid/sections/:sectionUid", statusPagesHandler.DeleteSection)
	orgStatusPages.GET("/:statusPageUid/sections/:sectionUid/resources", statusPagesHandler.ListResources)
	orgStatusPages.POST("/:statusPageUid/sections/:sectionUid/resources", statusPagesHandler.CreateResource)
	orgStatusPages.POST("/:statusPageUid/sections/:sectionUid/resources/bulk", statusPagesHandler.BulkCreateResources)
	orgStatusPages.POST(
		"/:statusPageUid/sections/:sectionUid/resources/reorder", statusPagesHandler.ReorderResources)
	orgStatusPages.PATCH("/:statusPageUid/sections/:sectionUid/resources/:resourceUid", statusPagesHandler.UpdateResource)
	orgStatusPages.DELETE("/:statusPageUid/sections/:sectionUid/resources/:resourceUid", statusPagesHandler.DeleteResource)

	// Incident publications, page side (authenticated). Updates are
	// append-only: there is deliberately no PATCH or DELETE on an update.
	orgStatusPages.GET("/:statusPageUid/incidents", incidentPublicationsHandler.List)
	orgStatusPages.POST("/:statusPageUid/incidents", incidentPublicationsHandler.Create)
	orgStatusPages.GET("/:statusPageUid/incidents/:uid", incidentPublicationsHandler.Get)
	orgStatusPages.PATCH("/:statusPageUid/incidents/:uid", incidentPublicationsHandler.Update)
	orgStatusPages.POST("/:statusPageUid/incidents/:uid/updates", incidentPublicationsHandler.AppendUpdate)

	// Incident publications, incident side (authenticated).
	orgIncidentPublications := orgGroup("/orgs/:org/incidents/:incidentUid/publications")
	orgIncidentPublications.GET("", incidentPublicationsHandler.ListForIncident)
	orgIncidentPublications.POST("", incidentPublicationsHandler.PublishIncident)
	orgIncidentPublications.DELETE("/:uid", incidentPublicationsHandler.Unpublish)

	// Status page subscribers (public email/RSS subscriptions). The handler is
	// shared by the authed admin routes (below) and the public routes (further
	// down, outside RequireAuth).
	statusSubscribersService := statussubscribers.NewService(s.dbService, s.services.Credentials,
		s.config.Auth.LinkKeySource(),
		statussubscribers.WithEgressGuard(s.services.EgressGuard),
		statussubscribers.WithLinkMailer(statusSubscriberNotifier),
		statussubscribers.WithConfirmBudget(s.config.StatusSubscribers))
	statusSubscribersHandler := statussubscribers.NewHandler(
		statusSubscribersService, s.dbService, s.services.EmailSender, s.services.EmailFormatter, s.config)
	// The list is org ADMIN only, structurally (spec 2026-11-02-04): it carries
	// the email addresses of third parties who subscribed on the public page,
	// which neither a viewer nor a `user` member needs. orgGroup's write floor
	// lets every GET through, so this route gets its own admin chain (with the
	// slug redirect first, like every other admin group). Removal keeps the
	// orgGroup write floor below.
	orgStatusPagesAdmin := api.NewGroup("/orgs/:org/status-pages").
		Use(orgSlugRedirect.Middleware,
			authMiddleware.RequireAuth, authMiddleware.RequireOrgAccess, authMiddleware.RequireOrgAdmin)
	orgStatusPagesAdmin.GET("/:statusPageUid/subscribers", statusSubscribersHandler.ListSubscribers)
	// Operator-side webhook/Slack subscriptions (spec 2026-08-21-07).
	//
	// The path is `/subscribers/endpoints`, NOT `/subscribers`, and that is
	// load-bearing: the public email-subscribe route further down registers
	// `POST /orgs/:org/status-pages/:statusPageUid/subscribers` on the SAME
	// chi mux. chi's node.setEndpoint silently OVERWRITES a duplicate
	// method+pattern rather than panicking, so two handlers on one pattern do
	// not fail loudly — the last registration simply wins and the other one
	// becomes unreachable. Splitting the path is the only way to keep both.
	// Pinned by TestStatusSubscriberRoutesDoNotCollide.
	orgStatusPages.POST(
		"/:statusPageUid/subscribers/endpoints", statusSubscribersHandler.CreateEndpointSubscriber)
	orgStatusPages.DELETE("/:statusPageUid/subscribers/:uid", statusSubscribersHandler.RemoveSubscriber)

	// Maintenance windows routes (authentication required)
	mwService := maintenancewindows.NewService(s.dbService)
	mwService.SetPageMemoInvalidator(statusPagesService)
	mwService.SetSubscriberNotifier(statusSubscriberNotifier)
	// Issue #1615: a window create/edit/delete must reach the ingest paths'
	// shared resolver immediately instead of up to maintenance.CacheTTL later.
	mwService.SetMaintenanceCacheInvalidator(s.services.MaintenanceResolver)
	mwHandler := maintenancewindows.NewHandler(mwService, s.config)
	manifestApplyHandler.SetService(manifestapply.NewService(
		s.dbService, checksService, integrationsService, mwService, statusPagesService))
	orgMW := orgGroup("/orgs/:org/maintenance-windows")
	orgMW.GET("", mwHandler.List)
	orgMW.POST("", mwHandler.Create)
	orgMW.GET("/:uid", mwHandler.Get)
	orgMW.PATCH("/:uid", mwHandler.Update)
	orgMW.DELETE("/:uid", mwHandler.Delete)
	orgMW.GET("/:uid/checks", mwHandler.ListChecks)
	orgMW.PUT("/:uid/checks", mwHandler.SetChecks)

	// SLO routes (spec 2026-08-20-01, authentication required)
	sloService := slos.NewService(s.dbService, s.config, s.services.Entitlements)
	sloHandler := slos.NewHandler(sloService, s.config)
	orgSLOs := orgGroup("/orgs/:org/slos")
	orgSLOs.GET("", sloHandler.List)
	orgSLOs.POST("", sloHandler.Create)
	orgSLOs.GET("/:uid", sloHandler.Get)
	orgSLOs.PATCH("/:uid", sloHandler.Update)
	orgSLOs.DELETE("/:uid", sloHandler.Delete)
	orgSLOs.GET("/:uid/status", sloHandler.Status)
	orgSLOs.GET("/:uid/history", sloHandler.History)
	orgSLOs.GET("/:uid/burndown", sloHandler.Burndown)

	// SLO burn-rate alert policies (spec 2026-08-21-08, authentication
	// required). The evaluator is registered on the services registry through
	// the SLOBurnEvaluator interface so the periodic job in jobs/jobtypes can
	// reach it without importing handlers/incidents (import cycle).
	sloAlertsService := sloalerts.NewService(
		s.dbService, sloService, incidentsService, s.services.Clock, slog.Default(),
	)
	s.services.SLOBurn = sloAlertsService

	// Degraded detection (spec 2026-09-22-03). Registered through the
	// DegradedEvaluator interface for the same import-cycle reason as the burn
	// evaluator above. There is no HTTP surface of its own: the configuration
	// lives on the check, and the incidents it opens are ordinary incidents.
	s.services.Degraded = degradedeval.NewService(
		s.dbService, incidentsService, s.services.Clock, slog.Default(),
	)

	// Check freshness (spec 2026-09-25-02): the minute sweep that moves a
	// check whose results stopped to `stale`. Same interface-registration
	// pattern, for the same import-cycle reason.
	s.services.Freshness = freshness.NewService(
		s.dbService, incidentsService, s.services.Realtime, slog.Default(),
	)
	sloAlertsHandler := sloalerts.NewHandler(sloAlertsService, s.config)
	orgSLOs.GET("/:uid/alert-policies", sloAlertsHandler.List)
	orgSLOs.GET("/:uid/alert-policies/:policyUid", sloAlertsHandler.Get)
	orgSLOs.PATCH("/:uid/alert-policies/:policyUid", sloAlertsHandler.Update)

	// Scheduled uptime reports (spec 2026-08-20-01, authentication required)
	reportSchedulesService := reportschedules.NewService(
		s.dbService, s.config, &reportTestSendEnqueuer{services: s.services},
	)
	reportSchedulesHandler := reportschedules.NewHandler(reportSchedulesService, s.config)
	orgReports := orgGroup("/orgs/:org/report-schedules")
	orgReports.GET("", reportSchedulesHandler.List)
	orgReports.POST("", reportSchedulesHandler.Create)
	orgReports.GET("/:uid", reportSchedulesHandler.Get)
	orgReports.PATCH("/:uid", reportSchedulesHandler.Update)
	orgReports.DELETE("/:uid", reportSchedulesHandler.Delete)
	orgReports.POST("/:uid/test", reportSchedulesHandler.TestSend)

	// Getting-started guide progress (spec 2026-12-16-10): a read, so any
	// member, viewer included.
	onboardingHandler := onboarding.NewHandler(onboarding.NewService(s.dbService), s.config)
	orgGroup("/orgs/:org/onboarding").GET("", onboardingHandler.GetProgress)

	// Public status page endpoints (no authentication required). The reads
	// are soft-authenticated (spec 2026-11-27-01): a signed-in member of the
	// page's organization may read its `private` and `password` pages, while
	// a missing or invalid credential continues as anonymous, never 401. The
	// unlock POSTs keep the plain public chain: the password is their
	// credential.
	publicStatusPageRead := publicOrgAPI.Use(authMiddleware.StatusPageMemberGrant)
	publicStatusPageRead.GET("/status-pages/:org", statusPagesHandler.ViewDefaultStatusPage)
	publicStatusPageRead.GET("/status-pages/:org/:slug", statusPagesHandler.ViewStatusPage)
	// Lightweight "is it up?" rollup — cheap alternative to the full page view
	// above, with a Cache-Control header the full view doesn't set (spec
	// 2026-08-08-06).
	publicStatusPageRead.GET("/status-pages/:org/:slug/summary", statusPagesHandler.ViewStatusPageSummary)
	// Unlock a password-protected page (spec 2026-08-21-07). Public and
	// unauthenticated by design: the password IS the credential. It sets a
	// host-only cookie so it works identically on a custom domain.
	publicOrgAPI.POST("/status-pages/:org/:slug/unlock", statusPagesHandler.Unlock)
	publicOrgAPI.POST("/status-pages/:org/unlock", statusPagesHandler.UnlockDefault)
	// Public SVG badge (page-level rollup) — same sibling as the per-check
	// badge under /orgs/:org/checks/:check/badges/:components (spec
	// 2026-08-08-07).
	publicStatusPageRead.GET("/status-pages/:org/:slug/badge", statusPagesHandler.GetBadge)
	// The per-page web app manifest the status0 shell links (issue #1397).
	publicStatusPageRead.GET("/status-pages/:org/:slug/manifest.webmanifest", statusPagesHandler.ViewStatusPageManifest)
	// Public Atom/RSS feed of the status-update timeline.
	publicStatusPageRead.GET("/status-pages/:org/:slug/feed.xml", statusSubscribersHandler.Feed)
	// Pixel of the no-JS snapshot (issue #1296): counts the visitors who see
	// the status page with JavaScript off.
	publicStatusPageRead.GET("/status-pages/:org/:slug/nojs.gif", statusPagesHandler.NoScriptPixel)
	// Public incident history (spec 2026-08-19-08). `?active=true` returns only
	// the open ones; the default returns the page's history window.
	publicStatusPageRead.GET("/status-pages/:org/:slug/incidents", incidentPublicationsHandler.ViewPublicIncidents)

	// Edge-TLS "ask" endpoint (public, no auth): 204 when the queried domain is a
	// verified+enabled+public custom domain, 404 otherwise. Contract for Caddy
	// on_demand_tls / cert-manager gating on the SaaS edge.
	api.GET("/public/custom-domains/allowed", statusPagesHandler.CustomDomainAllowed)

	// Public status-page subscription endpoints (no authentication). The
	// subscribe endpoint inherits the global per-IP rate limit on /api/v1/,
	// which is far too loose to protect a third-party mailbox on its own, so
	// the confirm mail is budgeted per recipient address (across all pages),
	// per page and per trusted client IP (status_subscribers.* config); over
	// budget it still answers 202 and sends nothing. A live confirmed
	// subscription is never touched by a repeat subscribe (no mail, same 202),
	// so the endpoint cannot cancel a subscriber nor reveal one. Confirm links
	// expire after 7 days and the state-cleanup job reaps the unconfirmed rows
	// (spec 2026-10-28-02). Confirm/unsubscribe are single-purpose token links
	// that render an HTML landing page.
	// Email-only, public. Its operator-side sibling deliberately lives at
	// `.../subscribers/endpoints` — see the comment there for why they cannot
	// share this pattern.
	publicOrgAPI.POST("/orgs/:org/status-pages/:statusPageUid/subscribers", statusSubscribersHandler.Subscribe)
	publicSubscribers := api.NewGroup("/public/status-subscribers")
	publicSubscribers.GET("/confirm", statusSubscribersHandler.Confirm)
	publicSubscribers.GET("/unsubscribe", statusSubscribersHandler.Unsubscribe)
	// The expired-link page posts here to get a fresh unsubscribe link by mail.
	publicSubscribers.POST("/unsubscribe/fresh-link", statusSubscribersHandler.SendFreshLink)

	// The instance support inbox (spec 2026-08-22-02). Built BEFORE the channel
	// integrations because each of them captures into it.
	//
	// The mailer is the shared instance sender. The support mailbox
	// (SP_EMAIL_REPLY_TO / email.reply_to) is what the whole feature hangs off:
	// unset, capture still happens but no mirror notification is sent, which is
	// the documented "off" state rather than a half-configured one.
	supportService := support.NewService(s.dbService, support.Options{
		Mailer:  s.services.EmailSender,
		Logger:  slog.Default(),
		BaseURL: s.config.Server.BaseURL,
		ReplyTo: s.config.Email.ReplyTo,
	})
	s.services.Support = supportService
	s.authService.SetSupportInbox(supportService)

	// SuperAdmin on EVERY endpoint. The dash0 route that consumes this is
	// unlinked, but a hidden route is not an access control — the URL is public
	// knowledge and that group is the boundary. The registration (gate
	// included) lives in the handler package so one function owns it and a test
	// can exercise the real thing.
	supportinbox.RegisterRoutes(api, authMiddleware, supportinbox.NewHandler(supportService, s.config))

	// Slack integration routes (inbound from Slack - no org auth)
	slackService := slack.NewService(
		s.dbService, s.config, s.authService, checksService, incidentsService, s.services.Credentials,
	)
	slackService.SetSupport(supportService)
	// One line at boot naming how many workspaces still owe a reinstall before
	// their DMs arrive. Slack does not grant new scopes to existing installs, so
	// the only other symptom is an inbox that stays quiet.
	slackService.ReportDMCapability(ctx)
	// Re-point the home org of workspaces an org-scoped install and a later
	// public install split across two orgs (spec 2026-11-30-02). Idempotent, and
	// it never deletes anything: the empty duplicate org stays for its owner.
	slackService.ReportSplitHomeOrgRepair(ctx)
	// Name the Slack connections whose team_id is not their own token's
	// workspace (rows rewritten before that key became server-owned). It calls
	// Slack once per connection, so it runs in the background, and not in test
	// mode where tokens are fakes. Logging only.
	if s.config.RunMode != "test" {
		go slackService.ReportMismatchedTeamConnections(ctx)
	}
	// And one line naming how many workspace/guild links point at an org that
	// no longer resolves. Such a link bricks both SSO and reinstall for that
	// workspace until something trips over it and heals it (spec 2026-08-27-02),
	// so counting them at boot is the only way an operator hears about it first.
	s.reportDanglingProviderLinks(ctx)
	// Auto-match members to workspace users right after an install so the first
	// alert can already mention the on-call person (spec 2026-08-12-03). The
	// dependency can only point this way — handlers/integrations imports the
	// slack package — hence the function seam.
	slackService.SetIdentitySync(func(ctx context.Context, orgSlug, integrationUID string) error {
		_, err := integrationsService.SyncIdentities(ctx, orgSlug, integrationUID)

		return err
	})
	slackHandler := slack.NewHandler(slackService, s.config)

	// Build the Socket Mode supervisor up-front when enabled so its status is
	// readable via GET /integrations/slack/socket/status even before Start().
	// The actual Run() goroutine is launched from Start() under workersWg.
	if s.config.Slack.Enabled && s.config.Slack.SocketModeEnabled && s.servesAPI() {
		s.slackSocketSupervisor = slack.NewSlackSocketSupervisor(slackService, s.config, slog.Default())
		slackHandler.SetSocketSupervisor(s.slackSocketSupervisor)
	}

	slackIntegration := api.NewGroup("/integrations/slack")
	slackIntegration.GET("/install", slackHandler.Install)
	slackIntegration.GET("/oauth", slackHandler.OAuthCallback)
	slackIntegration.GET("/socket/status", slackHandler.GetSocketStatus)
	// Apply signature verification middleware to Slack webhooks. It fails
	// closed: with no signing secret every request gets a 401. Socket Mode
	// never goes through these routes, so only an HTTP-mode install is hurt.
	// The secret is read at boot (the system-parameter overlay runs once), so
	// setting it later from Server settings needs a restart.
	if s.config.Slack.Enabled && !s.config.Slack.SocketModeEnabled && s.config.Slack.SigningSecret == "" {
		slog.WarnContext(ctx, "Slack HTTP endpoints will reject every request: no signing secret is set. "+
			"Set SP_SLACK_SIGNING_SECRET (or slack.signing_secret) and restart, or use Socket Mode")
	}

	slackIntegration.POST("/events", slackHandler.VerifyMiddleware(slackHandler.HandleEvents))
	slackIntegration.POST("/command", slackHandler.VerifyMiddleware(slackHandler.HandleCommand))
	slackIntegration.POST("/interaction", slackHandler.VerifyMiddleware(slackHandler.HandleInteraction))

	// Discord bot integration routes (inbound from Discord — no org auth;
	// authenticity for the interactions endpoint is the per-request Ed25519
	// signature check in VerifyMiddleware, which Discord probes and which it
	// DEACTIVATES the endpoint over if it ever fails).
	discordService := discord.NewService(s.dbService, s.config, checksService, incidentsService)
	discordService.SetSupport(supportService)
	discordHandler := discord.NewHandler(discordService, s.config)

	s.registerSupportRepliers(supportService, slackService, discordService)

	// Build the Gateway supervisor up-front when enabled so its status is
	// readable even before Start(). The Run() goroutine is launched from
	// Start() under workersWg, exactly like the Slack Socket Mode supervisor.
	if s.config.Discord.Enabled && s.config.Discord.GatewayEnabled && s.servesAPI() {
		s.discordGatewaySupervisor = discord.NewGatewaySupervisor(discordService, s.config, slog.Default())
		discordHandler.SetGatewaySupervisor(s.discordGatewaySupervisor)
	}

	s.mountDiscordBotRoutes(ctx, api, discordHandler)

	// Mattermost Blocks action callback (inbound from a Mattermost server —
	// no org auth). Authenticity is the HMAC token embedded in the block's
	// action context; the handler verifies it before touching the incident.
	mattermostHandler := mattermost.NewHandler(s.dbService, incidentsService, s.config)
	api.NewGroup("/integrations/mattermost").POST("/actions", mattermostHandler.HandleAction)

	// Microsoft Teams bot routes (inbound from Bot Framework — no org auth;
	// authenticity is the per-request JWT check against Microsoft's JWKS in
	// HandleMessages). The routes are always registered so the status and
	// manifest endpoints can explain an unconfigured instance; the messaging
	// endpoint itself refuses traffic with 503 while msteams.enabled is false.
	msTeamsService := msteams.NewService(s.dbService, s.config, checksService)
	msTeamsHandler := msteams.NewHandler(msTeamsService, s.config)

	// The messaging endpoint is the ONLY public route here — it has to be,
	// Microsoft calls it, and authenticity comes from the Bot Framework JWT
	// rather than session auth. Status, the app package and the link-code
	// endpoint all live on the authenticated org-scoped group further down:
	// served anonymously they would hand any caller the instance's Entra app
	// id, the pinned tenant GUID, and a live count of installed Microsoft 365
	// tenants.
	msTeamsIntegration := api.NewGroup("/integrations/msteams")
	msTeamsIntegration.POST("/messages", msTeamsHandler.HandleMessages)

	// Twilio inbound callbacks (voice TwiML + DTMF ack + delivery status).
	// No org auth — authenticity is the per-request X-Twilio-Signature check in
	// the verify middleware, which resolves the credentials from the `cid` query
	// param. Voice and status get DIFFERENT middlewares: a server-credential
	// status callback is validated with the instance credentials of the
	// capability it belongs to (SMS or voice), which are configured separately.
	twilioHandler := twiliocb.NewHandler(
		s.dbService, s.services.Credentials, s.config, incidentsService,
		twiliocb.WithSupport(supportService),
	)
	twilioIntegration := api.NewGroup("/integrations/twilio")
	twilioIntegration.POST("/voice", twilioHandler.VerifyVoiceMiddleware(twilioHandler.HandleVoice))
	twilioIntegration.POST("/voice/gather", twilioHandler.VerifyVoiceMiddleware(twilioHandler.HandleGather))
	twilioIntegration.POST("/status", twilioHandler.VerifyStatusMiddleware(twilioHandler.HandleStatus))
	// Inbound SMS. Until spec 2026-08-22-02 there was NO such route: the
	// Messaging Service had use_inbound_webhook_on_number: true and SolidPing
	// exposed nothing, so a reply died at Twilio. Carrier keywords
	// (STOP/START/HELP) are answered and NOT captured — Twilio's Advanced
	// Opt-Out owns those, and filing them as support tickets would bury real
	// opt-outs.
	twilioIntegration.POST(twiliocb.MessagePath,
		twilioHandler.VerifyMessageMiddleware(twilioHandler.HandleMessage))

	// OVH SMS delivery receipts. OVH does not sign its callbacks and offers no
	// per-job callback field, so the route authenticates by construction with a
	// high-entropy path token; an unknown token 404s. The route is registered
	// unconditionally so a token rotation needs no restart-order coordination —
	// the handler itself refuses every request while no token is configured.
	ovhSMSHandler := ovhsmscb.NewHandler(s.dbService, s.ovhDLRToken())
	ovhSMSIntegration := api.NewGroup("/integrations/ovhsms")
	ovhSMSIntegration.GET(ovhsmscb.DLRPath, ovhSMSHandler.HandleDLR)
	ovhSMSIntegration.POST(ovhsmscb.DLRPath, ovhSMSHandler.HandleDLR)

	// Meta WhatsApp Cloud API inbound webhook (subscription handshake +
	// delivery statuses + inbound replies). Instance-level, so unlike Twilio
	// there is no org-scoped `cid`: the GET handshake matches the configured
	// verify token and the POST validates X-Hub-Signature-256 over the raw body
	// with the app secret before parsing. Registered only when the instance has
	// WhatsApp configured — an unconfigured deployment exposes no route at all.
	if s.config.WhatsApp.Active() {
		whatsAppHandler := whatsappcb.NewHandler(s.dbService, s.config,
			whatsappcb.WithSupport(supportService))
		whatsAppIntegration := api.NewGroup("/integrations/whatsapp")
		whatsAppIntegration.GET("/webhook", whatsAppHandler.HandleVerify)
		whatsAppIntegration.POST("/webhook", whatsAppHandler.HandleEvent)
	}

	// Telegram Bot API inbound webhook (connect flow, in-chat opt-out, block
	// notifications). Instance-level like WhatsApp, but Telegram does NOT sign
	// its payloads: the only authenticity gate is the
	// X-Telegram-Bot-Api-Secret-Token header, compared constant-time before the
	// body is parsed. Registered only when the instance has Telegram configured
	// — an unconfigured deployment exposes no route at all.
	//
	// Gated on Configured(), NOT Active(): the bot @username is derived at boot
	// and may be unknown on a first run holding only a token. A route that was
	// never registered cannot be repaired without a restart, whereas an
	// early-registered one is 403-only until the secret is known.
	if s.config.Telegram.Configured() {
		telegramHandler := telegramcb.NewHandler(s.dbService, s.config,
			telegramcb.WithAcknowledger(incidentsService),
			telegramcb.WithCommenter(incidentsService),
			telegramcb.WithSupport(supportService),
			telegramcb.WithLinkNotifier(s.authService))
		telegramIntegration := api.NewGroup("/integrations/telegram")
		// Path kept in sync with TelegramWebhookPath, which the boot-time
		// self-registration uses.
		telegramIntegration.POST("/webhook", telegramHandler.HandleUpdate)
	}

	// Slack destinations picker (authenticated, org-scoped)
	slackOrgRoutes := orgGroup("/orgs/:org/channels/:uid/slack")
	slackOrgRoutes.GET("/destinations", slackHandler.GetDestinations)

	// Microsoft Teams destinations picker (authenticated, org-scoped). Unlike
	// Slack this reads the conversation references captured at install rather
	// than calling out to the provider — a Teams bot cannot enumerate the
	// channels of a team it was never added to.
	msTeamsOrgRoutes := orgGroup("/orgs/:org/channels/:uid/msteams")
	msTeamsOrgRoutes.GET("/destinations", msTeamsHandler.GetDestinations)

	// Teams bot setup (authenticated, org-scoped). link-code is the
	// proof-of-possession entry point: the org comes from the verified route
	// context, and the code it mints is the only thing that can bind a
	// Microsoft 365 tenant to this org.
	msTeamsOrgIntegrationRoutes := orgGroup("/orgs/:org/integrations/msteams")
	msTeamsOrgIntegrationRoutes.POST("/link-code", msTeamsHandler.StartLink)
	msTeamsOrgIntegrationRoutes.GET("/status", msTeamsHandler.GetStatus)
	msTeamsOrgIntegrationRoutes.GET("/manifest.zip", msTeamsHandler.DownloadManifest)

	// Org-scoped install-URL minting (spec 2026-07-05-01): the org comes from
	// the authenticated route context (RequireOrgAccess), never from a query
	// param, so a workspace already connected to another org can be installed
	// again here without landing the user in — or joining them to — that
	// other org.
	slackOrgIntegrationRoutes := orgGroup("/orgs/:org/integrations/slack")
	slackOrgIntegrationRoutes.POST("/install-url", slackHandler.BuildInstallURLForOrg)

	// Discord destinations picker (authenticated, org-scoped).
	discordOrgRoutes := orgGroup("/orgs/:org/channels/:uid/discord")
	discordOrgRoutes.GET("/destinations", discordHandler.GetDestinations)
	// Opening the DM at PICK time, not at send time: an admin choosing a DM
	// destination finds out immediately whether Discord will carry it, rather
	// than during the first real incident.
	discordOrgRoutes.POST("/dm", discordHandler.OpenDMDestination)

	// Org-scoped Discord bot install-URL minting. Same reasoning as Slack: the
	// org comes from the authenticated route context, never from a query param.
	// Gated on the same BotConfigured() predicate as the inbound routes above —
	// this is the endpoint that actually starts the OAuth round trip, so it is
	// the one that must not exist on a half-configured deployment.
	if s.config.Discord.BotConfigured() {
		orgGroup("/orgs/:org/integrations/discord").
			POST("/install-url", discordHandler.BuildInstallURLForOrg)
	}

	// Incident events (authentication required)
	orgIncidents.GET("/:uid/events", eventsHandler.ListIncidentEvents)

	// Check events (authentication required)
	orgChecks.GET("/:checkUid/events", eventsHandler.ListCheckEvents)

	// Management endpoints
	mgmt := mainGroup.NewGroup("/api/mgmt")
	mgmt.GET("/health", s.healthCheck)
	mgmt.GET("/version", s.getVersion)
	mgmt.GET("/limits", s.getLimits)
	// POST /report is anonymous (no auth, no org required) and outside
	// limitedPrefix, so it gets its own dedicated, much stricter per-IP
	// limiter rather than riding on the unlimited /api/mgmt traffic
	// assumption (spec 2026-09-25-26) — see reportRateLimitConfig.
	// RateLimitRoute (not RateLimit) because the route itself is the scope
	// here, not a path prefix. What it can STORE is bounded in
	// feedback.Service (spec 2026-10-29-01): screenshots from anyone but
	// members of the named org (and super admins), anonymous or signed in
	// (spec 2026-10-30-02), spend an instance-wide hourly budget
	// (app.feedback_anon_screenshots_per_hour) and need a free GitHub issue
	// dispatch slot, every screenshot also fits
	// the per-org quota (checked atomically with the insert), and the
	// state-cleanup job purges report files past app.feedback_retention_days.
	reportLimiter := middleware.NewRateLimiter(reportRateLimitConfig(s.config.Server.RateLimiting), ctx)
	mgmtReport := mainGroup.NewGroup("/api/mgmt").Use(reportLimiter.RateLimitRoute)
	mgmtReport.POST("/report", feedbackHandler.SubmitReport)

	// Memory snapshot (super-admin only): runtime memstats, process RSS,
	// suspect-subsystem sizes and build cgo/SQLite-driver facts. Gated because
	// memstats + subsystem cardinality are operationally sensitive, unlike
	// health/version. The raw pprof surface stays on the localhost-bound
	// profiler server.
	mgmtAdmin := mainGroup.NewGroup("/api/mgmt").
		Use(authMiddleware.RequireAuth).
		Use(authMiddleware.RequireSuperAdmin)
	mgmtAdmin.GET("/memory", s.getMemory)
	// Master key fingerprints, data keys per key and the re-wrap state (spec
	// 2026-12-20-01).
	mgmtAdmin.GET("/encryption", s.getEncryption)
	// Scheduler cost/delay distribution (super-admin, read-only): aggregate
	// percentiles of cost_ewma_ms / delay_ewma_ms across check_jobs plus
	// fast/slow counts at a candidate threshold. Low-cardinality analysis for
	// the fast/slow-lane go/no-go decision (spec 2026-07-01-01).
	mgmtAdmin.GET("/scheduling/cost-distribution", s.getCostDistribution)
	mgmtAdmin.GET("/scheduling/review", s.getSchedulingReview)
	mgmtAdmin.GET("/scheduling/review/last", s.getLastSchedulingReview)

	// Prometheus metrics endpoint (spec 2026-09-25-25): gated behind a bearer
	// scrape token read at REQUEST time, never captured here. Registration
	// only depends on Prometheus.Enabled (a plain koanf/env value, fully
	// resolved before SetupRoutes runs) — the token itself is a system
	// parameter that InitializeSystemConfig may have overlaid onto s.config
	// from the database, by the real boot order (main.go: NewServer ->
	// Initialize -> InitializeSystemConfig -> SetupRoutes) before this code
	// even runs, but reading it lazily here is what also lets a DB-only value
	// applied through a different call order (e.g. in tests) take effect
	// without a second code path.
	if s.config.Prometheus.Enabled {
		prommetrics.Register(prometheus.DefaultRegisterer)
		s.registerSubsystemMetrics(prometheus.DefaultRegisterer)

		// Not logged here: whether the route answers depends on the scrape
		// token, so logMetricsScrapeTokenState logs the one line that says so.
		mainGroup.GET(metricsPath(s.config), s.metricsHandler())
	}

	// Test/dev fixture routes. Everything registered inside the RunMode=="test"
	// block below 404s outside test mode; TestTestModeRoutesGatedByRunMode
	// walks the whole block from both directions so a route added here
	// without the gate, or a gate accidentally lifted, fails loudly instead of
	// shipping unauthenticated in production (spec 2026-08-23-07 — /test/jobs
	// used to sit here unauthenticated too, an open mail relay reachable by
	// anyone).
	testHandler := testapi.NewHandler(s.jobSvc, s.dbService, s.services.EventNotifier)

	// /fake is the one deliberate exception: a documented, intentionally
	// public self-test fixture (specs/done/2026/01/2026-01-02-fake-api.md)
	// with live dashboard callers (test.bulk.tsx, test.templates.tsx, which
	// build its URL from window.location.origin) and potentially customer
	// checks pointed at it. Do NOT move it inside the RunMode=="test" block —
	// a future "fix" here breaks both of those. It is bounded instead (spec
	// 2026-08-23-07): the delay/slowResponse ceiling is capped well below its
	// old 30000ms (see testapi.MaxFakeDelayMS), and it carries its own,
	// much stricter per-IP rate limit than the general budget, since a
	// self-test fixture has no legitimate high-frequency caller pattern.
	fakeLimiter := middleware.NewRateLimiter(fakeAPIRateLimitConfig(s.config.Server.RateLimiting), ctx)
	fakeAPI := api.Use(fakeLimiter.RateLimit)
	fakeAPI.GET("/fake", testHandler.FakeAPI)

	if s.config.RunMode == runModeTest {
		api.POST("/test/jobs", testHandler.CreateEmailJob)
		api.GET("/test/jobs", testHandler.ListJobs)
		api.GET("/test/state-entries", testHandler.ListStateEntries)
		api.POST("/test/users", testHandler.CreateUser)
		api.POST("/test/checks/bulk", testHandler.BulkCreateChecks)
		api.POST("/test/checks/samples", testHandler.CreateSampleChecks)
		api.DELETE("/test/checks/bulk", testHandler.BulkDeleteChecks)
		api.POST("/test/generate-data", testHandler.GenerateData)
		api.DELETE("/test/checks/all", testHandler.DeleteAllChecks)

		// Email design preview (spec D5): renders any shipped template with
		// fixture data through the real formatter, so the design can be
		// iterated on in a browser without round-tripping through SMTP.
		// Not compiled out — just 404s outside test mode, like the routes
		// above.
		emailPreviewHandler := emailpreview.NewHandler(s.services.EmailFormatter, s.config)
		mgmt.GET("/email-preview", emailPreviewHandler.Index)
		mgmt.GET("/email-preview/:template", emailPreviewHandler.Preview)
	}

	// OpenAPI schema + interactive (Swagger) explorer. The explorer moved from
	// /docs to /openapi now that /docs serves the documentation site.
	mainGroup.GET("/openapi.yaml", s.serveOpenAPISpec(openAPIFiles, "openapi/openapi.yaml"))
	mainGroup.GET("/openapi", s.serveFile(openAPIFiles, "openapi/index.html"))

	// robots.txt: indexable on solidping.io only, Disallow everywhere else.
	mainGroup.GET("/robots.txt", s.serveRobotsTxt)

	// Read-only agent image registry at the host root (spec 2026-11-22-04).
	s.registerAgentRegistry(ctx, mainGroup)

	// llms.txt / llms-full.txt at the conventional root path (GitHub issue
	// #183). The documentation site generates them; the root paths redirect
	// to its copies. See redirectToDocsSite.
	mainGroup.GET("/llms.txt", s.serveDocsRootFileRedirect)
	mainGroup.GET("/llms-full.txt", s.serveDocsRootFileRedirect)

	// One-word entry point into the shared public live demo (spec
	// 2026-09-08-02): a redirect to the canonical /d/login?demo=true link,
	// gated on demo mode at request time. See serveDemoShortcut.
	mainGroup.GET("/demo", s.serveDemoShortcut)
	mainGroup.GET("/demo/", s.serveDemoShortcut)

	// curl | sh installer: redirect to the script published on pkg.solidping.io
	// (HEAD is served by the router wherever GET is). See serveInstallScript.
	mainGroup.GET(installScriptPath, s.serveInstallScript)

	// Campaign links: /demo/<source> bounces to /demo/?utm_source=<source>
	// so a printed or posted link can carry its attribution. See
	// serveDemoCampaignShortcut.
	mainGroup.GET("/demo/*path", s.serveDemoCampaignShortcut)

	// The documentation site is no longer part of the binary: it is published
	// on its own host (server.docs_host, default docs.solidping.io). /docs and
	// everything under it redirect there, so links printed in the dashboard,
	// in emails and in older posts keep working. See redirectToDocsSite.
	mainGroup.GET("/docs", s.serveDocsRedirect)
	mainGroup.GET("/docs/*path", s.serveDocsRedirect)

	// Operator dashboard (dash0, served at /d/)
	mainGroup.GET(config.DashboardBasePath, s.serveDash0Root)
	mainGroup.GET(config.DashboardBasePath+"/*path", s.serveDash0Root)

	// The prefix the dashboard used to be mounted at. Permanent redirect, no
	// sunset: emails sent last month, bookmarks, chat messages, the marketing
	// site and search-engine indexes all still point at /dash0.
	mainGroup.GET(config.LegacyDashboardBasePath, s.serveLegacySPARedirect)
	mainGroup.GET(config.LegacyDashboardBasePath+"/*path", s.serveLegacySPARedirect)

	// Embeddable status widget (spec 2026-08-08-08). Frozen public contract:
	// customers paste this URL into their own sites, so it must keep working
	// forever — new behavior goes to /embed/v2/widget.js, never here.
	mainGroup.GET("/embed/v1/widget.js", s.serveEmbedWidgetV1)

	// Public status page (status0, served at /s/)
	mainGroup.GET(config.StatusBasePath, s.serveStatus0Root)
	mainGroup.GET(config.StatusBasePath+"/*path", s.serveStatus0Root)

	// The prefix the status page used to be mounted at — same permanent
	// redirect as /dash0 above.
	mainGroup.GET(config.LegacyStatusBasePath, s.serveLegacySPARedirect)
	mainGroup.GET(config.LegacyStatusBasePath+"/*path", s.serveLegacySPARedirect)

	// PostHog ingestion reverse proxy (config.PostHogProxyPath). The dashboard
	// posts analytics to this first-party path instead of *.posthog.com, so ad
	// blockers that block third-party analytics hosts do not silently drop
	// events. posthog-js uses GET (static assets, remote config) and POST
	// (events, flags). It is a genuinely public, credential-free surface
	// (isPublicCORSPath) — capture never carries a SolidPing session, and the
	// whole point is letting OTHER first-party hosts (e.g. a marketing site)
	// proxy their own analytics through here, which the CORS allowlist could
	// never enumerate. OPTIONS is registered alongside GET/POST so a
	// preflighted request (a JSON POST, or one carrying a custom header)
	// reaches corsMiddleware instead of a bare 405 with no CORS headers at all
	// (spec 2026-08-30-09).
	mainGroup.GET(config.PostHogProxyPath+"/*path", s.proxyPostHog)
	mainGroup.POST(config.PostHogProxyPath+"/*path", s.proxyPostHog)
	mainGroup.OPTIONS(config.PostHogProxyPath+"/*path", func(_ http.ResponseWriter, _ *http.Request) error {
		return nil
	})

	// Catch-all for frontend (must be last)
	mainGroup.GET("/*path", s.serveAppRoot)

	s.router = router
	s.handler = compressionWrapper(s.config.Server.Compression)(router)
}

// initSentry initializes the Sentry SDK for error tracking.
// If no DSN is configured, Sentry is silently disabled.
func initSentry(cfg config.SentryConfig) error {
	if cfg.DSN == "" {
		slog.Debug("Sentry disabled (no DSN configured)")
		return nil
	}

	err := sentry.Init(sentry.ClientOptions{
		Dsn:              cfg.DSN,
		Environment:      cfg.Environment,
		Release:          "solidping-server@" + version.Version,
		TracesSampleRate: cfg.TracesSampleRate,
		Debug:            cfg.Debug,
		// Filters credential headers and redacts credential query params
		// (the federated-login handoff code among them) — see sentry_scrub.go.
		BeforeSend: scrubSentryEvent,
	})
	if err != nil {
		return fmt.Errorf("sentry init: %w", err)
	}

	slog.Info("Sentry initialized", "environment", cfg.Environment)

	return nil
}

// sentryFlushTimeout bounds how long shutdown waits for queued Sentry events.
const sentryFlushTimeout = 2 * time.Second

// flushSentry sends the queued Sentry events before shutdown. Without a DSN
// initSentry never installs a client: the hub holds sentry-go's disabled
// no-op client, there is nothing to send, and sentry.Flush returns false,
// which would read as a timeout for a queue that does not exist.
func flushSentry(ctx context.Context) {
	if !sentry.CurrentHub().Client().IsEnabled() {
		return
	}

	if !sentry.Flush(sentryFlushTimeout) {
		slog.WarnContext(ctx, "Sentry flush timed out, some events may be lost")
	}
}

// isPublicCORSPath reports whether path falls under a genuinely public,
// credential-free surface: public status pages and their assets, the
// embeddable widget, or the PostHog ingest proxy. A request under one of
// these always answers Access-Control-Allow-Origin: "*" with NO
// Access-Control-Allow-Credentials, regardless of the configured allowlist —
// the domains that embed them (a customer's own site, a marketing site
// proxying anonymous analytics capture) can never be enumerated in that
// allowlist, and none of these surfaces ever need a SolidPing session to
// answer. Everything else goes through the allowlist (see corsMiddleware).
// Spec 2026-08-30-09.
func isPublicCORSPath(path string) bool {
	prefixes := [...]string{
		config.PostHogProxyPath + "/",
		"/embed/",
		statuspageassets.PublicPathPrefix,
		"/api/v1/status-pages/",
		// Public check tools, called from www.solidping.io in the browser
		// (spec 2026-10-14-02).
		"/api/v1/tools/",
		// The public list of shared check templates (spec 2026-12-17-32).
		"/api/v1/check-templates",
	}

	// The public read of a shared check template (spec 2026-12-17-32):
	// /api/v1/orgs/<org>/check-templates/<slug>, never the authenticated
	// resolve next to it.
	if rest, found := strings.CutPrefix(path, "/api/v1/orgs/"); found {
		parts := strings.Split(rest, "/")
		if len(parts) == 3 && parts[1] == "check-templates" && parts[2] != "resolve" {
			return true
		}
	}

	for _, prefix := range prefixes {
		if strings.HasPrefix(path, prefix) {
			return true
		}
	}

	return false
}

// isAllowedCORSOrigin reports whether origin exactly matches one of allowed —
// scheme, host and port all significant, per the Origin header's own
// semantics (https://example.com and https://example.com:8443 are different
// origins).
func isAllowedCORSOrigin(origin string, allowed []string) bool {
	for _, candidate := range allowed {
		if candidate == origin {
			return true
		}
	}

	return false
}

// corsMiddleware answers the CORS preflight/actual-request headers for the
// whole app. It never pairs a wildcard Access-Control-Allow-Origin with
// Access-Control-Allow-Credentials — the Fetch standard forbids that
// combination outright, and a browser making a credentialed cross-origin
// request refuses the response the moment it sees both, which is exactly what
// silently broke every credentialed cross-origin caller before this (spec
// 2026-08-30-09).
//
// Two distinct answers, chosen by request path:
//
//   - A genuinely public, credential-free surface (isPublicCORSPath) always
//     gets "*" with no Allow-Credentials — the correct pairing for a surface
//     whose callers can never be enumerated in an allowlist.
//   - Everything else echoes the request's Origin — with Allow-Credentials and
//     Vary: Origin — only when it matches Config.ResolvedCORSAllowedOrigins
//     (which defaults to the app's own public URL). A non-matching Origin gets
//     no Access-Control-Allow-Origin at all, so the browser blocks the
//     request, same as for any other unlisted cross-origin caller.
//
// The decision happens before the OPTIONS short-circuit below, so a preflight
// sees exactly the same headers an actual request would.
func (s *Server) corsMiddleware(next httpx.HandlerFunc) httpx.HandlerFunc {
	return func(writer http.ResponseWriter, req *http.Request) error {
		writer.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS, PATCH")
		writer.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Requested-With, Accept, Origin, "+
			"X-POSTHOG-SESSION-ID, X-POSTHOG-DISTINCT-ID")
		writer.Header().Set("Access-Control-Max-Age", "86400")

		switch origin := req.Header.Get("Origin"); {
		case isPublicCORSPath(req.URL.Path):
			writer.Header().Set("Access-Control-Allow-Origin", "*")
		case origin != "":
			writer.Header().Add("Vary", "Origin")

			if isAllowedCORSOrigin(origin, s.config.ResolvedCORSAllowedOrigins()) {
				writer.Header().Set("Access-Control-Allow-Origin", origin)
				writer.Header().Set("Access-Control-Allow-Credentials", "true")
			}
		}

		if req.Method == http.MethodOptions {
			writer.WriteHeader(http.StatusOK)
			return nil
		}

		return next(writer, req)
	}
}

func (s *Server) loggingMiddleware(next httpx.HandlerFunc) httpx.HandlerFunc {
	return accessLogMiddleware(slog.Default)(next)
}

// accessLogMiddleware writes one "HTTP request" line per request, with the
// response status and body size. Without the status, a 4xx answered through
// WriteValidationError / WriteErrorErr (which return nil to the chain) looked
// exactly like a 200: a refused upload left no trace of why. The logger is
// resolved per request so tests can inject one.
func accessLogMiddleware(logger func() *slog.Logger) httpx.Middleware {
	return func(next httpx.HandlerFunc) httpx.HandlerFunc {
		return func(w http.ResponseWriter, req *http.Request) error {
			start := time.Now()
			rec := middleware.NewStatusRecorder(w)
			err := next(rec, req)
			duration := time.Since(start)

			attrs := []any{
				"method", req.Method,
				"path", req.URL.Path,
				"status", rec.Status(err),
				"size", rec.Bytes(),
				"duration", duration,
			}
			// Only a failed request carries an error: "error=<nil>" on every
			// healthcheck reads as a failure in a colored terminal.
			if err != nil {
				attrs = append(attrs, "error", err)
			}

			logger().InfoContext(req.Context(), "HTTP request", attrs...)

			return err
		}
	}
}

// HealthResponse represents the health check response.
type HealthResponse struct {
	Status string          `json:"status"`
	Node   *HealthNodeInfo `json:"node,omitempty"`
	// Fault names the structural database fault that made this node
	// unhealthy ("undefined_table", …). Empty on a healthy node.
	Fault string `json:"fault,omitempty"`
}

// HealthNodeInfo contains node information for health response.
type HealthNodeInfo struct {
	Role   string `json:"role"`
	Region string `json:"region,omitempty"`
}

func (s *Server) healthCheck(writer http.ResponseWriter, _ *http.Request) error {
	writer.Header().Set("Content-Type", "application/json")

	response := HealthResponse{
		Status: "ok",
		Node: &HealthNodeInfo{
			Role: s.config.Node.Role,
		},
	}

	// A process whose schema has vanished answers every query with an error; it
	// must not answer "ok" here while it does. It is on its way out, but the
	// shutdown window is long enough for an orchestrator to see this.
	status := http.StatusOK
	if fault := s.dbFault.Fault(); fault != nil {
		status = http.StatusServiceUnavailable
		response.Status = "unhealthy"
		response.Fault = fault.Reason
	}

	writer.WriteHeader(status)

	if s.config.Node.Region != "" {
		response.Node.Region = s.config.Node.Region
	}

	data, err := json.Marshal(response)
	if err != nil {
		return err
	}

	_, err = writer.Write(data)

	return err
}

// LimitsRateLimit is the rate-limit section of the /api/mgmt/limits response.
type LimitsRateLimit struct {
	Enabled           bool     `json:"enabled"`
	RequestsPerMinute int      `json:"requestsPerMinute,omitempty"`
	Burst             int      `json:"burst,omitempty"`
	CallerRemaining   *float64 `json:"callerRemaining,omitempty"`
}

// LimitsConcurrency is the concurrency section of the /api/mgmt/limits response.
type LimitsConcurrency struct {
	Enabled        bool `json:"enabled"`
	Max            int  `json:"max,omitempty"`
	CallerInFlight *int `json:"callerInFlight,omitempty"`
}

// LimitsResponse is the body of GET /api/mgmt/limits.
//
// CallerIP echoes the client IP the limiter resolved for this request
// (respecting trusted_proxies), and CallerBucket says which bucket the
// caller's traffic is accounted against — "ip" or "token" — so diagnosing a
// bucketing misconfiguration is a single curl instead of a log dive.
type LimitsResponse struct {
	RateLimit    LimitsRateLimit   `json:"rateLimit"`
	Concurrency  LimitsConcurrency `json:"concurrency"`
	CallerIP     string            `json:"callerIp"`
	CallerBucket string            `json:"callerBucket"`
}

func (s *Server) getLimits(writer http.ResponseWriter, req *http.Request) error {
	cfg := s.rateLimiter.Config()
	key, kind, ip := s.rateLimiter.CallerBucket(req)
	state := s.rateLimiter.StateFor(key)

	resp := LimitsResponse{
		RateLimit:    LimitsRateLimit{Enabled: cfg.RequestsPerMinute > 0},
		Concurrency:  LimitsConcurrency{Enabled: cfg.MaxConcurrent > 0},
		CallerIP:     ip,
		CallerBucket: kind,
	}
	if resp.RateLimit.Enabled {
		resp.RateLimit.RequestsPerMinute = cfg.RequestsPerMinute
		resp.RateLimit.Burst = cfg.Burst
		remaining := state.Remaining
		resp.RateLimit.CallerRemaining = &remaining
	}
	if resp.Concurrency.Enabled {
		resp.Concurrency.Max = cfg.MaxConcurrent
		inFlight := state.InFlight
		resp.Concurrency.CallerInFlight = &inFlight
	}

	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(http.StatusOK)
	data, err := json.Marshal(resp)
	if err != nil {
		return err
	}
	_, err = writer.Write(data)
	return err
}

func (s *Server) getVersion(writer http.ResponseWriter, _ *http.Request) error {
	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(http.StatusOK)

	versionInfo := version.Get()

	data, err := json.Marshal(versionInfo)
	if err != nil {
		return err
	}

	_, err = writer.Write(data)

	return err
}

func (s *Server) serveFile(fs embed.FS, fileName string) func(writer http.ResponseWriter, _ *http.Request) error {
	return func(writer http.ResponseWriter, _ *http.Request) error {
		fileData, err := fs.ReadFile(fileName)
		if err != nil {
			http.Error(writer, "File not found", http.StatusNotFound)

			return err
		}

		// Only when we can actually name it: setting an empty Content-Type is
		// worse than setting none, because it suppresses net/http's sniffing
		// (see contentTypeForFile).
		if contentType := contentTypeForFile(fileName); contentType != "" {
			writer.Header().Set("Content-Type", contentType)
		}

		// Framing protection only: the /openapi explorer loads its renderer
		// from a CDN by design, so a fetch policy would just break it.
		s.applyBaselineHeaders(writer)

		writer.WriteHeader(http.StatusOK)

		if _, err := writer.Write(fileData); err != nil {
			return err
		}

		return nil
	}
}

// docsHostMatches reports whether the request Host (which may carry a port)
// equals the configured docs host, case-insensitively. The port is stripped
// from reqHost only: a docs host configured with a port never matches.
func docsHostMatches(reqHost, docsHost string) bool {
	host := reqHost
	if h, _, err := net.SplitHostPort(reqHost); err == nil {
		host = h
	}

	return strings.EqualFold(strings.TrimSuffix(host, "."), strings.TrimSuffix(docsHost, "."))
}

// serveDocsRedirect is the handler for /docs and /docs/*path: the page moved
// to the same path, without the /docs prefix, on the documentation site.
func (s *Server) serveDocsRedirect(writer http.ResponseWriter, req *http.Request) error {
	s.redirectToDocsSite(writer, req, strings.TrimPrefix(req.URL.Path, "/docs"))

	return nil
}

// serveDocsRootFileRedirect redirects a root file the documentation site
// publishes (/llms.txt, /llms-full.txt) to the same path there.
func (s *Server) serveDocsRootFileRedirect(writer http.ResponseWriter, req *http.Request) error {
	s.redirectToDocsSite(writer, req, req.URL.Path)

	return nil
}

// redirectToDocsSite answers with a permanent redirect to docsPath on the
// documentation site, https://<server.docs_host>, keeping the query string.
//
// The documentation used to be embedded in the binary and served at /docs.
// It is now a separate static site, so the binary only keeps the old
// addresses alive. Two cases answer 404 instead of redirecting:
//   - server.docs_host is empty: the operator opted out of the redirect;
//   - the request already arrived on the docs host: its DNS still points at
//     this server, and redirecting would send the browser back here forever.
func (s *Server) redirectToDocsSite(writer http.ResponseWriter, req *http.Request, docsPath string) {
	docsHost := strings.ToLower(strings.TrimSpace(s.config.Server.DocsHost))
	if docsHost == "" || docsHostMatches(req.Host, docsHost) {
		http.NotFound(writer, req)

		return
	}

	// path.Clean on a rooted path keeps the target on the docs host: a
	// request for /docs//acme.com cleans to /acme.com, never to a host.
	target := "https://" + docsHost + path.Clean("/"+docsPath)
	if req.URL.RawQuery != "" {
		target += "?" + req.URL.RawQuery
	}

	http.Redirect(writer, req, target, http.StatusMovedPermanently)
}

// embedWidgetV1Path is where the status0 build emits the compiled embeddable
// status widget (see web/status0/package.json's `build:widget` script), inside
// the same dist that becomes the embedded status0res filesystem.
const embedWidgetV1Path = "status0res/embed/v1/widget.js"

// serveEmbedWidgetV1 serves the embeddable status widget (spec
// 2026-08-08-08) at /embed/v1/widget.js — the script customers paste onto
// their own sites:
//
//	<script async src="https://<host>/embed/v1/widget.js" data-page="org/slug"></script>
//
// EVERYTHING UNDER /embed/v1/ IS A FROZEN PUBLIC CONTRACT. Once a customer has
// pasted the snippet we can never take the URL away or change what the script
// does; a behavior change ships as a new /embed/v2/widget.js route alongside
// this one. The long cache lifetime (1 h, versus 60 s for the summary data the
// widget polls) is deliberate: the script is immutable within a version, only
// the data behind it moves.
func (s *Server) serveEmbedWidgetV1(writer http.ResponseWriter, req *http.Request) error {
	data, err := fs.ReadFile(s.status0FSOrDefault(), embedWidgetV1Path)
	if err != nil {
		slog.ErrorContext(req.Context(), "Embed widget asset missing", "error", err)
		http.Error(writer, "Not found", http.StatusNotFound)

		return nil
	}

	writer.Header().Set("Content-Type", contentTypeJS+"; charset=utf-8")
	writer.Header().Set("Cache-Control", "public, max-age=3600")
	writer.WriteHeader(http.StatusOK)
	_, _ = writer.Write(data)

	return nil
}

// demoShortcutLocation is the canonical published link the /demo shortcut
// redirects to (see web/docs/docs/intro.md and configuration/index.md). The
// incoming request's query string is never forwarded: a stray ?returnTo= on a
// demo link is ignored by the auto-login anyway (web/dash0/src/routes/login.tsx).
const demoShortcutLocation = config.DashboardBasePath + "/login?demo=true"

// serveDemoShortcut implements the one-word /demo and /demo/ entry point into
// the shared public live demo (spec 2026-09-08-02). The gate is a
// request-time read of s.config.Demo.Enabled, not a registration-time one, so
// toggling demo.enabled takes effect on the next request with no restart and
// no special-casing in the router-building path:
//
//   - Demo enabled: 302 Found (never 301 — browsers cache permanent
//     redirects, and the shortcut must stop working the moment an operator
//     turns the demo off) to demoShortcutLocation.
//   - Demo disabled: delegate to serveAppRoot, so a self-hosted instance
//     without a demo sees no change at all — never a redirect into a login
//     page that then shows an ordinary form.
func (s *Server) serveDemoShortcut(writer http.ResponseWriter, req *http.Request) error {
	if !s.config.Demo.Enabled {
		return s.serveAppRoot(writer, req)
	}

	http.Redirect(writer, req, demoShortcutLocation, http.StatusFound)

	return nil
}

// serveDemoCampaignShortcut turns a campaign link — /demo/<source> — into the
// canonical /demo/?utm_source=<source>, so one memorable path per channel can
// be printed, posted or handed out and still be attributable. The redirect is
// a 302 for the same reason the plain shortcut is one: a 301 would be cached
// by the browser and outlive the campaign, and outlive demo mode being turned
// off.
//
// The source segment is attacker-controlled, so it is only ever re-emitted
// url-encoded into a fixed /demo/ prefix — the Location is built, never
// concatenated, which is what keeps this from being an open redirect or a
// header-injection point. Any query string on the way in is dropped rather
// than merged, matching serveDemoShortcut's rule that an incoming query on a
// demo link is never forwarded.
//
// With demo mode off it delegates to serveAppRoot exactly like the plain
// shortcut, so a self-hosted instance 404s these paths instead of advertising
// a demo it does not run.
func (s *Server) serveDemoCampaignShortcut(writer http.ResponseWriter, req *http.Request) error {
	if !s.config.Demo.Enabled {
		return s.serveAppRoot(writer, req)
	}

	source := strings.Trim(strings.TrimPrefix(req.URL.Path, "/demo/"), "/")
	if source == "" {
		// Defensive: /demo/ has its own exact route, so this is unreachable
		// through the router. Land on the plain shortcut rather than emit
		// utm_source=.
		http.Redirect(writer, req, demoShortcutLocation, http.StatusFound)

		return nil
	}

	location := "/demo/?" + url.Values{"utm_source": []string{source}}.Encode()

	http.Redirect(writer, req, location, http.StatusFound)

	return nil
}

// serveAppRoot determines whether to proxy to dev server or serve static files.
func (s *Server) serveAppRoot(writer http.ResponseWriter, req *http.Request) error {
	// Nothing under /api/ ever serves the SPA: an unmatched path in the API
	// namespace answers with the standard JSON error shape so non-browser
	// clients (MCP probes included) never receive text/html.
	if strings.HasPrefix(req.URL.Path, "/api/") {
		handlerBase := base.NewHandlerBase(s.config)

		return handlerBase.WriteError(writer, http.StatusNotFound, base.ErrorCodeNotFound, "API route not found")
	}

	// Redirect root to the operator dashboard
	if req.URL.Path == "/" {
		http.Redirect(writer, req, config.DashboardBasePath+"/", http.StatusFound)

		return nil
	}

	// Check if any redirect rule matches
	for i := range s.config.Server.Redirects {
		rule := &s.config.Server.Redirects[i]
		if redirectRuleMatches(req.URL.Path, rule.PathPrefix) {
			return s.serveAppRedirect(writer, req, *rule, nil)
		}
	}

	// Nothing matched. There is no longer a catch-all SPA shell to fall back
	// on (the legacy web/dash app was retired), so an unmatched path is a
	// plain 404 rather than the old dashboard rendered under a typo'd URL.
	writer.Header().Set("Content-Type", contentTypeHTML)
	s.applyBaselineHeaders(writer)
	writer.WriteHeader(http.StatusNotFound)

	_, err := io.WriteString(writer, notFoundHTML)

	return err
}

// notFoundHTML is the body served for an unmatched path. Self-contained on
// purpose: it must render without any SPA asset, since the whole point is that
// no SPA answers this path.
const notFoundHTML = `<!doctype html>
<html lang="en"><head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Not found</title>
<style>
:root{color-scheme:light dark}
body{margin:0;min-height:100vh;display:flex;align-items:center;justify-content:center;
font:16px/1.6 system-ui,-apple-system,"Segoe UI",Roboto,sans-serif}
main{max-width:28rem;padding:2rem;text-align:center}
h1{font-size:1.25rem;margin:0 0 .75rem}
p{margin:.5rem 0;opacity:.85}
</style></head>
<body><main>
<h1>Not found</h1>
<p>There is nothing at this address.</p>
</main></body></html>
`

// redirectRuleMatches reports whether a request path is covered by a
// SP_REDIRECTS rule's path prefix.
//
// The prefix is matched as WHOLE PATH SEGMENTS — exact, or followed by a slash
// — never as a raw string prefix. That distinction became load-bearing when the
// dashboard moved to the single-letter base "/d" (spec 2026-09-09-01): a bare
// strings.HasPrefix would route /docs, /demo and /dashboard-anything into the
// dashboard's dev server, and /s would swallow every path starting with an s.
//
// "/" is the documented catch-all rule (config.ParseRedirectRule accepts
// "/:host:port") and keeps matching everything.
func redirectRuleMatches(reqPath, prefix string) bool {
	if prefix == "" || prefix == "/" {
		return true
	}

	trimmed := strings.TrimSuffix(prefix, "/")

	return reqPath == trimmed || strings.HasPrefix(reqPath, trimmed+"/")
}

// serveAppRedirect proxies requests to the configured dev server.
// If a fallback function is provided and the proxy fails (e.g., dev server is down),
// the fallback is used to serve from embedded static files instead of returning 502.
func (s *Server) serveAppRedirect(
	writer http.ResponseWriter,
	req *http.Request,
	rule config.RedirectRule,
	fallback func(http.ResponseWriter, *http.Request) error,
) error {
	// Build the new path by replacing the matched prefix with the target path
	newPath := rule.TargetPath + strings.TrimPrefix(req.URL.Path, rule.PathPrefix)

	slog.DebugContext(req.Context(), "Proxying request",
		"originalPath", req.URL.Path,
		"targetHost", rule.TargetHost,
		"newPath", newPath,
	)

	//nolint:exhaustruct // Only Scheme and Host are needed for reverse proxy
	targetURL := &url.URL{
		Scheme: schemeHTTP,
		Host:   rule.TargetHost,
	}

	//nolint:exhaustruct // Only Rewrite and ModifyResponse are needed
	proxy := &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(targetURL)
			r.Out.URL.Path = newPath
			r.Out.URL.RawPath = newPath
		},
		ModifyResponse: func(resp *http.Response) error {
			resp.Header.Set("X-Proxied-By", "solidping-dev")
			return nil
		},
	}

	// When the dev server is unreachable, fall back to embedded static files
	if fallback != nil {
		proxy.ErrorHandler = func(writer http.ResponseWriter, errReq *http.Request, err error) {
			ctx := errReq.Context()
			slog.WarnContext(ctx, "Dev server proxy failed, falling back to embedded files",
				"error", err,
				"targetHost", rule.TargetHost,
				"path", req.URL.Path,
			)

			if fbErr := fallback(writer, req); fbErr != nil {
				slog.ErrorContext(ctx, "Fallback static serving failed", "error", fbErr)
				http.Error(writer, "Internal server error", http.StatusInternalServerError)
			}
		}
	}

	proxy.ServeHTTP(writer, req)

	return nil
}

// proxyPostHog reverse-proxies dashboard analytics traffic to PostHog through
// the SolidPing origin (config.PostHogProxyPath). Serving capture first-party
// keeps ad blockers that block requests to *.posthog.com from dropping events.
func (s *Server) proxyPostHog(writer http.ResponseWriter, req *http.Request) error {
	// Nothing to forward when analytics is off — the dashboard never targets
	// this path in that case, so a stray hit is just noise.
	if !s.config.PostHog.Active() {
		handlerBase := base.NewHandlerBase(s.config)

		return handlerBase.WriteError(writer, http.StatusNotFound, base.ErrorCodeNotFound, "Not found")
	}

	// /static/ carries posthog-js assets (toolbar, surveys, recorder), which
	// PostHog Cloud serves from a separate host; everything else is ingestion.
	upstream := s.config.PostHog.ResolvedHost()
	if strings.HasPrefix(req.URL.Path, config.PostHogProxyPath+"/static/") {
		upstream = config.DefaultPostHogAssetsHost
	}

	target, err := url.Parse(upstream)
	if err != nil {
		return fmt.Errorf("parse posthog upstream %q: %w", upstream, err)
	}

	// Strip the proxy prefix so the upstream receives the path it expects.
	upstreamPath := strings.TrimPrefix(req.URL.Path, config.PostHogProxyPath)

	//nolint:exhaustruct // Only Rewrite and ModifyResponse are needed for reverse proxying.
	proxy := &httputil.ReverseProxy{
		Rewrite: func(proxyReq *httputil.ProxyRequest) {
			proxyReq.SetURL(target)
			proxyReq.Out.URL.Path = upstreamPath
			proxyReq.Out.URL.RawPath = upstreamPath
			// The upstream routes and TLS-terminates on its own hostname.
			proxyReq.Out.Host = target.Host
			// Preserve the visitor IP so PostHog geolocates the real client,
			// not the SolidPing server.
			proxyReq.SetXForwarded()
		},
		// PostHog Cloud answers its own Access-Control-* headers. Left in
		// place, they land ALONGSIDE the ones corsMiddleware already set on
		// this response, so the client sees each header twice — a repeated
		// Access-Control-Allow-Origin fails the CORS check outright, even
		// though curl and every other non-browser probe cannot tell the
		// difference (spec 2026-08-30-09). Exactly one layer must own these
		// headers; stripping the upstream's here leaves corsMiddleware as
		// that one layer.
		ModifyResponse: func(resp *http.Response) error {
			for header := range resp.Header {
				if strings.HasPrefix(header, "Access-Control-") {
					resp.Header.Del(header)
				}
			}

			return nil
		},
	}

	proxy.ServeHTTP(writer, req)

	return nil
}

// legacySPALocation maps a request path under a retired SPA prefix onto the
// same path under the prefix that replaced it, returning false when the path is
// not under a retired prefix at all.
//
// The retired prefixes are permanent, with no sunset (spec 2026-09-09-01): the
// cost is two route registrations, and every link that ever escaped into the
// world — an email sent last month, a bookmark, a Slack message, a
// search-engine index entry — still points at the old one.
//
// Only the LEADING prefix segment is rewritten, so a remaining segment that
// happens to spell "dash0" further down is carried over untouched.
func legacySPALocation(reqPath string) (string, bool) {
	mappings := [...][2]string{
		{config.LegacyDashboardBasePath, config.DashboardBasePath},
		{config.LegacyStatusBasePath, config.StatusBasePath},
	}

	for i := range mappings {
		legacy, current := mappings[i][0], mappings[i][1]

		if reqPath == legacy {
			return current, true
		}

		if strings.HasPrefix(reqPath, legacy+"/") {
			return current + strings.TrimPrefix(reqPath, legacy), true
		}
	}

	return "", false
}

// serveLegacySPARedirect answers a request on a retired SPA prefix with a
// permanent redirect onto the current one, preserving the rest of the path and
// the query string verbatim (?demo=true, ?returnTo=… must survive the hop).
//
// It runs BEFORE redirectRenamedOrgSPA, so a bookmark that carries both a
// retired prefix and a renamed org slug costs two hops — one per concern — and
// the slug hop lands on the new prefix.
func (s *Server) serveLegacySPARedirect(writer http.ResponseWriter, req *http.Request) error {
	location, ok := legacySPALocation(req.URL.EscapedPath())
	if !ok {
		// Unreachable through the registered routes; treated as "nothing here"
		// rather than redirecting to a guessed location.
		http.NotFound(writer, req)

		return nil
	}

	// location is derived from EscapedPath(), so it is already in wire form:
	// it is concatenated rather than routed through url.URL.Path, which would
	// escape the percent signs a second time.
	if req.URL.RawQuery != "" {
		location += "?" + req.URL.RawQuery
	}

	http.Redirect(writer, req, location, http.StatusMovedPermanently)

	return nil
}

// serveDash0Root serves the dash0 status dashboard.
func (s *Server) serveDash0Root(writer http.ResponseWriter, req *http.Request) error {
	// A bookmarked /d/orgs/<old slug>/... URL still works after a rename.
	if s.redirectRenamedOrgSPA(writer, req) {
		return nil
	}

	// Check if any redirect rule matches for development proxying
	for i := range s.config.Server.Redirects {
		rule := &s.config.Server.Redirects[i]
		if redirectRuleMatches(req.URL.Path, rule.PathPrefix) {
			return s.serveAppRedirect(writer, req, *rule, s.serveDash0Static)
		}
	}

	// Serve from embedded dash0 files
	return s.serveDash0Static(writer, req)
}

// serveDash0Static serves static files from the embedded dash0res filesystem.
func (s *Server) serveDash0Static(writer http.ResponseWriter, req *http.Request) error {
	// Strip the dashboard base prefix and build file path
	reqPath := strings.TrimPrefix(req.URL.Path, config.DashboardBasePath)
	if reqPath == "" {
		reqPath = "/"
	}

	filePath := path.Join("dash0res", reqPath)

	slog.InfoContext(req.Context(), "Serving dash0 static file", "path", filePath)

	maxAgeSeconds := 31536000 // 1 year for assets

	// The asset is streamed, not read into a []byte: a dashboard reload pulls
	// the whole hashed bundle, and a heap copy per request is anonymous memory
	// the GC has to chase. See writeEmbeddedFile.
	if !embeddedFileExists(dash0Files, filePath) {
		// Not a file (missing, or a directory such as the bare "/d/"):
		// serve index.html so the SPA can route it client-side.
		maxAgeSeconds = 60 // Shorter cache for index.html
		filePath = path.Join("dash0res", "index.html")
	}

	writer.Header().Set("Cache-Control", fmt.Sprintf("public, max-age=%d", maxAgeSeconds))

	// Every embedded dash0 response carries the dashboard policy (spec
	// 2026-09-25-28); the shell is what it protects, and the service worker
	// script inherits it too. The policy reflects the request's own origin,
	// hence the Vary: a shared cache must not hand an http:// shell's policy
	// to an https:// visitor.
	s.applyDashboardHeaders(writer, req)
	writer.Header().Add("Vary", "X-Forwarded-Proto")

	if err := writeEmbeddedFile(writer, dash0Files, filePath, staticContentType(filePath)); err != nil {
		handleEmbeddedServeError(req.Context(), writer, "dash0", err)
	}

	return nil
}

// serveStatus0Root serves the status0 public status page app.
func (s *Server) serveStatus0Root(writer http.ResponseWriter, req *http.Request) error {
	// A pasted /s/<old slug>/<page> link still works after a rename.
	if s.redirectRenamedOrgSPA(writer, req) {
		return nil
	}

	for i := range s.config.Server.Redirects {
		rule := &s.config.Server.Redirects[i]
		if redirectRuleMatches(req.URL.Path, rule.PathPrefix) {
			return s.serveAppRedirect(writer, req, *rule, s.serveStatus0Static)
		}
	}

	return s.serveStatus0Static(writer, req)
}

// status0FSOrDefault returns the status0 filesystem, falling back to the real
// embedded status0Files when s.status0FS is unset (the normal, non-test case).
func (s *Server) status0FSOrDefault() fs.FS {
	if s.status0FS != nil {
		return s.status0FS
	}

	return status0Files
}

// serveStatus0Static serves static files from the embedded status0res filesystem.
func (s *Server) serveStatus0Static(writer http.ResponseWriter, req *http.Request) error {
	reqPath := strings.TrimPrefix(req.URL.Path, config.StatusBasePath)
	if reqPath == "" {
		reqPath = "/"
	}

	fsys := s.status0FSOrDefault()
	filePath := path.Join("status0res", reqPath)

	maxAgeSeconds := 31536000 // 1 year for assets
	servingIndexFallback := false

	if !embeddedFileExists(fsys, filePath) {
		// Not a file (missing, or a directory such as the bare "/s/"):
		// the SPA shell handles it.
		servingIndexFallback = true
		filePath = path.Join("status0res", "index.html")
	}

	// The shell's directive comes from statuspagecache, not a literal: it is a
	// public status-page surface and has to carry the same freshness contract as
	// its custom-domain twin, stale-while-revalidate included (spec
	// 2026-09-22-09). A pinning test asserts the two shells agree, and a literal
	// here is how they stopped agreeing.
	if servingIndexFallback {
		writer.Header().Set("Cache-Control",
			statuspagecache.Control(models.StatusPageVisibilityPublic, statuspagecache.PageMaxAge))
	} else {
		writer.Header().Set("Cache-Control", fmt.Sprintf("public, max-age=%d", maxAgeSeconds))
	}

	if !servingIndexFallback {
		// Assets are not documents, but the policy costs nothing and keeps
		// "every status0 response has one" a simple invariant to test.
		s.applyStatusPageHeaders(writer, false, nil)

		// Hashed assets are streamed rather than copied onto the heap: the
		// status0 bundle is the large one here, and a per-request copy is
		// anonymous memory the GC has to chase. See writeEmbeddedFile.
		err := writeEmbeddedFile(writer, fsys, filePath, staticContentType(filePath))
		if err != nil {
			handleEmbeddedServeError(req.Context(), writer, "status0", err)
		}

		return nil
	}

	// The SPA shell alone is read into memory, because it is REWRITTEN before
	// being sent: for a status-page path, per-page Open Graph / Twitter Card
	// metadata is injected so shared links get a rich preview. Non-status-page
	// paths and missing/disabled/private pages keep the generic head (no
	// page-existence leak). It is a few kilobytes, so the copy is irrelevant
	// next to the hashed assets streamed above.
	//
	// A `password` page keeps the generic head too, and that is not an
	// oversight to be fixed: status0MetaForPath resolves the page WITHOUT
	// installing the request's unlock grant, so statuspagelock.Allows denies by
	// default and no gated page's name or description is ever injected here.
	// That is why this shell stays safe to serve as a single shared-cacheable
	// artifact, unlike its custom-domain twin — there, the host IS the page, so
	// the meta is injected unconditionally and the directive has to follow the
	// page's visibility (serveStatus0IndexForCustomHost, spec 2026-08-22-06).
	data, err := fs.ReadFile(fsys, filePath)
	if err != nil {
		slog.ErrorContext(req.Context(), "Error reading status0 file", "error", err)
		http.Error(writer, "File not found", http.StatusNotFound)

		return nil
	}

	if page, orgSlug, ok := s.status0PageForPath(req, reqPath); ok {
		meta := status0MetaForPage(req, &page, orgSlug)
		doc := injectStatus0Meta(string(data), &meta)
		data = []byte(injectStatus0NoScript(req, doc, &page, orgSlug))
	}

	// The status-page policy (spec 2026-09-25-28): first-party fetches only,
	// so an operator's custom stylesheet cannot url() a third party, and
	// frame-ancestors widened by the owning org's embed allowlist. Keyed on
	// the URL's org segment, which the shared cache also keys on.
	s.applyStatusPageHeaders(writer, true, s.statusPageEmbedOrigins(req.Context(), statusPathOrgSlug(req.URL.Path)))

	// The injected og:url derives its scheme from X-Forwarded-Proto, so the
	// shell varies on it exactly like the custom-domain one. Hashed assets do
	// not, so they keep their unqualified year-long entry.
	// Add, not Set: the process-wide compression wrapper (server.compression)
	// runs outside this handler and already added its own
	// "Vary: Accept-Encoding" — Set would silently discard it.
	writer.Header().Add("Vary", statuspagecache.VaryPublic)
	writer.Header().Set("Content-Type", contentTypeHTML)

	if _, err := writer.Write(data); err != nil {
		return err
	}

	return nil
}

// staticContentType maps a static asset's extension to its content type,
// returning "" for anything unrecognized so the caller sniffs it instead.
func staticContentType(filePath string) string {
	switch {
	case strings.HasSuffix(filePath, ".css"):
		return contentTypeCSS
	case strings.HasSuffix(filePath, ".js"):
		return contentTypeJS
	case strings.HasSuffix(filePath, ".svg"):
		return contentTypeSVG
	case strings.HasSuffix(filePath, ".html"):
		return contentTypeHTML
	case strings.HasSuffix(filePath, ".png"):
		return contentTypePNG
	case strings.HasSuffix(filePath, ".ico"):
		return contentTypeICO
	default:
		return ""
	}
}

// runStartupJob runs the startup job synchronously to ensure critical resources
// (like the default organization) exist before workers start.
func (s *Server) runStartupJob(ctx context.Context) error {
	jobDef := &jobtypes.StartupJobDefinition{}

	jobRun, err := jobDef.CreateJobRun(json.RawMessage("{}"))
	if err != nil {
		return fmt.Errorf("failed to create startup job run: %w", err)
	}

	jctx := &jobdef.JobContext{
		DB:        s.dbService.DB(),
		DBService: s.dbService,
		Services:  s.services,
		AppConfig: s.config,
		Logger:    slog.Default().With("job", "startup"),
	}

	if err := jobRun.Run(ctx, jctx); err != nil {
		return fmt.Errorf("startup job failed: %w", err)
	}

	slog.DebugContext(ctx, "Startup job completed successfully")

	return nil
}

// serveHTTP runs the plain HTTP listener (and, when acme.enabled, the in-server
// TLS listeners) until ctx is canceled or the listener fails, then drains them.
// It is the body of Start's API-role branch, extracted so Start stays readable.
func (s *Server) serveHTTP(ctx context.Context) error {
	slog.DebugContext(ctx, "Starting HTTP server", "listen", s.config.Server.Listen)

	const readHeaderTimeout = 10 * time.Second

	topHandler := s.handlerWithCustomDomains(s.handler)

	srv := &http.Server{
		Addr:              s.config.Server.Listen,
		Handler:           topHandler,
		ReadHeaderTimeout: readHeaderTimeout,
	}

	// In-server TLS (opt-in): two extra listeners feeding the SAME handler
	// chain, so custom-host routing applies unchanged over HTTPS.
	if err := s.startTLSEdge(ctx, topHandler); err != nil {
		return err
	}

	// Bind first, serve second: the ready line must only be written once the
	// port is actually ours, and a bind failure is reported right here.
	listenAddr := srv.Addr
	if listenAddr == "" {
		listenAddr = ":http" // what ListenAndServe binds for an empty Addr
	}

	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", listenAddr)
	if err != nil {
		slog.ErrorContext(ctx, "HTTP server error", "error", err)

		return err
	}

	s.logReady(ctx, slog.Default(), listener.Addr())

	// Serve HTTP in a goroutine
	serverErr := make(chan error, 1)

	go func() {
		if err := srv.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.ErrorContext(ctx, "HTTP server error", "error", err)
			serverErr <- err
		}
	}()

	// Wait for shutdown signal or server error
	select {
	case <-ctx.Done():
		// Graceful shutdown initiated
		slog.InfoContext(ctx, "Shutting down server", "timeout", s.config.Server.ShutdownTimeout)
	case err := <-serverErr:
		// Server failed to start or encountered an error
		return err
	}

	// Close the realtime hub first: it terminates every held-open realtime
	// WebSocket connection so srv.Shutdown (which waits for active
	// connections) can drain instead of hanging until the shutdown timeout.
	if s.realtimeHub != nil {
		s.realtimeHub.Close()
	}

	// Same for agent connections, which srv.Shutdown cannot see either: end
	// them now and wait for their agent.disconnected {server_shutdown} rows,
	// or every restart leaves orphan agent.connected events behind.
	s.closeAgentConnections(ctx)

	// Shutdown HTTP server first to stop accepting new requests.
	// Using a fresh context for the shutdown timeout after main ctx is canceled.
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), s.config.Server.ShutdownTimeout)
	defer shutdownCancel()

	//nolint:contextcheck // shutdownCtx intentionally separate for timeout management
	if err := srv.Shutdown(shutdownCtx); err != nil {
		//nolint:contextcheck // shutdownCtx intentionally separate for timeout management
		slog.ErrorContext(shutdownCtx, "HTTP server shutdown error", "error", err)
	}

	if s.tlsEdge != nil {
		//nolint:contextcheck // shutdownCtx intentionally separate for timeout management
		if err := s.tlsEdge.Shutdown(shutdownCtx); err != nil {
			//nolint:contextcheck // shutdownCtx intentionally separate for timeout management
			slog.ErrorContext(shutdownCtx, "TLS edge shutdown error", "error", err)
		}
	}

	// The audit stream's kept syslog connections (spec 2026-12-16-06 §3).
	notifications.CloseSyslogConnections()

	return nil
}

// closeAgentConnections ends every live agent WebSocket connection and waits,
// bounded by the server shutdown timeout, for their teardown and every pending
// agent connection event write. No-op when the agent routes were never built.
func (s *Server) closeAgentConnections(ctx context.Context) {
	if s.agentWS == nil {
		return
	}

	s.agentWS.Close()

	// A zero timeout (bare test configs) would abandon the wait instantly.
	const fallbackTimeout = 10 * time.Second

	timeout := s.config.Server.ShutdownTimeout
	if timeout <= 0 {
		timeout = fallbackTimeout
	}

	waitCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
	defer cancel()

	if err := s.agentWS.WaitForEvents(waitCtx); err != nil {
		slog.WarnContext(ctx, "Agent connection events still pending at shutdown", "error", err)
	}
}

// logNodeStart logs the node configuration, then the star invitation.
func (s *Server) logNodeStart(ctx context.Context) {
	if s.config.Node.Region != "" {
		slog.InfoContext(ctx, "Starting SolidPing node", "role", s.config.Node.Role, "region", s.config.Node.Region)
	} else {
		slog.InfoContext(ctx, "Starting SolidPing node", "role", s.config.Node.Role)
	}

	s.logStarPrompt(ctx)
}

// logStarPrompt logs the one-line GitHub star invitation, once per process
// start, unless the operator turned it off (SP_APP_STARPROMPT=false).
func (s *Server) logStarPrompt(ctx context.Context) {
	if s.config.App.StarPrompt {
		slog.InfoContext(ctx, "If SolidPing is useful to you, a star helps: https://github.com/solidping/solidping")
	}
}

// Start starts the HTTP server and blocks until shutdown.
func (s *Server) Start(ctx context.Context) error {
	// A structural database fault is terminal: arm the latch so the first one
	// any runner sees unwinds this exact context, taking the whole process
	// through the ordinary graceful-shutdown path (HTTP drained, runners given
	// their timeout) rather than an os.Exit from a random goroutine. Armed
	// before any runner starts; Arm also fires retroactively if a fault somehow
	// beat us here.
	ctx, faultShutdown := s.armDatabaseFaultShutdown(ctx)
	defer faultShutdown()

	// Start profiler server (no-op if disabled)
	if err := s.profilerSrv.Start(ctx); err != nil {
		return fmt.Errorf("failed to start profiler server: %w", err)
	}

	s.logNodeStart(ctx)

	// Create independent cancellable context for job runners
	// This is NOT derived from ctx so that database operations can complete
	// during shutdown even after the shutdown signal is received
	runnerCtx, cancel := context.WithCancel(context.Background())
	s.cancelCtx = cancel

	// Start MCP session cleanup
	s.mcpHandler.Start(runnerCtx) //nolint:contextcheck // runnerCtx is intentionally separate from request context

	// Start JMAP inbox supervisor (idle when email_inbox not configured).
	// runnerCtx is intentionally separate from request context.
	//
	// Deliberately NOT gated on s.config.Node.Role, unlike the job worker and
	// check worker below: a static role assignment picks a leader that cannot
	// fail over, so the one pod configured to consume the mailbox taking a
	// crash-loop would silently stop all inbound email. runJMAPManager holds a
	// Postgres advisory lock instead — same "one consumer" outcome, but the
	// lock is released when its holder dies and the next replica picks the
	// mailbox up within the retry interval (spec 2026-08-22-01, layer 2).
	if s.jmapManager != nil {
		s.workersWg.Add(1)

		//nolint:contextcheck // runnerCtx is intentionally separate from request context
		go s.runJMAPManager(runnerCtx)
	}

	s.startReplicaRunners(runnerCtx) //nolint:contextcheck // runnerCtx is intentionally separate from request context

	// Start Slack Socket Mode supervisor when configured. The supervisor
	// dials Slack's outgoing WebSocket and dispatches events through the
	// shared Dispatch* functions; the HTTPS webhook handlers stay registered
	// but receive no traffic while Socket Mode is active (Slack picks one
	// transport per app at configuration time).
	if s.slackSocketSupervisor != nil {
		s.workersWg.Add(1)

		//nolint:contextcheck // runnerCtx is intentionally separate from request context
		go s.runSlackSocketSupervisor(runnerCtx)
	}

	// Start the Discord Gateway supervisor when configured. Unlike Slack's
	// Socket Mode this is not an alternative transport: the HTTP interactions
	// endpoint and the Gateway carry DIFFERENT traffic, and both are needed for
	// full parity — buttons and slash commands over HTTP, everything a human
	// types (thread replies, mention commands) over the Gateway.
	if s.discordGatewaySupervisor != nil {
		s.workersWg.Add(1)

		//nolint:contextcheck // runnerCtx is intentionally separate from request context
		go s.runDiscordGatewaySupervisor(runnerCtx)
	}

	// Telegram boot-time sanity check + webhook self-heal (no-op unless this
	// node serves the API and Telegram is configured). Best-effort and off the
	// startup path: a Telegram outage must never stop the server from booting.
	//
	// A headless node serves no webhook, so it must not re-point Telegram's.
	if !s.headless {
		//nolint:contextcheck // runnerCtx is intentionally separate from request context
		go bootstrapTelegram(runnerCtx, s.dbService, s.config)
	}
	// Run startup job synchronously to ensure default org exists before workers start
	if s.config.ShouldRunJobs() {
		if err := s.runStartupJob(ctx); err != nil {
			slog.ErrorContext(ctx, "Failed to run startup job", "error", err)
		}
	}

	// Start job worker (only if role allows)
	if s.config.ShouldRunJobs() {
		s.startJobWorker(runnerCtx) //nolint:contextcheck // runnerCtx is intentionally separate from request context
	} else {
		slog.InfoContext(ctx, "Skipping job worker", "role", s.config.Node.Role)
	}

	// Start check worker (only if role allows)
	if s.config.ShouldRunChecks() {
		// Validate worker region against defined regions
		regionSvc := regions.NewService(s.dbService)
		workerRegion := s.config.Server.CheckWorker.Region
		if err := regionSvc.ValidateWorkerRegion(ctx, workerRegion); err != nil {
			return fmt.Errorf("region validation failed: %w", err)
		}
		slog.DebugContext(ctx, "Worker region validated", "region", workerRegion)

		s.startCheckWorker(runnerCtx) //nolint:contextcheck // runnerCtx is intentionally separate from request context
	} else {
		slog.InfoContext(ctx, "Skipping check worker", "role", s.config.Node.Role)
	}

	// The startup job has run and the workers are up: a headless caller may
	// now resolve org-scoped state (the default org exists on a fresh DB).
	s.markReady()

	// Serve the API surfaces (HTTP + the embedded heartbeat beat listeners), or
	// simply wait for shutdown when this node's role does not serve them.
	if err := s.serveAPIOrWait(ctx, runnerCtx); err != nil {
		return err
	}

	// Signal runners to stop accepting new work AFTER HTTP server is shut down
	// This allows in-flight database operations to complete
	cancel()

	// Wait for all workers to complete their current work
	s.waitForRunners(ctx)

	// A fault-driven stop is a failure, not a clean shutdown: return the fault
	// so the process exits non-zero and the supervisor restarts it (which
	// re-runs migrations). A signal-driven stop still returns context.Canceled.
	if err := s.dbFault.Err(); err != nil {
		return err
	}

	return ctx.Err()
}

// serveAPIOrWait runs every ingest surface this node's role owns — the HTTP
// server and the embedded heartbeat beat listeners — and blocks until
// shutdown. When the role serves no API it waits for the signal, answering
// only /api/mgmt/health on loopback so `solidping healthcheck` works on a
// checks or jobs node too (issue #1215). A headless process (`mcp --stdio`)
// opens no port at all.
//
// runnerCtx (not ctx) drives the beat listeners for the same reason it drives
// the job and check workers: they must keep accepting until the HTTP server
// has drained, not stop the instant the shutdown signal arrives.
func (s *Server) serveAPIOrWait(ctx, runnerCtx context.Context) error {
	if !s.servesAPI() {
		slog.InfoContext(ctx, "Skipping HTTP server", "role", s.config.Node.Role, "headless", s.headless)

		if !s.headless {
			healthcheck.StartLoopback(ctx, slog.Default(), s.config.Server.Listen, s.healthy)
		}

		<-ctx.Done()
		slog.InfoContext(ctx, "Shutting down node", "timeout", s.config.Server.ShutdownTimeout)

		return nil
	}

	if err := s.startHeartbeatPush(runnerCtx); err != nil {
		return err
	}

	return s.serveHTTP(ctx)
}

// SetHeadless makes the server run without the api role's inbound surfaces
// (see the headless field). Call it before SetupRoutes: the Slack and Discord
// supervisors are built there.
func (s *Server) SetHeadless() {
	s.headless = true
}

// SetAuditLogProvider wires the logger provider of the server-wide OTLP audit
// stream (spec 2026-12-16-07). A nil provider leaves the field nil, never a
// typed nil in the interface.
func (s *Server) SetAuditLogProvider(provider *sdklog.LoggerProvider) {
	if provider == nil {
		return
	}

	s.services.AuditLogs = provider
}

// reportDanglingProviderLinks runs the startup dangling-link report only on
// nodes that serve the API: a checks-only node would otherwise repeat the same
// warning for the same stale link on every restart.
func (s *Server) reportDanglingProviderLinks(ctx context.Context) {
	if s.servesAPI() {
		s.authService.ReportDanglingProviderLinks(ctx)
	}
}

// healthy is the loopback health listener's verdict on a node that serves no
// API: the same database-fault rule as the healthCheck handler.
func (s *Server) healthy() bool {
	return s.dbFault.Fault() == nil
}

// servesAPI reports whether this process runs the api role's inbound
// surfaces: the role asks for them and the server is not headless.
func (s *Server) servesAPI() bool {
	return !s.headless && s.config.ShouldRunAPI()
}

// Ready is closed once Start has run the startup job and started the workers.
// It never closes if Start fails before that.
func (s *Server) Ready() <-chan struct{} {
	return s.readyChan()
}

func (s *Server) readyChan() chan struct{} {
	s.readyOnce.Do(func() { s.ready = make(chan struct{}) })

	return s.ready
}

func (s *Server) markReady() {
	s.readyClose.Do(func() { close(s.readyChan()) })
}

// MCPHandler returns the MCP handler SetupRoutes built, for the stdio
// transport. Nil before SetupRoutes.
func (s *Server) MCPHandler() *mcp.Handler {
	return s.mcpHandler
}

// startHeartbeatPush binds the embedded heartbeat beat listeners alongside the
// HTTP server: they are an ingest surface, so they belong to the API role.
//
// A bind failure is a deployment mistake (a port already taken) and stops the
// boot rather than leaving the operator believing the transport is live.
func (s *Server) startHeartbeatPush(ctx context.Context) error {
	if s.heartbeatPush == nil || !s.heartbeatPush.Enabled() {
		return nil
	}

	if err := s.heartbeatPush.Start(ctx); err != nil {
		return fmt.Errorf("failed to start heartbeat push listeners: %w", err)
	}

	return nil
}

// armDatabaseFaultShutdown returns a derived context that the first structural
// database fault cancels, taking the process through the ordinary
// graceful-shutdown path.
func (s *Server) armDatabaseFaultShutdown(ctx context.Context) (context.Context, context.CancelFunc) {
	faultCtx, shutdown := context.WithCancel(ctx)

	s.dbFault.Arm(func() {
		slog.ErrorContext(faultCtx, "Shutting down: the database fault above cannot be recovered by retrying")
		shutdown()
	})

	return faultCtx, shutdown
}

// waitForRunners gives the runners their shutdown budget to finish in-flight
// work.
func (s *Server) waitForRunners(ctx context.Context) {
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), s.config.Server.ShutdownTimeout)
	defer shutdownCancel()

	done := make(chan struct{})

	go func() {
		s.workersWg.Wait()
		close(done)
	}()

	select {
	case <-done:
		slog.InfoContext(ctx, "All runners stopped")
	case <-shutdownCtx.Done():
		slog.WarnContext(ctx, "Timeout waiting for runners, forcing shutdown")
	}
}

// startJobWorker starts the job worker with internal runner goroutines.
// runJMAPManager wraps jmap.Manager.Run for the goroutine launched in Start,
// under a Postgres advisory lock so that only one replica holds a JMAP session
// against the shared mailbox at a time (spec 2026-08-22-01, layer 2).
//
// The lock is an optimization — fewer JMAP sessions, less load on the mail
// provider — not the correctness mechanism. Even a single leader replays a
// message when its own claim-move fails, so the claim-by-archive ordering in
// jmap.Manager and the Message-ID dedup in emailcheck remain load-bearing.
//
// Cost to be aware of: while this process is the holder it pins one connection
// out of the Postgres pool for the process's lifetime. That is one slot, not
// one per sync, and it is the price of a session-scoped lock — see
// internal/db/dblock.
func (s *Server) runJMAPManager(ctx context.Context) {
	defer s.workersWg.Done()

	err := dblock.RunExclusive(
		ctx, s.dbService.DB(), dblock.KeyJMAPInbox, dblock.DefaultRetryInterval,
		slog.Default().With("component", "jmap.lock"),
		s.jmapManager.Run,
	)
	if err != nil && !errors.Is(err, context.Canceled) {
		slog.WarnContext(ctx, "JMAP inbox manager exited", "error", err)
	}
}

// runSlackSocketSupervisor wraps SlackSocketSupervisor.Run for the goroutine
// launched in Start.
func (s *Server) runSlackSocketSupervisor(ctx context.Context) {
	defer s.workersWg.Done()

	if err := s.slackSocketSupervisor.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
		slog.WarnContext(ctx, "Slack Socket Mode supervisor exited", "error", err)
	}
}

// runDiscordGatewaySupervisor wraps GatewaySupervisor.Run for the goroutine
// launched in Start.
func (s *Server) runDiscordGatewaySupervisor(ctx context.Context) {
	defer s.workersWg.Done()

	if err := s.discordGatewaySupervisor.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
		slog.WarnContext(ctx, "Discord Gateway supervisor exited", "error", err)
	}
}

func (s *Server) startJobWorker(ctx context.Context) {
	nbRunners := s.config.Server.JobWorker.Nb
	if nbRunners <= 0 {
		nbRunners = 2
	}

	worker := jobworker.NewJobWorker(
		s.dbService.DB(),
		s.dbService,
		s.config,
		s.services,
		s.jobSvc,
	)
	worker.SetFaultLatch(s.dbFault)

	s.workersWg.Add(1)
	go func() {
		defer s.workersWg.Done()
		if err := worker.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
			slog.ErrorContext(ctx, "Job worker error", "error", err)
		}
	}()

	// Passive checks (heartbeat, email) are evaluated here, on the jobs node,
	// and nowhere else (spec 2026-09-25-04): a dead region or an agent can no
	// longer silence or break them.
	s.startPassiveEvaluator(ctx)

	// Start the queue-depth sampler that publishes solidping_jobs_queue_depth.
	sampler := jobworker.NewQueueDepthSampler(s.jobSvc)

	s.workersWg.Add(1)
	go func() {
		defer s.workersWg.Done()
		if err := sampler.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
			slog.ErrorContext(ctx, "Job queue-depth sampler error", "error", err)
		}
	}()

	// The job worker's one INFO line, written here rather than from its
	// goroutine so it always precedes the "SolidPing is ready" line. Runner and
	// per-job lines are DEBUG; failures stay WARN/ERROR.
	slog.InfoContext(ctx, "Job worker started", "runners", nbRunners)
}

// startPassiveEvaluator starts the jobs node's passive-check evaluator, the
// only claimer of heartbeat/email jobs (spec 2026-09-25-04).
func (s *Server) startPassiveEvaluator(ctx context.Context) {
	evaluator := checkworker.NewPassiveEvaluator(s.dbService, s.config, s.services, s.services.CheckJobs)

	s.workersWg.Add(1)
	go func() {
		defer s.workersWg.Done()
		if err := evaluator.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
			slog.ErrorContext(ctx, "Passive evaluator error", "error", err)
		}
	}()
}

// startReplicaRunners starts the background runners every replica runs,
// whatever its role.
func (s *Server) startReplicaRunners(ctx context.Context) {
	s.startOrgParamSealRetry(ctx)
	s.startMasterKeyRewrapRetry(ctx)
	s.startWorkerTaskWatcher(ctx)
}

// startWorkerTaskWatcher starts this replica's worker-task watcher (spec
// 2026-12-19-01): it signals claimable tasks to the agents connected here and
// to the in-process worker, which claim tasks only on its signals.
func (s *Server) startWorkerTaskWatcher(ctx context.Context) {
	if s.services.WorkerTasks == nil {
		return
	}

	watcher := workertasks.NewWatcher(s.services.WorkerTasks, s.services.EventNotifier)

	s.workersWg.Go(func() { watcher.Run(ctx) })
}

// startCheckWorker starts the configured number of check runner goroutines.
func (s *Server) startCheckWorker(ctx context.Context) {
	nbRunners := s.config.Server.CheckWorker.Nb
	if nbRunners <= 0 {
		slog.InfoContext(ctx, "Check runners disabled (count = 0)")
		return
	}

	worker := checkworker.NewCheckWorker(
		s.dbService,
		s.config,
		s.services,
		s.services.CheckJobs,
	)
	worker.SetFaultLatch(s.dbFault)

	s.workersWg.Add(1)
	go func() {
		defer s.workersWg.Done()
		if err := worker.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
			slog.ErrorContext(ctx, "Check worker error", "error", err)
		}
	}()

	// The check worker's one INFO line, written here rather than from its
	// goroutine so it always precedes the "SolidPing is ready" line. Runner and
	// per-run lines are DEBUG: after this, a check run is only heard of at INFO
	// when its check changes status.
	slog.InfoContext(ctx, "Check worker started",
		"runners", nbRunners, "region", s.config.Server.CheckWorker.Region)
}

// Close closes the server and its database connection.
func (s *Server) Close(ctx context.Context) error {
	var closeErr error

	flushSentry(ctx)

	// Flush buffered product-analytics events. No-op (and instant) when
	// analytics is not configured.
	if err := analytics.Close(ctx); err != nil {
		slog.WarnContext(ctx, "Analytics flush failed, some events may be lost", "error", err)
	}

	// Shutdown profiler
	if s.profilerSrv != nil {
		shutdownCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		if err := s.profilerSrv.Shutdown(shutdownCtx); err != nil {
			slog.ErrorContext(ctx, "Error shutting down profiler", "error", err)
			closeErr = err
		}
	}

	// Stop accepting pushed beats before the database goes away.
	if s.heartbeatPush != nil {
		if err := s.heartbeatPush.Close(); err != nil {
			slog.WarnContext(ctx, "Error closing heartbeat push listeners", "error", err)
		}
	}

	// Stop the realtime fan-out before the notifier it rides on: the hub
	// releases any remaining WebSocket subscribers and the publisher flushes
	// its pending hints while the bus is still up.
	if s.realtimeHub != nil {
		s.realtimeHub.Close()
	}
	// Idempotent: serveHTTP already did this on the API path. Must run before
	// the database closes so pending agent events can still land.
	s.closeAgentConnections(ctx)
	if s.services != nil {
		// nil-safe; the shutdown flush deliberately runs on a background
		// context (the caller's ctx is already canceled at this point).
		s.services.Realtime.Close() //nolint:contextcheck // background flush by design
	}

	// Close notifier first (stops listening for notifications)
	if s.services != nil && s.services.EventNotifier != nil {
		if err := s.services.EventNotifier.Close(); err != nil {
			slog.ErrorContext(ctx, "Error closing event notifier", "error", err)
			closeErr = err
		}
	}

	// Close database service
	if s.dbService != nil {
		if err := s.dbService.Close(); err != nil {
			if closeErr == nil {
				closeErr = err
			}
		}
	}

	return closeErr
}

// Handler returns the HTTP handler for the server, wrapped with response
// compression (server.compression, default true) when enabled.
func (s *Server) Handler() http.Handler {
	return s.handler
}

// compressibleContentTypes is the allowlist gzhttp encodes. Everything else
// (images, fonts, event streams, WebSocket upgrades, and anything not in this
// list) passes through the wrapper untouched. Kept as a package-level slice so
// tests can assert against it directly. Deliberately excludes
// text/event-stream (the MCP endpoint's stream, see mcp/handler.go, would
// break if buffered) and every binary type.
//
//nolint:gochecknoglobals // Effectively a constant table; Go has no const slices.
var compressibleContentTypes = []string{
	"application/json", "application/problem+json", "application/manifest+json",
	"text/html", "text/css", "text/plain", "text/markdown", "text/csv",
	"text/javascript", "application/javascript",
	"image/svg+xml",
	"application/xml", "text/xml", "application/atom+xml", "application/rss+xml",
	"application/yaml", "application/x-yaml",
}

// compressionMinSize is the minimum response body size gzhttp will encode.
// Bodies below this pass through unmodified — the gzip framing overhead isn't
// worth it on small responses (e.g. /api/mgmt/health).
const compressionMinSize = 1024

// compressionWrapper returns a function that wraps a handler with gzip
// response compression (github.com/klauspost/compress/gzhttp) when enabled is
// true, or returns the handler unchanged when it is false — the
// server.compression / SP_SERVER_COMPRESSION kill switch.
//
// It must wrap the OUTERMOST handler (see SetupRoutes and Handler()), outside
// the httpx router and its middleware chain, so the logging and metrics
// middlewares keep observing the uncompressed body size. Level is BestSpeed:
// on a multi-megabyte JSON body it lands within a few percent of level 6's
// ratio at a fraction of the CPU.
func compressionWrapper(enabled bool) func(http.Handler) http.Handler {
	if !enabled {
		return func(h http.Handler) http.Handler { return h }
	}

	wrapper, err := gzhttp.NewWrapper(
		gzhttp.MinSize(compressionMinSize),
		gzhttp.CompressionLevel(gzip.BestSpeed),
		gzhttp.ContentTypes(compressibleContentTypes),
	)
	if err != nil {
		// Only returned for invalid static options above; a startup-time bug,
		// never an operator-facing failure mode.
		panic(fmt.Sprintf("compressionWrapper: invalid gzhttp options: %v", err))
	}

	return func(h http.Handler) http.Handler {
		return wrapper(h)
	}
}

// Initialize runs the database migrations, then loads the startup state that
// lives in the database (the Web Push VAPID keys).
func (s *Server) Initialize(ctx context.Context) error {
	if err := s.dbService.Initialize(ctx); err != nil {
		return err
	}

	s.InitializeWebPush(ctx)

	return nil
}

// InitializeWebPush loads the VAPID keypair for Web Push, creating and storing
// it on the first boot when it is not pre-provisioned through the environment.
// It needs a migrated database (the keys live in app_settings): Initialize
// calls it right after the migrations, and a caller that migrates the
// database some other way calls it before SetupRoutes. A database that cannot
// be read or written disables web push for this run, with one WARN.
func (s *Server) InitializeWebPush(ctx context.Context) {
	cfg := s.config

	pub, priv, err := webpushpkg.GetOrCreateVAPIDKeys(ctx, webpushpkg.Config{
		VAPIDPublicKey:  cfg.WebPush.VAPIDPublicKey,
		VAPIDPrivateKey: cfg.WebPush.VAPIDPrivateKey,
		Subject:         cfg.WebPush.Subject,
		Enabled:         cfg.WebPush.Enabled,
	}, s.dbService)
	if err != nil {
		slog.WarnContext(ctx, "webpush: VAPID key initialization failed, web push disabled", "err", err)

		return
	}

	cfg.WebPush.VAPIDPublicKey = pub
	cfg.WebPush.VAPIDPrivateKey = priv
	s.services.WebPushOptions = webpushpkg.Options{
		VAPIDPublicKey:  pub,
		VAPIDPrivateKey: priv,
		Subject:         cfg.WebPush.Subject,
	}
}

// InitializeSystemConfig loads system configuration from the database.
// This should be called after Initialize and before Start.
// It applies system parameters from the database to the config and makes sure
// the signing key rings have an active key.
func (s *Server) InitializeSystemConfig(ctx context.Context, cfg *config.Config) error {
	sysConfigSvc := systemconfig.NewService(s.dbService, cfg)

	if err := sysConfigSvc.Initialize(ctx); err != nil {
		return fmt.Errorf("failed to initialize system config: %w", err)
	}

	// Re-resolve and re-install the password-hashing policy now that the
	// system-parameter overlay has mutated cfg.Auth.Password.* (see spec Q2).
	reResolvePasswordPolicy(ctx, cfg)

	// Without a master key, name the secret system parameters (the generated
	// signing key included) a database read would expose.
	s.warnPlaintextSystemSecrets(ctx)

	// Local login configured off with no SSO provider fails open: say so
	// loudly at boot (spec 2026-11-21-02).
	systemconfig.WarnLocalLoginFailOpen(ctx, s.dbService, cfg)

	warnUnknownPolicyIDs(ctx, cfg)

	// The signing key ring: make sure a key is active (spec 2026-12-20-02).
	installSigningKeyRings(cfg, s.signingKeyRing)

	if err := s.initSigningKeyRing(ctx); err != nil {
		return err
	}

	// Build the notification-sender egress guard now that cfg carries the
	// overlaid egress.allow_private_targets system parameter (see the comment
	// on svcList.Clock in NewServer for why this can't happen any earlier).
	s.installEgressGuard(ctx, cfg)

	// Log the resolved /metrics scrape-token state now that cfg carries the
	// overlaid metrics.scrape_token system parameter (spec 2026-09-25-25).
	logMetricsScrapeTokenState(ctx, cfg)

	// Register the OVH delivery-receipt callback now that the base
	// URL is final (spec 2026-10-12-06).
	if err := s.ensureOVHDLRToken(ctx, cfg); err != nil {
		return err
	}

	s.configureOVHDeliveryCallback(ctx)

	return nil
}

// installEgressGuard builds this process's egress guard for notification
// sender URLs (spec 2026-09-25-20) and installs it on s.services, exactly
// once, from cfg AFTER InitializeSystemConfig has overlaid the DB-stored
// egress.allow_private_targets system parameter onto it — the same
// "restart to take effect" contract the check worker's own guard has
// (checkworker.newEgressGuard, built inside Start(), later still).
//
// Every consumer (integration CRUD validation, the manual test-notification
// endpoint, the job runner sending real deliveries) reads
// s.services.EgressGuard through the same *services.Registry pointer at call
// time, and every one of them is wired up (SetupRoutes, startJobWorker) AFTER
// this runs — see main.go's call order: NewServer -> Initialize ->
// InitializeSystemConfig -> seedStartupData -> SetupRoutes -> Start. A nil
// s.services here (a test harness that never calls InitializeSystemConfig) is
// a no-op: it means "no registry to install onto", not "install a nil guard".
func (s *Server) installEgressGuard(ctx context.Context, cfg *config.Config) {
	if s.services == nil {
		return
	}

	s.services.EgressGuard = egress.New(cfg.EgressAllowsPrivateTargets())

	slog.Log(ctx, cfg.EgressPolicyLogLevel(), "Egress policy for notification sender URLs",
		"allow_private_targets", s.services.EgressGuard.AllowsPrivate(),
		"source", cfg.EgressPolicySource(),
		"env", egress.EnvAllowPrivate,
		"parameter", egress.ParamAllowPrivate)
}

// reResolvePasswordPolicy re-resolves the process-wide password-hashing policy
// from cfg.Auth.Password after the system-parameter overlay has mutated it. The
// policy installed in NewServer (server.go:165) only reflected YAML/env, so
// without this any auth.password.* values stored via the Server Settings UI
// would be ignored even across a restart (see spec Q2).
//
// It is deliberately best-effort and NON-fatal: a malformed stored value (e.g.
// set via the raw API, bypassing write validation) must never brick startup, so
// on error we warn and keep the prior policy. The early NewServer install
// remains the default for any hashing before this point. The overlaid block is
// validated first (same bounds as config load) so a sub-floor value that slipped
// past the write handler can't install a degraded policy either.
func reResolvePasswordPolicy(ctx context.Context, cfg *config.Config) {
	if err := config.ValidatePasswordConfigBlock(&cfg.Auth.Password); err != nil {
		slog.WarnContext(ctx, "password policy from system params invalid; keeping prior policy", "error", err)

		return
	}

	pol, err := passwords.PolicyFromConfig(&cfg.Auth, passwordPolicyOptions(cfg)...)
	if err != nil {
		slog.WarnContext(ctx, "password policy from system params invalid; keeping prior policy", "error", err)

		return
	}

	passwords.SetDefaultPolicy(pol)
}

// passwordPolicyOptions gives PolicyFromConfig the small-host answer (spec
// 2026-10-12-07). The lighter argon2id profile is only for a single-process
// deployment (role "all"): in a split deployment, nodes of different sizes
// would rehash a user back and forth on each login. Both call sites (boot and
// after the system-parameter overlay) use this, so they always agree.
func passwordPolicyOptions(cfg *config.Config) []passwords.PolicyOption {
	small := cfg.NodeRoles().Has(config.NodeRoleAll) && memlimit.SmallHost()

	return []passwords.PolicyOption{passwords.WithSmallHost(small)}
}

// bytesPerMiB converts bytes to MiB for the small-host log line.
const bytesPerMiB = 1024 * 1024

// logSmallHostPasswordProfile logs once at boot when the small-host argon2id
// profile is active. Nothing is logged on a normal host.
func logSmallHostPasswordProfile(ctx context.Context, logger *slog.Logger, pol passwords.Policy) {
	if !pol.SmallHostProfile {
		return
	}

	hostBytes, _ := memlimit.EffectiveMemoryBytes()
	logger.InfoContext(ctx, fmt.Sprintf(
		"password hashing: argon2id small-host profile m=%d t=%d p=%d "+
			"(host memory %d MiB <= %d MiB; set SP_AUTH_PASSWORD_ARGON2_* to override)",
		pol.Argon2.Memory, pol.Argon2.Time, pol.Argon2.Threads,
		hostBytes/bytesPerMiB, memlimit.SmallHostMaxBytes/bytesPerMiB))
}

// MaybeAutoMigrateEncryption sweeps existing plaintext secrets into the
// encrypted columns when a master key is configured and AutoMigrate is on
// (default). Idempotent — only rows still in plaintext are touched. Logs
// a summary; errors propagate so the operator notices at startup.
//
// When credentials are *disabled* and the DB already holds encrypted rows
// (operator removed the master key), we log a loud WARN — those rows
// can't be decrypted at run time and workers will skip them.
func (s *Server) MaybeAutoMigrateEncryption(ctx context.Context) error {
	if s.services == nil || s.services.Credentials == nil || !s.services.Credentials.Enabled() {
		return s.maybeAutoMigrateEncryptionWithoutCredentials(ctx)
	}

	if err := s.prepareMasterKeys(ctx); err != nil {
		return err
	}

	if !s.config.Encryption.AutoMigrate {
		slog.InfoContext(ctx, "encrypt-credentials auto-migrate disabled by config")

		return nil
	}

	if err := s.sealPlaintextSystemParameters(ctx); err != nil {
		return err
	}

	stats, err := credmigrate.Run(ctx, s.dbService, s.services.Credentials, credmigrate.Options{
		Logger: slog.Default(),
	})
	if err != nil {
		return fmt.Errorf("auto-migrate credentials: %w", err)
	}

	if stats.ChecksMigrated > 0 || stats.ConnectionsMigrated > 0 || stats.ContactsMigrated > 0 {
		slog.InfoContext(ctx, "encrypted plaintext credentials at startup",
			"checksMigrated", stats.ChecksMigrated,
			"connectionsMigrated", stats.ConnectionsMigrated,
			"contactsMigrated", stats.ContactsMigrated)
	}

	// One-shot URL backfill: demote webhook url / *_webhook_url from the
	// encrypted blob to public settings so the edit form renders them.
	// Idempotent — skips rows already reconciled.
	recStats, recErr := credmigrate.ReconcileConnectionRegistry(
		ctx, s.dbService, s.services.Credentials, credmigrate.Options{Logger: slog.Default()},
	)
	if recErr != nil {
		return fmt.Errorf("reconcile connection url registry: %w", recErr)
	}

	if recStats.ConnectionsReconciled > 0 {
		slog.InfoContext(ctx, "reconciled connection URL fields to public settings at startup",
			"connectionsReconciled", recStats.ConnectionsReconciled)
	}

	if err := s.maybeMigrate2FAMaterial(ctx); err != nil {
		return err
	}

	return s.maybeNormalizePushoverSettings(ctx, s.services.Credentials)
}

// maybeAutoMigrateEncryptionWithoutCredentials handles the startup encryption
// sweeps when credentials are disabled (or no master key is configured).
// Even without a master key the recovery codes can still be hashed (hashing
// needs no key); TOTP seeds stay plaintext until one is set. Gated on
// AutoMigrate like the other startup row rewrites.
func (s *Server) maybeAutoMigrateEncryptionWithoutCredentials(ctx context.Context) error {
	s.warnIfEncryptedRowsExist(ctx)

	if err := s.maybeSplitPlaintextSecrets(ctx); err != nil {
		return err
	}

	if err := s.maybeMigrate2FAMaterial(ctx); err != nil {
		return err
	}

	return s.maybeNormalizePushoverSettings(ctx, nil)
}

// maybeMigrate2FAMaterial runs the auth service's 2FA-material migration at
// startup with the other encryption auto-migrations: plaintext TOTP seeds are
// sealed with the system DEK (when a master key is configured) and plaintext
// recovery codes are hashed with Argon2id. Idempotent; gated on the same
// AutoMigrate flag as the rest of the row rewrites.
func (s *Server) maybeMigrate2FAMaterial(ctx context.Context) error {
	if !s.config.Encryption.AutoMigrate || s.authService == nil {
		return nil
	}

	stats, err := s.authService.Migrate2FAMaterial(ctx)
	if err != nil {
		return fmt.Errorf("auto-migrate 2FA material: %w", err)
	}

	if stats.Migrated() {
		slog.InfoContext(ctx, "migrated 2FA material at startup",
			"usersScanned", stats.UsersScanned,
			"totpSecretsSealed", stats.SecretsSealed,
			"recoveryCodeSetsHashed", stats.RecoverySetsHashed,
			"recoveryCodesHashed", stats.RecoveryCodesHashed)
	}

	return nil
}

// sealPlaintextSystemParameters seals the secret system parameters still stored
// in plaintext (spec 2026-11-25-04).
// The value does not change, so tokens signed before the restart keep
// validating.
func (s *Server) sealPlaintextSystemParameters(ctx context.Context) error {
	if s.sysParams == nil {
		return nil
	}

	sealed, err := s.sysParams.SealPlaintextRows(ctx)
	if err != nil {
		return fmt.Errorf("auto-migrate system parameters: %w", err)
	}

	if sealed > 0 {
		slog.InfoContext(ctx, "encrypted plaintext secret system parameters at startup", "parametersSealed", sealed)
	}

	// The SAML SP and VAPID private keys in app_settings (spec 2026-11-26-06).
	// Same values, so push subscriptions and the IdP's SP certificate keep working.
	sealedSettings, err := s.sysParams.SealPlaintextAppSettings(ctx)
	if err != nil {
		return fmt.Errorf("auto-migrate app settings: %w", err)
	}

	if sealedSettings > 0 {
		slog.InfoContext(ctx, "encrypted plaintext private keys in app settings at startup",
			"appSettingsSealed", sealedSettings)
	}

	// The signing keys (spec 2026-12-20-02). Same secrets, so every session
	// and link keeps verifying.
	sealedKeys, err := s.sysParams.SealPlaintextSigningKeys(ctx)
	if err != nil {
		return fmt.Errorf("auto-migrate signing keys: %w", err)
	}

	if sealedKeys > 0 {
		slog.InfoContext(ctx, "encrypted plaintext signing keys at startup", "keysSealed", sealedKeys)
	}

	// The TLS storage assets certmagic keeps: certificates, their private
	// keys and the ACME account material (issue #1636). Same values once
	// opened, so live certificates and renewals keep working. Deferred while
	// a live direct-DB worker cannot open sealed rows, and retried by
	// runOrgParamSealRetry.
	sealedTLS, err := s.sysParams.SealPlaintextTLSStorageRows(ctx)

	var tlsDeferred *sysparamseal.TLSSealDeferredError
	switch {
	case errors.As(err, &tlsDeferred):
		slog.WarnContext(ctx, "sealing TLS storage assets deferred: "+
			"a live direct-DB worker cannot open them yet; upgrade it to this version, "+
			"the seal is retried until it is",
			"workers", tlsDeferred.Blockers, "reason", tlsDeferred.Cause,
			"minimumWorkerVersion", minSealedTLSStorageVersion,
			"retryEvery", orgParamSealRetryInterval.String())
	case err != nil:
		return fmt.Errorf("auto-migrate TLS storage assets: %w", err)
	case sealedTLS > 0:
		slog.InfoContext(ctx, "encrypted plaintext TLS storage assets at startup", "assetsSealed", sealedTLS)
	}

	// The secret organization parameters behind `${param:…}` (spec
	// 2026-11-27-02). Same values, so every check that references them keeps
	// resolving. Deferred while a live direct-DB worker cannot open them (spec
	// 2026-11-28-01), and retried by runOrgParamSealRetry.
	_, err = s.sealOrgParameters(ctx, true)

	return err
}

// warnPlaintextSystemSecrets names the secret system parameters stored in
// plaintext because no master key is configured, and counts the secret
// organization parameters in the same state. The signing key comes first:
// a read of the database alone lets anyone sign tokens with it.
func (s *Server) warnPlaintextSystemSecrets(ctx context.Context) {
	if s.sysParams == nil || s.sysParams.Enabled() {
		return
	}

	keys, err := s.sysParams.PlaintextSecretKeys(ctx)
	if err != nil {
		return
	}

	if settingKeys, settingsErr := s.sysParams.PlaintextAppSettingKeys(ctx); settingsErr == nil {
		keys = append(keys, settingKeys...)
	}

	// The organizations' own secret parameters are counted, not named: their
	// keys belong to the organizations.
	orgParams, orgErr := s.sysParams.PlaintextSecretOrgParameterCount(ctx)
	if orgErr != nil {
		orgParams = 0
	}

	// TLS private keys stored plaintext (issue #1636): counted like the org
	// parameters, so the warning fires even when no other secret exists.
	tlsKeys, tlsErr := s.sysParams.PlaintextTLSKeyCount(ctx)
	if tlsErr != nil {
		tlsKeys = 0
	}

	// The signing keys of the ring (spec 2026-12-20-02): anyone who reads
	// the database could sign any session.
	signingKeys, jwtErr := s.sysParams.PlaintextSigningKeyCount(ctx)
	if jwtErr != nil {
		signingKeys = 0
	}

	if len(keys) == 0 && orgParams == 0 && tlsKeys == 0 && signingKeys == 0 {
		return
	}

	slog.WarnContext(ctx, "secret system parameters stored in plaintext",
		"keys", keys,
		"secretOrgParameters", orgParams,
		"tlsPrivateKeys", tlsKeys,
		"signingKeys", signingKeys,
		"how_to_fix", "set SP_ENCRYPTION_MASTER_KEY (or SP_ENCRYPTION_MASTER_KEY_FILE) to encrypt them")
}

// maybeNormalizePushoverSettings runs the one-shot Pushover key backfill
// (spec 2026-10-08-03): legacy user/token and userKey/apiToken become
// user_key/api_token, stored in settings_private. creds is nil when
// encryption is disabled (plaintext envelope). Gated on AutoMigrate like the
// other startup row rewrites. Idempotent.
func (s *Server) maybeNormalizePushoverSettings(ctx context.Context, creds credentials.Service) error {
	if s.dbService == nil || !s.config.Encryption.AutoMigrate {
		return nil
	}

	if _, err := credmigrate.NormalizePushoverSettings(
		ctx, s.dbService, creds, credmigrate.Options{Logger: slog.Default()},
	); err != nil {
		return fmt.Errorf("normalize pushover settings: %w", err)
	}

	return nil
}

// ReconcileCheckJobSchedules re-materializes every check_job that has drifted
// away from its check, in either of the two ways a job can drift.
//
// PERIOD (spec 2026-07-20-05): multi-region checks written before the
// per-region-full-period change carry a stale basePeriod×region_count job
// period and would keep it until the check is next edited.
//
// REGION (spec 2026-08-24-08): renaming a worker region leaves every job under
// the old slug, where the worker's prefix-matched claim can never reach it —
// a silent, permanent outage of everything that region ran. Healing it at boot
// means the operator's deploy fixes it even if nobody calls
// POST /system/regions/migrate.
//
// One-shot at startup, and idempotent — a database whose jobs already match
// reconciles nothing.
func (s *Server) ReconcileCheckJobSchedules(ctx context.Context) error {
	if s.dbService == nil || s.services == nil {
		return nil
	}

	checksService := checks.NewService(
		s.dbService, s.services.EventNotifier, s.services.Credentials, s.services.Entitlements)

	reconciled, err := checksService.ReconcileStaleJobSchedules(ctx)
	if err != nil {
		return fmt.Errorf("reconcile stale check job schedules: %w", err)
	}

	if reconciled > 0 {
		slog.InfoContext(ctx, "reconciled stale check job schedules and regions at startup",
			"checksReconciled", reconciled)
	}

	return nil
}

// CloseOrphanedStatusPagePublications resolves, once at startup, the
// status-page entries whose check was deleted and that nothing will ever close
// (spec 2026-11-05-05): those of checks deleted before the check-deletion hook
// existed. Idempotent; the state_cleanup job runs the same sweep periodically.
// Best-effort: a stale status-page entry is a papercut, not a reason to refuse
// to boot, so a failure is logged and not returned.
// No subscriber notifier here: its egress guard is built later, and these
// entries are old enough that a closure mail would only be noise.
func (s *Server) CloseOrphanedStatusPagePublications(ctx context.Context) {
	var (
		clk       clock.Clock
		publisher *realtime.Publisher
	)

	if s.services != nil {
		clk = s.services.Clock
		publisher = s.services.Realtime
	}

	publications := incidentpublications.NewService(s.dbService, clk, publisher)
	if _, err := publications.CloseOrphanedPublications(ctx); err != nil {
		slog.WarnContext(ctx, "Failed to close status-page entries of deleted checks", "error", err)
	}
}

// maybeSplitPlaintextSecrets is the no-master-key counterpart to the encryption
// auto-migrate: with encryption disabled, it moves any secret still sitting in a
// PUBLIC column (checks.config, check_jobs.config, connection settings) into a
// plaintext envelope in the matching private column, closing the API leak for
// databases written before that fix. Read-time redaction already protects the
// API surface; this cleans the storage so the leak has no source at all.
//
// Gated on the same AutoMigrate flag as the encrypted sweep so an operator who
// opts out of automatic startup row rewrites gets none. Idempotent.
func (s *Server) maybeSplitPlaintextSecrets(ctx context.Context) error {
	if s.dbService == nil {
		return nil
	}

	if !s.config.Encryption.AutoMigrate {
		return nil
	}

	stats, err := credmigrate.RunPlaintext(ctx, s.dbService, credmigrate.Options{Logger: slog.Default()})
	if err != nil {
		return fmt.Errorf("split plaintext credentials: %w", err)
	}

	if stats.Migrated() > 0 {
		slog.InfoContext(ctx, "split public-column plaintext secrets into private column at startup",
			"checksMigrated", stats.ChecksMigrated,
			"checkJobsMigrated", stats.CheckJobsMigrated,
			"connectionsMigrated", stats.ConnectionsMigrated,
			"contactsMigrated", stats.ContactsMigrated)
	}

	return nil
}

// warnIfEncryptedRowsExist scans the secret-bearing tables for non-NULL
// private columns when encryption is disabled and emits a single WARN
// per startup. The query is a counting scan, not a row fetch — cheap
// enough to run unconditionally.
func (s *Server) warnIfEncryptedRowsExist(ctx context.Context) {
	if s.dbService == nil {
		return
	}

	bun := s.dbService.DB()

	checkCount, err := bun.NewSelect().Model((*models.Check)(nil)).
		Where("config_private IS NOT NULL AND config_private != ''").Count(ctx)
	if err != nil {
		return
	}

	connCount, err := bun.NewSelect().Model((*models.Integration)(nil)).
		Where("settings_private IS NOT NULL AND settings_private != ''").Count(ctx)
	if err != nil {
		return
	}

	// Sealed TOTP seeds: a JSON envelope always starts with '{', the legacy
	// base32 seed never does. Those users' 2FA secrets are unreadable while
	// encryption stays off.
	totpSealedCount, err := bun.NewSelect().Model((*models.User)(nil)).
		Where("totp_secret IS NOT NULL AND totp_secret LIKE '{%'").Count(ctx)
	if err != nil {
		return
	}

	// Sealed TLS storage rows (issue #1636) cannot be opened without the
	// master key either: certmagic would treat them as missing and re-issue
	// every certificate.
	tlsCount := 0
	if s.sysParams != nil {
		if count, tlsErr := s.sysParams.SealedTLSRowCount(ctx); tlsErr == nil {
			tlsCount = count
		}
	}

	if checkCount == 0 && connCount == 0 && totpSealedCount == 0 && tlsCount == 0 {
		return
	}

	//nolint:sloglint // startup-only; no request context
	slog.Warn("encrypted rows present but credentials encryption is disabled — these rows are unreadable",
		"checks", checkCount, "connections", connCount, "totpSecrets", totpSealedCount, "tlsStorageRows", tlsCount,
		"how_to_fix", "set SP_ENCRYPTION_MASTER_KEY (or SP_ENCRYPTION_MASTER_KEY_FILE) to the original key")
}

// InitializeTestData creates test data for test mode.
// This should be called after Initialize and before Start.
func (s *Server) InitializeTestData(ctx context.Context) error {
	if s.config.RunMode != runModeTest {
		return nil
	}

	slog.InfoContext(ctx, "Test mode detected, creating test data")

	return testdata.CreateTestData(ctx, s.dbService, s.config)
}

//nolint:ireturn // Returning interface is intentional for testing

// SigningKeyRing returns the signing key rings (used for testing).
func (s *Server) SigningKeyRing() *signingring.Set {
	return s.signingKeyRing
}

// DBService returns the database service instance (used for testing).
func (s *Server) DBService() db.Service {
	return s.dbService
}

// Services returns the services registry (used for testing).
func (s *Server) Services() *services.Registry {
	return s.services
}

// JobSvc returns the job service (used for testing).
func (s *Server) JobSvc() jobsvc.Service {
	return s.jobSvc
}

// defaultCheckTimeout is the resolved global per-check execution ceiling
// (`scheduling.check_timeout_ms`) as a duration. It feeds the incident
// service's confirmation-hold cap and the dependency lint's margin formula,
// both of which need "how late can a check possibly notice an outage".
func (s *Server) defaultCheckTimeout() time.Duration {
	return s.config.Server.Scheduling.CheckTimeout()
}

// newKubernetesClientsetResolver resolves a cluster connection to a clientset
// unless the operator forbids the kubernetes integration type, in which case
// the data source stops being consumed (spec 2026-12-12-06).
func newKubernetesClientsetResolver(
	dbService db.Service, credSvc credentials.Service, cfg *config.Config,
) func(ctx context.Context, clusterUID string) (k8sclient.Interface, error) {
	return func(ctx context.Context, clusterUID string) (k8sclient.Interface, error) {
		if !cfg.IntegrationTypeAllowed(string(models.ConnectionTypeKubernetes)) {
			return nil, notifications.CheckTypeAllowed(cfg, models.ConnectionTypeKubernetes)
		}

		// An in-cluster check: this node's own cluster, if the operator opted in.
		if clusterUID == "" {
			return integrationk8s.ResolveInCluster(ctx)
		}

		// The check's own organization, never the connection's: a cluster of
		// another organization resolves as not found.
		orgUID := checkerdef.OrganizationUIDFrom(ctx)
		if orgUID == "" {
			return nil, integrationk8s.ErrClusterNotFound
		}

		return integrationk8s.ResolveClientset(ctx, dbService, credSvc, orgUID, clusterUID)
	}
}

// Sentinel errors surfaced by newFreeboxConnectionResolver. Defining
// them statically lets callers branch on them and keeps err113 happy
// without spelling out every formatted variant.
var (
	errFreeboxWrongType          = errors.New("connection is not a freebox connection")
	errFreeboxEncryptionDisabled = errors.New(
		"connection has encrypted settings but credentials service is disabled",
	)
	// errFreeboxNoAppToken is a connection that is not paired: a listing of
	// it fails with FREEBOX_NOT_GRANTED (spec 2026-12-19-05).
	errFreeboxNoAppToken = fmt.Errorf("connection has no app_token: %w", freebox.ErrFreeboxNotGranted)
	errFreeboxNotFound   = errors.New("freebox connection not found in the check's organization")
)

// loadFreeboxConnection loads the freebox connection a freebox_line check
// names, in the executing check's organization (checkerdef.OrganizationUIDFrom),
// and refuses it when the operator forbids the type or it is not a freebox row.
func loadFreeboxConnection(
	ctx context.Context, dbService db.Service, cfg *config.Config, connectionUID string,
) (*models.Integration, error) {
	// The check's own organization: no organization on the context means
	// no connection, never "any organization's".
	orgUID := checkerdef.OrganizationUIDFrom(ctx)
	if orgUID == "" {
		return nil, fmt.Errorf("%w: %s", errFreeboxNotFound, connectionUID)
	}

	conn, err := dbService.GetChannel(ctx, connectionUID)
	if err != nil {
		return nil, fmt.Errorf("get channel %s: %w", connectionUID, err)
	}

	// Another organization's connection reads exactly like a missing one,
	// so a check cannot borrow it nor learn that it exists.
	if conn.OrganizationUID != orgUID {
		return nil, fmt.Errorf("%w: %s", errFreeboxNotFound, connectionUID)
	}

	// A data-source type the operator forbids stops being consumed too
	// (spec 2026-12-12-06).
	if policyErr := notifications.CheckTypeAllowed(cfg, conn.Type); policyErr != nil {
		return nil, policyErr
	}

	if conn.Type != models.ConnectionTypeFreebox {
		return nil, fmt.Errorf(
			"%w: connection %s is %q, expected %q",
			errFreeboxWrongType, connectionUID, conn.Type, models.ConnectionTypeFreebox,
		)
	}

	return conn, nil
}

// newFreeboxConnectionResolver returns a ConnectionResolver closure that
// looks up an IntegrationConnection by UID, asserts it belongs to the
// organization of the executing check (checkerdef.OrganizationUIDFrom),
// asserts the type is `freebox`, and merges the decrypted app_token from settings_private
// with the public base URL / app_id fields. Returns an error when the
// connection is missing, of the wrong type, or has no app_token (a
// connection still in the pairing state).
func newFreeboxConnectionResolver(
	dbService db.Service, credSvc credentials.Service, cfg *config.Config,
) checkfreeboxline.ConnectionResolver {
	return func(ctx context.Context, connectionUID string) (*checkfreeboxline.ResolvedConnection, error) {
		conn, err := loadFreeboxConnection(ctx, dbService, cfg, connectionUID)
		if err != nil {
			return nil, err
		}

		settings, err := models.FreeboxSettingsFromJSONMap(conn.Settings)
		if err != nil {
			return nil, fmt.Errorf("parse freebox settings: %w", err)
		}

		// The app_token lives in the encrypted private side. With no
		// encryption configured the channel handler stores plaintext in
		// the public settings under the same key — we honor both paths.
		appToken := ""

		if conn.SettingsPrivate != nil && *conn.SettingsPrivate != "" {
			if !credSvc.Enabled() {
				return nil, fmt.Errorf("%w: %s", errFreeboxEncryptionDisabled, connectionUID)
			}

			privMap, decErr := credSvc.DecryptForOrg(ctx, conn.OrganizationUID, *conn.SettingsPrivate)
			if decErr != nil {
				return nil, fmt.Errorf("decrypt freebox app_token: %w", decErr)
			}

			if v, ok := privMap["appToken"].(string); ok {
				appToken = v
			}
		}

		if appToken == "" {
			// Plaintext-fallback path: pre-encryption installs and tests
			// with credentials disabled keep the app_token under the same
			// key in the public Settings map.
			if v, ok := conn.Settings["appToken"].(string); ok {
				appToken = v
			}
		}

		if appToken == "" {
			return nil, fmt.Errorf(
				"%w: connection %s (pairing status: %s)",
				errFreeboxNoAppToken, connectionUID, settings.Status,
			)
		}

		return &checkfreeboxline.ResolvedConnection{
			BaseURL:  settings.BaseURL,
			AppID:    settings.AppID,
			AppToken: appToken,
		}, nil
	}
}

// BuildCredentialsService loads the KEK (env or file), constructs the
// credentials service, and wires the per-org DEK store against the
// existing parameters table. Returns a disabled service (no error) when
// no master key is configured — that is the documented fallback.
//
// Exported so the encrypt-credentials CLI command can build the same
// service the server uses, without duplicating the wiring.
func BuildCredentialsService(cfg *config.Config, dbService db.Service) (credentials.Service, error) {
	ring, err := LoadEncryptionKeyRing(cfg)
	if err != nil {
		return nil, err
	}

	return credentials.NewServiceWithRing(ring, credentials.NewParamStore(dbService)), nil
}

// BuildSystemParamSealer wraps dbService with the decorator that seals the
// secret system parameters under the system DEK, wrapped by the same master
// key as the per-org DEKs. With no master key the decorator writes plaintext
// (the documented fallback) and refuses to read sealed rows.
func BuildSystemParamSealer(cfg *config.Config, dbService db.Service) (*sysparamseal.Service, error) {
	ring, err := LoadEncryptionKeyRing(cfg)
	if err != nil {
		return nil, err
	}

	sealer := credentials.NewSystemSealerWithRing(ring, dbService)

	return sysparamseal.Wrap(dbService, sealer, systemconfig.ShouldSealParameter), nil
}

// statusPageUnlockGrant installs the request's own status-page unlock decision
// on its context (spec 2026-08-21-07).
//
// It is mounted on the public API surface rather than checked in each handler
// so the gate lives at ONE place, next to the visibility check it belongs
// with. Anything reached without it — the MCP tools, a background job — gets
// statuspagelock's deny-by-default, so forgetting to mount it locks pages
// rather than exposing them.
func statusPageUnlockGrant(next httpx.HandlerFunc) httpx.HandlerFunc {
	return func(writer http.ResponseWriter, req *http.Request) error {
		return next(writer, statuspagelock.WithRequestGrant(req))
	}
}

// statusPageKioskGrant installs the request's own kiosk-token decision on its
// context (spec 2026-08-29-08).
//
// Mounted alongside statusPageUnlockGrant, and for the same reason: the gate
// belongs at ONE place, next to the visibility check. It only READS
// `?kiosk=<token>`; whether that token means anything is decided per page by
// statuspagekiosk.Decide, so an unmounted middleware locks pages rather than
// exposing them.
func statusPageKioskGrant(next httpx.HandlerFunc) httpx.HandlerFunc {
	return func(writer http.ResponseWriter, req *http.Request) error {
		return next(writer, statuspagekiosk.WithRequestGrant(req))
	}
}

// mountDiscordBotRoutes registers the inbound Discord bot routes — and only
// when the bot is FULLY configured: client id AND secret AND bot token AND
// application public key (config.DiscordOAuthConfig.BotConfigured()).
//
// Until spec 2026-09-19-01 they were mounted unconditionally, so production —
// which has the three values an OAuth *login* provider needs and neither of
// the two the bot needs — advertised an install button, sent users to Discord,
// and could not finish the round trip. An absent channel is better than one
// that dead-ends.
//
// The interactions endpoint in particular MUST NOT exist without the public
// key: its authenticity is the per-request Ed25519 check, and a deployment
// that cannot verify has nothing to serve there.
// mountTelegramLoginRoutes mounts Sign in with Telegram (org-optional,
// public). Off unless the operator set SP_TELEGRAM_LOGIN_ENABLED after giving
// the bot its domain with @BotFather /setdomain; the handler re-checks the
// switch on every call.
func (s *Server) mountTelegramLoginRoutes(api *httpx.Group) {
	if !s.config.Telegram.LoginActive() {
		return
	}

	telegramLoginService := auth.NewTelegramLoginService(s.dbService, s.config, s.authService)
	telegramLoginHandler := auth.NewTelegramLoginHandler(telegramLoginService, s.config)
	telegramAuth := api.NewGroup("/auth/telegram")
	telegramAuth.GET("/login", telegramLoginHandler.Login)
	telegramAuth.GET("/callback", telegramLoginHandler.Callback)
}

func (s *Server) mountDiscordBotRoutes(
	ctx context.Context, api *httpx.Group, discordHandler *discord.Handler,
) {
	if s.config.Discord.BotConfigured() {
		discordIntegration := api.NewGroup("/integrations/discord")
		discordIntegration.GET("/oauth", discordHandler.OAuthCallback)
		discordIntegration.GET("/gateway/status", discordHandler.GetGatewayStatus)
		discordIntegration.POST("/interactions",
			discordHandler.VerifyMiddleware(discordHandler.HandleInteractions))

		return
	}

	// Exactly one WARN, naming the keys. Discord login is unaffected and keeps
	// working on the client id/secret pair alone.
	if missing := s.config.Discord.MissingBotConfigKeys(); len(missing) > 0 {
		slog.WarnContext(ctx, "Discord bot disabled: missing configuration",
			"missing", strings.Join(missing, ", "),
			"effect", "install routes not mounted, install button hidden; Discord login unaffected",
			"runbook", "wiki/runbooks/discord-bot-setup.md")
	}
}

// lanAddressQuota is the daily address quota of the LAN listings of an
// organization (discovery_agent_addresses_per_day); nil is unlimited.
func lanAddressQuota(svc *entitlementsapi.Service) listingtask.QuotaFunc {
	if svc == nil {
		return nil
	}

	return func(ctx context.Context, orgUID string) (*int, error) {
		resolved, err := svc.Resolve(ctx, orgUID)
		if err != nil {
			return nil, fmt.Errorf("resolve entitlements: %w", err)
		}

		return resolved.Limits.MaxDiscoveryAgentAddressesPerDay, nil
	}
}
