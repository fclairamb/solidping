// Package checkworker implements distributed check job execution.
package checkworker

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/fclairamb/solidping/server/internal/app/services"
	"github.com/fclairamb/solidping/server/internal/checkers/checkbrowser"
	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkers/checkjs"
	"github.com/fclairamb/solidping/server/internal/checkers/checklanscan"
	"github.com/fclairamb/solidping/server/internal/checkers/registry"
	"github.com/fclairamb/solidping/server/internal/checkworker/backend"
	"github.com/fclairamb/solidping/server/internal/checkworker/checkjobsvc"
	"github.com/fclairamb/solidping/server/internal/checkworker/egressreport"
	"github.com/fclairamb/solidping/server/internal/checkworker/scheduling"
	"github.com/fclairamb/solidping/server/internal/checkworker/tasks"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/crawltask"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/crypto/masterkey"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/dbfault"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/egress"
	"github.com/fclairamb/solidping/server/internal/entitlements"
	"github.com/fclairamb/solidping/server/internal/errorreport"
	"github.com/fclairamb/solidping/server/internal/handlers/attachments"
	"github.com/fclairamb/solidping/server/internal/handlers/files"
	"github.com/fclairamb/solidping/server/internal/handlers/incidentpublications"
	"github.com/fclairamb/solidping/server/internal/handlers/incidents"
	"github.com/fclairamb/solidping/server/internal/handlers/statussubscribers"
	"github.com/fclairamb/solidping/server/internal/handlers/tracediag"
	"github.com/fclairamb/solidping/server/internal/integrations/tunnel"
	"github.com/fclairamb/solidping/server/internal/jobs/jobtypes"
	"github.com/fclairamb/solidping/server/internal/listingtask"
	"github.com/fclairamb/solidping/server/internal/memlimit"
	"github.com/fclairamb/solidping/server/internal/plugins"
	"github.com/fclairamb/solidping/server/internal/prommetrics"
	"github.com/fclairamb/solidping/server/internal/resultinvert"
	"github.com/fclairamb/solidping/server/internal/scheduling/review"
	"github.com/fclairamb/solidping/server/internal/secretref"
	"github.com/fclairamb/solidping/server/internal/secretref/mask"
	"github.com/fclairamb/solidping/server/internal/stats"
	"github.com/fclairamb/solidping/server/internal/utils/clock"
	"github.com/fclairamb/solidping/server/internal/version"
	"github.com/fclairamb/solidping/server/internal/workertasks"
)

// Errors returned by the check runner.
var (
	ErrUnknownCheckType   = errors.New("unknown check type")
	ErrCheckerNotFound    = errors.New("checker not found for type")
	ErrFailedToParseConf  = errors.New("failed to parse config")
	ErrFailedToFetchCheck = errors.New("failed to fetch check from database")
	ErrNoCheckType        = errors.New("check job has no type set")
	// ErrDockerNotAvailableInSaaS is returned when a docker job reaches a SaaS
	// shared worker (spec 2026-09-25-22). The create/update gate
	// (checks.Service.validateHostLocalDeploymentConfig) is meant to keep such a
	// job from ever being scheduled, but a check created before that gate
	// shipped, or one whose placement moved off a private region since, must
	// still be refused here — without ever dialing the socket. Same message
	// as the create-time gate, so the two read as one rule from either side.
	ErrDockerNotAvailableInSaaS = errors.New("docker checks are not available on this deployment")
	// ErrSystemdNotAvailableInSaaS is the systemd twin of
	// ErrDockerNotAvailableInSaaS (issue #1000): a SaaS shared worker never
	// reports on its own host's units. Same message as the create gate.
	ErrSystemdNotAvailableInSaaS = errors.New("systemd checks are not available on this deployment")
	// ErrInClusterNotAvailableInSaaS is its Kubernetes twin: the service
	// account of a shared worker's pod is never a tenant's.
	ErrInClusterNotAvailableInSaaS = errors.New(
		"in-cluster checks are not available on this deployment's shared regions")

	// ErrHostLocalNotAvailableInSaaS is the generic sibling of
	// ErrDockerNotAvailableInSaaS for every other host-local check (a Unix
	// socket target, spec 2026-11-24-01). Same message as the create gate.
	ErrHostLocalNotAvailableInSaaS = errors.New(
		"checks on a local Unix socket are not available on this deployment's shared regions: " +
			"pin the check to one of your private locations to run it on your own agent")

	// ErrCheckerPanic wraps a recovered panic from inside a checker's
	// Execute call (spec 2026-07-05-05 D2). The runner survives; the panic
	// is converted into a StatusError result instead of crashing the
	// process.
	ErrCheckerPanic = errors.New("checker panicked")

	// ErrCheckerAbandoned marks a checker execution the watchdog gave up
	// on because the checker never observed its context deadline within
	// execTimeout + abandonGrace (spec 2026-07-05-05 D1).
	ErrCheckerAbandoned = errors.New("check execution abandoned: checker did not honor its context")
)

const (
	// heartbeatInterval is how often the worker updates its last_active_at.
	heartbeatInterval = 50 * time.Second

	// Registration retries with capped backoff until the run context is
	// canceled (issue #1582).
	registerRetryInitial = 1 * time.Second
	registerRetryMax     = 30 * time.Second

	periodTypeRaw = "raw"

	outputKeyMessage = "message"

	// Output keys the passive evaluator stamps on the rows IT writes (spec
	// 2026-09-02-04). A passive check's raw history interleaves two kinds of
	// row that used to be indistinguishable to a reader: SIGNAL rows (beats,
	// written by handlers/heartbeat's recordBeat and handlers/emailcheck,
	// carrying caller metadata and no worker/region) and EVALUATION rows,
	// written once per period by executePassiveJob. Both said "Heartbeat
	// received", so opening the evaluation row that landed seconds after a
	// ping showed status Up with no Caller card and read as "my ping was not
	// recorded".
	//
	// outputKeyEvaluation is the declaration dash0, the API and MCP consumers
	// key off; it is written on evaluation rows ONLY. recordBeat and the email
	// ingest are deliberately untouched, so the absence of this key is a
	// reliable "this row is a real signal".
	outputKeyEvaluation = "evaluation"
	// outputKeyLastSignalAt / outputKeyLastSignalResultUID point at the beat
	// the evaluation was computed from, so the UI can say when the last signal
	// landed and link straight to it.
	outputKeyLastSignalAt        = "lastSignalAt"
	outputKeyLastSignalResultUID = "lastSignalResultUid"
	outputKeyOverdueBy           = "overdueBy"
	outputKeyRunStarted          = "runStarted"

	// abandonGrace is how much extra time a checker gets past its
	// execTimeout before the watchdog abandons it (spec 2026-07-05-05 D1).
	// This gives well-behaved checkers room to observe ctx.Done() and
	// return their own StatusTimeout first — the watchdog only fires for
	// checkers that ignore the context entirely.
	abandonGrace = 5 * time.Second
)

// abandonGraceOverride lets tests shrink abandonGrace so hang/panic watchdog
// tests don't have to wait out the real 5s grace. Zero (the default) means
// "use abandonGrace". Package-private; production code never sets it.
//
//nolint:gochecknoglobals // test-only override, never mutated outside _test.go files
var abandonGraceOverride time.Duration

// effectiveAbandonGrace returns abandonGraceOverride when a test has set one,
// else the real abandonGrace constant.
func effectiveAbandonGrace() time.Duration {
	if abandonGraceOverride > 0 {
		return abandonGraceOverride
	}

	return abandonGrace
}

// lastChanceReceive is how long the watchdog keeps listening for the checker's
// outcome once its abandon timer fires (spec 2026-11-20-02). After a process
// pause (VM freeze) the timer and the checker's own context deadline expire
// together on resume; the checker needs a few ms to unwind and send. A result
// that lands in this window is a normal (timeout) result, not an abandon.
const lastChanceReceive = 250 * time.Millisecond

// lastChanceOverride lets tests shrink or stretch lastChanceReceive. Zero (the
// default) means "use lastChanceReceive".
//
//nolint:gochecknoglobals // test-only override, never mutated outside _test.go files
var lastChanceOverride time.Duration

func effectiveLastChance() time.Duration {
	if lastChanceOverride > 0 {
		return lastChanceOverride
	}

	return lastChanceReceive
}

// pausedBudgetRatio: a guarded run whose wall time exceeds this multiple of its
// watchdog budget (execTimeout + grace) was not hung, the process was frozen
// (spec 2026-11-20-02). The watchdog timer fires at 1x the budget, so a real
// hang is caught near 1x and never reaches it.
const pausedBudgetRatio = 2

// abandonReason classifies a watchdog abandonment. A process pause wins over
// an agent outage: the pause is the root cause, and the outage it triggers is
// a symptom of it.
func abandonReason(elapsed, budget time.Duration, connLost bool) string {
	switch {
	case elapsed > pausedBudgetRatio*budget:
		return prommetrics.AbandonReasonProcessPaused
	case connLost:
		return prommetrics.AbandonReasonConnectionLost
	default:
		return prommetrics.AbandonReasonIgnoredContext
	}
}

// CheckWorker executes check jobs from the queue.
type CheckWorker struct {
	// worker holds the registered worker identity. It is written once by
	// registerWorker (from Run's goroutine) and then read from many goroutines
	// (runners, fetcher, heartbeat, the Prometheus channel collector, and tests),
	// so access goes through atomic.Pointer to avoid a data race. Use
	// setWorker/getWorker rather than touching the field directly.
	worker atomic.Pointer[models.Worker]
	// backend is the transport the loop runs on: DirectBackend in-process (the
	// production server), WSBackend inside a deported agent. Every claim,
	// result submission, and lease release goes through it, so the lease/lane
	// loop, budgets, and express path run identically everywhere (spec
	// 2026-07-16-02).
	backend backend.WorkerBackend
	// outage collapses an agent connection outage into one WARN plus a
	// recovery summary instead of one ERROR per failed claim/submit.
	outage connOutage
	// dbService and services are the in-process conveniences (self-stats,
	// entitlements). Both are nil in agent mode; every use is nil-guarded.
	dbService db.Service
	services  *services.Registry
	config    *config.Config
	logger    *slog.Logger
	wg        sync.WaitGroup
	stats     stats.ProcessingStats

	// getChecker/parseConfig default to registry.GetChecker/registry.ParseConfig
	// (set by NewCheckWorker) and are only ever overridden in tests, to drive
	// executeJob/runnerLoop end-to-end with a stub checkerdef.Checker that
	// deliberately hangs or panics — registry.GetChecker itself is a hardcoded
	// switch with no such seam. Production behavior is unchanged: the default
	// wiring calls the exact same registry functions executeJob called before
	// this field existed.
	getChecker  func(checkerdef.CheckType) (checkerdef.Checker, bool)
	parseConfig func(checkerdef.CheckType) (checkerdef.Config, bool)

	// writtenCaps is the capability set last stored for this worker, by
	// registerWorker and then by the heartbeat loop (the only goroutines that
	// touch it, one after the other). A heartbeat rewrites the set only when it
	// differs, and never rewrites the version: it is written at registration
	// and does not change for the life of the process.
	writtenCaps []string
	// kekCaps are the `kek-<fingerprint>` capabilities of the master keys this
	// process holds (spec 2026-12-20-01), read once at registration.
	kekCaps []string

	// activation is this process's server-level check-type gate. It filters
	// the plugin types the worker advertises, so a SaaS cloud worker never
	// claims an unsafe (exec, nagios) plugin type (spec 2026-10-17-05 §19).
	activation *checkerdef.ActivationResolver

	// orgDisabledTypes returns the check types disabled for an org — the
	// single seam a future per-org disable source plugs into. nil today:
	// every org falls back to server-level only (orgDisabledFor handles it).
	orgDisabledTypes func(orgUID string) []string

	// Channel-based architecture fields
	poolSize         int                   // Number of runner goroutines
	availableRunners atomic.Int32          // Runners waiting for jobs
	jobsChan         chan *models.CheckJob // Fetcher → Runners
	completionChan   chan struct{}         // Runners → Fetcher (wake-up signal)

	// parked counts runners currently occupied by a claimed job that is
	// sleeping until its scheduled_at (spec 2026-07-05-08 D5) — claimed but
	// not yet actually probing. Incremented on entry to executeJob's
	// pre-schedule sleep accounting and decremented once the sleep resolves
	// (timer fires or is skipped because the job was already due), so it
	// reflects "in the sleep window" rather than "holds a lease". Surfaced
	// alongside freeRunners on the Processing stats log line and as the
	// solidping_check_runner_parked gauge, giving visibility into how much
	// of the pool D3's bounded claim-ahead window is currently occupying.
	parked atomic.Int32

	// Fast/slow lane reservation (spec 2026-07-01-03 D3/D4): slow-lane jobs in
	// flight never exceed poolSize − fastLaneReserved on this worker, so a
	// burst of slow probes can never occupy the whole pool and starve due fast
	// checks. busySlow counts in-flight slow-lane jobs: incremented by the
	// fetcher right after a successful claim (accounting at claim time — not
	// at runner start — closes the window where a re-fetch could read a stale
	// count and over-claim slow) and decremented by the runner when the job
	// finishes. The express path bypasses both the pool and this accounting (a
	// freshly created check is lane-fast by definition; its goroutine is
	// additive).
	busySlow         atomic.Int32
	fastLaneReserved int // reserved fast-only slots, clamped to [0, poolSize−1]

	// Cost-aware, plan-weighted scheduling (spec 2026-06-30-09): schedParams is
	// the pure math config that deprioritizes slow checks (and credits paid
	// tiers) by pushing each job's effective scheduled_at on reschedule. It only
	// reorders fetch order — it never sheds or defers a claimed job.
	schedParams scheduling.Params

	// Self-stats reporting fields
	internalCheckUID string // UID of the internal check for this worker
	defaultOrgUID    string // UID of the default organization

	// egressGuard is the outbound-connection policy of this process's checks
	// (spec 2026-09-25-19), put on every execution context. Nil allows
	// everything (tests building a CheckWorker by hand).
	egressGuard *egress.Guard

	// faults classifies fetch errors and, on a structural one, takes the
	// process down. Nil is safe (dbfault.Latch has nil-receiver methods), which
	// is what agent mode and tests rely on: an agent has no database of its
	// own, so it never installs a latch.
	faults *dbfault.Latch

	// taskClient, when set, runs the worker-task loop (spec 2026-10-22-02)
	// for every registered executor, taskSlots tasks per executor at once.
	taskClient tasks.Client
	taskSlots  int
}

// EnableTasks turns on the worker-task loop: the in-process client on a
// cloud worker, the signed HTTP client on an agent. It only starts in Run
// when an executor is registered.
func (r *CheckWorker) EnableTasks(client tasks.Client, slots int) {
	r.taskClient = client
	r.taskSlots = slots
}

