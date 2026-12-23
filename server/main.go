// Package main provides the CLI entry point for the SolidPing monitoring service.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/urfave/cli/v3"
	"go.opentelemetry.io/contrib/bridges/otelslog"
	sdklog "go.opentelemetry.io/otel/sdk/log"

	"github.com/fclairamb/solidping/server/internal/agentmode"
	"github.com/fclairamb/solidping/server/internal/app"
	"github.com/fclairamb/solidping/server/internal/auditstream/auditsystem"
	"github.com/fclairamb/solidping/server/internal/caps"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/credmigrate"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/migrationguard"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/postgres"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/envcheck"
	"github.com/fclairamb/solidping/server/internal/healthcheck"
	"github.com/fclairamb/solidping/server/internal/logsetup"
	"github.com/fclairamb/solidping/server/internal/memlimit"
	"github.com/fclairamb/solidping/server/internal/otelsetup"
	"github.com/fclairamb/solidping/server/internal/plugins"
	"github.com/fclairamb/solidping/server/internal/procwatch"
	"github.com/fclairamb/solidping/server/internal/signingring"
	slogutil "github.com/fclairamb/solidping/server/internal/utils/slog"
	"github.com/fclairamb/solidping/server/internal/version"
	spCli "github.com/fclairamb/solidping/server/pkg/cli"
)

func main() {
	// Set up the logger before the configuration loads, from the same
	// environment variables config.Load reads, so startup logs already honor
	// them.
	setupLogger(config.LogLevelFromEnv(os.Getenv), config.ParseLogFormat(os.Getenv("SP_LOG_FORMAT")))

	os.Exit(run(context.Background(), buildRootCommand(), os.Args))
}

// run executes the command tree and returns the process exit code. A failure
// is logged through slog's default logger: stdout for the server commands,
// stderr under "client" and "mcp" (see logToStderr).
func run(ctx context.Context, cmd *cli.Command, args []string) int {
	// Raise the binary's file capability CAP_NET_RAW (Docker image) for raw ICMP
	// sockets; best effort, before the command starts any goroutine.
	caps.RaiseNetRaw()

	if err := cmd.Run(ctx, args); err != nil {
		slog.ErrorContext(ctx, "Application failed", "error", err)

		return 1
	}

	return 0
}

// logToStderr points slog's default logger at stderr for the "client" subtree
// and the "mcp" command. Client commands print their results on stdout, and
// `client mcp` and `mcp --stdio` speak JSON-RPC there, so a log line (main's
// own "Application failed" included) must never land in it. The other server
// commands keep logging to stdout.
func logToStderr(ctx context.Context, _ *cli.Command) (context.Context, error) {
	handler := logsetup.NewHandler(os.Stderr,
		config.LogLevelFromEnv(os.Getenv), config.ParseLogFormat(os.Getenv("SP_LOG_FORMAT")))
	slog.SetDefault(slog.New(handler))

	return ctx, nil
}

// buildRootCommand builds the "solidping" binary's command tree. Pulled out
// of main() so tests can exercise the REAL tree (flags, structure, command
// nesting) through urfave/cli v3's actual Run()/parsing, rather than only a
// hand-built mirror of its shape. Must stay free of side effects (no I/O,
// no os.Exit) so it's safe to call from a test.
func buildRootCommand() *cli.Command {
	return &cli.Command{
		Name:           "solidping",
		Usage:          "SolidPing monitoring service",
		Description:    spCli.StarPromptText(),
		Version:        version.Get().Version,
		DefaultCommand: "serve",
		// The pkg/cli client flags (config/url/org/output/json/verbose) are
		// declared here, at the root, rather than on the "client" node below.
		// urfave/cli v3 flags are persistent/inherited by default, but only
		// down to a node that doesn't redeclare the same name itself - and
		// with DefaultCommand set, an unrecognized flag ahead of the first
		// subcommand is passed through as a positional arg rather than
		// erroring, so a --org declared only on "client" would silently not
		// reach `solidping --org test client ...` (only the flag-after-
		// "client" form would work). Declaring once, at the root, matches
		// pkg/cli's own single-declaration fix and keeps --org/--url valid in
		// any position for every command that reuses pkg/cli.
		Flags: spCli.GetGlobalFlags(),
		Commands: []*cli.Command{
			{
				Name:   "serve",
				Usage:  "Start the HTTP server",
				Action: serve,
			},
			{
				Name: "healthcheck",
				Usage: "Probe the local server's /api/mgmt/health endpoint and exit 0/1 accordingly " +
					"(used as the Dockerfile HEALTHCHECK — the runtime image is distroless, no shell/curl)",
				Action: healthcheckAction,
			},
			{
				Name:   "migrate",
				Usage:  "Run database migrations",
				Action: migrate,
				Commands: []*cli.Command{
					{
						Name: "repair",
						Usage: "Re-record checksums for applied migrations after a deliberate edit " +
							"(comment/whitespace changes, or after applying missing statements by hand)",
						Action: migrateRepair,
					},
				},
			},
			{
				Name:     "client",
				Usage:    "Client commands for managing SolidPing remotely",
				Before:   logToStderr,
				Commands: spCli.GetCommands(),
			},
			mcpCommand(),
			sealCommand(),
			spCli.AgentCommand(),
			{
				Name:  "encrypt-credentials",
				Usage: "Encrypt plaintext secret fields in checks and connections (idempotent)",
				Flags: []cli.Flag{
					&cli.BoolFlag{
						Name:  "dry-run",
						Usage: "Report what would be encrypted without writing",
					},
				},
				Action: encryptCredentials,
			},
			{
				Name: "rotate-master-key",
				Usage: "Re-wrap the data keys under the current master key " +
					"(previous keys: SP_ENCRYPTION_MASTER_KEY_PREVIOUS[_FILE])",
				Flags: []cli.Flag{
					&cli.BoolFlag{
						Name: "generate",
						Usage: "Rotate the server-generated key file (SP_ENCRYPTION_GENERATE_KEY): " +
							"write a new key, re-wrap, then swap the files",
					},
					&cli.BoolFlag{
						Name:  "force",
						Usage: "Do not wait for live direct-DB workers to hold the new key",
					},
				},
				Action: rotateMasterKey,
			},
			rotateDataKeysCommand(),
			signingKeysCommand(),
			adminCommand(),
			serviceCommand(),
			devCommand(),
			spCli.BinaryVersionCommand(),
		},
	}
}

// setupLogger points the default slog logger at stdout with the given level
// and format. logsetup.NewHandler is the single place that maps a
// config.LogFormat onto a slog.Handler, so this path, the stderr one and the
// OTel fanout path below can never drift apart.
func setupLogger(level slog.Level, format config.LogFormat) {
	slog.SetDefault(slog.New(logsetup.NewHandler(os.Stdout, level, format)))
}

func serve(ctx context.Context, _ *cli.Command) error {
	return serveTo(ctx, os.Stdout)
}

// serveTo runs the server with its logs written to logOut: stdout for `serve`,
// a rotated file for `service run`, as a Windows service has no console.
func serveTo(ctx context.Context, logOut io.Writer) error {
	cfg, otelProvider, err := loadServeConfig(ctx, logOut)
	if err != nil {
		return err
	}

	defer otelProvider.Shutdown(ctx)

	// Deported-agent mode (SP_NODE_ROLE=agent, spec 2026-07-16-02): the agent
	// has no database and runs no migrations — branch BEFORE any DB init. It
	// enrolls (or reconnects) over WebSocket and runs the check worker loop.
	if cfg.IsAgentMode() {
		return runAgentMode(ctx, cfg)
	}

	server, err := prepareServer(ctx, cfg, false, otelProvider.AuditLoggerProvider())
	if err != nil {
		return err
	}

	// Create context that cancels on shutdown signals
	ctx, stop := signal.NotifyContext(
		ctx, syscall.SIGTERM, syscall.SIGINT,
	)
	defer stop()

	// Opt-in: die with whoever started us instead of being adopted by PID 1.
	ctx, stopParentWatch := watchParent(ctx, cfg)
	defer stopParentWatch()

	// Start server (blocks until context is canceled)
	err = server.Start(ctx)

	// Cleanup resources
	if closeErr := server.Close(ctx); closeErr != nil {
		slog.ErrorContext(ctx, "Error closing server", "error", closeErr)
	}

	// If the error is context.Canceled, it means graceful shutdown
	if errors.Is(err, context.Canceled) {
		return nil
	}

	return err
}

// loggedError ends a command whose failure is already logged: the CLI library
// prints the message of a returned cli.ExitCoder as plain text on stderr, which
// would repeat the log line and break JSON log parsing in a container. The
// message is therefore empty; the cause stays reachable with errors.Is/As.
type loggedError struct{ cause error }

func (e *loggedError) Error() string { return "" }

func (e *loggedError) ExitCode() int { return 1 }

func (e *loggedError) Unwrap() error { return e.cause }

// invalidConfiguration logs a configuration error, once and in the configured
// log format, and returns the error that ends the command with exit code 1.
func invalidConfiguration(ctx context.Context, err error) error {
	slog.ErrorContext(ctx, "Invalid configuration", "error", err)

	return &loggedError{cause: err}
}