// taskIdentity is the cloud worker's identity for the in-process task client.
func (r *CheckWorker) taskIdentity() workertasks.WorkerIdentity {
	identity := workertasks.WorkerIdentity{Slots: r.taskSlots}

	if worker := r.getWorker(); worker != nil {
		identity.UID = worker.UID

		if worker.Region != nil {
			identity.Region = *worker.Region
		}
	}

	return identity
}

// startTasks runs the worker-task loop under the worker's egress guard.
func (r *CheckWorker) startTasks(ctx context.Context) {
	executors := tasks.Registered()
	if r.taskClient == nil || len(executors) == 0 {
		return
	}

	// Run calls this after registering, so a gated client already knows. Only
	// an agent's client is gated, and its log is its only record: INFO, once.
	if gated, ok := r.taskClient.(tasks.Gated); ok && !gated.TasksAllowed() {
		r.logger.InfoContext(ctx, "Server serves this agent no worker tasks, task loop not started")

		return
	}

	loop := &tasks.Loop{
		Client:    r.taskClient,
		Executors: executors,
		Slots:     r.taskSlots,
		Guard:     r.egressGuard,
		Logger:    slog.Default().With("component", "worker_tasks"),
		InfoLogs:  r.config.IsAgentMode(),
	}

	// An agent with an idle window polls tasks once per window.
	if idler, ok := r.taskClient.(tasks.IdleDelayer); ok {
		loop.IdleDelayFunc = idler.IdleDelay
	}

	r.wg.Add(1)

	go func() {
		defer r.wg.Done()
		loop.Run(ctx)
	}()
}

// SetFaultLatch installs the process-wide structural-fault latch. Set by the
// server before Run; a worker without one never terminates the process.
func (r *CheckWorker) SetFaultLatch(latch *dbfault.Latch) {
	r.faults = latch
}

// NewCheckWorker creates a new check runner wired to the in-process
// DirectBackend (the production server path).
func NewCheckWorker(
	dbService db.Service,
	cfg *config.Config,
	svc *services.Registry,
	checkJobSvc checkjobsvc.Service,
) *CheckWorker {
	incidentSvc, attachmentSvc := newInProcessIncidentService(dbService, cfg, svc)

	// Path diagnostics (spec 2026-08-21-10), same argument as the screenshots
	// (see newInProcessIncidentService): this is the process that ran the
	// probe, so this is the only process whose route to the target is the one
	// that just failed.
	//
	// The local-worker test is unconditionally true here BY CONSTRUCTION, not
	// by luck: this incident service is reachable only through the
	// DirectBackend below, whose single caller is this worker. Every result it
	// ever sees was produced a few milliseconds ago, in this process.
	traceDispatcher := tracediag.New(cfg.Checkers.TraceroutePolicy(), attachmentSvc, slog.Default())
	traceDispatcher.SetLocalWorkerResolver(tracediag.LocalWorkerFunc(func(string) bool { return true }))
	incidentSvc.SetTraceRequester(traceDispatcher)

	directBackend := backend.NewDirectBackend(
		dbService, checkJobSvc, incidentSvc, svc.EventNotifier, svc.Credentials,
	)
	directBackend.SetConfig(cfg)
	worker := newCheckWorker(cfg, directBackend)
	worker.dbService = dbService
	worker.services = svc

	// Worker tasks (website crawls) run in-process through the same service
	// the agents reach over HTTP, BulkLaneMax of them at once.
	if svc.WorkerTasks != nil {
		worker.EnableTasks(
			backend.NewDirectTaskClient(svc.WorkerTasks, worker.taskIdentity),
			worker.schedParams.EffectiveBulkLaneMax(),
		)
	}

	// A local trace runs from this process, so it answers to this process's
	// egress policy: never trace towards an address a check was refused.
	traceDispatcher.SetEgressGuard(worker.egressGuard)

	return worker
}

// newInProcessIncidentService builds the incident service a result written in
// THIS process goes through: the check worker's, and the jobs node's passive
// evaluator's (spec 2026-09-25-04). Returns the attachment store too, which
// the check worker's trace dispatcher also writes to.
func newInProcessIncidentService(
	dbService db.Service, cfg *config.Config, svc *services.Registry,
) (*incidents.Service, *attachments.Service) {
	incidentSvc := incidents.NewService(dbService, svc.Jobs, clock.Real{}, svc.Realtime)
	incidentSvc.SetDefaultCheckTimeout(cfg.Server.Scheduling.CheckTimeout())
	// Share the process-wide maintenance resolver when the app wiring provides
	// one (issue #1615): a window create/edit/delete must reach THIS ingest
	// path on its next result, not up to maintenance.CacheTTL later. Nil in
	// tests — the service keeps the per-instance resolver it built.
	if svc.MaintenanceResolver != nil {
		incidentSvc.SetMaintenanceResolver(svc.MaintenanceResolver)
	}

	// The in-process worker is the path most incidents actually open on, so it
	// needs the status-page publication hook too — without it, auto-publish
	// would only ever fire for incidents opened through the HTTP server.
	publicationSvc := incidentpublications.NewService(dbService, clock.Real{}, svc.Realtime)
	publicationSvc.SetJobsService(svc.Jobs)
	publicationSvc.SetScheduler(jobtypes.NewIncidentPublishScheduler(svc.Jobs))

	// Unconditional now: the fan-out no longer needs a mailer to be useful —
	// webhook and Slack subscriptions deliver on an instance with no SMTP at
	// all, and the notifier skips only the email leg when the sender is nil.
	publicationSvc.SetSubscriberNotifier(statussubscribers.NewNotifier(
		dbService, svc.EmailSender, svc.EmailFormatter, cfg.Server.BaseURL,
		slog.Default(), svc.Credentials, svc.EgressGuard, cfg.Auth.LinkKeySource()))

	incidentSvc.SetPublicationHook(publicationSvc)

	// Incident screenshots (spec 2026-08-21-01) are captured by the IN-PROCESS
	// browser checker, so this is the path that actually persists them — the
	// HTTP server's own incident service would only ever see results submitted
	// by remote workers.
	attachmentSvc := attachments.NewService(files.NewService(dbService, cfg), dbService, cfg)
	incidentSvc.SetAttachmentStore(attachmentSvc)

	return incidentSvc, attachmentSvc
}

// configureLANScan tells the lan-scan check what this process may scan (spec
// 2026-12-19-05), and reports the "discovery" capability when it may.
func configureLANScan(cfg *config.Config) {
	settings := lanScanSettings(cfg)
	if settings.Enabled {
		tasks.RegisterCapability(models.CapabilityDiscovery)
	}

	checklanscan.Configure(settings)
}

// lanScanSettings are what a process may scan. An agent scans only when its
// operator set SP_AGENT_DISCOVERY_ENABLED, inside a valid
// SP_AGENT_DISCOVERY_CIDRS; a server scans what its egress policy allows.
func lanScanSettings(cfg *config.Config) checklanscan.Settings {
	if !cfg.IsAgentMode() {
		return checklanscan.Settings{}
	}

	settings := checklanscan.Settings{Agent: true}
	if !cfg.Agent.DiscoveryEnabled {
		return settings
	}

	prefixes, err := cfg.Agent.DiscoveryPrefixes()
	if err != nil {
		slog.Error("Agent discovery disabled: invalid allow-list", "error", err)

		return settings
	}

	settings.Enabled, settings.Allowed = true, prefixes

	return settings
}

// NewAgentCheckWorker creates a check runner for agent mode: no database, no
// services registry — everything flows through the given (remote) backend.
// Self-stats and the entitlements gate are in-process concerns and are
// skipped; the server enforces per-org rate limits on the agent claim path.
func NewAgentCheckWorker(cfg *config.Config, workerBackend backend.WorkerBackend) *CheckWorker {
	return newCheckWorker(cfg, workerBackend)
}

// newCheckWorker is the shared constructor: everything except the in-process
// conveniences (dbService/services), which the in-process wrapper fills in.
func newCheckWorker(cfg *config.Config, workerBackend backend.WorkerBackend) *CheckWorker {
	logger := slog.Default().With("component", "check_worker")

	// Every worker, cloud or agent, runs website crawls as worker tasks
	// (spec 2026-10-22-03). Registering is idempotent.
	tasks.Register(crawltask.NewExecutor(cfg.EnvRefAllowed))

	// LAN listings run only on an agent whose operator enabled discovery
	// (spec 2026-12-19-05): no "discovery" capability, no LAN listing claimed.
	configureLANScan(cfg)

	poolSize := cfg.Server.CheckWorker.Nb
	if poolSize <= 0 {
		// I/O-bound work tolerates far more concurrency than a CPU-bound pool;
		// a goroutine parked on a slow socket costs ~KB and zero CPU. Slow
		// checks are deprioritized in fetch order (spec 2026-06-30-09) and
		// capacity-capped by the fast-lane reservation below (spec
		// 2026-07-01-03), not by this count.
		poolSize = 25
	}

	// Clamp the fast-lane floor to [0, poolSize−1] (spec 2026-07-01-03 D3): a
	// floor at or above the pool size would leave the slow lane zero slots
	// forever, silently killing every slow check.
	fastLaneReserved := cfg.Server.Scheduling.FastLaneReserved
	switch {
	case fastLaneReserved < 0:
		logger.Warn("scheduling.fast_lane_reserved is negative; clamping to 0 (no reservation)",
			"configured", cfg.Server.Scheduling.FastLaneReserved)
		fastLaneReserved = 0
	case fastLaneReserved >= poolSize:
		logger.Warn("scheduling.fast_lane_reserved >= pool size would starve the slow lane; clamping to pool−1",
			"configured", cfg.Server.Scheduling.FastLaneReserved,
			"pool_size", poolSize,
			"clamped", poolSize-1)
		fastLaneReserved = poolSize - 1
	}

	schedParams := scheduling.ParamsFromConfig(&cfg.Server.Scheduling)

	// Install the browser backend here, in the ONE constructor both the
	// in-process worker and the deported agent go through, so a `browser` check
	// finds the same configured Chrome (remote CDP or local binary) wherever it
	// executes. The checker registry hands out zero-value checkers, so there is
	// no per-instance seam to pass this through.
	checkbrowser.Configure(checkbrowser.Settings{
		CDPURL:     cfg.Checkers.Browser.CDPURL,
		ChromePath: cfg.Checkers.Browser.ChromePath,
		NoSandbox:  cfg.Checkers.Browser.NoSandbox,
	})

	// Same reasoning, same place: install the server-level check-type
	// activation gate consulted by `js` sub-checks here, in the ONE constructor
	// the in-process worker and the deported agent both go through. Wiring it
	// only in the HTTP route setup (app/server.go, where the resolver is also
	// built for checktypes.Service) would leave it nil in an agent process,
	// which never runs that code — i.e. exactly where checks execute.
	//
	// Sibling construction site: app/server.go's `activationResolver`. Both are
	// checkerdef.NewLiveActivationResolver(cfg) —
	// the same constructor over the same pure input — so they cannot diverge;
	// keep them in step.
	//
	// nil orgDisabledFor: server-level only, today — see orgDisabledFor below.
	//
	// Agent semantics: an agent reads its OWN checkers.* config, not the
	// control plane's, so it enforces the configuration of the host it runs on.
	// An agent left at defaults enables every type.
	activation := checkerdef.NewLiveActivationResolver(cfg)
	checkjs.SetDeploymentGate(NewDeploymentGate(cfg))

	worker := &CheckWorker{
		backend:     workerBackend,
		config:      cfg,
		logger:      logger,
		egressGuard: newEgressGuard(cfg, logger),
		stats:       stats.NewProcessingStats(time.Minute, time.Minute, logger),
		getChecker:  registry.GetChecker,
		parseConfig: registry.ParseConfig,
		activation:  activation,
		// orgDisabledTypes is the single seam for a future per-org disable
		// source. nil today: every org falls back to server-level only.
		orgDisabledTypes: nil,
		// Channel-based architecture
		poolSize:         poolSize,
		fastLaneReserved: fastLaneReserved,
		jobsChan:         make(chan *models.CheckJob),
		completionChan:   make(chan struct{}, 1),
		schedParams:      schedParams,
	}

	// Org-aware activation gate for `js` sub-checks and the runtime gates
	// (browser/rdp/vnc/socket/websocket), installed after construction so it
	// can resolve the org's disable list through worker.orgDisabledFor. The
	// org UID arrives on the execution context (checkerdef.WithOrganizationUID
	// in executeJob); an empty UID falls back to server-level only.
	checkjs.SetTypeEnabled(func(checkType checkerdef.CheckType, orgUID string) bool {
		return activation.IsTypeEnabled(checkType, worker.orgDisabledFor(orgUID))
	})

	// Listings of checks with discovery on run on every worker (spec
	// 2026-12-19-02), unless an agent's operator refused them with
	// SP_AGENT_CHECK_DISCOVERY_ENABLED=false: no executor, no capability, no
	// claim.
	if listsChecks(cfg) {
		tasks.Register(listingtask.NewExecutor(registry.GetChecker, worker.listingConfig))
	}

	return worker
}

// listsChecks reports whether this worker runs the listings of checks: every
// worker but an agent with SP_AGENT_CHECK_DISCOVERY_ENABLED=false.
func listsChecks(cfg *config.Config) bool {
	return !cfg.IsAgentMode() || !cfg.Agent.CheckDiscoveryDisabled
}

// orgDisabledFor returns the check types disabled for orgUID, nil when none
// are (including the empty UID and the nil orgDisabledTypes seam): those
// callers answer the SERVER-level question only. IsTypeEnabled treats a nil
// list exactly as "no per-org override".
func (r *CheckWorker) orgDisabledFor(orgUID string) []string {
	if r.orgDisabledTypes == nil || orgUID == "" {
		return nil
	}

	return r.orgDisabledTypes(orgUID)
}

// SealedJobOpener is a backend that opens a job's sealed envelope with its
// own identities (the agent's WSBackend).
type SealedJobOpener interface {
	OpenSealedJob(ctx context.Context, job *models.CheckJob) error
}

// listingConfig builds the checker config a listing uses, exactly as a run of
// the job would (spec 2026-12-19-02): the sealed envelope opened with the
// agent's identities, the references resolved, the typed config parsed. It
// returns the resolved secret values for masking.
func (r *CheckWorker) listingConfig(ctx context.Context, job *models.CheckJob) (checkerdef.Config, []string, error) {
	if job.ConfigSealed != nil && *job.ConfigSealed != "" {
		opener, ok := r.backend.(SealedJobOpener)
		if !ok {
			return nil, nil, backend.ErrSealedForOthers
		}

		if err := opener.OpenSealedJob(ctx, job); err != nil {
			return nil, nil, err
		}
	}

	if err := r.materializeConfig(job); err != nil { //nolint:contextcheck // resolves references in memory, no I/O
		return nil, job.ResolvedRefValues, err
	}

	config, ok := r.parseConfig(checkerdef.CheckType(job.Type))
	if !ok {
		return nil, job.ResolvedRefValues, fmt.Errorf("%w: %s", ErrUnknownCheckType, job.Type)
	}

	if err := config.FromMap(job.Config); err != nil {
		return nil, job.ResolvedRefValues, fmt.Errorf("%w: %w", ErrFailedToParseConf, err)
	}

	return config, job.ResolvedRefValues, nil
}

// Run starts the runner loop (blocking).
func (r *CheckWorker) Run(ctx context.Context) error {
	r.logger.DebugContext(ctx, "Starting check worker")

	// 1. Register worker in database
	if err := r.registerWorker(ctx); err != nil {
		return fmt.Errorf("failed to register worker: %w", err)
	}

	registered := r.getWorker()
	r.logger.DebugContext(ctx, "Worker registered",
		"worker_uid", registered.UID,
		"worker_slug", registered.Slug,
		"pool_size", r.poolSize)

	// 1b. Register per-worker Prometheus channel-depth collector
	prometheus.DefaultRegisterer.MustRegister(newWorkerChannelCollector(r))

	// 2. Setup self-stats reporting
	if err := r.setupSelfStats(ctx); err != nil {
		r.logger.WarnContext(ctx, "Failed to setup self-stats, continuing without it", "error", err)
	}

	// 3. Start heartbeat goroutine
	r.wg.Add(1)
	go r.heartbeatLoop(ctx)

	// 4. Start runner pool
	for i := 0; i < r.poolSize; i++ {
		r.wg.Add(1)
		go r.runnerLoop(ctx, i)
	}

	// 5. Start fetcher (owns jobsChan, closes it on exit)
	r.wg.Add(1)
	go r.fetcherLoop(ctx)

	// 6. Start express runner (handles check.created events directly)
	r.wg.Add(1)
	go r.expressLoop(ctx)

	// 6b. Worker tasks (spec 2026-10-22-02), when enabled and an executor runs.
	r.startTasks(ctx)

	// Per-runner, per-job and stop lines are DEBUG, so a quiet node logs
	// nothing until a check changes status (incidents.logStatusChange). On a
	// server, the INFO "Check worker started" summary is written by
	// app.Server.startCheckWorker, ahead of the ready line. A deported agent
	// has no such caller, so this line is its INFO proof that it registered.
	startedLevel := slog.LevelDebug
	if r.config.IsAgentMode() {
		startedLevel = slog.LevelInfo
	}

	startedAttrs := []any{"runners", r.poolSize, "worker_slug", registered.Slug}
	if registered.Region != nil {
		startedAttrs = append(startedAttrs, "region", *registered.Region)
	}

	r.logger.Log(ctx, startedLevel, "Check worker started", startedAttrs...)

	// 7. Wait for shutdown signal
	<-ctx.Done()
	r.logger.DebugContext(ctx, "Check worker stopping, waiting for goroutines")

	// 7. Wait for all goroutines to finish
	// The fetcherLoop closes jobsChan on exit, which signals runners to stop
	r.wg.Wait()

	// The connections of broker checks do not outlive their worker (spec
	// 2026-12-13-07).
	r.releaseKeptConnections(ctx)
	r.logger.DebugContext(ctx, "Check worker stopped")

	return ctx.Err()
}

// registerWorker registers or updates the worker in the database.
func (r *CheckWorker) registerWorker(ctx context.Context) error {
	// Identity is SP_NODE_NAME when set, otherwise the lowercased, sanitized OS
	// hostname truncated to config.WorkerHostnameMaxLen. Config.Validate() has
	// already rejected a slug the database CHECK constraint would refuse.
	identity := r.config.WorkerIdentity()
	identity.LogDerivation(ctx, r.logger, r.config.WorkerSlugMayCollide())

	region := "default"
	if r.config.Server.CheckWorker.Region != "" {
		region = r.config.Server.CheckWorker.Region
	}

	agentVersion := version.Get().Version

	// `dkid` tells the fleet gate of a data key rotation (spec 2026-12-20-04)
	// that this build understands the data key ids and the previous data key.
	r.kekCaps = append(r.masterKeyCapabilities(ctx), credentials.DKIDCapability)

	worker := &models.Worker{
		UID:    uuid.New().String(),
		Slug:   identity.Slug,
		Name:   identity.Name,
		Region: &region,
		Capabilities: backend.WithKEKCapabilities(backend.Capabilities(
			checkjobsvc.WithBuiltinTypes(ctx, r.advertisedBuiltinTypes()), r.advertisedPluginTypes(),
		), r.kekCaps),
		Version: &agentVersion,
		// Capacity for the daily scheduling review (spec 2026-12-08-01).
		PoolSize:         &r.poolSize,
		FastLaneReserved: &r.fastLaneReserved,
		MaxPoolHint:      review.MaxPoolHint(memlimit.EffectiveMemoryBytes()),
	}

	// Taken before Register: nothing this process claims can predate it, so
	// every lease older than this one was left by a previous process.
	registeredAt := time.Now()

	// An agent describes itself as soon as it connects: it needs its check types.
	registeredWorker, err := retryRegister(
		r.claimContext(ctx), r.backend, worker, r.logger, registerRetryInitial, registerRetryMax,
	)
	if err != nil {
		return err
	}

	r.setWorker(registeredWorker)
	r.writtenCaps = worker.Capabilities

	// A restarted process comes back under the same worker UID (registration
	// matches by slug) but does not know it holds its predecessor's leases.
	// Free them before the fetcher starts, or nobody runs those jobs until
	// their lease expires, up to a whole period later (spec 2026-11-14-03).
	// A failure only costs that wait, so it does not stop the worker.
	released, err := r.backend.ReleaseStaleLeases(ctx, registeredWorker.UID, registeredAt)
	if err != nil {
		r.logger.WarnContext(ctx, "Failed to release the leases of a previous process", "error", err)
	} else if released > 0 {
		r.logger.InfoContext(ctx, "Released the leases of a previous process",
			"worker", registeredWorker.Slug, "released", released)
	}

	return nil
}

// setWorker publishes the registered worker identity. Safe to call from any
// goroutine.
func (r *CheckWorker) setWorker(worker *models.Worker) {
	r.worker.Store(worker)
}

// getWorker returns the registered worker identity, or nil before registration.
// Safe to call from any goroutine.
func (r *CheckWorker) getWorker() *models.Worker {
	return r.worker.Load()
}

// heartbeatLoop periodically updates the worker's last_active_at.
func (r *CheckWorker) heartbeatLoop(ctx context.Context) {
	defer r.wg.Done()
	ticker := time.NewTicker(heartbeatInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.updateHeartbeat(ctx)
		}
	}
}

// masterKeyCapabilities reports the master keys this process holds, as
// `kek-<fingerprint>` capabilities, so the server re-wraps its data keys only
// once every live direct-DB worker can open them (spec 2026-12-20-01). An
// unreadable configuration reports none: such a worker could not open anything.
// A deported agent holds no master key by design and is not part of that gate,
// so it does not look for one.
func (r *CheckWorker) masterKeyCapabilities(ctx context.Context) []string {
	if r.config == nil || r.config.IsAgentMode() {
		return nil
	}

	ring, err := masterkey.LoadRing(&r.config.Encryption)
	if err != nil {
		r.logger.WarnContext(ctx, "Could not load the master keys to report them", "error", err)

		return nil
	}

	return ring.KEKCapabilities()
}

// updateHeartbeat updates the worker's last_active_at timestamp. The capability
// set and the build version are written at registration; a beat rewrites the
// set only when it changed since (the egress probe answering after startup, a
// node gaining or losing an IPv6 route, the browser becoming reachable), and
// never the version, which is fixed for the life of the process. The set is
// still computed every beat, so a change is stored within one beat.
func (r *CheckWorker) updateHeartbeat(ctx context.Context) {
	caps := backend.WithKEKCapabilities(backend.Capabilities(
		checkjobsvc.WithBuiltinTypes(ctx, r.advertisedBuiltinTypes()), r.advertisedPluginTypes(),
	), r.kekCaps)

	report := caps
	if models.SameCapabilitySet(caps, r.writtenCaps) {
		report = nil // nil leaves the stored set untouched
	}

	if err := r.backend.Heartbeat(ctx, r.getWorker().UID, report, ""); err != nil {
		r.logger.ErrorContext(ctx, "Failed to update heartbeat", "error", err)

		return
	}

	if report != nil {
		r.writtenCaps = caps
	}
}

// fetcherLoop fetches jobs from the database and distributes them to runners.
func (r *CheckWorker) fetcherLoop(ctx context.Context) {
	defer r.wg.Done()
	defer close(r.jobsChan) // Signal runners to exit when fetcher stops

	logger := r.logger.With("role", "fetcher")
	logger.DebugContext(ctx, "Fetcher started")
	defer logger.DebugContext(ctx, "Fetcher stopped")

	checkCreatedChan := r.backend.Hints()

	for {
		// Check for shutdown
		select {
		case <-ctx.Done():
			return
		default:
		}

		// Fetch and distribute jobs if runners are available
		pace, err := r.fetchAndDistributeJobs(ctx, logger)
		if err != nil {
			if errors.Is(err, context.Canceled) {
				return
			}
			// A structural fault (the schema is gone) can never clear by
			// retrying: stop fetching and let the latch take the process down.
			if r.faults.Report(ctx, err, "component", "check_worker", "role", "fetcher") {
				return
			}
			// Wait briefly before retry on error
			select {
			case <-ctx.Done():
				return
			case <-time.After(claimRetryDelay):
			}
			continue
		}

		r.waitForNextFetch(ctx, checkCreatedChan, pace)
	}
}

// waitForNextFetch blocks until the fetcher has a reason to claim again, or
// until ctx is done.
func (r *CheckWorker) waitForNextFetch(ctx context.Context, checkCreatedChan <-chan string, pace fetchPace) {
	// Armed before the linger: the hint counts from the claim.
	poll := time.After(nextPollDelay(pace.nextIn, r.fallbackPoll()))

	// Let the runners that finish meanwhile share the next claim.
	if pace.linger > 0 {
		select {
		case <-ctx.Done():
			return
		case <-checkCreatedChan:
			// A new check does not wait for the batch
			return
		case <-time.After(pace.linger):
		}
	}

	select {
	case <-ctx.Done():
	case <-r.completionChan:
		// A runner completed a job, capacity available
	case <-checkCreatedChan:
		// New check created, might be ready to execute
	case <-poll:
		// The claim's next-eligible hint, or the fallback poll
	}
}

// fetchPace is what one claim says about when to do the next one.
type fetchPace struct {
	// nextIn is the claim's next-eligible hint: 0 when none, or when the claim
	// was skipped because no runner was free (a completion wakes the fetcher).
	nextIn time.Duration
	// linger is the minimum wait before the next claim, see claimLinger.
	linger time.Duration
}

// maxClaimLinger bounds claimLinger. It is also the longest a job that is
// already due, but was left out of the last claim (its lane was full), can wait
// for a runner that just became free.
const maxClaimLinger = time.Second

// claimLinger is how long the fetcher waits before its next claim. On a busy
// worker the pool is always full of runners holding a job until its time: they
// finish one by one, and each used to cost a whole claim transaction for a
// single job. When the jobs just claimed are ahead of their schedule, so are
// the ones left behind, and there is time to wait for more runners: half the
// lead of the most urgent job, one second at most. Nothing claimed, or a job
// already due (the worker is late): no wait.
func claimLinger(jobs []*models.CheckJob, now time.Time) time.Duration {
	if len(jobs) == 0 {
		return 0
	}

	linger := maxClaimLinger

	for _, job := range jobs {
		if job.ScheduledAt == nil {
			return 0
		}

		linger = min(linger, job.ScheduledAt.Sub(now)/2)
	}

	return max(linger, 0)
}

// claimRetryDelay is how long the fetcher backs off after a failed claim
// before it tries again.
const claimRetryDelay = 5 * time.Second

// isClaimTimeout reports whether a claim failed on a timeout — the driver's
// read/write deadline (`i/o timeout`) or a context deadline — rather than on
// a fault. It is a transient state of a slow database link (spec
// 2026-11-11-06).
func isClaimTimeout(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}

	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return true
	}

	return strings.Contains(err.Error(), "i/o timeout")
}

// fallbackPollInterval is the fetcher's periodic re-poll when the last claim
// returned no next-eligible hint (nothing upcoming in the hint horizon, an
// older server on the agent path, or a claim skipped for lack of runners).
const fallbackPollInterval = time.Minute

// fallbackPoller is implemented by a backend that wants a longer fallback
// poll: the agent's WSBackend once the server applied its idle window
// (agents.ParamMaxIdleSeconds), so that an idle agent claims once per window.
type fallbackPoller interface {
	// FallbackPollInterval returns the fallback poll, 0 for the default.
	FallbackPollInterval() time.Duration
}

// fallbackPoll is the fetcher's re-poll without a next-eligible hint.
func (r *CheckWorker) fallbackPoll() time.Duration {
	if poller, ok := r.backend.(fallbackPoller); ok {
		if d := poller.FallbackPollInterval(); d > 0 {
			return d
		}
	}

	return fallbackPollInterval
}

// minPollDelay floors a hint-driven wake so a hint at (or past) the
// eligibility boundary can never spin the fetcher hot.
const minPollDelay = 100 * time.Millisecond

// nextPollDelay converts a claim's next-eligible hint into the fetcher's
// sleep. Before the hint existed the only periodic wake was the flat
// fallback, so on an idle worker a 10s-period job — claimable just 5s
// (period/2) before it is due — was never claimable at wake time and ran
// once per minute (spec 2026-07-20-03).
//
// fallback is the re-poll without a hint (fallbackPollInterval, or longer
// for an agent with an idle window, see fallbackPoll).
func nextPollDelay(nextEligibleIn, fallback time.Duration) time.Duration {
	if nextEligibleIn <= 0 || nextEligibleIn >= fallback {
		return fallback
	}

	if nextEligibleIn < minPollDelay {
		return minPollDelay
	}

	return nextEligibleIn
}

// advertisedPluginTypes is the loaded plugin types this worker's activation
// gate enables: what it claims and reports. An unsafe type left off on a SaaS
// cloud node is not advertised, so its jobs never land here (spec
// 2026-10-17-05 §19). An agent enforces its own host's config, which enables
// every type by default. An http plugin whose service is down is not
// advertised either (spec 2026-10-17-06), so its jobs go to nodes whose
// service is up.
func (r *CheckWorker) advertisedPluginTypes() []string {
	loaded := plugins.Advertised(registry.PluginTypes())
	if r.activation == nil {
		return loaded
	}

	out := make([]string, 0, len(loaded))

	for _, checkType := range loaded {
		if r.activation.IsTypeEnabled(checkerdef.CheckType(checkType), nil) {
			out = append(out, checkType)
		}
	}

	return out
}