// loadServeConfig is the front half of `serve`, shared with `mcp --stdio`: it
// loads and validates the configuration, points slog at logOut, applies the
// runtime guardrails and the User-Agent, and starts OpenTelemetry. The
// returned provider is shut down by the caller; it also carries the audit
// logger provider of the server-wide OTLP audit stream.
func loadServeConfig(ctx context.Context, logOut io.Writer) (*config.Config, *otelsetup.Provider, error) {
	cfg, err := config.Load()
	if err != nil {
		slog.ErrorContext(ctx, "Failed to load configuration", "error", err)
		return nil, nil, err
	}

	// Re-configure logger with the log level from config
	slog.SetDefault(slog.New(logsetup.NewHandler(logOut, cfg.LogLevel, cfg.LogFormat)))

	// Warn about unrecognized SP_* environment variables before validating: a
	// typo'd var is often *why* validation fails, so the hint must print before
	// a possible fatal exit. WARN-only — never fails startup, since unknown SP_*
	// names are legitimate in mixed fleets and check config-as-code.
	envcheck.WarnUnrecognizedEnv(ctx)

	if validationErr := cfg.Validate(); validationErr != nil {
		return nil, nil, invalidConfiguration(ctx, validationErr)
	}

	// The server-wide audit streams (spec 2026-12-16-07): an unknown
	// category, a bad syslog setting or an unreadable certificate file stops
	// the boot with the variable named.
	if auditErr := auditsystem.Validate(ctx, cfg, time.Now()); auditErr != nil {
		return nil, nil, invalidConfiguration(ctx, auditErr)
	}

	// Check plugins (spec 2026-10-17-05) register their types before anything
	// builds an activation resolver or a worker. A broken plugin is logged and
	// skipped; it never stops the boot. Loaded once per process, for its life.
	plugins.Load(ctx, cfg.Plugins.Dir, slog.Default())

	// Apply Go runtime memory guardrails (GOMEMLIMIT soft cap, GOGC) as early as
	// possible so the GC honors them for the whole process lifetime. On a
	// container with a memory limit this auto-derives a soft cap that keeps RSS
	// below the cgroup limit; off-container it is a no-op unless configured.
	memGuard := memlimit.Apply(memlimit.Config{
		MemoryLimit: cfg.Runtime.MemoryLimit,
		Auto:        cfg.Runtime.AutoMemoryLimit,
		Ratio:       cfg.Runtime.MemoryLimitRatio,
		GCPercent:   cfg.Runtime.GCPercent,
	})
	// INFO only when something other than the runtime defaults applies (an
	// operator setting or a container limit): the all-defaults line says nothing.
	memGuardLevel := slog.LevelDebug
	if !memGuard.IsDefault() {
		memGuardLevel = slog.LevelInfo
	}

	slog.Log(ctx, memGuardLevel, "Runtime memory guardrails applied",
		"memoryLimit", memGuard.MemoryLimitHuman(),
		"memoryLimitSource", memGuard.MemoryLimitSource,
		"gcPercent", memGuard.GCPercent,
		"gcPercentSource", memGuard.GCPercentSource)

	// Apply user-agent from config, or use default with version
	userAgentLevel := slog.LevelDebug
	if cfg.UserAgent != "" {
		version.UserAgent = cfg.UserAgent
		userAgentLevel = slog.LevelInfo
	} else {
		version.UserAgent = version.DefaultUserAgent()
	}

	slog.Log(ctx, userAgentLevel, "User-Agent identity", "userAgent", version.UserAgent)

	// Initialize OpenTelemetry
	otelProvider := otelsetup.NewProvider(cfg.OTel)

	logProvider, otelErr := otelProvider.Start(ctx)
	if otelErr != nil {
		slog.ErrorContext(ctx, "Failed to start OTel", "error", otelErr)
		return nil, nil, otelErr
	}

	// If OTel logs are enabled, add otelslog bridge via fanout
	if logProvider != nil {
		outHandler := logsetup.NewHandler(logOut, cfg.LogLevel, cfg.LogFormat)
		otelHandler := otelslog.NewHandler(
			"solidping",
			otelslog.WithLoggerProvider(logProvider),
		)
		fanout := slogutil.NewFanoutHandler(
			outHandler, otelHandler,
		)
		slog.SetDefault(slog.New(fanout))
	}

	slog.InfoContext(ctx, "Configuration loaded",
		"runMode", cfg.RunModeName(),
		"dbType", cfg.Database.Type,
		"logSQL", cfg.Database.LogSQL)

	return cfg, otelProvider, nil
}

// prepareServer is the middle of `serve`, shared with `mcp --stdio`: it builds
// the server, runs the migrations, overlays the system configuration, seeds the
// startup data, sets up the routes and runs the one-shot data fixups. The
// returned server is ready to Start. headless drops the api role's inbound
// surfaces (see app.Server.SetHeadless).
func prepareServer(
	ctx context.Context, cfg *config.Config, headless bool, auditLogs *sdklog.LoggerProvider,
) (*app.Server, error) {
	server, err := app.NewServer(ctx, cfg)
	if err != nil {
		slog.ErrorContext(ctx, "Failed to create server", "error", err)
		return nil, err
	}

	server.SetAuditLogProvider(auditLogs)

	if headless {
		server.SetHeadless()
	}

	// Run database migrations on startup
	slog.InfoContext(ctx, "Running database migrations...",
		"type", cfg.Database.Type)

	if initErr := server.Initialize(ctx); initErr != nil {
		slog.ErrorContext(ctx, "Failed to run migrations", "error", initErr)
		return nil, initErr
	}

	slog.InfoContext(ctx, "Migrations completed successfully",
		"type", cfg.Database.Type)

	// Initialize system configuration from database
	if sysConfigErr := server.InitializeSystemConfig(
		ctx, cfg,
	); sysConfigErr != nil {
		slog.ErrorContext(ctx,
			"Failed to initialize system config",
			"error", sysConfigErr)
		return nil, sysConfigErr
	}

	// Seed startup data driven by env/deployment (SaaS entitlements, named
	// regions, the first-party CLI OAuth client). All idempotent no-ops when the
	// relevant env/state is absent.
	if seedErr := seedStartupData(ctx, server); seedErr != nil {
		return nil, seedErr
	}

	// Routes are constructed after InitializeSystemConfig so handlers see
	// the post-overlay config — e.g. PasskeyService picks up the
	// system-parameter override of server.base_url and uses it to derive
	// the WebAuthn RP ID.
	server.SetupRoutes(ctx)

	// Idempotent one-shot startup data fixups (credential encryption sweep,
	// multi-region check-job re-leveling). No-ops once the DB is already in the
	// current shape.
	if fixupErr := runStartupDataFixups(ctx, server); fixupErr != nil {
		return nil, fixupErr
	}

	// Initialize test data if in test mode
	if testDataErr := server.InitializeTestData(ctx); testDataErr != nil {
		slog.ErrorContext(ctx,
			"Failed to initialize test data", "error", testDataErr)
		return nil, testDataErr
	}

	return server, nil
}