// advertisedBuiltinTypes is the built-in check types this process can run: the
// registered ones its activation gate enables. An agent older than a type
// does not list it, so the server keeps that type's jobs away from it.
func (r *CheckWorker) advertisedBuiltinTypes() []string {
	all := checkerdef.ListCheckTypes(nil)
	out := make([]string, 0, len(all))

	for _, checkType := range all {
		if _, ok := r.getChecker(checkType); !ok {
			continue
		}

		if r.activation != nil && !r.activation.IsTypeEnabled(checkType, nil) {
			continue
		}

		out = append(out, string(checkType))
	}

	return out
}

// fetchAndDistributeJobs claims jobs from the database and sends them to
// runners. Returns when to claim again.
func (r *CheckWorker) fetchAndDistributeJobs(
	ctx context.Context, logger *slog.Logger,
) (fetchPace, error) {
	available := int(r.availableRunners.Load())

	if available == 0 {
		logger.DebugContext(ctx, "All runners busy, waiting for completion")
		return fetchPace{}, nil
	}

	// Per-lane reservation (spec 2026-07-01-03 D3): fast may fill every free
	// slot; slow gets the budget left above the fast floor.
	limits := scheduling.LaneLimits(available, r.poolSize, r.fastLaneReserved, int(r.busySlow.Load()))

	cfg := r.config.Server.CheckWorker
	fetchStart := time.Now()
	worker := r.getWorker()
	// Advertise the plugin types this process loaded: a plugin-type job is
	// only claimed by a worker that can run it (spec 2026-10-17-05 §17).
	jobs, nextIn, err := r.backend.ClaimJobs(
		r.claimContext(ctx),
		worker.UID,
		worker.Region,
		limits.Fast,
		limits.Slow,
		cfg.FetchMaxAhead,
	)
	prommetrics.RecordCheckStage("fetch", time.Since(fetchStart).Seconds())
	recordClaimOutcome(len(jobs), err)

	if err != nil {
		r.logClaimError(ctx, logger, err, time.Since(fetchStart))

		return fetchPace{}, err
	}
	r.outage.noteRecovered(ctx, logger)

	// Account in-flight slow jobs at claim time (D4): the count must be
	// visible before any subsequent fetch computes its slow budget, and a
	// runner-side increment would leave a window between channel handoff and
	// runner start where a re-fetch could over-claim slow. The runner
	// decrements when the job finishes.
	r.accountClaimedLanes(jobs)

	// Distribute jobs to runners
	for _, job := range jobs {
		select {
		case r.jobsChan <- job:
			// Job delivered to a runner
		case <-ctx.Done():
			return fetchPace{}, ctx.Err()
		}
	}

	if len(jobs) > 0 {
		logger.DebugContext(ctx, "Distributed jobs",
			"count", len(jobs),
			"available_runners", available)
	}

	pace := fetchPace{nextIn: nextIn, linger: claimLinger(jobs, time.Now())}

	// Runners are still free: the next job is claimed as soon as it can be.
	if len(jobs) < available && nextIn > 0 {
		pace.linger = min(pace.linger, nextIn)
	}

	return pace, nil
}

// recordClaimOutcome counts one claim under solidping_claim_jobs_result_total.
// A shutdown cancellation is not counted.
func recordClaimOutcome(claimed int, err error) {
	switch {
	case err != nil && errors.Is(err, context.Canceled):
		// no-op: shutdown path
	case err != nil && isClaimTimeout(err):
		prommetrics.RecordClaimJobsOutcome("timeout")
	case err != nil:
		prommetrics.RecordClaimJobsOutcome("error")
	case claimed == 0:
		prommetrics.RecordClaimJobsOutcome("empty")
	default:
		prommetrics.RecordClaimJobsOutcome("jobs")
	}
}

// logClaimError logs a failed claim at the level its cause deserves.
func (r *CheckWorker) logClaimError(ctx context.Context, logger *slog.Logger, err error, elapsed time.Duration) {
	switch {
	case errors.Is(err, context.Canceled):
		// shutdown path
	case isConnLoss(err):
		r.outage.noteLoss(ctx, logger, "claim", err)
	case isClaimTimeout(err):
		// A slow database link, not a bug (spec 2026-11-11-06): the fetcher
		// retries after its back-off, so the region is not left idle. A claim
		// that keeps timing out needs a longer driver read timeout
		// (`read_timeout` in the Postgres DSN, default 10s).
		logger.WarnContext(ctx, "Claim timed out: retrying after back-off",
			"error", err, "elapsed", elapsed.String(), "retry_in", claimRetryDelay.String())
	default:
		logger.ErrorContext(ctx, "Failed to claim jobs", "error", err)
	}
}

// accountClaimedLanes counts freshly claimed slow jobs as in flight
// (claim-time accounting, D4) and records the per-lane claim metrics.
func (r *CheckWorker) accountClaimedLanes(jobs []*models.CheckJob) {
	slowClaimed := 0

	for _, job := range jobs {
		if job.Lane == scheduling.LaneSlow {
			r.busySlow.Add(1)
			slowClaimed++
		}
	}

	prommetrics.RecordLaneClaims(prommetrics.LaneLabelFast, len(jobs)-slowClaimed)
	prommetrics.RecordLaneClaims(prommetrics.LaneLabelSlow, slowClaimed)
}

// expressLoop subscribes to check.created and runs the freshly-created
// check on its own goroutine, bypassing the regular runner pool. This
// keeps first-run latency bounded by execution time rather than by
// however long the busiest pool runner is mid-check. Jobs claimed here
// are atomic via the shared lease mechanism, so a parallel
// fetcherLoop pickup of the same row cannot double-execute it.
func (r *CheckWorker) expressLoop(ctx context.Context) {
	defer r.wg.Done()

	logger := r.logger.With("role", "express")
	logger.DebugContext(ctx, "Express runner started")
	defer logger.DebugContext(ctx, "Express runner stopped")

	events := r.backend.Hints()

	for {
		select {
		case <-ctx.Done():
			return
		case payload, ok := <-events:
			if !ok {
				return
			}
			r.handleExpressEvent(ctx, logger, payload)
		}
	}
}

// handleExpressEvent decodes one check.created payload and runs the
// matching job, if it can claim it. Old senders publish "{}" (no
// check_uid), in which case the express path silently no-ops and the
// regular fetcher still picks the new check up on its next poll.
func (r *CheckWorker) handleExpressEvent(ctx context.Context, logger *slog.Logger, payload string) {
	// The wire format uses snake_case to stay aligned with the check.* event
	// payloads stored in the events table; switching only the notifier
	// payload to camelCase would split the convention across two surfaces
	// for the same check_uid concept.
	var msg struct {
		CheckUID string `json:"check_uid"` //nolint:tagliatelle // intentional: matches event payload convention
	}

	if err := json.Unmarshal([]byte(payload), &msg); err != nil || msg.CheckUID == "" {
		return
	}

	worker := r.getWorker()
	jobs, err := r.backend.ClaimJobsForCheck(
		r.claimContext(ctx), worker.UID, worker.Region, msg.CheckUID)
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			logger.WarnContext(ctx, "express claim failed",
				"error", err,
				"check_uid", msg.CheckUID)
		}

		return
	}

	for _, job := range jobs {
		if err := r.executeJob(ctx, logger, job); err != nil && !errors.Is(err, context.Canceled) {
			logger.ErrorContext(ctx, "express execution failed",
				"error", err,
				"check_uid", job.CheckUID)
		}
	}
}

// runnerLoop is the main loop for a runner goroutine.
func (r *CheckWorker) runnerLoop(ctx context.Context, id int) {
	defer r.wg.Done()

	logger := r.logger.With("runner_id", id)
	logger.DebugContext(ctx, "Runner started")
	defer logger.DebugContext(ctx, "Runner stopped")

	firstLoop := true

	for {
		// Signal: "I'm available for work"
		r.availableRunners.Add(1)

		// The fetcher may have run its first claim before any runner was
		// counted and skipped it: wake it so jobs already due (e.g. the ones
		// a restart just freed) do not wait for the fallback poll.
		if firstLoop {
			firstLoop = false

			select {
			case r.completionChan <- struct{}{}:
			default:
			}
		}

		// Wait for a job
		var job *models.CheckJob
		var ok bool

		select {
		case job, ok = <-r.jobsChan:
			// Got a job or channel was closed
		case <-ctx.Done():
			r.availableRunners.Add(-1)
			return
		}

		// Signal: "I'm now busy"
		r.availableRunners.Add(-1)

		// Channel closed = shutdown
		if !ok {
			return
		}

		// Execute the job
		if err := r.executeJob(ctx, logger, job); err != nil {
			r.logJobError(ctx, logger, job, err)
		}

		// A finished slow-lane job frees its reserved-budget slot (the
		// matching increment happened in the fetcher at claim time).
		if job.Lane == scheduling.LaneSlow {
			r.busySlow.Add(-1)
		}

		// Signal completion to wake fetcher (non-blocking)
		select {
		case r.completionChan <- struct{}{}:
		default:
			// Channel already has a signal, that's fine
		}
	}
}

// logJobError logs a failed job at the level its cause deserves: the normal
// races of a remote agent (connection loss, a gone job, a re-claimed lease)
// are not errors.
func (r *CheckWorker) logJobError(ctx context.Context, logger *slog.Logger, job *models.CheckJob, err error) {
	switch {
	case isConnLoss(err):
		// Expected transient state of a remote agent: the job is left
		// for re-claim once the connection is back.
		r.outage.noteLoss(ctx, logger, "submit", err)
	case errors.Is(err, backend.ErrJobGone):
		// The check was deleted or reconciled while it ran: the
		// result has nowhere to go, and nothing went wrong.
		logger.DebugContext(ctx, "Result dropped: job no longer exists",
			"check_uid", job.CheckUID)
	case errors.Is(err, backend.ErrLeaseReclaimed):
		// The run outlasted its lease (a slow or sleeping device) and
		// another runner took the job: the server stored this result
		// anyway, so nothing is lost and nothing is broken.
		logger.InfoContext(ctx, "Result recorded late: the job was re-claimed meanwhile",
			"check_uid", job.CheckUID)
	case errors.Is(err, checkjobsvc.ErrJobClaimedByAnother):
		// Same race in process. The result is stored, and ObserveRelease
		// already logged the lost lease with its timings.
		logger.DebugContext(ctx, "Release refused: the job was re-claimed meanwhile",
			"check_uid", job.CheckUID)
	default:
		logger.ErrorContext(ctx, "Error executing job",
			"error", err,
			"check_uid", job.CheckUID)
	}
}

// redactionPlaceholder replaces a secret value in the job log line.
const redactionPlaceholder = "<redacted>"

// redactedConfig returns a log-safe view of a job config: every value the
// check type declares secret (checkerdef configs implementing
// credentials.SecretFielder) is replaced by a placeholder, keys are kept so
// the line stays useful for debugging.
//
// This matters twice over. Since spec 2026-07-16-05 the config reaching the
// worker is the MERGED plaintext (the decrypt happens at the claim boundary),
// so logging it verbatim would print the very credentials the encryption is
// there to protect — a leak that did not exist while the bug was live, because
// back then the config never carried the secrets at all. And on deployments
// with no master key, where secrets are plaintext in the public config by
// design, this redaction is what keeps them out of the log too.
//
// A check type we cannot resolve gets every value redacted: an unknown config
// shape is exactly when we cannot tell which keys are sensitive, so the safe
// default is to assume they all are.
func (r *CheckWorker) redactedConfig(checkType string, cfg models.JSONMap) map[string]any {
	if len(cfg) == 0 {
		return map[string]any{}
	}

	out := make(map[string]any, len(cfg))

	parsed, ok := r.parseConfig(checkerdef.CheckType(checkType))
	if !ok {
		for key := range cfg {
			out[key] = redactionPlaceholder
		}

		return out
	}

	secrets := credentials.SecretFieldsFor(parsed)

	secretSet := make(map[string]struct{}, len(secrets))
	for _, key := range secrets {
		secretSet[key] = struct{}{}
	}

	for key, value := range cfg {
		if _, isSecret := secretSet[key]; isSecret {
			out[key] = redactionPlaceholder

			continue
		}

		out[key] = value
	}

	return out
}

// materializeConfig resolves the secret references left in a claimed job's
// config against THIS process's environment, replacing the job's config map
// with the resolved copy. The job row is never written back, so nothing
// persisted or served ever carries the resolved value.
//
// A job with no references is untouched (and pays one regexp scan per string).
//
// It also records, on checkJob.ResolvedRefValues, the values the env/param
// references resolved to (spec 2026-11-15-01), so the checker can withhold a
// header carrying one from a redirect to another origin.
func (r *CheckWorker) materializeConfig(checkJob *models.CheckJob) error {
	checkJob.ResolvedRefValues = nil

	// The template the references are read from: a deported agent merged its
	// sealed envelope (the resolved ${param:…} values) over Config already, so
	// only StoredConfig still shows where the references were.
	template := map[string]any(checkJob.Config)
	if checkJob.StoredConfig != nil {
		template = checkJob.StoredConfig
	}

	if len(checkJob.ParamOverlay) == 0 && !secretref.ContainsInConfig(checkJob.Config) {
		checkJob.ResolvedRefValues = appendMissing(
			secretref.ReferenceValues(template, checkJob.Config), checkJob.OverlaySecretValues)

		return nil
	}

	merged := make(map[string]any, len(checkJob.Config))
	for key, value := range checkJob.Config {
		merged[key] = value
	}

	// One var resolver for the whole run: the URL rendered for the result and
	// the config handed to the checker carry the same generated values.
	vars := secretref.NewVarResolver(time.Now(), rand.Reader)

	// The URL as the stored result shows it: generated values in, secrets
	// still as references. Rendered from the stored config, BEFORE the param
	// overlay replaces the reference with its value.
	checkJob.DisplayURL = ""

	if rawURL, ok := checkJob.Config["url"].(string); ok && secretref.ContainsSecretRef(rawURL) {
		display, _, renderErr := secretref.ResolveString(
			context.Background(), rawURL, secretref.VarsOnlyResolver(vars))
		if renderErr != nil {
			return fmt.Errorf("%w (config %q)", renderErr, "url")
		}

		checkJob.DisplayURL = display
	}

	// The ${param:…} half, resolved server-side at claim time and carried here
	// out of band so it never appeared in the job log.
	for key, value := range checkJob.ParamOverlay {
		merged[key] = value
	}

	var envValues []string

	resolved, _, err := secretref.ResolveConfig(context.Background(), merged,
		secretref.CollectingResolver(secretref.ExecutionResolverWith(vars, r.config.EnvRefAllowed), &envValues))
	if err != nil {
		return err
	}

	// ${env:…} values are known exactly; ${param:…} ones arrived resolved, in
	// the overlay, and are read back against the template.
	values := secretref.ReferenceValues(template, resolved)
	values = appendMissing(values, envValues)
	// The password an mqtt check's connectionUid resolved to replaces no
	// reference, so ReferenceValues cannot find it: it is added by name.
	values = appendMissing(values, checkJob.OverlaySecretValues)

	checkJob.Config = models.JSONMap(resolved)
	checkJob.ResolvedRefValues = values

	return nil
}