// healthcheckAction implements the `solidping healthcheck` subcommand: it
// loads the config just enough to know the server's listen port, then GETs
// the local /api/mgmt/health endpoint. Exit 0 on HTTP 200, exit 1 otherwise
// (transport error, timeout, or a non-200 status such as the 503 the server
// returns during its graceful-shutdown window). This is the whole point of
// the subcommand: the final image is distroless, so nothing inside the
// container can run `curl` for a Docker/Kubernetes healthcheck.
func healthcheckAction(ctx context.Context, _ *cli.Command) error {
	cfg, err := config.Load()
	if err != nil {
		slog.ErrorContext(ctx, "healthcheck: failed to load configuration", "error", err)
		return cli.Exit(err.Error(), 1)
	}

	url := healthcheck.URLFromListen(cfg.Server.Listen)

	if checkErr := healthcheck.Check(ctx, url, healthcheck.DefaultTimeout); checkErr != nil {
		slog.ErrorContext(ctx, "healthcheck failed", "error", checkErr, "url", url)
		return cli.Exit(checkErr.Error(), 1)
	}

	return nil
}

// watchParent wires the opt-in parent-death watch (SP_EXIT_WITH_PARENT): the
// returned context is canceled when the process that started this one
// disappears, so a server spawned by a test harness or an ad-hoc wrapper shuts
// down with it instead of being adopted by PID 1 and outliving its session
// (spec 2026-08-12-05). Disabled, it returns ctx untouched — a normal
// deployment is started BY a supervisor whose death is not a reason to stop.
func watchParent(ctx context.Context, cfg *config.Config) (context.Context, context.CancelFunc) {
	if !cfg.Server.ExitWithParent {
		return ctx, func() {}
	}

	watchCtx, orphaned := context.WithCancel(ctx)

	go procwatch.ParentWatcher{}.Run(watchCtx, orphaned)

	return watchCtx, orphaned
}

// runStartupDataFixups runs the idempotent one-shot data migrations that must
// happen after routes are set up but before the server accepts traffic:
//   - auto-encrypt plaintext secrets so existing self-hosted installs pick up
//     encryption transparently when the operator first sets the master key
//     (no-op when encryption is disabled or AutoMigrate=false);
//   - re-level any multi-region check_jobs still carrying the old split period
//     (basePeriod × region_count) onto the per-region full period and
//     inter-region spread (spec 2026-07-20-05).
//
// Both are idempotent no-ops once the database is already in the current shape.
func runStartupDataFixups(ctx context.Context, server *app.Server) error {
	// A "no such column" here, after migrations reported nothing pending, is the
	// signature of a database left half-migrated by an interrupted older boot.
	return db.DescribeHalfMigrated(runStartupDataFixupsInner(ctx, server))
}

func runStartupDataFixupsInner(ctx context.Context, server *app.Server) error {
	if migrateErr := server.MaybeAutoMigrateEncryption(ctx); migrateErr != nil {
		slog.ErrorContext(ctx, "Failed to auto-migrate credentials", "error", migrateErr)

		return migrateErr
	}

	if recErr := server.ReconcileCheckJobSchedules(ctx); recErr != nil {
		slog.ErrorContext(ctx, "Failed to reconcile check job schedules", "error", recErr)

		return recErr
	}

	server.CloseOrphanedStatusPagePublications(ctx)

	return nil
}

// runAgentMode runs the deported-agent loop until interrupted (spec
// 2026-07-16-02). No database, no migrations, no HTTP server (only the
// loopback health listener the container healthcheck probes).
func runAgentMode(ctx context.Context, cfg *config.Config) error {
	agentCtx, stopAgent := signal.NotifyContext(ctx, syscall.SIGTERM, syscall.SIGINT)
	defer stopAgent()

	if agentErr := agentmode.Run(agentCtx, cfg); agentErr != nil && !errors.Is(agentErr, context.Canceled) {
		slog.ErrorContext(ctx, "Agent stopped with error", "error", agentErr)

		return agentErr
	}

	return nil
}