// appendMissing appends to values each of extra it does not hold yet.
func appendMissing(values, extra []string) []string {
	for _, value := range extra {
		if !slices.Contains(values, value) {
			values = append(values, value)
		}
	}

	return values
}

// resultOutput is the output map to store for a result. When the job's URL
// carried a secret reference and the checker echoed the resolved URL into
// Output["url"], the echo is replaced by the display rendering, so the stored
// result (and the incident built from it) shows `${param:…}` and never the
// secret. The checker's own map is left untouched.
//
// Any other place the checker echoed a resolved `${env:…}` / `${param:…}`
// value is masked as well: a dnsbl check whose zone is
// `${param:key}.zen.example.net` lists the queried zones in its output, and
// would otherwise store the key in clear.
func resultOutput(checkJob *models.CheckJob, output map[string]any) map[string]any {
	if output == nil {
		return output
	}

	out := output

	if checkJob.DisplayURL != "" {
		echoed, echoedOK := output["url"].(string)
		resolved, resolvedOK := checkJob.Config["url"].(string)

		if echoedOK && resolvedOK && echoed == resolved {
			out = make(map[string]any, len(output))
			for key, value := range output {
				out[key] = value
			}

			out["url"] = checkJob.DisplayURL
		}
	}

	return maskResolvedValues(checkJob, out)
}

// executeJob executes a single check job.
//
//nolint:funlen,cyclop // Slightly over limits due to OTel tracing
func (r *CheckWorker) executeJob(
	ctx context.Context,
	logger *slog.Logger,
	checkJob *models.CheckJob,
) error {
	ctx, span := otel.Tracer("solidping.check").Start(
		ctx, "check.execute",
		trace.WithAttributes(
			attribute.String("check.uid", checkJob.CheckUID),
			attribute.String("check.type", checkJob.Type),
			attribute.String(
				"organization.uid",
				checkJob.OrganizationUID,
			),
		),
	)
	defer span.End()

	logger.DebugContext(
		ctx,
		"Executing check job",
		"check_type", checkJob.Type,
		"check_config", r.redactedConfig(checkJob.Type, checkJob.Config),
	)

	startTime := time.Now()

	// 1. Get check type from check_jobs.type
	if checkJob.Type == "" {
		return r.saveErrorResult(ctx, checkJob, ErrNoCheckType)
	}
	checkType := checkJob.Type

	sleepTime := checkJob.ScheduledAt.Sub(startTime)

	// wait is the pre-schedule sleep actually observed (claimed ahead of
	// scheduled_at, e.g. by D3's bounded claim-ahead window); delay is how
	// far past-due the job was at dispatch (claimed late). Exactly one of
	// the two is ever non-zero. Reported as separate fields on the
	// completion log (D4) instead of being folded into duration_ms, which
	// previously conflated wait + exec + save/release overhead into one
	// number — a healthy sub-second check claimed minutes ahead of schedule
	// logged as if it had taken minutes to execute.
	wait, delay := waitAndDelay(sleepTime)

	// Wait for the check time to come. Counted as "parked" for the duration
	// of the sleep (D5): claimed but not yet actually due, so this runner
	// slot isn't free but isn't doing real work either — visibility into how
	// much of the pool D3's bounded claim-ahead window is occupying at any
	// instant. Applies to passive jobs too (below): without this wait, a
	// heartbeat/email job claimed ahead of its scheduled_at would re-fire
	// immediately after every release instead of waiting out the claim-ahead
	// window, thundering-herding the pool until the phase-locked tick
	// actually arrives.
	if sleepTime > 0 {
		r.parked.Add(1)
		defer r.parked.Add(-1)

		timer := time.NewTimer(sleepTime)
		select {
		case <-ctx.Done():
			timer.Stop()
			// Server is shutting down — don't save a result, let the lease expire
			// so the job is picked up again on restart
			logger.DebugContext(ctx, "Server shutting down during sleep, leaving job for next startup")

			return nil
		case <-timer.C:
			// Scheduled time reached, continue with check execution
		}
	}

	// Passive checks (heartbeat, email) don't make outbound requests — the
	// worker just inspects whether a recent inbound signal arrived in time.
	if isPassiveCheckType(checkerdef.CheckType(checkType)) {
		return r.executePassiveJob(ctx, logger, checkJob)
	}

	// Materialize the effective config (spec 2026-09-11-03). A config string
	// may hold `${env:NAME}` / `${param:KEY}`; the REFERENCE is what is stored,
	// so the value only ever exists from here down, in memory.
	//
	// `${param:}` was already resolved server-side, at the claim/dispatch
	// boundary (checkjobsvc.ParamOverlay), because it reads the API's database.
	// `${env:}` resolves HERE, on whichever process is executing — which for a
	// deported agent is the agent's own environment, and that is the feature.
	// Anything still unresolved at this point is a hard error result: sending
	// the literal "${param:x}" to the target would silently probe the wrong
	// thing and, against an endpoint that does not enforce the credential,
	// would look green.
	// The repair grant is decided on the stored config, before references are
	// resolved (spec 2026-10-25-01): the resolved text is not what it was
	// issued for.
	storedConfig := checkJob.Config
	if checkJob.StoredConfig != nil {
		// A deported agent merged its sealed envelope over Config already.
		storedConfig = checkJob.StoredConfig
	}

	if refErr := r.materializeConfig(checkJob); refErr != nil {
		return r.saveErrorResult(ctx, checkJob, refErr)
	}

	// 2. Parse check configuration
	var checkConfig checkerdef.Config

	// Parse config from check_jobs.config
	config, ok := r.parseConfig(checkerdef.CheckType(checkType))
	if !ok {
		return r.saveErrorResult(ctx, checkJob, fmt.Errorf("%w: %s", ErrUnknownCheckType, checkType))
	}

	// Resolve the effective per-check execution budget up front so an unset
	// `timeout` can be threaded into the checker config below (spec
	// 2026-07-11-09). The cost-aware clamp still applies to unset checks
	// (scheduling density); an explicit user value bypasses it and is already
	// present in the config map. checkTimeout also becomes the execution
	// context budget in step 4.
	checkTimeout := r.schedParams.ExecutionTimeout(checkJob.CostEWMAMs)

	checkerConfigMap := checkJob.Config
	if perCheck, userSet := perCheckTimeout(checkJob.Config); userSet {
		// Explicit user value: take precedence over the clamp and the global
		// default (spec 2026-07-11-05); it is already in the config map.
		checkTimeout = perCheck
	} else {
		// Unset: thread the resolved 15s (or cost-clamped) budget in so every
		// checker honors the uniform default instead of its own short internal
		// defaultTimeout — an icmp check with no timeout now runs the full
		// worker budget rather than giving up at 5s.
		checkerConfigMap = configWithDefaultTimeout(checkJob.Config, checkTimeout)
	}

	if err := config.FromMap(checkerConfigMap); err != nil {
		return r.saveErrorResult(ctx, checkJob, fmt.Errorf("%w: %w", ErrFailedToParseConf, err))
	}

	checkConfig = config

	// Configs holding per-region data (the dns change-detection baseline, spec
	// 2026-10-03-04) learn the region this run reports under before Execute.
	r.selectRegion(checkConfig, checkJob)

	// Burst-style checkers (icmp, spec 2026-09-21-01) size their cost from
	// count/interval/timeout, not from a single probe. `timeout` keeps only its
	// per-packet meaning from here down — it is never the whole-burst budget —
	// so the execution context is raised to the config's own worst-case burst
	// cost (count × timeout + (count-1) × interval). A burst that meets packet
	// loss runs to completion and reports truthful loss instead of being
	// truncated into over-reporting it. For an unset `timeout` the threaded
	// default makes a count-1 burst identical to the pre-burst budget.
	checkTimeout = resolveBurstBudget(checkConfig, checkTimeout)

	// "Capture now" (spec 2026-09-25-34): the claim consumed a pending
	// on-demand request, so this run keeps its screenshot whatever the
	// verdict. Read here, ahead of the execution-budget sizing below, because
	// a forced capture also needs the worker's extra execution budget (spec
	// 2026-09-25-35) — not only the context marker applied further down.
	forcedCapture := checkJob.CaptureRequestedAt != nil

	// Some checkers need wall-clock time AFTER their own verdict is decided —
	// a browser check's screenshot capture is taken against a session the
	// checker deliberately keeps alive past its probe timeout (spec
	// 2026-09-25-35). Declared through the optional checkerdef.ExtraBudgeter
	// interface so the worker can extend the HARD execution deadline below
	// without ever growing the budget threaded into the checker's own config
	// (checkTimeout, unchanged): only the ceiling moves, so extra time here
	// can never let a slow target answer that would otherwise have timed out.
	extraBudget := resolveExtraBudget(checkConfig, forcedCapture)

	// 3. Get checker from registry
	checker, ok := r.getChecker(checkerdef.CheckType(checkType))
	if !ok {
		return r.saveErrorResult(ctx, checkJob, fmt.Errorf("%w: %s", ErrCheckerNotFound, checkType))
	}

	// docker checks hand whoever executes them the local Docker socket (spec
	// 2026-09-25-22). Gated on THIS process's role, not the check row: an
	// agent-mode worker (a customer's own private location) is exactly the
	// supported way to run docker checks under SaaS and must keep executing
	// them, while a SaaS shared worker refuses the job outright — no dial, no
	// socket contacted — before it ever reaches the checker.
	//
	// The same rule covers every host-local check (spec 2026-11-24-01): a
	// config targeting a Unix socket reads THIS host's sockets just as well.
	refusal := hostLocalRefusal(r.dockerBlockedOnThisWorker(), checkerdef.CheckType(checkType), checkConfig)
	if refusal != nil {
		return r.saveErrorResult(ctx, checkJob, refusal)
	}

	if deferred, rateErr := r.applyRateLimitGate(ctx, logger, checkJob); deferred {
		return rateErr
	}

	// 4. Execute check with a cost-aware timeout.
	// Use background context so the check can complete even during shutdown —
	// only the timeout should cancel the check, not the runner shutdown.
	// checkTimeout was resolved in step 2: for an unset `timeout` it is the
	// cost-aware clamp — clamp(factor × cost_ewma, floor, check_timeout): a
	// 200ms-p95 check no longer reserves the full ceiling of worst-case
	// occupancy, while chronic offenders still hit it (with the cost-aware
	// timeout disabled it is the flat configured check timeout, default 15s) —
	// and that same value was threaded into the checker config so it honors the
	// uniform default. For an explicit per-check `timeout` (spec 2026-07-11-05)
	// it is the user's value, taking precedence over both the clamp and the
	// global default — a user asking for up to 30s must not be cut off by the
	// ~16s global context; legacy over-cap values are clamped defensively at
	// 30s inside perCheckTimeout so they can't buy a 61s context.
	//
	// The execution *context* deadline is checkTimeout + 1s + extraBudget
	// (spec 2026-07-10-11, extraBudget added by spec 2026-09-25-35): the +1s
	// margin lets a checker that honors its own timeout report a clean
	// StatusTimeout result before the hard context cancellation, instead of
	// the generic context-deadline-exceeded; extraBudget is the wall-clock a
	// checker declared (via checkerdef.ExtraBudgeter) it needs AFTER that
	// verdict — e.g. to photograph a session it is keeping alive past the
	// probe. The budget handed down to the checker stays checkTimeout (no
	// +1s, no extraBudget), so the checker-level timeout always fires first,
	// and the watchdog below is sized off the SAME extended budget so it
	// cannot abandon a checker that is legitimately using the extra time.
	hardBudget := checkTimeout + extraBudget

	execCtx, cancel := context.WithTimeout(context.Background(), hardBudget+time.Second)
	defer cancel()

	// Detaching from ctx above drops its values; carry the tunnel-resolver
	// override across so a per-execution resolver is still honored.
	execCtx = tunnel.CarryResolver(ctx, execCtx)

	// Egress policy (spec 2026-09-25-19): every outbound connection of this
	// execution — the SSH bastion included — goes through the worker's guard,
	// and any refusal is recorded so the result reports it uniformly.
	execCtx, egressDenials := r.withEgress(execCtx)

	// Tunnel-capable checks (`tunnelCheckUid` in config) dial their probe
	// through an SSH check's connection. A fresh session is established per
	// execution — the dependency is config-level, not runtime-level — and torn
	// down when this job finishes. Establishing it here (rather than inside the
	// checker) is what keeps DB/credential concerns out of the checkers: they
	// only see a dialer on their context.
	//
	// A broker check (spec 2026-12-13-07) keeps its connection between runs,
	// and the tunnel with it: setupJobTunnel opens one only for a run that has
	// no usable kept connection.
	share := r.brokerShareFor(checkJob, storedConfig)

	activeTun, tunnelErr := r.setupJobTunnel(execCtx, checkJob, share)
	if tunnelErr != nil {
		// The tunnel is the prerequisite: the target probe never runs, and the
		// result says "tunnel failed" rather than blaming the target.
		logger.WarnContext(ctx, "Tunnel setup failed; skipping probe",
			"check_uid", checkJob.CheckUID, "error", tunnelErr)

		return r.saveTunnelFailureResult(ctx, checkJob, tunnelErr, activeTun, egressDenials)
	}

	if activeTun != nil {
		defer closeJobTunnel(activeTun, share)

		execCtx = checkerdef.WithTunnelDialer(execCtx, activeTun.dialer())
	}

	if share != nil {
		execCtx = checkerdef.WithBrokerShare(execCtx, share)
	}

	// Address family pinning (`ipVersion` in config, spec 2026-08-09-02). Read
	// generically off the raw config map like `timeout`/`tunnelCheckUid`, so no
	// checker config struct carries the field, and handed to the checkers on the
	// context — the same seam the tunnel dialer uses.
	//
	// Only an explicitly pinned family touches the context: an unset/auto check
	// keeps IPVersionFrom returning IPVersionAuto and every checker's address
	// pick stays byte-for-byte what it was. A malformed value cannot reach here
	// (write-time validation rejects it), so a parse failure is treated as auto
	// rather than failing a check that used to run.
	if version, versionErr := checkerdef.IPVersionFromConfig(checkJob.Config); versionErr != nil {
		logger.WarnContext(ctx, "Ignoring invalid ipVersion in check config",
			"check_uid", checkJob.CheckUID, "error", versionErr)
	} else if version.Explicit() {
		execCtx = checkerdef.WithIPVersion(execCtx, version)
	}

	execCtx = applySMTPDeliveryContext(execCtx, checkJob)

	if checkerdef.CheckType(checkType) == checkerdef.CheckTypeJS {
		execCtx = checkjs.WithStoredRepairHold(execCtx, storedConfig)
		execCtx = checkjs.WithStoredAllowedHosts(execCtx, storedConfig)
	}

	// "Capture now" (spec 2026-09-25-34): forcedCapture was resolved above,
	// ahead of the execution-budget sizing that also depends on it.
	if forcedCapture {
		execCtx = checkerdef.WithForcedCapture(execCtx)
	}

	// The values the env/param references resolved to: a redirect to another
	// origin withholds the headers carrying one (spec 2026-11-15-01).
	execCtx = checkerdef.WithResolvedReferenceValues(execCtx, checkJob.ResolvedRefValues)

	// The check's identity, for checkers that keep state per check across
	// executions (the HTTP keep-alive pool, issue 1291).
	execCtx = checkerdef.WithCheckUID(execCtx, checkJob.CheckUID)

	// The owning organization, for checkers that resolve an org-scoped
	// reference (a freebox or kubernetes connection): their resolvers refuse
	// a connection of another organization.
	execCtx = checkerdef.WithOrganizationUID(execCtx, checkJob.OrganizationUID)

	execStart := time.Now()
	result, err := r.runCheckerGuarded(execCtx, logger, checker, checkConfig, checkJob, hardBudget, startTime)
	prommetrics.RecordCheckStage("execute", time.Since(execStart).Seconds())
	if err != nil {
		duration := time.Since(startTime)

		// Distinguish timeout (check took too long) from other errors
		if errors.Is(err, context.DeadlineExceeded) {
			logger.WarnContext(ctx, "Check execution timed out", "duration_ms", duration.Milliseconds())
			result = &checkerdef.Result{
				Status:   checkerdef.StatusTimeout,
				Duration: duration,
				Output: map[string]any{
					checkerdef.OutputKeyError: "check execution timed out",
				},
			}
		} else {
			logger.ErrorContext(ctx, "Check execution failed", "error", maskErrorText(checkJob, err.Error()))
			result = &checkerdef.Result{
				Status:   checkerdef.StatusError,
				Duration: duration,
				Output: map[string]any{
					checkerdef.OutputKeyError: err.Error(),
				},
			}
		}
	}

	// Tunnel bookkeeping: record setup time as its own metric (never folded into
	// the check's Duration — the checker times only its own probe, so latency
	// graphs stay about the target rather than about SSH handshakes), and
	// re-classify a failure the bastion itself caused.
	activeTun.annotate(result)

	// A refused destination wins over whatever the checker made of it.
	r.applyEgressDenial(ctx, checkJob, result, egressDenials)

	// 5. Save result
	// Use a fallback context for cleanup operations if the main context is canceled
	saveCtx := ctx //nolint:contextcheck // Conditional context assignment is intentional
	if ctx.Err() != nil {
		// Context is canceled, use background context with timeout for cleanup
		var cancel context.CancelFunc
		saveCtx, cancel = context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
	}

	r.stats.AddMetric(result.Status == checkerdef.StatusUp, result.Duration, delay)

	// Wire up the long-standing Prometheus counter + duration histogram.
	// They were defined in prommetrics but never observed in production
	// before this; without these two lines the existing
	// solidping_check_executions_total / _duration_seconds emit only
	// from tests.
	region := ""
	if checkJob.Region != nil {
		region = *checkJob.Region
	}
	prommetrics.RecordExecution(
		checkJob.Type,
		result.Status.String(),
		region,
		checkJob.OrganizationUID,
		float64(result.Duration.Milliseconds()),
	)
	prommetrics.RecordSchedulingDelay(region, delay.Seconds())

	// Submit through the backend: one call carries the result row, incident
	// processing (always server-side), and the lease release folding the
	// just-measured cost into the same post-exec write (no extra query on the
	// hot path). Timeouts are pinned to the ceiling so a chronic offender's
	// cost reflects its worst-case occupancy.
	submitReq := r.buildSubmitRequest(checkJob, *result, execStart)
	attachBrokerOutcome(submitReq, share)

	if submitErr := r.backend.SubmitResult(
		saveCtx, checkJob, r.getWorker().UID, submitReq,
	); submitErr != nil {
		return fmt.Errorf("failed to submit result: %w", submitErr)
	}
	r.outage.noteRecovered(ctx, logger)

	// duration_ms is the actual exec duration (D4) — previously this logged
	// time.Since(startTime), which conflated the pre-schedule sleep (wait_ms)
	// and the past-due dispatch delay (delay_ms) into the same number as the
	// probe's real cost. That conflation is what made
	// "duration_ms≈179000" for a genuinely sub-second check read as a hung
	// checker during live incident triage (see spec 2026-07-05-08 context).
	execDuration := time.Since(execStart)
	logger.DebugContext(ctx, "Check job completed",
		"status", result.Status,
		"duration_ms", execDuration.Milliseconds(),
		"wait_ms", wait.Milliseconds(),
		"delay_ms", delay.Milliseconds())

	return nil
}