// seedStartupData runs the env/deployment-driven seeds after migrations: the
// SaaS entitlements parameters, the named-regions parameter, the platform
// (system) agent enrollment tokens, and the first-party CLI OAuth client. Each
// is idempotent and a no-op when its inputs are absent.
func seedStartupData(ctx context.Context, server *app.Server) error {
	// In SaaS mode, seed the entitlements system parameters (service token +
	// upgrade URL template) from env so the billing service can authenticate
	// and the dashboard renders the upgrade link. No-op when self-hosted.
	if err := server.SeedSaaSEntitlements(ctx); err != nil {
		slog.ErrorContext(ctx, "Failed to seed SaaS entitlements parameters", "error", err)
		return err
	}

	// Seed the `regions` system parameter from SP_REGIONS so a deployment can
	// name its regions declaratively (e.g. "🇪🇺 EU1 (default)" instead of the
	// raw "default" slug). No-op when unset.
	if err := server.SeedRegionsFromEnv(ctx); err != nil {
		slog.ErrorContext(ctx, "Failed to seed regions parameter", "error", err)
		return err
	}

	// Reconcile the platform (kind='system') agent enrollment tokens from
	// SP_SYSTEM_AGENT_ENROLLMENT_TOKENS so SolidPing-operated check workers
	// running outside the cluster (fly.io) can enroll on boot. Must run AFTER
	// the regions seed: each token's region is validated against the `regions`
	// parameter. No-op when the variable is unset.
	if err := server.SeedSystemAgentEnrollmentTokens(ctx); err != nil {
		slog.ErrorContext(ctx, "Failed to seed system agent enrollment tokens", "error", err)
		return err
	}

	// Register the first-party `solidping-cli` OAuth client so `sp auth login`
	// can drive the browser authorization-code flow. Idempotent — a no-op once
	// the client exists.
	if err := server.SeedCLIOAuthClient(ctx); err != nil {
		slog.ErrorContext(ctx, "Failed to seed CLI OAuth client", "error", err)
		return err
	}

	return nil
}

func migrate(ctx context.Context, _ *cli.Command) error {
	cfg, err := config.Load()
	if err != nil {
		slog.ErrorContext(ctx, "Failed to load configuration", "error", err)
		return err
	}

	// Re-configure logger with the log level from config
	setupLogger(cfg.LogLevel, cfg.LogFormat)

	if validationErr := cfg.Validate(); validationErr != nil {
		return invalidConfiguration(ctx, validationErr)
	}

	return runMigrations(ctx, cfg)
}

// migrateRepair re-records migration checksums after a deliberate edit
// (cosmetic changes to an already-applied migration, or applying missing
// statements by hand). It deliberately does NOT call Initialize/run
// migrations — repair only touches migration_checksums, on whatever database
// state already exists, via the same open path as encrypt-credentials.
func migrateRepair(ctx context.Context, _ *cli.Command) error {
	cfg, err := config.Load()
	if err != nil {
		slog.ErrorContext(ctx, "Failed to load configuration", "error", err)
		return err
	}

	setupLogger(cfg.LogLevel, cfg.LogFormat)

	if validationErr := cfg.Validate(); validationErr != nil {
		return invalidConfiguration(ctx, validationErr)
	}

	dbSvc, err := openDB(ctx, cfg)
	if err != nil {
		return err
	}

	defer func() {
		if closeErr := dbSvc.Close(); closeErr != nil {
			slog.ErrorContext(ctx, "Failed to close database service", "error", closeErr)
		}
	}()

	results, err := dbSvc.RepairMigrationChecksums(ctx)
	if err != nil {
		return fmt.Errorf("migrate repair failed: %w", err)
	}

	if len(results) == 0 {
		slog.InfoContext(ctx, "migrate repair: nothing to repair")
		return nil
	}

	for i := range results {
		res := &results[i]
		slog.InfoContext(ctx, "migrate repair: re-recorded checksum",
			"migration", res.Name, "comment", res.Comment,
			"old", shortSum(res.Old), "new", shortSum(res.New))
	}

	slog.InfoContext(ctx, "migrate repair done", "count", len(results))

	return nil
}

// shortSum truncates a checksum for log readability. "" (a backfill's Old)
// prints as "" rather than a truncated empty string.
func shortSum(sum string) string {
	const shortLen = 12
	if len(sum) <= shortLen {
		return sum
	}

	return sum[:shortLen]
}