// checkTimeoutConfigKey is the check-config key holding the optional per-check
// timeout duration string (spec 2026-07-11-05).
const checkTimeoutConfigKey = checkjobsvc.CheckTimeoutConfigKey

// configWithDefaultTimeout returns a shallow copy of a check config with the
// `timeout` key set to the resolved execution budget, used when the user left
// `timeout` unset (spec 2026-07-11-09). Threading the budget in means every
// checker honors the uniform default (15s, or the cost-aware clamp) instead of
// its own short internal defaultTimeout — an icmp check with no timeout now
// runs the full worker budget rather than giving up at 5s. The original map is
// never mutated (copy-on-write), so executeJob's clamp decision still reflects
// the user's real input.
func configWithDefaultTimeout(config map[string]any, timeout time.Duration) map[string]any {
	clone := make(map[string]any, len(config)+1)
	for key, value := range config {
		clone[key] = value
	}

	clone[checkTimeoutConfigKey] = timeout.String()

	return clone
}

// resolveBurstBudget raises an execution budget to a burst-style config's own
// worst-case wall-clock cost when the config implements
// checkerdef.BurstBudgeter (spec 2026-09-21-01). Non-burst configs and burst
// configs whose burst fits in the resolved budget pass straight through.
func resolveBurstBudget(checkConfig checkerdef.Config, checkTimeout time.Duration) time.Duration {
	burst, ok := checkConfig.(checkerdef.BurstBudgeter)
	if !ok {
		return checkTimeout
	}

	if budget := burst.BurstBudget(); budget > checkTimeout {
		return budget
	}

	return checkTimeout
}

// resolveExtraBudget returns the extra wall-clock a checker's config declares
// it needs beyond its own probe timeout for work that happens AFTER the
// verdict — a browser check's screenshot capture is the motivating case (spec
// 2026-09-25-35) — when the config implements checkerdef.ExtraBudgeter.
// Configs that don't implement it need none, and this only ever GROWS the
// hard execution deadline: the budget threaded into the checker's own config
// is untouched, so a slow target can never buy itself extra time to answer
// through this path.
//
// forcedCapture is threaded through rather than read off the config, because
// whether a capture is FORCED is a property of the claimed job (an on-demand
// "Capture now" request, spec 2026-09-25-34) — the config alone cannot know
// it.
func resolveExtraBudget(checkConfig checkerdef.Config, forcedCapture bool) time.Duration {
	extra, ok := checkConfig.(checkerdef.ExtraBudgeter)
	if !ok {
		return 0
	}

	return extra.ExtraBudget(forcedCapture)
}

// applySMTPDeliveryContext marks execCtx as a real, dispatched SMTP check job
// (revised design, 2026-08-19 — spec 2026-08-19-04). send_email's recipient
// (`delivery_to`) is now a plain config field the checker reads directly, no
// longer resolved/threaded here — see checksmtp.SMTPConfig's DeliveryTo doc
// comment for why. What still needs threading is a narrower marker: only a
// job that reached this exact worker.go dispatch path is trusted to run send
// mode at all.
//
// Gated on check type so a JS check's own job (type "js") never carries this
// context value — the JS sub-check path (checkjs/checker.go:307) calls
// Execute directly with its own context that never passes through here,
// which is the guardrail: it can request send_email with a valid
// inbox-domain delivery_to in a sub-check's config, but it can never make the
// checker believe it is a real dispatched job.
func applySMTPDeliveryContext(execCtx context.Context, checkJob *models.CheckJob) context.Context {
	if checkJob.Type != string(checkerdef.CheckTypeSMTP) {
		return execCtx
	}

	return checkerdef.WithSMTPJobIdentity(execCtx, checkerdef.SMTPJobIdentity{
		CheckUID: checkJob.CheckUID,
	})
}

// perCheckTimeout extracts the optional per-check `timeout` duration from a
// job's config. Returns (0, false) when the key is absent, not a duration
// string, or non-positive — the caller then falls back to the global /
// cost-aware execution budget. Valid values are clamped at 30s. The lease is
// sized on the same reading (checkjobsvc.LeaseDuration).
func perCheckTimeout(config map[string]any) (time.Duration, bool) {
	return checkjobsvc.PerCheckTimeout(config)
}

// execOutcome carries a checker's Execute result (or panic) from the child
// goroutine to runCheckerGuarded's select (spec 2026-07-05-05 D1).
type execOutcome struct {
	result *checkerdef.Result
	err    error
}

// runCheckerGuarded runs checker.Execute in a child goroutine and abandons it
// if it does not return within execTimeout + abandonGrace (spec
// 2026-07-05-05 D1). This bounds the blast radius of a checker that ignores
// its context (or panics) to one goroutine instead of the runner that would
// otherwise be lost for the process lifetime.
//
// On the happy path (checker returns, or honors ctx and returns its own
// DeadlineExceeded/error within the grace window) this returns exactly what
// checker.Execute returned, so executeJob's existing
// errors.Is(err, context.DeadlineExceeded) / generic-error branches are
// unchanged (D1: additive, not a replacement).
//
// On a recovered panic (D2), it returns (nil, error) wrapping
// ErrCheckerPanic and the panic value/stack; executeJob's generic-error
// branch turns that into a StatusError result exactly like any other
// checker error.
//
// On abandonment (D3), it returns a fully-formed StatusTimeout result (nil
// error) so executeJob's save+release-lease steps run unchanged — the check
// surfaces as "timeout" instead of eternal "created". The child's eventual
// send lands in the cap-1 buffer nobody reads and is garbage-collected with
// the goroutine (D4): no double result, no double lease release.
func (r *CheckWorker) runCheckerGuarded(
	ctx context.Context,
	logger *slog.Logger,
	checker checkerdef.Checker,
	checkConfig checkerdef.Config,
	checkJob *models.CheckJob,
	execTimeout time.Duration,
	startTime time.Time,
) (*checkerdef.Result, error) {
	outcomeCh := make(chan execOutcome, 1) // cap 1: a late send from an abandoned child never blocks

	// abandoned is read by the child goroutine's deferred cleanup and written
	// by the select below — two different goroutines, no channel or lock
	// between the write and that read, so a plain bool would be a data race.
	// atomic.Bool makes the write/read pair safe without adding a mutex.
	var abandoned atomic.Bool

	go func() {
		defer func() {
			if p := recover(); p != nil {
				panicErr := fmt.Errorf("%w: %v\n%s", ErrCheckerPanic, p, debug.Stack())

				// A checker that crashes is our bug; a checker that reports its
				// target down is the product working. Only this path reports.
				errorreport.CaptureWithTags(ctx, panicErr, map[string]string{
					"check.type":   checkJob.Type,
					"check.uid":    checkJob.CheckUID,
					"organization": checkJob.OrganizationUID,
				})

				outcomeCh <- execOutcome{err: panicErr}
			}

			if abandoned.Load() {
				prommetrics.DecCheckRunnerAbandonedActive()
			}
		}()

		res, execErr := checker.Execute(ctx, checkConfig)
		outcomeCh <- execOutcome{result: res, err: execErr}
	}()

	guardStart := time.Now()
	budget := execTimeout + effectiveAbandonGrace()

	select {
	case out := <-outcomeCh:
		return out.result, out.err
	case <-time.After(budget):
	}

	// Measured when the abandon timer fires, before the last-chance window: a
	// timer that fires far past its budget means the process was frozen.
	elapsed := time.Since(guardStart)

	// Last-chance receive: on resume from a process pause both deadlines are
	// ready at once, and the checker that honored its context may need a few
	// ms to send its timeout result (spec 2026-11-20-02).
	select {
	case out := <-outcomeCh:
		return out.result, out.err
	case <-time.After(effectiveLastChance()):
	}

	abandoned.Store(true)

	return r.abandonCheckerExecution(ctx, logger, checkJob, abandonTiming{
		duration:    time.Since(startTime),
		elapsed:     elapsed,
		execTimeout: execTimeout,
		budget:      budget,
	})
}

// abandonTiming is what abandonCheckerExecution needs to classify and log an
// abandonment: the result duration (since the job started), the wall time of
// the guarded run when the abandon timer fired, and its budget.
type abandonTiming struct {
	duration    time.Duration
	elapsed     time.Duration
	execTimeout time.Duration
	budget      time.Duration
}

// abandonCheckerExecution implements the D3 abandon branch: loud logging,
// the two watchdog metrics, and a saved StatusTimeout result shaped exactly
// like the spec's D3 output.
func (r *CheckWorker) abandonCheckerExecution(
	ctx context.Context,
	logger *slog.Logger,
	checkJob *models.CheckJob,
	timing abandonTiming,
) (*checkerdef.Result, error) {
	region := ""
	if checkJob.Region != nil {
		region = *checkJob.Region
	}

	reason := abandonReason(timing.elapsed, timing.budget, r.outage.active())

	prommetrics.RecordCheckRunnerAbandoned(checkJob.Type, reason)
	prommetrics.IncCheckRunnerAbandonedActive()

	attrs := []any{
		"check_uid", checkJob.CheckUID,
		"check_type", checkJob.Type,
		"org", checkJob.OrganizationUID,
		"region", region,
		"reason", reason,
		"elapsed", timing.elapsed,
		"exec_timeout", timing.execTimeout,
		"abandon_count", 1,
	}

	switch reason {
	case prommetrics.AbandonReasonProcessPaused:
		// The process was frozen past every deadline: not a checker bug.
		logger.WarnContext(ctx, "Checker abandoned: process paused", attrs...)
	case prommetrics.AbandonReasonConnectionLost:
		// Cut off while blocked on the dead agent connection: expected.
		logger.WarnContext(ctx, "Checker abandoned: agent connection lost", attrs...)
	default:
		logger.ErrorContext(ctx, "Checker abandoned: did not honor context", attrs...)
	}

	return &checkerdef.Result{
		Status:   checkerdef.StatusTimeout,
		Duration: timing.duration,
		Output: map[string]any{
			checkerdef.OutputKeyError: ErrCheckerAbandoned.Error(),
		},
	}, nil
}