func encryptCredentials(ctx context.Context, cmd *cli.Command) error {
	cfg, err := config.Load()
	if err != nil {
		slog.ErrorContext(ctx, "Failed to load configuration", "error", err)
		return err
	}

	setupLogger(cfg.LogLevel, cfg.LogFormat)

	if validationErr := cfg.Validate(); validationErr != nil {
		return invalidConfiguration(ctx, validationErr)
	}

	dbSvc, err := openDB(ctx, cfg)
	if err != nil {
		return err
	}

	defer func() {
		if closeErr := dbSvc.Close(); closeErr != nil {
			slog.ErrorContext(ctx, "Failed to close database service", "error", closeErr)
		}
	}()

	if initErr := dbSvc.Initialize(ctx); initErr != nil {
		return fmt.Errorf("init db: %w", initErr)
	}

	creds, err := app.BuildCredentialsService(cfg, dbSvc)
	if err != nil {
		return fmt.Errorf("build credentials service: %w", err)
	}

	if !creds.Enabled() {
		return cli.Exit("encryption disabled — set SP_ENCRYPTION_MASTER_KEY first", 1)
	}

	dryRun := cmd.Bool("dry-run")

	stats, err := credmigrate.Run(ctx, dbSvc, creds, credmigrate.Options{
		DryRun: dryRun,
		Logger: slog.Default(),
	})
	if err != nil {
		return fmt.Errorf("encrypt-credentials failed: %w", err)
	}

	// Reconcile URL fields to public settings (idempotent one-shot backfill).
	recStats, recErr := credmigrate.ReconcileConnectionRegistry(ctx, dbSvc, creds, credmigrate.Options{
		DryRun: dryRun,
		Logger: slog.Default(),
	})
	if recErr != nil {
		return fmt.Errorf("encrypt-credentials reconcile failed: %w", recErr)
	}

	// Pushover key backfill (spec 2026-10-08-03), idempotent.
	poStats, poErr := credmigrate.NormalizePushoverSettings(ctx, dbSvc, creds, credmigrate.Options{
		DryRun: dryRun,
		Logger: slog.Default(),
	})
	if poErr != nil {
		return fmt.Errorf("encrypt-credentials pushover backfill failed: %w", poErr)
	}

	slog.InfoContext(ctx, "encrypt-credentials done",
		"dryRun", dryRun,
		"checksScanned", stats.ChecksScanned,
		"checksMigrated", stats.ChecksMigrated,
		"connectionsScanned", stats.ConnectionsScanned,
		"connectionsMigrated", stats.ConnectionsMigrated,
		"connectionsReconciled", recStats.ConnectionsReconciled,
		"pushoverNormalized", poStats.Normalized)

	return nil
}

// rotateMasterKey is `solidping rotate-master-key` (spec 2026-12-20-01).
func rotateMasterKey(ctx context.Context, cmd *cli.Command) error {
	cfg, err := config.Load()
	if err != nil {
		slog.ErrorContext(ctx, "Failed to load configuration", "error", err)

		return err
	}

	setupLogger(cfg.LogLevel, cfg.LogFormat)

	dbSvc, err := openDB(ctx, cfg)
	if err != nil {
		return err
	}

	defer func() {
		if closeErr := dbSvc.Close(); closeErr != nil {
			slog.ErrorContext(ctx, "Failed to close database service", "error", closeErr)
		}
	}()

	if initErr := dbSvc.Initialize(ctx); initErr != nil {
		return fmt.Errorf("init db: %w", initErr)
	}

	result, err := app.RotateMasterKey(ctx, cfg, dbSvc, cmd.Bool("generate"), cmd.Bool("force"))
	if err != nil {
		return cli.Exit("rotate-master-key failed: "+err.Error(), 1)
	}

	out := io.Writer(os.Stdout)
	if root := cmd.Root(); root != nil && root.Writer != nil {
		out = root.Writer
	}

	_, _ = fmt.Fprintf(out, "data keys re-wrapped: %d\ncurrent master key: %s\n",
		result.Rewrapped, result.NewFingerprint)

	if result.PreviousPath != "" {
		_, _ = fmt.Fprintf(out, "old master key %s kept in %s\n"+
			"Copy %s next to the database backups taken before this rotation, "+
			"and back up the new key file. The server deletes it once no data key needs it.\n",
			result.OldFingerprint, result.PreviousPath, result.PreviousPath)
	}

	for fingerprint, count := range result.Remaining {
		if fingerprint != result.NewFingerprint && count > 0 {
			_, _ = fmt.Fprintf(out, "data keys still wrapped by %s: %d\n", fingerprint, count)
		}
	}

	return nil
}

// flagSystem selects the system scope of `rotate-data-keys`.
const flagSystem = "system"

// rotateDataKeysCommand is `solidping rotate-data-keys` (spec 2026-12-20-04).
func rotateDataKeysCommand() *cli.Command {
	return &cli.Command{
		Name: "rotate-data-keys",
		Usage: "Generate new data keys and re-encrypt every sealed value under them " +
			"(for a leaked master key plus a leaked database dump)",
		Flags: []cli.Flag{
			&cli.StringFlag{Name: "org", Usage: "Rotate the data key of this organization (slug)"},
			&cli.BoolFlag{Name: flagSystem, Usage: "Rotate the system data key"},
			&cli.BoolFlag{Name: "all", Usage: "Rotate the system data key and every organization's"},
			&cli.BoolFlag{
				Name:  "force",
				Usage: "Do not wait for live direct-DB workers to understand data key ids",
			},
			&cli.DurationFlag{
				Name: "settle", Value: credentials.DEKCacheTTL + 2*time.Second,
				Usage: "How long to wait for the other processes to reload the new data key " +
					"before the previous one is dropped",
			},
		},
		Action: rotateDataKeys,
	}
}