// markOnDemandCapture stamps the capture of a "Capture now" run (spec
// 2026-09-25-34) so the server stores it under the check even when the run was
// healthy. The stamp rides the agent marker too (Screenshot.OnDemand is
// serialized), so a deported agent's upload is routed the same way.
func markOnDemandCapture(checkJob *models.CheckJob, diagnostics *checkerdef.Diagnostics) {
	if checkJob.CaptureRequestedAt == nil || diagnostics == nil || diagnostics.Screenshot == nil {
		return
	}

	diagnostics.Screenshot.OnDemand = true
}

// buildSubmitRequest assembles the terminal backend write for an
// actively-probed check: the result row fields plus the scheduling-state
// release folding the new cost and delay EWMAs, the recomputed
// effective_scheduled_at, and the hysteresis-classified lane into the same
// write. The effective deadline and the lane are computed from the cost EWMA
// only (specs 2026-07-01-02 / 2026-07-01-03): the delay EWMA is persisted as
// telemetry but never steers the claim order nor the lane — delay is a victim
// signal, and classifying on it would send starved fast checks into the slow
// lane. execStart is when the outbound probe actually began.
func (r *CheckWorker) buildSubmitRequest(
	checkJob *models.CheckJob,
	result checkerdef.Result,
	execStart time.Time,
) *backend.SubmitResultRequest {
	nextScheduledAt := r.calculateNextScheduledAt(checkJob)
	state := r.schedParams.PostExec(&scheduling.PostExecInput{
		PrevCostEWMAMs:       checkJob.CostEWMAMs,
		PrevDelayEWMAMs:      checkJob.DelayEWMAMs,
		PrevLane:             checkJob.Lane,
		PlanWeight:           checkJob.PlanWeight,
		ScheduledAt:          checkJob.ScheduledAt,
		EffectiveScheduledAt: checkJob.EffectiveScheduledAt,
		DurationMs:           float64(result.Duration.Milliseconds()),
		TimedOut:             result.Status == checkerdef.StatusTimeout,
		ExecStart:            &execStart,
		NextScheduledAt:      nextScheduledAt,
	})

	markOnDemandCapture(checkJob, result.Diagnostics)

	return &backend.SubmitResultRequest{
		Status:          int(result.Status),
		Duration:        float32(result.Duration.Seconds() * 1000),
		Metrics:         mask.MetricKeys(result.Metrics, mask.Values(checkJob.ResolvedRefValues)),
		Output:          resultOutput(checkJob, result.Output),
		Diagnostics:     mask.Diagnostics(result.Diagnostics, mask.Values(checkJob.ResolvedRefValues)),
		ConfigPatch:     result.ConfigPatch,
		Region:          r.resolveResultRegion(checkJob),
		NextScheduledAt: nextScheduledAt,
		ExecStart:       execStart,
		Sched: &backend.SchedulingState{
			CostEWMAMs:           state.CostEWMAMs,
			DelayEWMAMs:          state.DelayEWMAMs,
			EffectiveScheduledAt: state.EffectiveScheduledAt,
			Lane:                 state.Lane,
		},
	}
}

// resolveResultRegion is the region recorded on a result row: the job's region,
// falling back to the worker's own region for region-less jobs.
func (r *CheckWorker) resolveResultRegion(checkJob *models.CheckJob) *string {
	if checkJob.Region != nil {
		return checkJob.Region
	}

	return r.getWorker().Region
}

// selectRegion hands the job's resolved region (the value the result row
// records) to a config implementing checkerdef.RegionSelector.
func (r *CheckWorker) selectRegion(checkConfig checkerdef.Config, checkJob *models.CheckJob) {
	selector, ok := checkConfig.(checkerdef.RegionSelector)
	if !ok {
		return
	}

	region := ""
	if resolved := r.resolveResultRegion(checkJob); resolved != nil {
		region = *resolved
	}

	selector.SelectRegion(region)
}

// dockerBlockedOnThisWorker reports whether THIS process must refuse a docker
// job rather than execute it: a SaaS shared worker, never a deported agent
// (spec 2026-09-25-22). Named function rather than an inline expression
// because executeJob shadows the `config` package identifier with a local
// variable of the same name a few lines above the call site.
func (r *CheckWorker) dockerBlockedOnThisWorker() bool {
	return r.config.DockerChecksBlocked()
}

// hostLocalRefusal returns the error a worker that blocks host-local checks
// (blocked: a SaaS shared worker) refuses checkType/cfg with, nil to run it.
func hostLocalRefusal(blocked bool, checkType checkerdef.CheckType, cfg checkerdef.Config) error {
	if !blocked || !checkerdef.IsHostLocal(checkType, cfg) {
		return nil
	}

	switch checkType { //nolint:exhaustive // only the type-level host-local types have their own message
	case checkerdef.CheckTypeDocker:
		return ErrDockerNotAvailableInSaaS
	case checkerdef.CheckTypeSystemd:
		return ErrSystemdNotAvailableInSaaS
	case checkerdef.CheckTypeKubernetes:
		return ErrInClusterNotAvailableInSaaS
	}

	return ErrHostLocalNotAvailableInSaaS
}

// NewDeploymentGate builds the js sub-check deployment gate for this process's
// config: it refuses a nested host-local sub-check (docker, a Unix socket
// target) exactly where executeJob refuses a top-level one, with the same
// message (specs 2026-10-16-09, 2026-11-24-01). cfg may be nil (the type-only
// pass, before the sub-check config is parsed).
func NewDeploymentGate(cfg *config.Config) checkjs.DeploymentGateFunc {
	blocked := cfg.DockerChecksBlocked()

	return func(checkType checkerdef.CheckType, subCfg checkerdef.Config) string {
		if refusal := hostLocalRefusal(blocked, checkType, subCfg); refusal != nil {
			return refusal.Error()
		}

		return ""
	}
}

// saveErrorResult submits an error result (with a plain lease release) when
// check execution fails before/without a probe result.
func (r *CheckWorker) saveErrorResult(ctx context.Context, checkJob *models.CheckJob, err error) error {
	// Use a fallback context for cleanup operations if the main context is canceled
	saveCtx := ctx //nolint:contextcheck // Conditional context assignment is intentional
	if ctx.Err() != nil {
		// Context is canceled, use background context with timeout for cleanup
		var cancel context.CancelFunc
		saveCtx, cancel = context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
	}

	req := &backend.SubmitResultRequest{
		Status:          int(checkerdef.StatusError),
		Duration:        0,
		Metrics:         map[string]any{},
		Output:          map[string]any{checkerdef.OutputKeyError: maskErrorText(checkJob, err.Error())},
		Region:          r.resolveResultRegion(checkJob),
		NextScheduledAt: r.calculateNextScheduledAt(checkJob),
	}

	return r.backend.SubmitResult(saveCtx, checkJob, r.getWorker().UID, req)
}

// deferRateLimited releases the job lease and reschedules for the next
// phase-aligned tick after the per-org rate limiter turned the job away.
//
// scheduled_at moves (calculateNextScheduledAt → scheduling.NextAligned, so the
// deterministic per-check phase of spec 2026-07-20-05 is preserved), but the
// backend write deliberately leaves effective_scheduled_at where it was: the
// claim's ORDER BY key keeps receding, so this window's loser is next window's
// first pick and an over-cap org rotates the deficit (spec 2026-08-26-02).
// applyRateLimitGate is the per-org MaxChecksPerMinute gate on the in-process
// worker path. A drained bucket reschedules the job for its next period without
// writing a result, so the user sees missed executions in their history rather
// than a hard error. The entitlements service treats nil caps as unlimited
// (no-op). In agent mode there is no in-process entitlements service — the
// server enforces the same per-org cap on the agent claim path instead.
//
// Passive checks (heartbeat, email) never reach this point: they returned via
// executePassiveJob earlier, because they make no outbound request and so
// consume no execution budget. The cap meters probes, not rows.
//
// Internal checks ARE turned away here rather than earlier, because unlike a
// passive check they still execute — they are simply not billed for it (spec
// 2026-08-27-01): they are exempt from MaxChecks and excluded from the demand
// figure, so charging them a per-minute token would let server plumbing eat a
// customer's execution budget and tick their skipped-today counter.
//
// A job this gate already deferred may borrow from the bucket
// (ReserveJobExecution): claim priority alone cannot save a
// long-period check whose single attempt per period always lands just after
// its siblings drained the bucket.
//
// Returns deferred=true when the job was turned away (the caller must stop and
// return err); false means the check may run.
func (r *CheckWorker) applyRateLimitGate(
	ctx context.Context, logger *slog.Logger, checkJob *models.CheckJob,
) (bool, error) {
	if checkJob.IsInternal() {
		return false, nil
	}

	entSvc := r.entitlementsService()
	if entSvc == nil {
		return false, nil
	}

	rateErr := entSvc.ReserveJobExecution(ctx, checkJob)
	if rateErr == nil {
		return false, nil
	}

	var quotaErr *entitlements.QuotaError
	if !errors.As(rateErr, &quotaErr) {
		// Anything else is an unexpected resolve failure — log and fall through
		// so the check still runs (fail-open: better to occasionally
		// over-execute than to silently halt).
		logger.WarnContext(ctx, "ReserveCheckExecution failed; running check anyway",
			"error", rateErr)

		return false, nil
	}

	prommetrics.ChecksRateLimited.WithLabelValues(checkJob.OrganizationUID).Inc()

	// A Prometheus counter and a log line reach the operator, not the customer.
	// The daily per-org counter is what lets the dashboard tell an over-limit
	// org why its results have gaps (spec 2026-08-26-03); best-effort, and it
	// never blocks the deferral.
	entSvc.RecordRateLimitedSkip(ctx, checkJob.OrganizationUID)

	logger.InfoContext(ctx, "Check execution rate-limited; deferring to next period",
		"check_uid", checkJob.CheckUID, "limit", quotaErr.Limit)

	// Defer to the next aligned tick without writing a result, and without
	// re-anchoring the claim ordering key — this window's loser must outrank its
	// on-time siblings next window, or the same UID-hash phases starve forever
	// (spec 2026-08-26-02).
	return true, r.deferRateLimited(ctx, checkJob)
}

func (r *CheckWorker) deferRateLimited(ctx context.Context, checkJob *models.CheckJob) error {
	// Parse period and calculate next scheduled time
	nextScheduledAt := r.calculateNextScheduledAt(checkJob)

	return r.backend.DeferRateLimited(ctx, checkJob, r.getWorker().UID, nextScheduledAt)
}

// isPassiveCheckType reports whether a check type is passive — driven by
// inbound signals (HTTP heartbeats, incoming emails) rather than outbound
// probes. Passive checks share the same overdue/grace-period logic.
//
// Delegates to checkerdef so the entitlements demand computation and this gate
// can never disagree about what "passive" means.
func isPassiveCheckType(t checkerdef.CheckType) bool {
	return t.IsPassive()
}

// passiveSignalNoun returns the human-readable noun used in result messages
// for the given passive check type ("heartbeat" / "email").
func passiveSignalNoun(t checkerdef.CheckType) string {
	if t == checkerdef.CheckTypeEmail {
		return "Email"
	}

	return "Heartbeat"
}

// passiveFailedSignalMessage words the evaluation of a passive check whose
// newest signal reports a deliberate failure — a cron job that pinged with
// `?status=down`, or an `error` beat (spec 2026-09-02-04).
//
// This branch used to reuse the no-signal-at-all message, "No heartbeat
// received", which is a false statement: the beat was received, and it said
// the job failed. The two situations page for different reasons — one means
// the scheduler never fired, the other means the work ran and failed — so
// they must not read identically.
//
// noun is passiveSignalNoun's capitalized form; it is lowercased here because
// it lands mid-sentence.
func passiveFailedSignalMessage(noun string, signalStatus int) string {
	if signalStatus == int(checkerdef.StatusError) {
		return "Last " + strings.ToLower(noun) + " reported error"
	}

	return "Last " + strings.ToLower(noun) + " reported failure"
}

// passiveEvaluation derives an evaluation row's status and output from the
// newest INBOUND SIGNAL (nil when the check has never been pinged, or when its
// only rows are its own past evaluations and the creation marker).
//
// Split out of executePassiveJob so the message table and the marking rules
// below read as one thing rather than as a tail on the job plumbing.
func passiveEvaluation(
	noun string, period time.Duration, lastSignal *models.Result,
) (checkerdef.Status, map[string]any) {
	status := checkerdef.StatusDown
	output := map[string]any{outputKeyMessage: "No " + strings.ToLower(noun) + " received"}

	if lastSignal != nil && lastSignal.Status != nil {
		elapsed := time.Since(lastSignal.PeriodStart)

		// The raw verdict of the last signal (issue #1732): the signal row of
		// an inverted check is stored already-flipped, and reading it back
		// through RawStatus keeps the evaluation from double-inverting it. The
		// evaluation's own verdict below is inverted at its own save site.
		rawStatus := checkerdef.Status(resultinvert.RawStatus(lastSignal))

		switch {
		// Last signal was UP and recent enough.
		//
		// "on time", NOT "received" (spec 2026-09-02-04): the ingest's own
		// wording for a beat is "Heartbeat received", and this row is not a
		// beat — it is the scheduler saying the beat arrived inside the
		// period. Two rows seconds apart both reading "Heartbeat received",
		// only one of them carrying caller metadata, is exactly what made
		// users conclude their ping had not been recorded.
		case rawStatus == checkerdef.StatusUp && elapsed <= period:
			status = checkerdef.StatusUp
			output = map[string]any{
				outputKeyMessage: noun + " on time",
			}

		// Last signal was UP but overdue
		case rawStatus == checkerdef.StatusUp:
			output = map[string]any{
				outputKeyMessage:   noun + " overdue",
				outputKeyOverdueBy: (elapsed - period).String(),
			}

		// Last signal was RUNNING and still within grace period (2x period)
		case rawStatus == checkerdef.StatusRunning && elapsed <= period*2:
			status = checkerdef.StatusRunning
			output = map[string]any{
				outputKeyMessage:    "Run in progress",
				outputKeyRunStarted: lastSignal.PeriodStart.Format(time.RFC3339),
			}

		// Last signal was RUNNING but exceeded grace period — stale run
		case rawStatus == checkerdef.StatusRunning:
			status = checkerdef.StatusTimeout
			output = map[string]any{
				outputKeyMessage:    "Run started but never completed",
				outputKeyRunStarted: lastSignal.PeriodStart.Format(time.RFC3339),
				outputKeyOverdueBy:  (elapsed - period*2).String(),
			}

		// A signal exists but reports a non-Up, non-Running status (a `down`
		// or `error` beat the caller sent deliberately). "No heartbeat
		// received" was simply false here — a heartbeat WAS received, and it
		// said the job failed. Saying so is the difference between "your cron
		// never ran" and "your cron ran and blew up", which are different
		// incidents with different fixes.
		default:
			output = map[string]any{
				outputKeyMessage: passiveFailedSignalMessage(noun, int(rawStatus)),
			}
		}

		// Every branch above reached its verdict by looking at this one beat,
		// so every branch points back at it — including the running/stale-run
		// ones, whose runStarted happens to be the same instant but is a
		// different statement ("when the run began" vs "the row I read").
		// lastSignalResultUid is what lets the UI offer "open the signal"
		// instead of leaving the reader to hunt for it by timestamp.
		output[outputKeyLastSignalAt] = lastSignal.PeriodStart.Format(time.RFC3339)
		output[outputKeyLastSignalResultUID] = lastSignal.UID
	}

	// The row's self-declaration (spec 2026-09-02-04). Unconditional, and
	// written here — after the switch — so no future branch can forget it.
	// Nothing on the ingest side ever sets this key, which is what makes its
	// absence a reliable "this row is a real signal" for dash0, the REST API
	// and MCP consumers alike.
	output[outputKeyEvaluation] = true

	return status, output
}

// passiveFirstSignalGracePeriods is how long, in periods after created_at, a
// passive check that has NEVER received a signal stays `created` instead of
// going Down (spec 2026-09-25-04 §3). Reporting "No heartbeat received" at the
// first evaluation paged for a sender that was being deployed minutes later;
// two periods leave room for that, and a sender that is never set up still
// alerts right after. Deliberately under the freshness threshold (3 × period),
// so the grace can never read as stale.
const passiveFirstSignalGracePeriods = 2

// inFirstSignalGrace reports whether a passive evaluation is still inside the
// first-signal grace: no signal on record at all, and the check younger than
// passiveFirstSignalGracePeriods periods. Once any signal has arrived the
// normal rules apply, whatever the check's age. A nil check (not attached to
// the job) gets no grace.
//
// "No signal on record" is NOT just "no raw signal row": raw rows are rolled
// up and deleted after their retention window (aggregation.retention_raw,
// default 24h), so a heartbeat with a period at or beyond that window can
// have its one and only signal's raw row disappear while the check is still
// younger than the grace window. Reading lastSignal alone would then
// re-open the grace it already used, delaying the Down transition by up to
// one more period. check.LastResultAt is denormalized specifically to
// survive rollup (it is written by incidents.ProcessCheckResult for every
// real result, including the ingest's own beat, and is never rolled up), so
// it is the durable half of "has a signal ever arrived".
func inFirstSignalGrace(check *models.Check, lastSignal *models.Result, period time.Duration, now time.Time) bool {
	if check == nil || period <= 0 {
		return false
	}

	if lastSignal != nil || check.LastResultAt != nil {
		return false
	}

	return now.Before(check.CreatedAt.Add(passiveFirstSignalGracePeriods * period))
}

// passiveVerdict is the evaluation of one passive job, shared by the jobs
// node's PassiveEvaluator (the only production path, spec 2026-09-25-04) and
// CheckWorker's defensive passive branch. It reads the newest INBOUND SIGNAL
// and returns the row to write. grace=true means "inside the first-signal
// grace: write nothing, just move the schedule on".
//
// Reading "the newest raw row" here (the pre-2026-09-02-03 behavior) was
// self-referential: every evaluation writes a raw row of its own, so from the
// second tick after a beat onwards the evaluator read its own predecessor.
// `elapsed` then measured the gap between two consecutive evaluations (≈
// period ± claim jitter) rather than the gap since the beat, which made the
// overdue branch a per-tick coin flip, reported the previous evaluation's
// timestamp as lastSignalAt, and made the stale-run branch unreachable.
func passiveVerdict(
	ctx context.Context, workerBackend backend.WorkerBackend, checkJob *models.CheckJob, now time.Time,
) (checkerdef.Status, map[string]any, bool, error) {
	// Dispatched by check type, inside the one passive loop (spec
	// 2026-09-25-05): the private-location monitor has no inbound signal, it
	// counts the location's connected agents.
	if checkerdef.CheckType(checkJob.Type) == checkerdef.CheckTypePrivateLocation {
		return privateLocationVerdict(ctx, workerBackend, checkJob, now)
	}

	// A check that listens through a broker check (spec 2026-12-13-07) has a
	// second input: whether its broker check was listening.
	if checkerdef.CheckType(checkJob.Type) == checkerdef.CheckTypeMQTTListen {
		return mqttListenVerdict(ctx, workerBackend, checkJob, now)
	}

	period := time.Duration(checkJob.Period)
	noun := passiveSignalNoun(checkerdef.CheckType(checkJob.Type))

	lastSignals, err := workerBackend.LastSignals(ctx, checkJob.OrganizationUID, []string{checkJob.CheckUID})
	if err != nil {
		return 0, nil, false, fmt.Errorf("failed to get last signal: %w", err)
	}

	lastSignal := lastSignals[checkJob.CheckUID]

	if inFirstSignalGrace(checkJob.Check, lastSignal, period, now) {
		return 0, nil, true, nil
	}

	if held := heldDeliveryTimeout(ctx, workerBackend, checkJob, lastSignal); held != nil {
		return checkerdef.StatusDown, held, false, nil
	}

	status, output := passiveEvaluation(noun, period, lastSignal)

	return status, output, false, nil
}

// heldDeliveryTimeout keeps an email check down after the DeliveryWatch
// recorded a missed probe (spec 2026-11-18-03): without it the regular
// once-per-period evaluation would read an older up signal and write `up`
// over the timeout. It returns the output to re-write (the timeout's message
// and markers), or nil when the newest row is no timeout or a real email
// arrived after it.
func heldDeliveryTimeout(
	ctx context.Context, workerBackend backend.WorkerBackend, checkJob *models.CheckJob, lastSignal *models.Result,
) map[string]any {
	reader, ok := workerBackend.(backend.DeliveryTimeoutReader)
	if !ok || checkerdef.CheckType(checkJob.Type) != checkerdef.CheckTypeEmail {
		return nil
	}

	last, err := reader.LastEvaluation(ctx, checkJob.OrganizationUID, checkJob.CheckUID)
	if err != nil || last == nil {
		return nil
	}

	raw, _ := last.Output[outputKeyTimeoutAt].(string)

	timeoutAt, parseErr := time.Parse(time.RFC3339Nano, raw)
	if parseErr != nil {
		return nil
	}

	if lastSignal != nil && lastSignal.PeriodStart.After(timeoutAt) {
		return nil
	}

	output := make(map[string]any, len(last.Output))
	for key, value := range last.Output {
		output[key] = value
	}

	return output
}

// executePassiveJob handles a passive job that reached a CHECK WORKER.
//
// Defensive only. Since spec 2026-09-25-04 no production claim routes a
// passive job here: every cloud and agent claim excludes passive types, and
// the jobs node's PassiveEvaluator is their only claimer. The branch stays so
// a passive row that somehow reached a worker is still evaluated correctly
// rather than handed to a checker that makes an outbound request.
func (r *CheckWorker) executePassiveJob(ctx context.Context, logger *slog.Logger, checkJob *models.CheckJob) error {
	status, output, grace, err := passiveVerdict(ctx, r.backend, checkJob, time.Now())
	if err != nil {
		return r.saveErrorResult(ctx, checkJob, err)
	}

	if grace {
		// Nothing to write: the check stays `created`. The rate-limit release
		// is the backend's only "release without a result" call.
		return r.backend.DeferRateLimited(ctx, checkJob, r.getWorker().UID, r.calculateNextScheduledAt(checkJob))
	}

	result := checkerdef.Result{
		Status:   status,
		Duration: 0,
		Metrics:  make(map[string]any),
		Output:   output,
	}

	r.stats.AddMetric(result.Status == checkerdef.StatusUp, result.Duration, 0)

	req := &backend.SubmitResultRequest{
		Status:          int(result.Status),
		Duration:        0,
		Metrics:         result.Metrics,
		Output:          result.Output,
		Region:          r.resolveResultRegion(checkJob),
		NextScheduledAt: r.calculateNextScheduledAt(checkJob),
	}

	if err := r.backend.SubmitResult(ctx, checkJob, r.getWorker().UID, req); err != nil {
		return fmt.Errorf("failed to submit passive check result: %w", err)
	}

	logger.DebugContext(ctx, "Passive check completed",
		"type", checkJob.Type,
		"status", result.Status,
		"check_uid", checkJob.CheckUID)

	return nil
}

// waitAndDelay splits a job's sleepTime (scheduled_at − dispatch time) into
// the pre-schedule wait (claimed ahead of schedule, sleepTime > 0) and the
// past-due delay (claimed late, sleepTime < 0). Exactly one return value is
// ever non-zero; sleepTime == 0 returns (0, 0) (fires exactly on schedule).
// Pure function so the D4 wait/delay separation is unit-testable without
// driving executeJob end-to-end.
func waitAndDelay(sleepTime time.Duration) (time.Duration, time.Duration) {
	switch {
	case sleepTime > 0:
		return sleepTime, 0
	case sleepTime < 0:
		return 0, -sleepTime
	default:
		return 0, 0
	}
}

// calculateNextScheduledAt calculates the next scheduled time for a check job
// (checkjobsvc.NextScheduledAt, shared with the agent submit path).
//
// Phase-locked rescheduling (spec 2026-07-05-08 D1): when the job's check is
// attached (populated at claim time by ClaimJobs/ClaimJobsForCheck — always
// true for jobs flowing through the regular runner pool), the next tick is
// aligned to the job's deterministic phase (scheduling.NextAligned) rather
// than computed as "scheduled_at + period" or "now + period". This makes
// rescheduling immune to lateness: a late or missed run resumes at the next
// phase-aligned tick instead of re-anchoring to the claim-batch timestamp,
// which is what previously made every job in a cohort lock-step onto the
// same tick after a restart (F2).
//
// Falls back to the old anchor-preserving/catch-up logic when there is no
// attached check (defensive only — the regular claim path always attaches
// one) or when either period is non-positive.
func (r *CheckWorker) calculateNextScheduledAt(checkJob *models.CheckJob) time.Time {
	return r.calculateNextScheduledAtFrom(checkJob, time.Now())
}

// calculateNextScheduledAtFrom is calculateNextScheduledAt anchored on an
// arbitrary instant: a multi-step run anchors its next run on the run's
// start, not on its last slice (spec 2026-10-03-03).
func (r *CheckWorker) calculateNextScheduledAtFrom(checkJob *models.CheckJob, now time.Time) time.Time {
	return checkjobsvc.NextScheduledAt(checkJob, checkJob.Check, now)
}

// entitlementsService returns the in-process entitlements service, or nil in
// agent mode (no services registry).
func (r *CheckWorker) entitlementsService() *entitlements.Service {
	if r.services == nil {
		return nil
	}

	return r.services.Entitlements
}

// setupSelfStats configures self-stats reporting for the worker.
func (r *CheckWorker) setupSelfStats(ctx context.Context) error {
	// Self-stats need direct DB access (internal check + result rows in the
	// default org); agent mode has no database, so it simply skips them.
	if r.dbService == nil {
		r.logger.DebugContext(ctx, "Self-stats disabled (no direct database access)")

		return nil
	}

	// Get the default organization
	org, err := r.dbService.GetOrganizationBySlug(ctx, "default")
	if err != nil {
		return fmt.Errorf("failed to get default organization: %w", err)
	}
	r.defaultOrgUID = org.UID

	// Create or get the internal check
	if err := r.createInternalCheck(ctx); err != nil {
		return fmt.Errorf("failed to create internal check: %w", err)
	}

	// Wire up the stats reporter
	r.stats.SetReporter(r.reportStats)
	r.stats.SetFreeRunnersFunc(func() float64 {
		return float64(r.availableRunners.Load())
	})
	r.stats.SetParkedFunc(func() float64 {
		return float64(r.parked.Load())
	})

	r.logger.DebugContext(ctx, "Self-stats reporting configured",
		"internal_check_uid", r.internalCheckUID)

	return nil
}

// createInternalCheck creates or retrieves the internal check for this worker.
func (r *CheckWorker) createInternalCheck(ctx context.Context) error {
	worker := r.getWorker()
	slug := "int-checks-" + worker.Slug

	// Check if already exists
	existing, err := r.dbService.GetCheckByUidOrSlug(ctx, r.defaultOrgUID, slug)
	if err == nil && existing != nil {
		r.internalCheckUID = existing.UID

		// Fix legacy checks that had type "internal:checkworker" and internal=false
		if !existing.Internal || existing.Type != "checkworker" {
			internalTrue := true
			newType := "checkworker"
			_ = r.dbService.UpdateCheck(ctx, existing.UID, &models.CheckUpdate{
				Internal: &internalTrue,
				Type:     &newType,
			})
		}

		return nil
	}

	// Create new internal check
	check := models.NewCheck(r.defaultOrgUID, slug, "checkworker")
	name := "Check Worker: " + worker.Name
	check.Name = &name
	check.Enabled = false // Don't schedule it as a regular check
	check.Internal = true

	if err := r.dbService.CreateCheck(ctx, check); err != nil {
		return err
	}

	r.internalCheckUID = check.UID
	return nil
}

// reportStats saves worker stats as a result to the database.
func (r *CheckWorker) reportStats(reported stats.ReportedStats) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Determine status: UP if at least one check succeeded
	status := int(models.ResultStatusUp)
	if reported.TotalChecks == 0 || reported.TotalChecks == reported.FailedChecks {
		status = int(models.ResultStatusDown)
	}

	resultUID, err := uuid.NewV7()
	if err != nil {
		r.logger.Error("Failed to generate result UID for self-stats", "error", err)
		return
	}

	worker := r.getWorker()
	result := &models.Result{
		UID:             resultUID.String(),
		OrganizationUID: r.defaultOrgUID,
		CheckUID:        r.internalCheckUID,
		PeriodType:      periodTypeRaw,
		PeriodStart:     time.Now(),
		WorkerUID:       &worker.UID,
		Status:          &status,
		Metrics: models.JSONMap{
			"job_runs":         reported.TotalChecks,
			"free_runners":     reported.FreeRunners,
			"parked":           reported.Parked,
			"average_duration": reported.AverageDuration,
			"average_delay":    reported.AverageDelay,
		},
		CreatedAt: time.Now(),
	}

	region := ""
	if worker.Region != nil {
		region = *worker.Region
	}

	prommetrics.SetWorkerFreeRunners(worker.UID, region, reported.FreeRunners)
	prommetrics.SetCheckRunnerParked(worker.UID, region, reported.Parked)

	if err := r.dbService.CreateResult(ctx, result); err != nil {
		r.logger.Error("Failed to save self-stats result", "error", err)
	}
}

// claimContext advertises this worker's claim limits: the plugin types it
// loaded, and whether its ICMP probe said it cannot ping.
func (r *CheckWorker) claimContext(ctx context.Context) context.Context {
	ctx = checkjobsvc.WithNoICMP(ctx, checkjobsvc.NoICMPFromCapabilities(egressreport.Current(ctx)))

	ctx = checkjobsvc.WithBuiltinTypes(ctx, r.advertisedBuiltinTypes())

	return checkjobsvc.WithPluginTypes(ctx, r.advertisedPluginTypes())
}