// rotateDataKeys is `solidping rotate-data-keys` (spec 2026-12-20-04).
func rotateDataKeys(ctx context.Context, cmd *cli.Command) error {
	cfg, err := config.Load()
	if err != nil {
		slog.ErrorContext(ctx, "Failed to load configuration", "error", err)

		return err
	}

	setupLogger(cfg.LogLevel, cfg.LogFormat)

	dbSvc, err := openDB(ctx, cfg)
	if err != nil {
		return err
	}

	defer func() {
		if closeErr := dbSvc.Close(); closeErr != nil {
			slog.ErrorContext(ctx, "Failed to close database service", "error", closeErr)
		}
	}()

	if initErr := dbSvc.Initialize(ctx); initErr != nil {
		return fmt.Errorf("init db: %w", initErr)
	}

	scopes := app.DataKeyScopes{Org: cmd.String("org"), System: cmd.Bool(flagSystem), All: cmd.Bool("all")}

	// The other processes reload their data keys within a minute: wait for them
	// before the previous key is dropped.
	results, err := app.RotateDataKeys(ctx, cfg, dbSvc, scopes, cmd.Bool("force"), cmd.Duration("settle"))

	out := io.Writer(os.Stdout)
	if root := cmd.Root(); root != nil && root.Writer != nil {
		out = root.Writer
	}

	for _, result := range results {
		_, _ = fmt.Fprintf(out, "%s: data key %s -> %s, %d value(s) re-encrypted, previous key deleted: %t\n",
			result.Scope, result.OldID, result.NewID, result.Total(), result.PreviousDeleted)
	}

	if err != nil {
		return cli.Exit("rotate-data-keys failed: "+err.Error(), 1)
	}

	_, _ = fmt.Fprintln(out, "This only stops the old data keys from opening the current database: "+
		"change the secrets that were in a leaked dump at their source.")

	return nil
}

func openDB(ctx context.Context, cfg *config.Config) (db.Service, error) {
	guardMode := migrationguard.Mode(cfg.Database.MigrationGuardMode)

	switch cfg.Database.Type {
	case "postgres":
		return postgres.New(ctx, &postgres.Config{DSN: cfg.Database.URL, Embedded: false, GuardMode: guardMode})
	case "sqlite":
		return sqlite.New(ctx, sqlite.Config{DataDir: cfg.Database.Dir, InMemory: false, GuardMode: guardMode})
	case "sqlite-memory":
		return sqlite.New(ctx, sqlite.Config{InMemory: true, GuardMode: guardMode})
	default:
		return nil, cli.Exit("Unsupported database type: "+cfg.Database.Type, 1)
	}
}

func runMigrations(ctx context.Context, cfg *config.Config) error {
	var (
		svc db.Service
		err error
	)

	guardMode := migrationguard.Mode(cfg.Database.MigrationGuardMode)

	switch cfg.Database.Type {
	case "postgres":
		svc, err = postgres.New(ctx, &postgres.Config{
			DSN:       cfg.Database.URL,
			Embedded:  false,
			GuardMode: guardMode,
		})
	case "sqlite":
		svc, err = sqlite.New(ctx, sqlite.Config{
			DataDir:   cfg.Database.Dir,
			InMemory:  false,
			GuardMode: guardMode,
		})
	case "sqlite-memory":
		svc, err = sqlite.New(ctx, sqlite.Config{
			InMemory:  true,
			GuardMode: guardMode,
		})
	default:
		return cli.Exit("Unsupported database type: "+cfg.Database.Type, 1)
	}

	if err != nil {
		slog.ErrorContext(ctx, "Failed to create database service", "error", err, "type", cfg.Database.Type)
		return err
	}

	defer func() {
		if closeErr := svc.Close(); closeErr != nil {
			slog.ErrorContext(ctx, "Failed to close database service", "error", closeErr)
		}
	}()

	slog.InfoContext(ctx, "Running migrations...", "type", cfg.Database.Type)

	if err := svc.Initialize(ctx); err != nil {
		slog.ErrorContext(ctx, "Failed to run migrations", "error", err)
		return err
	}

	slog.InfoContext(ctx, "Migrations completed successfully", "type", cfg.Database.Type)

	return nil
}

// sealCommand is `solidping seal` (spec 2026-11-10-03): its logs go to stderr,
// stdout carries the sealedSecrets object.
func sealCommand() *cli.Command {
	cmd := spCli.SealCommand()
	cmd.Before = logToStderr

	return cmd
}

// signingKeysCommand is `solidping signing-keys list | rotate | revoke` (spec 2026-12-20-02).
func signingKeysCommand() *cli.Command {
	return &cli.Command{
		Name:  "signing-keys",
		Usage: "Manage the signing key rings (session and link keys)",
		Commands: []*cli.Command{
			{Name: "list", Usage: "List the signing keys (never their secrets)", Action: signingKeysList},
			{
				Name:  "rotate",
				Usage: "Make a new key the active one; the old key keeps verifying",
				Flags: []cli.Flag{&cli.StringFlag{
					Name:  "type",
					Usage: "Rotate only the session keys or only the link keys (default: both)",
				}},
				Action: signingKeysRotate,
			},
			{
				Name:      "revoke",
				Usage:     "Delete a key at once (after a leak): everything it signed stops working",
				ArgsUsage: "<kid>",
				Flags:     []cli.Flag{&cli.BoolFlag{Name: "yes", Usage: "Confirm the revocation"}},
				Action:    signingKeysRevoke,
			},
		},
	}
}

// withSigningKeyRing opens the database and the ring for one signing-keys command.
func withSigningKeyRing(
	ctx context.Context, cmd *cli.Command, run func(rings *signingring.Set, dbSvc db.Service, out io.Writer) error,
) error {
	cfg, err := config.Load()
	if err != nil {
		slog.ErrorContext(ctx, "Failed to load configuration", "error", err)

		return err
	}

	setupLogger(cfg.LogLevel, cfg.LogFormat)

	dbSvc, err := openDB(ctx, cfg)
	if err != nil {
		return err
	}

	defer func() {
		if closeErr := dbSvc.Close(); closeErr != nil {
			slog.ErrorContext(ctx, "Failed to close database service", "error", closeErr)
		}
	}()

	if initErr := dbSvc.Initialize(ctx); initErr != nil {
		return fmt.Errorf("init db: %w", initErr)
	}

	ring, err := app.OpenSigningKeyRing(cfg, dbSvc)
	if err != nil {
		return cli.Exit("signing-keys failed: "+err.Error(), 1)
	}

	out := io.Writer(os.Stdout)
	if root := cmd.Root(); root != nil && root.Writer != nil {
		out = root.Writer
	}

	return run(ring, dbSvc, out)
}

func signingKeysList(ctx context.Context, cmd *cli.Command) error {
	return withSigningKeyRing(ctx, cmd, func(rings *signingring.Set, _ db.Service, out io.Writer) error {
		keys, err := rings.List(ctx)
		if err != nil {
			return cli.Exit("signing-keys list failed: "+err.Error(), 1)
		}

		_, _ = fmt.Fprintf(out, "%-14s %-8s %-13s %-7s %-20s %-20s %s\n",
			"KID", "TYPE", "SOURCE", "ACTIVE", "CREATED", "RETIRED", "VERIFY UNTIL")

		for index := range keys {
			key := &keys[index]

			source := "generated"
			if key.Source != nil {
				source = *key.Source
			}

			_, _ = fmt.Fprintf(out, "%-14s %-8s %-13s %-7t %-20s %-20s %s\n",
				key.KID, key.Type, source, key.Active, key.CreatedAt.UTC().Format(time.DateTime),
				formatOptionalTime(key.RetiredAt), formatOptionalTime(key.VerifyUntil))
		}

		return nil
	})
}

func signingKeysRotate(ctx context.Context, cmd *cli.Command) error {
	var keyTypes []models.SigningKeyType
	if raw := cmd.String("type"); raw != "" {
		keyTypes = append(keyTypes, models.SigningKeyType(raw))
	}

	return withSigningKeyRing(ctx, cmd, func(rings *signingring.Set, dbSvc db.Service, out io.Writer) error {
		rotated, err := rings.Rotate(ctx, keyTypes...)
		for i := range rotated {
			key := &rotated[i]
			app.AuditSigningKeyCLI(ctx, dbSvc, models.EventTypeSigningKeyRotated, key.Type, key.KID)
			_, _ = fmt.Fprintf(out, "new active %s key: %s\n", key.Type, key.KID)
		}

		if err != nil {
			return cli.Exit("signing-keys rotate failed: "+err.Error(), 1)
		}

		_, _ = fmt.Fprintln(out, "The previous keys keep verifying what they signed until it expires.")

		return nil
	})
}

func signingKeysRevoke(ctx context.Context, cmd *cli.Command) error {
	kid := cmd.Args().First()
	if kid == "" {
		return cli.Exit("usage: solidping signing-keys revoke <kid> --yes", 1)
	}

	if !cmd.Bool("yes") {
		return cli.Exit("revoking "+kid+" deletes it at once: every session, link and signed URL it signed "+
			"stops working (revoking the active key creates a new one first). Run again with --yes.", 1)
	}

	return withSigningKeyRing(ctx, cmd, func(rings *signingring.Set, dbSvc db.Service, out io.Writer) error {
		keyType, err := rings.Revoke(ctx, kid)
		if err != nil {
			return cli.Exit("signing-keys revoke failed: "+err.Error(), 1)
		}

		app.AuditSigningKeyCLI(ctx, dbSvc, models.EventTypeSigningKeyRevoked, string(keyType), kid)
		_, _ = fmt.Fprintf(out, "%s key %s revoked\n", keyType, kid)

		return nil
	})
}

func formatOptionalTime(value *time.Time) string {
	if value == nil {
		return "-"
	}

	return value.UTC().Format(time.DateTime)
}
