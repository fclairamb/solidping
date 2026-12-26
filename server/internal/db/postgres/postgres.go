// Package postgres provides a PostgreSQL implementation of the db.Service interface.
//
//nolint:revive // Methods implement db.Service interface
package postgres

import (
	"context"
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
	"github.com/uptrace/bun/driver/pgdriver"
	"github.com/uptrace/bun/migrate"
	"golang.org/x/sync/errgroup"

	"github.com/fclairamb/solidping/server/internal/audit"
	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkfilter"
	"github.com/fclairamb/solidping/server/internal/checkworker/scheduling"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/dblock"
	"github.com/fclairamb/solidping/server/internal/db/migrationguard"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/postgres/embeddedpg"
	"github.com/fclairamb/solidping/server/internal/db/sloghook"
	"github.com/fclairamb/solidping/server/internal/prommetrics"
)

// backendLabel is the value used for the "backend" label on
// Postgres-flavored Prometheus metrics.
const backendLabel = "postgres"

// runModeTest is the RunMode value that permits a destructive database
// reset (alongside runModeDemo) and, for embedded-Postgres tests in this
// package, selects the test-oriented startup path.
const runModeTest = "test"

// runModeDemo is the RunMode value that permits a destructive database
// reset alongside runModeTest.
const runModeDemo = "demo"

//go:embed migrations/*.sql
var migrationsFS embed.FS

// errResourceNotInSection signals that a status-page reorder request referenced
// a resource UID that is not part of the targeted section.
var errResourceNotInSection = errors.New("resource not in section")

// errSectionNotInPage signals that a status-page section reorder request
// referenced a section UID that is not part of the targeted page.
var errSectionNotInPage = errors.New("section not in status page")

// Config holds PostgreSQL connection configuration.
type Config struct {
	// DSN is the PostgreSQL connection string (used when not using embedded)
	DSN string

	// Embedded configuration (for testing)
	Embedded bool
	Port     uint32

	// LogSQL enables SQL query logging using slog
	LogSQL bool

	// RunMode is the run mode (test, demo, etc.)
	RunMode string

	// Reset drops all tables before running migrations (only for test/demo run modes)
	Reset bool

	// GuardMode controls the migration guard's behavior on a checksum
	// mismatch: migrationguard.ModeStrict (default, fails boot) or
	// migrationguard.ModeWarn (logs and continues). The zero value behaves as
	// ModeStrict. Not threaded through the Embedded branch's positional
	// NewEmbedded — New sets it on the returned Service afterward instead, so
	// NewEmbedded's signature (and its other test callers) stays unchanged.
	GuardMode migrationguard.Mode

	// Connection-pool bounds. Zero values leave database/sql's defaults
	// (MaxOpenConns unlimited, MaxIdleConns 2, no lifetime), so an unset config
	// behaves exactly as before.
	MaxOpenConns    int
	MaxIdleConns    int
	ConnMaxLifetime time.Duration
	// ConnMaxIdleTime reaps connections that have sat idle this long, even if
	// MaxIdleConns hasn't been reached. Without it, a quiet fleet pins
	// MaxIdleConns × replica-count connections against the Postgres role's
	// rolconnlimit indefinitely. See spec 2026-07-05-09 (D2).
	ConnMaxIdleTime time.Duration
	// ReadTimeout is pgdriver's socket read timeout. 0 keeps the driver
	// default (10 s).
	ReadTimeout time.Duration

	// SlowQueryThreshold logs a successful query at WARN once it takes at
	// least this long (see internal/db/sloghook). 0 disables slow-query
	// logging.
	SlowQueryThreshold time.Duration
}

// applyPoolLimits bounds the connection pool. Left unbounded, a burst can open
// arbitrarily many Postgres connections, each consuming client- and server-side
// memory; the cap trades a little queueing for a predictable ceiling.
func applyPoolLimits(sqldb *sql.DB, cfg *Config) {
	if cfg.MaxOpenConns > 0 {
		sqldb.SetMaxOpenConns(cfg.MaxOpenConns)
	}
	if cfg.MaxIdleConns > 0 {
		sqldb.SetMaxIdleConns(cfg.MaxIdleConns)
	}
	if cfg.ConnMaxLifetime > 0 {
		sqldb.SetConnMaxLifetime(cfg.ConnMaxLifetime)
	}
	if cfg.ConnMaxIdleTime > 0 {
		sqldb.SetConnMaxIdleTime(cfg.ConnMaxIdleTime)
	}
}

// checkRoleConnLimitHeadroom warns, once at startup, when this process's
// MaxOpenConns alone is enough to exhaust the connecting role's
// rolconnlimit — before any other process sharing the role (other replicas,
// migrations, a debugging session, a rolling-deploy surge pod) opens even one
// connection. rolconnlimit <= 0 means unlimited, so no warning is possible or
// needed. A single process cannot know the fleet size, so this is a signal,
// not a hard failure: any query error (including permission errors on
// pg_roles/pg_stat_activity, which some managed Postgres setups restrict) is
// swallowed silently — this must never fail startup. See spec 2026-07-05-09
// (D3).
func checkRoleConnLimitHeadroom(ctx context.Context, bunDB *bun.DB, maxOpenConns int) {
	if maxOpenConns <= 0 {
		return // Unbounded pool: nothing to compare against rolconnlimit.
	}

	var rolConnLimit int
	if err := bunDB.NewSelect().
		ColumnExpr("rolconnlimit").
		TableExpr("pg_roles").
		Where("rolname = current_user").
		Scan(ctx, &rolConnLimit); err != nil {
		return // Permission error or transient failure: skip silently.
	}

	if rolConnLimit <= 0 || maxOpenConns < rolConnLimit {
		return // Unlimited role, or this process's ceiling fits comfortably.
	}

	var currentUsage int
	if err := bunDB.NewSelect().
		ColumnExpr("count(*)").
		TableExpr("pg_stat_activity").
		Where("usename = current_user").
		Scan(ctx, &currentUsage); err != nil {
		return // Same fallback: never block startup on this diagnostic.
	}

	slog.WarnContext(ctx, roleConnLimitHeadroomWarning,
		"maxOpenConns", maxOpenConns,
		"rolConnLimit", rolConnLimit,
		"currentUsage", currentUsage,
		"hint", "rolconnlimit must cover every process sharing this role "+
			"(API pods + region workers + migrations + rolling-deploy surge pods) plus operator headroom")
}

// Service implements db.Service for PostgreSQL.
type Service struct {
	db        *bun.DB
	embedded  *embeddedpg.Instance
	reset     bool   // Reset database before migrations
	runMode   string // Run mode (test, demo, etc.)
	guardMode migrationguard.Mode

	// migrations overrides the embedded migration files (same-package tests only).
	migrations fs.FS

	// compactFailpoint, when non-nil, is invoked inside CompactResults after the
	// rollup upsert and before the source delete. It exists only so same-package
	// tests can prove the transaction rolls the upsert back when a later step
	// fails; production never sets it.
	compactFailpoint func(context.Context) error
}

// roleConnLimitHeadroomWarning is logged once at startup when the configured
// pool ceiling for this process alone can already exhaust the shared Postgres
// role's connection limit. See checkRoleConnLimitHeadroom.
const roleConnLimitHeadroomWarning = "Postgres role connection limit may be too low for this pool size"

// Compile-time assertion that Service implements db.Service.
var _ db.Service = (*Service)(nil)

// New creates a new PostgreSQL service with an external database.
func New(ctx context.Context, cfg *Config) (*Service, error) {
	if cfg.Embedded {
		// Only the Postgres test suites reach this branch: the
		// postgres-embedded database type was removed from the server.
		//
		// cfg's pool fields (MaxOpenConns, MaxIdleConns, ConnMaxLifetime,
		// ConnMaxIdleTime) are ignored on this branch ON PURPOSE: NewEmbedded
		// applies its own fixed, conservative bound (see applyPoolLimits call
		// there) sized against the embedded Postgres server's own
		// max_connections=10, which this same process also starts and
		// controls. That ceiling, not whatever a caller happened to set on
		// Config, is the binding constraint — honoring a larger
		// cfg.MaxOpenConns here would just reopen the 53300 "too many clients
		// already" failure the fixed bound exists to prevent. Raising
		// embedded throughput requires raising both the client pool bound
		// (NewEmbedded's applyPoolLimits call) and the server's
		// max_connections together; changing only one reintroduces the bug in
		// one direction or the other. So silently dropping cfg's pool fields
		// is intentional rather than an oversight. (It used to be an
		// oversight: see spec 2026-09-04-04, including its amendment — this
		// is a real production code path, not test-only.)
		suite := cfg.RunMode
		if suite == "" {
			suite = "app"
		}

		svc, err := NewEmbedded(ctx, suite, cfg.Port, cfg.LogSQL, cfg.RunMode, cfg.Reset, cfg.SlowQueryThreshold)
		if err != nil {
			return nil, err
		}

		// NewEmbedded's signature is shared with several test callers that
		// all want the strict default, so GuardMode travels via the returned
		// Service instead of an extra positional parameter.
		svc.guardMode = cfg.GuardMode

		return svc, nil
	}

	if SocketOverridesAuthorityHost(cfg.DSN) {
		// pg_hba.conf matches `local` and `host` connections differently: say
		// which one this DSN gets rather than switching silently.
		slog.InfoContext(ctx, "Postgres DSN has both a host and a host= socket parameter: connecting via the Unix socket")
	}

	installDriverLogger()

	opts := []pgdriver.Option{pgdriver.WithDSN(DriverDSN(cfg.DSN))}
	if cfg.ReadTimeout > 0 {
		opts = append(opts, pgdriver.WithReadTimeout(cfg.ReadTimeout))
	}

	sqldb := sql.OpenDB(pgdriver.NewConnector(opts...))
	applyPoolLimits(sqldb, cfg)
	bunDB := bun.NewDB(sqldb, pgdialect.New())

	// Query hook is always installed: it emits Prometheus histograms
	// (solidping_db_query_duration_seconds) regardless of cfg.LogSQL.
	bunDB.AddQueryHook(sloghook.New(cfg.LogSQL, backendLabel, cfg.SlowQueryThreshold))

	// Expose connection-pool stats via /metrics. Idempotent per backend.
	prommetrics.RegisterDB(sqldb, backendLabel)

	// Startup-only headroom check (D3, spec 2026-07-05-09): warn if this
	// process's pool ceiling alone can exhaust the role's connection limit.
	// Best-effort — never fails startup.
	checkRoleConnLimitHeadroom(ctx, bunDB, cfg.MaxOpenConns)

	return &Service{
		db:        bunDB,
		reset:     cfg.Reset,
		runMode:   cfg.RunMode,
		guardMode: cfg.GuardMode,
	}, nil
}

// NewEmbedded creates a new PostgreSQL service with an embedded server (for
// testing). suite labels the embedded-postgres data directory for debugging
// (e.g. "test", "notifier") — the directory itself, its owner marker, the
// startup sweep, and the parent-death watchdog are all owned by the
// embeddedpg package; callers no longer manage their own data directory.
// embeddedReadTimeout bounds how long NewEmbedded's connections wait for a
// reply from the local embedded server (see the comment at its use).
const embeddedReadTimeout = time.Minute

func NewEmbedded(
	_ context.Context, suite string, port uint32, logSQL bool, runMode string, reset bool,
	slowQueryThreshold time.Duration,
) (*Service, error) {
	// contextcheck: the watchdog subprocess embeddedpg.Start spawns is
	// intentionally detached from any request/caller context — it must
	// outlive it.
	inst, err := embeddedpg.Start(&embeddedpg.Options{ //nolint:contextcheck
		Suite: suite,
		Port:  port,
		StartParameters: map[string]string{
			"dynamic_shared_memory_type": "posix",
			"shared_buffers":             "128kB",
			"max_connections":            "10",
		},
	})
	if err != nil {
		return nil, fmt.Errorf("failed to start embedded postgres: %w", err)
	}

	// Wait for server to be ready
	time.Sleep(1 * time.Second)

	// pgdriver's default 10 s read timeout is a network guard; this server is a
	// local child process, so a slow answer means a loaded machine, not a lost
	// peer. The Postgres test layer runs packages concurrently, and an EXPLAIN
	// ANALYZE that takes 10 s alone crossed that line under load and failed
	// with "i/o timeout" (2026-10-11).
	installDriverLogger()

	sqldb := sql.OpenDB(pgdriver.NewConnector(
		pgdriver.WithDSN(inst.DSN()),
		pgdriver.WithReadTimeout(embeddedReadTimeout),
	))

	// Bound the pool by default: the embedded server above is started with
	// max_connections=10, three of which Postgres reserves for superusers,
	// leaving 7 available. Left unbounded (database/sql's default is
	// unlimited), a 50-goroutine concurrency test asks for ~50 backends and
	// everything past the 7th is refused with `53300 sorry, too many clients
	// already` — a test-infrastructure failure that reads exactly like a
	// product bug (spec 2026-09-04-04). Reuse applyPoolLimits, the same
	// function the non-embedded New path uses, so there is exactly one place
	// that bounds a pool. NewEmbedded's positional signature is shared by many
	// callers and intentionally not widened for this — the default lives here
	// instead of another parameter; a caller needing a different bound can
	// still call sqldb.SetMaxOpenConns via the returned Service's DB().
	applyPoolLimits(sqldb, &Config{MaxOpenConns: 5, MaxIdleConns: 2})

	bunDB := bun.NewDB(sqldb, pgdialect.New())

	// Query hook is always installed for metrics; verbose slog logging is opt-in.
	bunDB.AddQueryHook(sloghook.New(logSQL, backendLabel, slowQueryThreshold))

	// Expose connection-pool stats via /metrics. Idempotent per backend.
	prommetrics.RegisterDB(sqldb, backendLabel)

	return &Service{
		db:       bunDB,
		embedded: inst,
		reset:    reset,
		runMode:  runMode,
	}, nil
}

// Initialize sets up the database schema using migrations.
func (s *Service) Initialize(ctx context.Context) error {
	// Reset database if requested and in test/demo mode
	if s.reset && (s.runMode == runModeTest || s.runMode == runModeDemo) {
		if err := s.resetDatabase(ctx); err != nil {
			return fmt.Errorf("failed to reset database: %w", err)
		}
	}

	migrations := migrate.NewMigrations()
	if err := migrations.Discover(s.migrationFS()); err != nil {
		return fmt.Errorf("failed to discover migrations: %w", err)
	}

	guard, err := newMigrationGuard(s.db, s.migrationFS())
	if err != nil {
		return err
	}

	// Mark a migration applied only once it succeeded (spec 2026-10-13-01). A
	// migration that failed half way is retried on the next boot; statements
	// that already ran may then fail with "already exists", a loud startup error
	// naming the migration instead of a silently missing column.
	migrator := migrate.NewMigrator(s.db, migrations, migrate.WithMarkAppliedOnSuccess(true))
	if initErr := migrator.Init(ctx); initErr != nil {
		return fmt.Errorf("failed to init migrator: %w", initErr)
	}

	// Verify (and, on a database that predates the guard, backfill) what is
	// already applied BEFORE migrating: a migration rewritten after it was
	// applied must fail the boot, not be silently skipped (spec 2026-08-18-02).
	mismatches, err := guard.Reconcile(ctx, s.guardMode)
	if err != nil {
		return err
	}

	if applyErr := s.guardMode.Apply(mismatches); applyErr != nil {
		return applyErr
	}

	migrationguard.LogMismatches(ctx, mismatches)

	if _, migrateErr := migrator.Migrate(ctx); migrateErr != nil {
		return fmt.Errorf("failed to run migrations: %w", migrateErr)
	}

	// Data half of 024's hash-user-tokens section; idempotent, and must run
	// before anything reads or writes user_tokens (spec 2026-09-25-23).
	if _, hashErr := db.HashPlaintextUserTokens(ctx, s.db); hashErr != nil {
		return hashErr
	}

	// Data half of the hash-tokens-at-rest work (issue #1641): subscriber
	// confirm/unsubscribe tokens and iCal feed secrets. Idempotent, same
	// contract as above.
	if _, hashErr := db.HashPlaintextPresentedTokens(ctx, s.db); hashErr != nil {
		return hashErr
	}

	// Record what this boot just applied.
	mismatches, err = guard.Reconcile(ctx, s.guardMode)
	if err != nil {
		return err
	}

	if applyErr := s.guardMode.Apply(mismatches); applyErr != nil {
		return applyErr
	}

	return nil
}

// newMigrationGuard builds the checksum guard over the embedded SQL migrations.
func newMigrationGuard(db *bun.DB, fsys fs.FS) (*migrationguard.Guard, error) {
	expected, err := migrationguard.Checksums(fsys, "migrations")
	if err != nil {
		return nil, fmt.Errorf("failed to checksum migrations: %w", err)
	}

	return migrationguard.New(db, expected).WithSuperseded(supersededMigrations()...), nil
}

// supersededMigrations lists released migration files that were edited after
// they shipped. v0.38.4 carried a 027 with the 028 sections appended to it.
func supersededMigrations() []migrationguard.Superseded {
	return []migrationguard.Superseded{
		{Name: "027", Checksum: "7e1a1bc2901cc6f1cd971bd0ac64e2724bfdcd366cad96a6b80483eb4ea0dd1a", Covers: []string{"028"}},
	}
}

// migrationFS returns the migration files: the embedded ones, or a test override.
func (s *Service) migrationFS() fs.FS {
	if s.migrations != nil {
		return s.migrations
	}

	return migrationsFS
}

// RepairMigrationChecksums re-records checksums for every applied migration
// this binary ships — inserting a missing row or updating a drifted one to
// the current file checksum — without running any migration. Used by the
// `solidping migrate repair` CLI command; see internal/db/migrationguard.
func (s *Service) RepairMigrationChecksums(ctx context.Context) ([]migrationguard.RepairResult, error) {
	guard, err := newMigrationGuard(s.db, s.migrationFS())
	if err != nil {
		return nil, err
	}

	return guard.Repair(ctx)
}

// resetDatabase drops all tables in the database.
func (s *Service) resetDatabase(ctx context.Context) error {
	slog.InfoContext(ctx, "Resetting PostgreSQL database: dropping all tables")

	// Drop all tables in the public schema
	_, err := s.db.ExecContext(ctx, `
		DO $$ DECLARE
			r RECORD;
		BEGIN
			FOR r IN (SELECT tablename FROM pg_tables WHERE schemaname = 'public') LOOP
				EXECUTE 'DROP TABLE IF EXISTS ' || quote_ident(r.tablename) || ' CASCADE';
			END LOOP;
		END $$;
	`)
	if err != nil {
		return fmt.Errorf("failed to drop tables: %w", err)
	}

	slog.InfoContext(ctx, "Database reset complete")

	return nil
}

// DB returns the underlying bun.DB instance.
func (s *Service) DB() *bun.DB {
	return s.db
}

// Close closes the database connection and stops embedded server if running.
func (s *Service) Close() error {
	if err := s.db.Close(); err != nil {
		return err
	}

	if s.embedded != nil {
		return s.embedded.Stop()
	}

	return nil
}

// Organization operations

// CreateOrganization inserts an organization and releases any rename alias
// still holding its slug.
//
// The release lives here, at the single choke point every creation path goes
// through (the API, and every connector's zero-member bootstrap), rather than
// in one caller: a slug held only as an alias is claimable, and once claimed it
// must never resolve to the renamed organization again — not even later, if the
// claiming organization is itself deleted (spec 2026-08-08-12).
func (s *Service) CreateOrganization(ctx context.Context, org *models.Organization) error {
	if _, err := s.db.NewInsert().Model(org).Exec(ctx); err != nil {
		return err
	}

	return s.ReleaseOrganizationPreviousSlug(ctx, org.Slug)
}

func (s *Service) GetOrganization(ctx context.Context, uid string) (*models.Organization, error) {
	org := new(models.Organization)

	err := s.db.NewSelect().
		Model(org).
		Where("uid = ?", uid).
		Where("deleted_at IS NULL").
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return org, nil
}

func (s *Service) GetOrganizationBySlug(ctx context.Context, slug string) (*models.Organization, error) {
	org := new(models.Organization)

	err := s.db.NewSelect().
		Model(org).
		Where("slug = ?", slug).
		Where("deleted_at IS NULL").
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return org, nil
}

func (s *Service) ListOrganizations(ctx context.Context) ([]*models.Organization, error) {
	var orgs []*models.Organization

	err := s.db.NewSelect().
		Model(&orgs).
		Where("deleted_at IS NULL").
		Order("created_at DESC").
		Scan(ctx)

	return orgs, err
}

func (s *Service) UpdateOrganization(ctx context.Context, uid string, update models.OrganizationUpdate) error {
	if update.Slug == nil {
		return s.updateOrganization(ctx, s.db, uid, update)
	}

	// A slug change takes the references to the organization's templates
	// along, in the same transaction (spec 2026-12-17-30).
	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := db.FollowOrganizationRename(ctx, tx, uid, *update.Slug); err != nil {
			return err
		}

		return s.updateOrganization(ctx, tx, uid, update)
	})
	if err != nil {
		return err
	}

	// Same rule as CreateOrganization: an organization now living on this slug
	// outranks any alias that still held it.
	return s.ReleaseOrganizationPreviousSlug(ctx, *update.Slug)
}

func (s *Service) updateOrganization(
	ctx context.Context, idb bun.IDB, uid string, update models.OrganizationUpdate,
) error {
	query := idb.NewUpdate().
		Model((*models.Organization)(nil)).
		Where("uid = ?", uid).
		Where("deleted_at IS NULL").
		Set("updated_at = ?", time.Now())

	if update.Slug != nil {
		query = query.Set("slug = ?", *update.Slug)
	}

	if update.Name != nil {
		query = query.Set("name = ?", *update.Name)
	}

	switch {
	case update.ClearDefaultEscalationPolicyUID:
		query = query.Set("default_escalation_policy_uid = NULL")
	case update.DefaultEscalationPolicyUID != nil:
		query = query.Set("default_escalation_policy_uid = ?", *update.DefaultEscalationPolicyUID)
	}

	switch {
	case update.ClearLogoURL:
		query = query.Set("logo_url = NULL")
	case update.LogoURL != nil:
		query = query.Set("logo_url = ?", *update.LogoURL)
	}

	switch {
	case update.ClearLogoFileUID:
		query = query.Set("logo_file_uid = NULL")
	case update.LogoFileUID != nil:
		query = query.Set("logo_file_uid = ?", *update.LogoFileUID)
	}

	_, err := query.Exec(ctx)

	return err
}

func (s *Service) DeleteOrganization(ctx context.Context, uid string) error {
	_, err := s.db.NewUpdate().
		Model((*models.Organization)(nil)).
		Where("uid = ?", uid).
		Set("deleted_at = ?", time.Now()).
		Exec(ctx)
	if err != nil {
		return err
	}

	// Report schedules of a deleted organization would only be orphans.
	_, err = s.db.NewUpdate().
		Model((*models.ReportSchedule)(nil)).
		Where("organization_uid = ?", uid).
		Where("deleted_at IS NULL").
		Set("enabled = ?", false).
		Set("updated_at = ?", time.Now()).
		Exec(ctx)
	if err != nil {
		return err
	}

	// SLO burn-rate policies of a deleted organization would stay in the
	// instance-wide evaluation queue forever, taking batch slots from live orgs.
	_, err = s.db.NewUpdate().
		Model((*models.SLOAlertPolicy)(nil)).
		Where("organization_uid = ?", uid).
		Where("enabled = ?", true).
		Set("enabled = ?", false).
		Set("updated_at = ?", time.Now()).
		Exec(ctx)

	return err
}

// AddOrganizationPreviousSlug records a slug an organization has just renamed
// away from. Any live alias already holding that slug is released first: the
// partial unique index allows a single live alias per slug, and the newest
// claim is the truthful one.
func (s *Service) AddOrganizationPreviousSlug(ctx context.Context, orgUID, slug string) error {
	if err := s.ReleaseOrganizationPreviousSlug(ctx, slug); err != nil {
		return err
	}

	alias := models.NewOrganizationPreviousSlug(orgUID, slug)

	_, err := s.db.NewInsert().Model(alias).Exec(ctx)

	return err
}

// GetOrganizationByPreviousSlug resolves a rename alias to its organization.
//
// It deliberately delegates the second hop to GetOrganization, which filters
// `deleted_at IS NULL`: a soft-deleted organization must never be reachable
// through its previous slug (spec 2026-08-08-11 — a deleted org's slug 404s
// immediately, with no alias, tombstone or redirect).
//
// Callers must try GetOrganizationBySlug FIRST; a live org always wins over an
// alias.
func (s *Service) GetOrganizationByPreviousSlug(ctx context.Context, slug string) (*models.Organization, error) {
	alias := new(models.OrganizationPreviousSlug)

	err := s.db.NewSelect().
		Model(alias).
		Where("slug = ?", slug).
		Where("deleted_at IS NULL").
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return s.GetOrganization(ctx, alias.OrganizationUID)
}

// ReleaseOrganizationPreviousSlug drops every live alias on a slug, whichever
// org holds it. Called when a slug is claimed by a real organization (creation
// or rename) so an alias can never resolve across tenants once reclaimed.
func (s *Service) ReleaseOrganizationPreviousSlug(ctx context.Context, slug string) error {
	_, err := s.db.NewUpdate().
		Model((*models.OrganizationPreviousSlug)(nil)).
		Where("slug = ?", slug).
		Where("deleted_at IS NULL").
		Set("deleted_at = ?", time.Now()).
		Exec(ctx)

	return err
}

// ReleaseOrganizationPreviousSlugsForOrg drops every alias of an organization.
// Used on org deletion so nothing of the deleted org keeps holding slugs.
func (s *Service) ReleaseOrganizationPreviousSlugsForOrg(ctx context.Context, orgUID string) error {
	_, err := s.db.NewUpdate().
		Model((*models.OrganizationPreviousSlug)(nil)).
		Where("organization_uid = ?", orgUID).
		Where("deleted_at IS NULL").
		Set("deleted_at = ?", time.Now()).
		Exec(ctx)

	return err
}

// ListOrganizationPreviousSlugs returns an organization's live aliases, newest
// first.
func (s *Service) ListOrganizationPreviousSlugs(
	ctx context.Context, orgUID string,
) ([]*models.OrganizationPreviousSlug, error) {
	var aliases []*models.OrganizationPreviousSlug

	err := s.db.NewSelect().
		Model(&aliases).
		Where("organization_uid = ?", orgUID).
		Where("deleted_at IS NULL").
		Order("created_at DESC").
		Scan(ctx)

	return aliases, err
}

// OrganizationProvider operations

func (s *Service) CreateOrganizationProvider(ctx context.Context, provider *models.OrganizationProvider) error {
	_, err := s.db.NewInsert().Model(provider).Exec(ctx)
	return err
}

func (s *Service) GetOrganizationProvider(ctx context.Context, uid string) (*models.OrganizationProvider, error) {
	provider := new(models.OrganizationProvider)

	err := s.db.NewSelect().
		Model(provider).
		Where("uid = ?", uid).
		Where("deleted_at IS NULL").
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return provider, nil
}

func (s *Service) GetOrganizationProviderByProviderID(
	ctx context.Context, providerType models.ProviderType, providerID string,
) (*models.OrganizationProvider, error) {
	provider := new(models.OrganizationProvider)

	err := s.db.NewSelect().
		Model(provider).
		Where("provider_type = ?", providerType).
		Where("provider_id = ?", providerID).
		Where("deleted_at IS NULL").
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return provider, nil
}

func (s *Service) ListOrganizationProviders(
	ctx context.Context, orgUID string,
) ([]*models.OrganizationProvider, error) {
	var providers []*models.OrganizationProvider

	err := s.db.NewSelect().
		Model(&providers).
		Where("organization_uid = ?", orgUID).
		Where("deleted_at IS NULL").
		Order("created_at DESC").
		Scan(ctx)

	return providers, err
}

// CountDanglingOrganizationProviders counts live organization_providers rows
// pointing at an organization that no longer resolves. Soft-deleting an org
// does not cascade to its links, so such a row keeps winning the partial unique
// lookup on (provider_type, provider_id) and blocks every later SSO login and
// app install for that workspace/guild until it is healed.
func (s *Service) CountDanglingOrganizationProviders(ctx context.Context) (int, error) {
	liveOrgs := s.db.NewSelect().
		Model((*models.Organization)(nil)).
		Column("uid").
		Where("deleted_at IS NULL")

	count, err := s.db.NewSelect().
		Model((*models.OrganizationProvider)(nil)).
		Where("deleted_at IS NULL").
		Where("organization_uid NOT IN (?)", liveOrgs).
		Count(ctx)
	if err != nil {
		return 0, err
	}

	return count, nil
}

func (s *Service) UpdateOrganizationProvider(
	ctx context.Context, uid string, update models.OrganizationProviderUpdate,
) error {
	query := s.db.NewUpdate().
		Model((*models.OrganizationProvider)(nil)).
		Where("uid = ?", uid).
		Where("deleted_at IS NULL").
		Set("updated_at = ?", time.Now())

	if update.ProviderName != nil {
		query = query.Set("provider_name = ?", *update.ProviderName)
	}

	if update.Metadata != nil {
		query = query.Set("metadata = ?", *update.Metadata)
	}

	_, err := query.Exec(ctx)

	return err
}

func (s *Service) DeleteOrganizationProvider(ctx context.Context, uid string) error {
	_, err := s.db.NewUpdate().
		Model((*models.OrganizationProvider)(nil)).
		Where("uid = ?", uid).
		Set("deleted_at = ?", time.Now()).
		Exec(ctx)

	return err
}

// User operations

func (s *Service) CreateUser(ctx context.Context, user *models.User) error {
	_, err := s.db.NewInsert().Model(user).Exec(ctx)
	return err
}

func (s *Service) GetUser(ctx context.Context, uid string) (*models.User, error) {
	user := new(models.User)

	err := s.db.NewSelect().
		Model(user).
		Where("uid = ?", uid).
		Where("deleted_at IS NULL").
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return user, nil
}

func (s *Service) GetUserByEmail(ctx context.Context, email string) (*models.User, error) {
	user := new(models.User)

	err := s.db.NewSelect().
		Model(user).
		Where("lower(email) = lower(?)", email).
		Where("deleted_at IS NULL").
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return user, nil
}

// GetUserByUsername finds a live user by sign-in name. Names are stored
// lowercase, so the typed value is lowered and compared as is.
func (s *Service) GetUserByUsername(ctx context.Context, username string) (*models.User, error) {
	user := new(models.User)

	err := s.db.NewSelect().
		Model(user).
		Where("username = ?", strings.ToLower(username)).
		Where("deleted_at IS NULL").
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return user, nil
}

func (s *Service) ListUsers(ctx context.Context) ([]*models.User, error) {
	var users []*models.User

	err := s.db.NewSelect().
		Model(&users).
		Where("deleted_at IS NULL").
		Order("created_at DESC").
		Scan(ctx)

	return users, err
}

// setUsername applies the username half of a UserUpdate. The name is always
// stored lowercase.
func setUsername(query *bun.UpdateQuery, update *models.UserUpdate) *bun.UpdateQuery {
	switch {
	case update.ClearUsername:
		return query.Set("username = NULL")
	case update.Username != nil:
		return query.Set("username = ?", strings.ToLower(*update.Username))
	default:
		return query
	}
}

// setSuperAdminSource applies the super_admin_source half of a UserUpdate.
func setSuperAdminSource(query *bun.UpdateQuery, update *models.UserUpdate) *bun.UpdateQuery {
	if update.ClearSuperAdminSource {
		return query.Set("super_admin_source = NULL")
	}

	if update.SuperAdminSource != nil {
		return query.Set("super_admin_source = ?", *update.SuperAdminSource)
	}

	return query
}

// CountSuperAdmins counts the live super admins.
func (s *Service) CountSuperAdmins(ctx context.Context) (int, error) {
	return s.db.NewSelect().
		Model((*models.User)(nil)).
		Where("deleted_at IS NULL").
		Where("super_admin = ?", true).
		Count(ctx)
}

// SearchUsers pages the global user directory (super-admin only). Query, when
// non-empty, matches a case-insensitive substring on email OR name; `%` and
// `_` in Query are escaped so they are matched literally, never as SQL LIKE
// wildcards. The existing users_email_idx (on lower(email)) cannot serve a
// leading-wildcard scan, which is an accepted trade-off at this scale.
func (s *Service) SearchUsers(
	ctx context.Context, filter models.UserSearchFilter,
) ([]*models.User, int, error) {
	var users []*models.User

	query := s.db.NewSelect().
		Model(&users).
		Where("deleted_at IS NULL")

	if filter.Query != "" {
		pattern := "%" + escapeLikePrefix(strings.ToLower(filter.Query)) + "%"
		query = query.Where(
			"(lower(email) LIKE ? ESCAPE '\\' OR lower(name) LIKE ? ESCAPE '\\' OR username LIKE ? ESCAPE '\\')",
			pattern, pattern, pattern)
	}

	total, err := query.Count(ctx)
	if err != nil {
		return nil, 0, err
	}

	query = query.Order("created_at DESC", "uid ASC")

	if filter.Limit > 0 {
		query = query.Limit(filter.Limit)
	}

	if filter.Offset > 0 {
		query = query.Offset(filter.Offset)
	}

	if err := query.Scan(ctx); err != nil {
		return nil, 0, err
	}

	if users == nil {
		users = []*models.User{}
	}

	return users, total, nil
}

func (s *Service) UpdateUser(ctx context.Context, uid string, update *models.UserUpdate) error {
	query := s.db.NewUpdate().
		Model((*models.User)(nil)).
		Where("uid = ?", uid).
		Where("deleted_at IS NULL").
		Set("updated_at = ?", time.Now())

	if update.Email != nil {
		query = query.Set("email = ?", *update.Email)
	}

	if update.Name != nil {
		query = query.Set("name = ?", *update.Name)
	}

	if update.AvatarURL != nil {
		query = query.Set("avatar_url = ?", *update.AvatarURL)
	}

	if update.PasswordHash != nil {
		query = query.Set("password_hash = ?", *update.PasswordHash)
	}

	if update.ClearEmailVerifiedAt {
		query = query.Set("email_verified_at = NULL")
	} else if update.EmailVerifiedAt != nil {
		query = query.Set("email_verified_at = ?", *update.EmailVerifiedAt)
	}

	if update.SuperAdmin != nil {
		query = query.Set("super_admin = ?", *update.SuperAdmin)
	}

	query = setUsername(query, update)
	query = setSuperAdminSource(query, update)

	if update.TOTPSecret != nil {
		query = query.Set("totp_secret = ?", *update.TOTPSecret)
	}

	if update.TOTPEnabled != nil {
		query = query.Set("totp_enabled = ?", *update.TOTPEnabled)
	}

	if update.MustChangePassword != nil {
		query = query.Set("must_change_password = ?", *update.MustChangePassword)
	}

	if update.Demo != nil {
		query = query.Set("demo = ?", *update.Demo)
	}

	query, err := setUserJSONColumns(query, update)
	if err != nil {
		return err
	}

	if update.LastActiveAt != nil {
		query = query.Set("last_active_at = ?", *update.LastActiveAt)
	}

	_, err = query.Exec(ctx)

	return err
}

// setUserJSONColumns adds the JSON-column assignments of a user update.
func setUserJSONColumns(query *bun.UpdateQuery, update *models.UserUpdate) (*bun.UpdateQuery, error) {
	if update.TOTPRecoveryCodes != nil {
		codesJSON, err := json.Marshal(*update.TOTPRecoveryCodes)
		if err != nil {
			return nil, fmt.Errorf("failed to marshal recovery codes: %w", err)
		}

		query = query.Set("totp_recovery_codes = ?::jsonb", string(codesJSON))
	}

	if update.Preferences == nil {
		return query, nil
	}

	if update.Preferences.IsEmpty() {
		return query.Set("preferences = NULL"), nil
	}

	prefsJSON, err := json.Marshal(update.Preferences)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal preferences: %w", err)
	}

	return query.Set("preferences = ?::jsonb", string(prefsJSON)), nil
}

// ListOrganizationsDeletedBefore returns soft-deleted organizations past their grace period.
func (s *Service) ListOrganizationsDeletedBefore(
	ctx context.Context, before time.Time, limit int,
) ([]*models.Organization, error) {
	return db.ListOrganizationsDeletedBefore(ctx, s.db, before, limit)
}

// PurgeOrganization hard-deletes a soft-deleted organization. See db.PurgeOrganization.
func (s *Service) PurgeOrganization(ctx context.Context, orgUID string) error {
	return db.PurgeOrganization(ctx, s.db, orgUID)
}

// ListOrganizationFilesForPurge pages through every file row of an org. See
// db.ListOrganizationFilesForPurge.
func (s *Service) ListOrganizationFilesForPurge(
	ctx context.Context, orgUID, afterUID string, limit int,
) ([]*models.File, error) {
	return db.ListOrganizationFilesForPurge(ctx, s.db, orgUID, afterUID, limit)
}

// AnonymizeUser erases a deleted account's personal data. See db.AnonymizeUser.
func (s *Service) AnonymizeUser(ctx context.Context, uid string, now time.Time) error {
	return db.AnonymizeUser(ctx, s.db, uid, now)
}

func (s *Service) DeleteUser(ctx context.Context, uid string) error {
	_, err := s.db.NewUpdate().
		Model((*models.User)(nil)).
		Where("uid = ?", uid).
		Set("deleted_at = ?", time.Now()).
		Exec(ctx)

	return err
}

// UserProvider operations

func (s *Service) CreateUserProvider(ctx context.Context, provider *models.UserProvider) error {
	_, err := s.db.NewInsert().Model(provider).Exec(ctx)
	return err
}

func (s *Service) GetUserProvider(ctx context.Context, uid string) (*models.UserProvider, error) {
	provider := new(models.UserProvider)

	err := s.db.NewSelect().
		Model(provider).
		Where("uid = ?", uid).
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return provider, nil
}

func (s *Service) GetUserProviderByProviderID(
	ctx context.Context, providerType models.ProviderType, providerID string,
) (*models.UserProvider, error) {
	provider := new(models.UserProvider)

	err := s.db.NewSelect().
		Model(provider).
		Where("provider_type = ?", providerType).
		Where("provider_id = ?", providerID).
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return provider, nil
}

func (s *Service) ListUserProvidersByUser(ctx context.Context, userUID string) ([]*models.UserProvider, error) {
	var providers []*models.UserProvider

	err := s.db.NewSelect().
		Model(&providers).
		Where("user_uid = ?", userUID).
		Order("created_at DESC").
		Scan(ctx)

	return providers, err
}

func (s *Service) DeleteUserProvider(ctx context.Context, uid string) error {
	_, err := s.db.NewDelete().
		Model((*models.UserProvider)(nil)).
		Where("uid = ?", uid).
		Exec(ctx)

	return err
}

// OrganizationMember operations

func (s *Service) CreateOrganizationMember(ctx context.Context, member *models.OrganizationMember) error {
	_, err := s.db.NewInsert().Model(member).Exec(ctx)
	return err
}

func (s *Service) GetOrganizationMember(ctx context.Context, uid string) (*models.OrganizationMember, error) {
	// uid is a uuid-typed column: Postgres refuses any other value instead of
	// matching no row, and the UID comes straight from the URL.
	if !db.IsCanonicalUID(uid) {
		return nil, sql.ErrNoRows
	}

	member := new(models.OrganizationMember)

	err := s.db.NewSelect().
		Model(member).
		Where("uid = ?", uid).
		Where("deleted_at IS NULL").
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return member, nil
}

func (s *Service) GetMemberByUserAndOrg(
	ctx context.Context, userUID, orgUID string,
) (*models.OrganizationMember, error) {
	member := new(models.OrganizationMember)

	err := s.db.NewSelect().
		Model(member).
		Where("user_uid = ?", userUID).
		Where("organization_uid = ?", orgUID).
		Where("deleted_at IS NULL").
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return member, nil
}

func (s *Service) ListMembersByOrg(ctx context.Context, orgUID string) ([]*models.OrganizationMember, error) {
	var members []*models.OrganizationMember

	err := s.db.NewSelect().
		Model(&members).
		Relation("User").
		Where("organization_member.organization_uid = ?", orgUID).
		Where("organization_member.deleted_at IS NULL").
		Where(notAgentMemberClause).
		Order("organization_member.created_at DESC").
		Scan(ctx)

	return members, err
}

// notAgentMemberClause hides the service-account users of AI agents (spec
// 2026-12-11-12) from the members of an organization: no list, picker,
// recipient set or seat count sees them.
const notAgentMemberClause = "organization_member.user_uid NOT IN " +
	"(SELECT uid FROM users WHERE agent_integration_uid IS NOT NULL)"

// GetUserByAgentIntegration returns the service-account user of an AI agent
// integration, sql.ErrNoRows when it has none yet.
func (s *Service) GetUserByAgentIntegration(ctx context.Context, integrationUID string) (*models.User, error) {
	user := new(models.User)

	err := s.db.NewSelect().
		Model(user).
		Where("agent_integration_uid = ?", integrationUID).
		Where("deleted_at IS NULL").
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return user, nil
}

func (s *Service) ListMembersByUser(ctx context.Context, userUID string) ([]*models.OrganizationMember, error) {
	var members []*models.OrganizationMember

	err := s.db.NewSelect().
		Model(&members).
		Relation("Organization").
		Where("organization_member.user_uid = ?", userUID).
		Where("organization_member.deleted_at IS NULL").
		Order("organization_member.created_at DESC").
		Scan(ctx)

	return members, err
}

// ListMembersByUsers batches ListMembersByUser across a page of users into one
// query, so a directory page costs a fixed two queries (SearchUsers plus
// this) rather than 1+N. An empty userUIDs returns an empty slice without
// querying — callers page a fixed-size window, so an empty page (e.g. no
// search matches) must not fall through to "no filter at all".
func (s *Service) ListMembersByUsers(
	ctx context.Context, userUIDs []string,
) ([]*models.OrganizationMember, error) {
	if len(userUIDs) == 0 {
		return []*models.OrganizationMember{}, nil
	}

	var members []*models.OrganizationMember

	// Relation("Organization") is a belongs-to, which bun joins inline (a
	// single LEFT JOIN in this same query, not a second round trip). The
	// apply closure's Where runs against the joined "organization" table
	// (bun repoints q.table for the closure's duration) and lands in the main
	// query's WHERE — which, on a LEFT JOIN, turns into a de facto INNER JOIN:
	// a membership whose org is soft-deleted (or missing) has every joined
	// column NULL and gets excluded by "deleted_at IS NULL" rather than kept
	// with Organization left nil.
	err := s.db.NewSelect().
		Model(&members).
		Relation("Organization", func(q *bun.SelectQuery) *bun.SelectQuery {
			return q.Where("organization.deleted_at IS NULL")
		}).
		Where("organization_member.user_uid IN (?)", bun.List(userUIDs)).
		Where("organization_member.deleted_at IS NULL").
		Order("organization_member.created_at DESC").
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	if members == nil {
		members = []*models.OrganizationMember{}
	}

	return members, nil
}

func (s *Service) UpdateOrganizationMember(
	ctx context.Context, uid string, update models.OrganizationMemberUpdate,
) error {
	query := s.db.NewUpdate().
		Model((*models.OrganizationMember)(nil)).
		Where("uid = ?", uid).
		Where("deleted_at IS NULL").
		Set("updated_at = ?", time.Now())

	if update.Role != nil {
		// Whoever changes the role owns it: a change naming no source is a
		// local grant, which the OIDC group claim never revokes. Re-setting
		// the current role keeps its source (the right-hand side reads the
		// row's old values), so a same-role write can't launder a claim grant.
		query = query.
			Set("role_source = CASE WHEN role = ? THEN role_source ELSE ? END", *update.Role, update.RoleSource).
			Set("role = ?", *update.Role)
	}

	if update.JoinedAt != nil {
		query = query.Set("joined_at = ?", *update.JoinedAt)
	}

	_, err := query.Exec(ctx)

	return err
}

func (s *Service) DeleteOrganizationMember(ctx context.Context, uid string) error {
	_, err := s.RemoveOrganizationMember(ctx, uid)

	return err
}

// RemoveOrganizationMember soft-deletes a membership together with the user's
// contacts and notification routes in that org, in one transaction.
func (s *Service) RemoveOrganizationMember(ctx context.Context, uid string) (int, error) {
	removed := 0
	now := time.Now()

	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		// One statement, no separate read: RETURNING hands back whose
		// membership it was.
		member := new(models.OrganizationMember)
		if err := tx.NewUpdate().
			Model(member).
			Where("uid = ?", uid).
			Set("deleted_at = ?", now).
			Returning("user_uid, organization_uid").
			Scan(ctx); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}

			return fmt.Errorf("soft-delete membership: %w", err)
		}

		if _, err := tx.NewDelete().
			Model((*models.UserNotificationRoute)(nil)).
			Where("user_uid::text = ?", member.UserUID).
			Where("org_uid::text = ?", member.OrganizationUID).
			Exec(ctx); err != nil {
			return fmt.Errorf("delete notification routes: %w", err)
		}

		res, err := tx.NewUpdate().
			Model((*models.UserContact)(nil)).
			Where("user_uid::text = ?", member.UserUID).
			Where("organization_uid::text = ?", member.OrganizationUID).
			Where("deleted_at IS NULL").
			Set("deleted_at = ?", now).
			Set("updated_at = ?", now).
			Exec(ctx)
		if err != nil {
			return fmt.Errorf("soft-delete contacts: %w", err)
		}

		if n, rowsErr := res.RowsAffected(); rowsErr == nil {
			removed = int(n)
		}

		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("remove organization member: %w", err)
	}

	return removed, nil
}

// CountAdminsByOrg counts the members who hold at least the admin role. Owners
// are included deliberately: they outrank admins, so an org whose only
// privileged member is its owner must not read as "zero admins" to the
// last-admin guards.
func (s *Service) CountAdminsByOrg(ctx context.Context, orgUID string) (int, error) {
	count, err := s.db.NewSelect().
		Model((*models.OrganizationMember)(nil)).
		Where("organization_uid = ?", orgUID).
		Where("role IN (?)", bun.List([]models.MemberRole{models.MemberRoleOwner, models.MemberRoleAdmin})).
		Where("deleted_at IS NULL").
		Where("joined_at IS NOT NULL").
		Count(ctx)

	return count, err
}

// CountOwnersByOrg counts the org's live owners. Used by the last-owner guard.
func (s *Service) CountOwnersByOrg(ctx context.Context, orgUID string) (int, error) {
	count, err := s.db.NewSelect().
		Model((*models.OrganizationMember)(nil)).
		Where("organization_uid = ?", orgUID).
		Where("role = ?", models.MemberRoleOwner).
		Where("deleted_at IS NULL").
		Where("joined_at IS NOT NULL").
		Count(ctx)

	return count, err
}

// UserToken operations

func (s *Service) CreateUserToken(ctx context.Context, token *models.UserToken) error {
	_, err := s.db.NewInsert().Model(token).Exec(ctx)
	return err
}

func (s *Service) GetUserToken(ctx context.Context, uid string) (*models.UserToken, error) {
	token := new(models.UserToken)

	err := s.db.NewSelect().
		Model(token).
		Where("uid = ?", uid).
		Where("deleted_at IS NULL").
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return token, nil
}

// GetUserTokenByToken looks a live token up by its raw value. Only the hash
// is stored (spec 2026-09-25-23), so the presented value is hashed here, the
// one place every caller goes through: no caller can match a raw value
// against the column by mistake.
func (s *Service) GetUserTokenByToken(ctx context.Context, tokenValue string) (*models.UserToken, error) {
	token := new(models.UserToken)

	err := s.db.NewSelect().
		Model(token).
		Where("token_hash = ?", models.HashUserToken(tokenValue)).
		Where("deleted_at IS NULL").
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return token, nil
}

func (s *Service) ListUserTokens(ctx context.Context, userUID string) ([]*models.UserToken, error) {
	var tokens []*models.UserToken

	err := s.db.NewSelect().
		Model(&tokens).
		Where("user_uid = ?", userUID).
		Where("deleted_at IS NULL").
		Order("created_at DESC").
		Scan(ctx)

	return tokens, err
}

func (s *Service) ListUserTokensByType(
	ctx context.Context, userUID string, tokenType models.TokenType,
) ([]*models.UserToken, error) {
	var tokens []*models.UserToken

	err := s.db.NewSelect().
		Model(&tokens).
		Where("user_uid = ?", userUID).
		Where("type = ?", tokenType).
		Where("deleted_at IS NULL").
		Order("created_at DESC").
		Scan(ctx)

	return tokens, err
}

func (s *Service) UpdateUserToken(ctx context.Context, uid string, update models.UserTokenUpdate) error {
	query := s.db.NewUpdate().
		Model((*models.UserToken)(nil)).
		Where("uid = ?", uid).
		Where("deleted_at IS NULL").
		Set("updated_at = ?", time.Now())

	if update.Properties != nil {
		query = query.Set("properties = ?", *update.Properties)
	}

	if update.ExpiresAt != nil {
		query = query.Set("expires_at = ?", *update.ExpiresAt)
	}

	if update.LastActiveAt != nil {
		query = query.Set("last_active_at = ?", *update.LastActiveAt)
	}

	_, err := query.Exec(ctx)

	return err
}

// DeleteUserToken soft-deletes a token, returning whether a live row existed
// to delete (compare-and-set on deleted_at IS NULL): false means the token
// was already deleted — for rotating OAuth refresh grants that is a replay
// racing a concurrent redemption.
func (s *Service) DeleteUserToken(ctx context.Context, uid string) (bool, error) {
	res, err := s.db.NewUpdate().
		Model((*models.UserToken)(nil)).
		Where("uid = ?", uid).
		Where("deleted_at IS NULL").
		Set("deleted_at = ?", time.Now()).
		Exec(ctx)
	if err != nil {
		return false, err
	}

	affected, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("failed to read delete user token result: %w", err)
	}

	return affected > 0, nil
}

// DeleteUserTokensByOrg soft-deletes every token scoped to an organization
// (refresh tokens, PATs, OAuth grants) and returns how many rows it killed.
// Called when an organization is deleted so no surviving session can keep
// talking to it. Org-less tokens (organization_uid IS NULL) are untouched.
func (s *Service) DeleteUserTokensByOrg(ctx context.Context, orgUID string) (int, error) {
	res, err := s.db.NewUpdate().
		Model((*models.UserToken)(nil)).
		Where("organization_uid = ?", orgUID).
		Where("deleted_at IS NULL").
		Set("deleted_at = ?", time.Now()).
		Exec(ctx)
	if err != nil {
		return 0, err
	}

	affected, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("failed to read delete org tokens result: %w", err)
	}

	return int(affected), nil
}

// TokenActivityByUsers implements db.Service. See db.FoldTokenActivity for
// the folding rules shared with the SQLite backend.
func (s *Service) TokenActivityByUsers(
	ctx context.Context, userUIDs []string,
) (map[string]db.UserTokenActivity, error) {
	if len(userUIDs) == 0 {
		return nil, nil //nolint:nilnil // empty input intentionally skips the query entirely
	}

	var tokens []*models.UserToken

	err := s.db.NewSelect().
		Model(&tokens).
		Column("user_uid", "type", "last_active_at", "created_at").
		Where("user_uid IN (?)", bun.List(userUIDs)).
		Where("type IN (?)", bun.List([]models.TokenType{
			models.TokenTypeRefresh, models.TokenTypePAT, models.TokenTypeOAuthRefresh,
		})).
		Scan(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get token activity by users: %w", err)
	}

	return db.FoldTokenActivity(tokens), nil
}

// ListOrgTokensByType returns the live (not soft-deleted) tokens of the given
// types scoped to one organization, across all its users, in one query.
func (s *Service) ListOrgTokensByType(
	ctx context.Context, orgUID string, tokenTypes []models.TokenType,
) ([]*models.UserToken, error) {
	if len(tokenTypes) == 0 {
		return nil, nil
	}

	var tokens []*models.UserToken

	err := s.db.NewSelect().
		Model(&tokens).
		Where("organization_uid = ?", orgUID).
		Where("type IN (?)", bun.List(tokenTypes)).
		Where("deleted_at IS NULL").
		Scan(ctx)

	return tokens, err
}

// ListUserPasskeysByUsers returns the live passkeys of every given user in one
// query. An empty input skips the query.
func (s *Service) ListUserPasskeysByUsers(
	ctx context.Context, userUIDs []string,
) ([]*models.UserPasskey, error) {
	if len(userUIDs) == 0 {
		return nil, nil
	}

	var rows []*models.UserPasskey

	err := s.db.NewSelect().
		Model(&rows).
		Where("user_uid IN (?)", bun.List(userUIDs)).
		Where("deleted_at IS NULL").
		Scan(ctx)

	return rows, err
}

// ListUserProvidersByUsers returns the linked sign-in providers of every given
// user in one query. An empty input skips the query.
func (s *Service) ListUserProvidersByUsers(
	ctx context.Context, userUIDs []string,
) ([]*models.UserProvider, error) {
	if len(userUIDs) == 0 {
		return nil, nil
	}

	var rows []*models.UserProvider

	err := s.db.NewSelect().
		Model(&rows).
		Where("user_uid IN (?)", bun.List(userUIDs)).
		Scan(ctx)

	return rows, err
}

// UserPasskey operations

// CreateUserPasskey inserts a new passkey row.
func (s *Service) CreateUserPasskey(ctx context.Context, passkey *models.UserPasskey) error {
	_, err := s.db.NewInsert().Model(passkey).Exec(ctx)

	return err
}

// GetUserPasskey returns a non-deleted passkey by uid.
func (s *Service) GetUserPasskey(ctx context.Context, uid string) (*models.UserPasskey, error) {
	row := new(models.UserPasskey)

	err := s.db.NewSelect().
		Model(row).
		Where("uid = ?", uid).
		Where("deleted_at IS NULL").
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return row, nil
}

// GetUserPasskeyByCredentialID looks a passkey up by its WebAuthn
// credential ID. Used during the assertion-verification step.
func (s *Service) GetUserPasskeyByCredentialID(
	ctx context.Context, credentialID []byte,
) (*models.UserPasskey, error) {
	row := new(models.UserPasskey)

	err := s.db.NewSelect().
		Model(row).
		Where("credential_id = ?", credentialID).
		Where("deleted_at IS NULL").
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return row, nil
}

// ListUserPasskeysByUser returns all non-deleted passkeys for a user.
func (s *Service) ListUserPasskeysByUser(
	ctx context.Context, userUID string,
) ([]*models.UserPasskey, error) {
	var rows []*models.UserPasskey

	err := s.db.NewSelect().
		Model(&rows).
		Where("user_uid = ?", userUID).
		Where("deleted_at IS NULL").
		Order("created_at DESC").
		Scan(ctx)

	return rows, err
}

// UpdateUserPasskey applies a partial update. SignCount/LastUsedAt are
// the hot path (called on every successful assertion); Name is the cold
// path (rename UI).
func (s *Service) UpdateUserPasskey(
	ctx context.Context, uid string, update models.UserPasskeyUpdate,
) error {
	query := s.db.NewUpdate().
		Model((*models.UserPasskey)(nil)).
		Where("uid = ?", uid).
		Where("deleted_at IS NULL").
		Set("updated_at = ?", time.Now())

	if update.Name != nil {
		query = query.Set("name = ?", *update.Name)
	}

	if update.SignCount != nil {
		query = query.Set("sign_count = ?", *update.SignCount)
	}

	if update.LastUsedAt != nil {
		query = query.Set("last_used_at = ?", *update.LastUsedAt)
	}

	if update.BackupState != nil {
		query = query.Set("backup_state = ?", *update.BackupState)
	}

	_, err := query.Exec(ctx)

	return err
}

// DeleteUserPasskey soft-deletes a passkey.
func (s *Service) DeleteUserPasskey(ctx context.Context, uid string) error {
	_, err := s.db.NewUpdate().
		Model((*models.UserPasskey)(nil)).
		Where("uid = ?", uid).
		Set("deleted_at = ?", time.Now()).
		Exec(ctx)

	return err
}

// Worker operations

func (s *Service) CreateWorker(ctx context.Context, worker *models.Worker) error {
	_, err := s.db.NewInsert().Model(worker).Exec(ctx)
	return err
}

func (s *Service) GetWorker(ctx context.Context, uid string) (*models.Worker, error) {
	worker := new(models.Worker)

	err := s.db.NewSelect().
		Model(worker).
		Where("uid = ?", uid).
		Where("deleted_at IS NULL").
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return worker, nil
}

func (s *Service) GetWorkerBySlug(ctx context.Context, slug string) (*models.Worker, error) {
	worker := new(models.Worker)

	err := s.db.NewSelect().
		Model(worker).
		Where("slug = ?", slug).
		Where("deleted_at IS NULL").
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return worker, nil
}

func (s *Service) ListWorkers(ctx context.Context) ([]*models.Worker, error) {
	var workers []*models.Worker

	err := s.db.NewSelect().
		Model(&workers).
		Where("deleted_at IS NULL").
		Order("created_at DESC").
		Scan(ctx)

	return workers, err
}

func (s *Service) UpdateWorker(ctx context.Context, uid string, update models.WorkerUpdate) error {
	query := s.db.NewUpdate().
		Model((*models.Worker)(nil)).
		Where("uid = ?", uid).
		Where("deleted_at IS NULL").
		Set("updated_at = ?", time.Now())

	if update.Slug != nil {
		query = query.Set("slug = ?", *update.Slug)
	}

	if update.Name != nil {
		query = query.Set("name = ?", *update.Name)
	}

	if update.Region != nil {
		query = query.Set("region = ?", *update.Region)
	}

	if update.LastActiveAt != nil {
		query = query.Set("last_active_at = ?", *update.LastActiveAt)
	}

	_, err := query.Exec(ctx)

	return err
}

func (s *Service) DeleteWorker(ctx context.Context, uid string) error {
	_, err := s.db.NewUpdate().
		Model((*models.Worker)(nil)).
		Where("uid = ?", uid).
		Set("deleted_at = ?", time.Now()).
		Exec(ctx)

	return err
}

func (s *Service) RegisterOrUpdateWorker(ctx context.Context, worker *models.Worker) (*models.Worker, error) {
	now := time.Now()
	worker.CreatedAt = now
	worker.UpdatedAt = now
	worker.LastActiveAt = &now
	if worker.UID == "" {
		// The upsert must attempt a real INSERT before the slug conflict can
		// fire, and the uid column is a uuid on Postgres. A re-registration
		// that only identifies itself by slug has no uid to write anyway —
		// the conflict path discards it (RETURNING hands back the stored
		// row's uid) — so any fresh uuid keeps the statement valid.
		worker.UID = uuid.NewString()
	}

	// One statement, race-free: two processes registering the same slug at
	// once (rolling deploy, shared node name) both succeed — the loser's
	// INSERT turns into the DO UPDATE below instead of a workers_slug_idx
	// duplicate-key error that would kill its goroutine. The conflict target
	// names the partial index of migrations 001 exactly, so it fires only for
	// a LIVE row; a soft-deleted row under the same slug does not match and a
	// brand-new row is inserted, exactly as before.
	//
	// SET fragments reference EXCLUDED columns — the values this very INSERT
	// writes — and bind no Go-side placeholder: capabilities is text[] on
	// Postgres, and a raw `Set("capabilities = ?", caps)` would JSON-encode
	// the slice and be rejected (see UpdateWorkerHeartbeat). EXCLUDED.x has
	// no value to encode, so it cannot hit that path.
	//
	// The list MUST stay explicit. With no Set calls bun auto-generates
	// `SET <every model column> = EXCLUDED.<column>`, clobbering uid, name,
	// region and every agent-side column a re-registration must preserve.
	sets := []string{
		"last_active_at = EXCLUDED.last_active_at",
		"updated_at = EXCLUDED.updated_at",
	}
	if worker.Capabilities != nil { // nil: not reported — keep the stored set
		sets = append(sets, "capabilities = EXCLUDED.capabilities")
	}
	if worker.Version != nil {
		sets = append(sets, "version = EXCLUDED.version")
	}
	sets = append(sets, workerCapacitySets(worker)...)

	query := s.db.NewInsert().
		Model(worker).
		On("CONFLICT (slug) WHERE deleted_at IS NULL DO UPDATE")
	for _, set := range sets {
		query = query.Set(set)
	}

	// RETURNING hands back the post-upsert row: the existing row's uid on
	// the conflict path (the caller's uuid was never written — ReleaseStaleLeases
	// and later heartbeats key off it), the fresh row's on the insert path.
	// It lists the model's columns, not `*` (see db.WorkerReturning).
	if err := query.Returning("?", db.WorkerReturning(s.db)).Scan(ctx, worker); err != nil {
		return nil, fmt.Errorf("failed to register worker: %w", err)
	}

	return worker, nil
}

func (s *Service) ListLiveWorkers(ctx context.Context, since time.Time) ([]*models.Worker, error) {
	var workers []*models.Worker

	err := s.db.NewSelect().
		Model(&workers).
		Where("deleted_at IS NULL").
		Where("last_active_at IS NOT NULL").
		Where("last_active_at >= ?", since).
		Scan(ctx)

	return workers, err
}

// workerLivenessColumns are the columns every worker registration and
// heartbeat refreshes, whatever else it does or does not report.
func workerLivenessColumns() []string {
	return []string{"last_active_at", "updated_at"}
}

func (s *Service) UpdateWorkerHeartbeat(
	ctx context.Context, workerUID string, capabilities []string, version string,
) error {
	now := time.Now()

	// Model-driven rather than Set("capabilities = ?", …) on purpose: the raw
	// argument path would JSON-encode the slice on BOTH dialects, which the
	// Postgres `text[]` column rejects. Going through the model lets the bun
	// field tag pick the right per-dialect encoding.
	worker := &models.Worker{UID: workerUID, LastActiveAt: &now, UpdatedAt: now}
	columns := workerLivenessColumns()

	// nil means "not reported" and must not touch the stored set. An empty
	// non-nil slice is a real report of "none" and is written.
	if capabilities != nil {
		worker.Capabilities = capabilities
		columns = append(columns, "capabilities")
	}

	// Empty string means "not reported" and must not touch the stored value —
	// a real build version is never the empty string, so this sentinel is
	// safe (unlike capabilities, there is no "reported and empty" answer to
	// protect here).
	if version != "" {
		worker.Version = &version
		columns = append(columns, "version")
	}

	_, err := s.db.NewUpdate().
		Model(worker).
		Column(columns...).
		Where("uid = ?", workerUID).
		Exec(ctx)

	return err
}

// Check operations

func (s *Service) CreateCheck(ctx context.Context, check *models.Check) error {
	// A passive check never stores a region (spec 2026-09-25-04). Done here
	// as well as in the checks service so the raw-DB creators (samples, demo,
	// test API) cannot write one either.
	check.NormalizePassiveRegions()
	check.NormalizePlacement()

	if !check.Enabled && check.DisabledAt == nil {
		now := time.Now()
		check.DisabledAt = &now
	}

	// Insert check and create corresponding check_job(s) in a transaction
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		// Insert the check
		if _, err := tx.NewInsert().Model(check).Exec(ctx); err != nil {
			return err
		}

		// Create corresponding check_job(s)
		if check.Enabled {
			if err := createCheckJobs(ctx, tx, check); err != nil {
				return err
			}
		}

		// Create initial result to mark check creation
		initialStatus := int(models.ResultStatusCreated)
		initialResult := models.Result{
			UID:             uuid.Must(uuid.NewV7()).String(),
			OrganizationUID: check.OrganizationUID,
			CheckUID:        check.UID,
			PeriodType:      "raw",
			PeriodStart:     time.Now(),
			Status:          &initialStatus,
			Metrics:         make(models.JSONMap),
			Output:          models.JSONMap{"message": "Check created"},
			CreatedAt:       time.Now(),
		}
		if _, err := tx.NewInsert().Model(&initialResult).Exec(ctx); err != nil {
			return err
		}

		// Version 1 of the check's history (spec 2026-10-03-06).
		if _, err := db.RecordCheckVersion(ctx, tx, check.UID); err != nil {
			return err
		}

		return nil
	})
}

// createCheckJobs creates check jobs for a check: one per region, each running
// at the FULL check period (spec 2026-07-20-05 — no more basePeriod×n split),
// their first tick staggered by the inter-region spread.
func createCheckJobs(ctx context.Context, tx bun.Tx, check *models.Check) error {
	now := time.Now()
	basePeriod := time.Duration(check.Period)
	// JobRegions, not Regions: a passive check owns exactly one NULL-region
	// job, which only the jobs node claims (spec 2026-09-25-04).
	jobRegions := check.JobRegions()

	if len(jobRegions) == 0 {
		// No regions: create a single job without region
		checkJob := models.NewCheckJob(check.OrganizationUID, check.UID, check.Period)
		checkJob.Type = check.Type
		checkJob.Lane = models.InitialLaneForType(check.Type)
		checkJob.Config = check.Config
		checkJob.ConfigPrivate = check.ConfigPrivate
		checkJob.ConfigPrivateKeys = check.ConfigPrivateKeys
		checkJob.ConfigSealed = check.ConfigSealed
		checkJob.Encrypted = check.ConfigPrivate != nil
		checkJob.ScheduledAt = &now
		if _, err := tx.NewInsert().Model(checkJob).Exec(ctx); err != nil {
			return err
		}

		return nil
	}

	// Multi-region: one job per region at the full check period. Stagger the
	// first tick by the inter-region spread (region 0 stays at now so the
	// check-created express path — checkjobsvc.ClaimJobsForCheck, gated on
	// "scheduled_at <= now" — fires a fast first result; the worker re-levels
	// every region onto its deterministic phase from the first release, see
	// reconcile_test.go's scope note).
	n := len(jobRegions)
	spread := scheduling.RegionSpread(basePeriod, n, check.RegionSpreadDuration())

	for i, region := range jobRegions {
		scheduledAt := now.Add(spread * time.Duration(i))
		regionCopy := region

		checkJob := models.NewCheckJob(check.OrganizationUID, check.UID, check.Period)
		checkJob.Type = check.Type
		checkJob.Lane = models.InitialLaneForType(check.Type)
		checkJob.Config = check.Config
		checkJob.ConfigPrivate = check.ConfigPrivate
		checkJob.ConfigPrivateKeys = check.ConfigPrivateKeys
		checkJob.ConfigSealed = check.ConfigSealed
		checkJob.Encrypted = check.ConfigPrivate != nil
		checkJob.Region = &regionCopy
		checkJob.ScheduledAt = &scheduledAt

		if _, err := tx.NewInsert().Model(checkJob).Exec(ctx); err != nil {
			return err
		}
	}

	return nil
}

func (s *Service) GetCheck(ctx context.Context, orgUID, checkUID string) (*models.Check, error) {
	// A declared incident may carry no check (spec 2026-11-29-04): answer
	// "not found" without a query that PostgreSQL would reject as a bad uuid.
	if checkUID == "" {
		return nil, sql.ErrNoRows
	}

	check := new(models.Check)

	err := s.db.NewSelect().
		Model(check).
		Where("uid = ?", checkUID).
		Where("organization_uid = ?", orgUID).
		Where("deleted_at IS NULL").
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return check, nil
}

// checksByUIDsChunkSize caps how many check UIDs go into a single IN(...)
// query. Unlike the incident/group UID batches this method's other two
// siblings deal with, checkUIDs here is NOT bounded by the response page
// size — incidents.buildIncidentEnrichment folds in every distinct member
// check across every group incident on the page, and check-group membership
// itself has no size cap anywhere in the checkgroups/checks handlers.
//
// This does NOT guard SQLITE_MAX_VARIABLE_NUMBER or Postgres's
// 65535-parameter ceiling specifically: bun's
// `Where("uid IN (?)", bun.List(...))` renders every UID as an inlined SQL
// literal rather than a driver-bound placeholder (confirmed by inspecting
// the emitted SQL and by a manual probe — a single unchunked query with two
// million inlined UUID literals raised no error against this repo's SQLite
// driver). What this bounds instead is how large a single generated SQL
// statement gets — keeping query text size and parse/plan cost small and
// predictable regardless of how big one check group happens to be. 500 is
// comfortably small on that basis, and identical on both engines.
const checksByUIDsChunkSize = 500

// GetChecksByUIDs returns the requested checks keyed by UID, in one or more
// batched queries (absent UIDs — deleted or unknown — simply have no entry).
// Mirrors GetLabelsForChecks's shape: used to replace one GetCheck call per
// row with a small number of IN(...) queries for a whole response page.
func (s *Service) GetChecksByUIDs(
	ctx context.Context, orgUID string, checkUIDs []string,
) (map[string]*models.Check, error) {
	checkUIDs = slices.DeleteFunc(slices.Clone(checkUIDs), func(uid string) bool { return uid == "" })
	if len(checkUIDs) == 0 {
		return make(map[string]*models.Check), nil
	}

	checkMap := make(map[string]*models.Check, len(checkUIDs))

	for batch := range slices.Chunk(checkUIDs, checksByUIDsChunkSize) {
		var checks []*models.Check
		err := s.db.NewSelect().
			Model(&checks).
			Where("uid IN (?)", bun.List(batch)).
			Where("organization_uid = ?", orgUID).
			Where("deleted_at IS NULL").
			Scan(ctx)
		if err != nil {
			return nil, fmt.Errorf("failed to get checks by uids: %w", err)
		}

		for _, check := range checks {
			checkMap[check.UID] = check
		}
	}

	return checkMap, nil
}

// ListOpenIncidentFlagsByCheckUIDs returns the per-check open-incident
// overlay (spec 2026-12-06-01) in one query: every active, non-deleted
// incident on the given checks, with RolledUp = the incident is a rollup
// child (caused_by_incident_uid set) or paging-suppressed. Aggregation
// happens in Go rather than GROUP BY + boolean aggregates, so the exact same
// statement is valid on both dialects.
func (s *Service) ListOpenIncidentFlagsByCheckUIDs(
	ctx context.Context, orgUID string, checkUIDs []string,
) (map[string]db.IncidentFlag, error) {
	checkUIDs = slices.DeleteFunc(slices.Clone(checkUIDs), func(uid string) bool { return uid == "" })
	if len(checkUIDs) == 0 {
		return make(map[string]db.IncidentFlag), nil
	}

	// Batched like GetChecksByUIDs: with includeIsolated the list is every
	// check of the org, which must not become one huge IN (...) statement.
	var incidents []*models.Incident
	for batch := range slices.Chunk(checkUIDs, checksByUIDsChunkSize) {
		var chunk []*models.Incident
		err := s.db.NewSelect().
			Model(&chunk).
			Column("check_uid", "caused_by_incident_uid", "paging_suppressed").
			Where("organization_uid = ?", orgUID).
			Where("check_uid IN (?)", bun.List(batch)).
			Where("state = ?", models.IncidentStateActive).
			Where("deleted_at IS NULL").
			Scan(ctx)
		if err != nil {
			return nil, fmt.Errorf("failed to list open incident flags: %w", err)
		}

		incidents = append(incidents, chunk...)
	}

	flags := make(map[string]db.IncidentFlag, len(checkUIDs))
	for _, incident := range incidents {
		flag := flags[incident.CheckUID]
		flag.Open = true
		flag.RolledUp = flag.RolledUp || incident.CausedByIncidentUID != nil || incident.PagingSuppressed
		flags[incident.CheckUID] = flag
	}

	return flags, nil
}

func (s *Service) GetCheckByUidOrSlug(ctx context.Context, orgUID, identifier string) (*models.Check, error) {
	check := new(models.Check)

	query := s.db.NewSelect().
		Model(check).
		Where("organization_uid = ?", orgUID).
		Where("deleted_at IS NULL")

	if _, err := uuid.Parse(identifier); err == nil {
		query = query.Where("uid = ?", identifier)
	} else {
		query = query.Where("slug = ?", identifier)
	}

	if err := query.Scan(ctx); err != nil {
		return nil, err
	}

	return check, nil
}

// GetCheckByEmailToken looks up an email check by its random token. Tokens
// are server-minted, 24 random bytes (48 hex chars), and unique among live
// email checks (idx_checks_email_token_unique), so org scoping is unnecessary.
// Two matches can only mean corruption: ErrDuplicateEmailToken, never a pick
// of whichever row comes first (spec 2026-11-14-01).
func (s *Service) GetCheckByEmailToken(ctx context.Context, token string) (*models.Check, error) {
	var found []*models.Check

	if err := s.db.NewSelect().
		Model(&found).
		// A deleted org keeps its checks live (DeleteOrganization only
		// soft-deletes the org row), so its tokens must read as unknown here
		// or inbound mail keeps writing results into it (spec 2026-11-15-03).
		Join("JOIN organizations AS o ON o.uid = ?TableAlias.organization_uid").
		Where("?TableAlias.type = ?", string(checkerdef.CheckTypeEmail)).
		Where("?TableAlias.deleted_at IS NULL").
		Where("o.deleted_at IS NULL").
		Where("?TableAlias.config->>'token' = ?", token).
		Limit(2).
		Scan(ctx); err != nil {
		return nil, err
	}

	switch len(found) {
	case 0:
		return nil, sql.ErrNoRows
	case 1:
		return found[0], nil
	default:
		return nil, db.ErrDuplicateEmailToken
	}
}

// ListChecksByTunnelCheckUID returns the org's non-deleted checks whose config
// references the given SSH check as their tunnel. The JSONB key is queried
// directly (`config->>'tunnelCheckUid'`) — the reference lives on the public
// side of the config split, never in the encrypted private side, precisely so
// it stays queryable.
func (s *Service) ListChecksByTunnelCheckUID(
	ctx context.Context, orgUID, tunnelCheckUID string,
) ([]*models.Check, error) {
	var checks []*models.Check

	if err := s.db.NewSelect().
		Model(&checks).
		Where("organization_uid = ?", orgUID).
		Where("deleted_at IS NULL").
		Where("config->>? = ?", checkerdef.TunnelCheckUIDConfigKey, tunnelCheckUID).
		Order("slug ASC").
		Scan(ctx); err != nil {
		return nil, err
	}

	return checks, nil
}

// ListChecksByConnectionUID returns the org's non-deleted checks of checkType
// whose config names the given integration as their connectionUid.
func (s *Service) ListChecksByConnectionUID(
	ctx context.Context, orgUID, checkType, connectionUID string,
) ([]*models.Check, error) {
	var checks []*models.Check

	if err := s.db.NewSelect().
		Model(&checks).
		Where("organization_uid = ?", orgUID).
		Where("type = ?", checkType).
		Where("deleted_at IS NULL").
		Where("config->>'connectionUid' = ?", connectionUID).
		Order("slug ASC").
		Scan(ctx); err != nil {
		return nil, err
	}

	return checks, nil
}

// ListChecksByBrokerCheckUID returns the org's non-deleted checks whose config
// references the given broker check (spec 2026-12-13-07).
func (s *Service) ListChecksByBrokerCheckUID(
	ctx context.Context, orgUID, brokerCheckUID string,
) ([]*models.Check, error) {
	var checks []*models.Check

	if err := s.db.NewSelect().
		Model(&checks).
		Where("organization_uid = ?", orgUID).
		Where("deleted_at IS NULL").
		Where("config->>? = ?", checkerdef.BrokerCheckUIDConfigKey, brokerCheckUID).
		Order("slug ASC").
		Scan(ctx); err != nil {
		return nil, err
	}

	return checks, nil
}

// applyCheckSearchFilter narrows a checks query to the free-text search. The
// search is split on whitespace and every word must match, as a
// case-insensitive substring of the name or the slug: "ts- ssh" finds
// "ts-prod-ssh" but not "ts-prod-http". LIKE wildcards in the words are
// matched literally.
func applyCheckSearchFilter(query *bun.SelectQuery, search string) *bun.SelectQuery {
	for _, word := range checkfilter.SearchTerms(strings.ToLower(search)) {
		pattern := "%" + escapeLikePrefix(word) + "%"
		query = query.Where(
			"(LOWER(name) LIKE ? ESCAPE '\\' OR LOWER(slug) LIKE ? ESCAPE '\\')", pattern, pattern)
	}

	return query
}

// applyCheckTypeFilter narrows a checks query to the requested types. It is
// extracted from ListChecks so the row query and the count query share one
// definition of the filter, and so ListChecks stays inside its complexity
// budget.
func applyCheckTypeFilter(query *bun.SelectQuery, types []string) *bun.SelectQuery {
	if len(types) == 0 {
		return query
	}

	return query.Where("type IN (?)", bun.List(types))
}

// groupSortKeyExpr is the effective group-ordering key for sort=group: the
// check's group sort_order, or a large sentinel for ungrouped checks so they
// sort strictly last (sort_order is int16, max 32767 < the sentinel). It is a
// correlated subquery referencing the outer checks.check_group_uid by bare
// column name — deliberately not qualified, since bun aliases the checks table
// as the reserved word "check". Kept byte-identical to the sqlite twin so the
// composite cursor produced by one store is honored by the other.
const groupSortKeyExpr = `COALESCE((SELECT g.sort_order FROM check_groups AS g ` +
	`WHERE g.uid = check_group_uid), 2147483647)`

// targetHostSortKeyExpr is the effective ordering key for sort=targetHost: the
// check's config `host`, else `url`, else `target` (as raw text — NOT the
// hostname-parsed value the response's targetHost field carries, since
// portably parsing a hostname out of a URL in SQL is impractical across both
// backends), or a sentinel that sorts strictly last for checks with none of
// those fields. A same-host prefix (the common case: same scheme, same host,
// differing path) still sorts contiguously, which is all this ordering needs
// to do — clients bucket by the exact `targetHost` field from each response,
// not by this key.
//
// Forced to COLLATE "C": Postgres's default database collation is locale-aware
// (e.g. en_US.UTF-8, via ICU/glibc) and does NOT guarantee the sentinel's
// U+FFFF noncharacter bytes compare greater than ordinary hostname text —
// under that collation the sentinel sorted FIRST instead of last, silently
// breaking the "none of host/url/target sorts last" contract (caught by
// TestListChecksSortByTargetHostOrdering_Postgres). "C" collation is always a
// raw byte comparison, matching SQLite's default (non-locale) BINARY
// collation, so both stores behave identically — the reason this is NOT kept
// byte-identical in spirit to the sqlite twin's raw expression the way
// groupSortKeyExpr is (that one is numeric and has no collation to fight).
const targetHostSortKeyExpr = `(COALESCE(` +
	`NULLIF(config->>'host', ''), NULLIF(config->>'url', ''), NULLIF(config->>'target', ''), ` +
	`'￿￿￿￿￿￿￿￿￿￿') COLLATE "C")`

// attentionSortExprs are the sort=attention keys (spec 2026-12-18-10). The
// bucket mirrors the dashboard's isAttentionStatus: 1 and 3 are the created
// and up statuses, and a disabled check is never an attention item whatever
// its stored status. The name key is the row label compared without case.
// Forced to COLLATE "C" for the same reason as targetHostSortKeyExpr: the
// default database collation is locale-aware, SQLite compares bytes, and both
// stores must return the same order. The case is folded with translate() on
// ASCII letters only: SQLite's LOWER() leaves non-ASCII letters alone while
// PostgreSQL's would fold them ("É" to "é"), and the key must be the same
// string on both stores.
const (
	attentionBucketExpr  = `(CASE WHEN NOT enabled THEN 2 WHEN status IN (1, 3) THEN 1 ELSE 0 END)`
	attentionNameKeyExpr = `(translate(COALESCE(NULLIF(name, ''), slug, ''), ` +
		`'ABCDEFGHIJKLMNOPQRSTUVWXYZ', 'abcdefghijklmnopqrstuvwxyz') COLLATE "C")`
)

func attentionSortExprs() db.AttentionSortExprs {
	return db.AttentionSortExprs{Bucket: attentionBucketExpr, NameKey: attentionNameKeyExpr}
}

// applyChecksCursor adds the keyset cursor predicate to the ListChecks row
// query. sort=group uses a composite (group key, created_at, uid) tuple;
// sort=targetHost uses a composite (target host key, name, uid) tuple; the
// default ordering keeps the two-part (created_at, uid) cursor.
func applyChecksCursor(query *bun.SelectQuery, filter *models.ListChecksFilter) *bun.SelectQuery {
	if filter.SortByAttention {
		return db.ApplyAttentionCursor(query, filter, attentionSortExprs())
	}

	if filter.SortByGroup {
		if filter.CursorGroupSortKey == nil || filter.CursorCreatedAt == nil || filter.CursorUID == nil {
			return query
		}

		return query.Where(
			"("+groupSortKeyExpr+" > ?"+
				" OR ("+groupSortKeyExpr+" = ? AND created_at < ?)"+
				" OR ("+groupSortKeyExpr+" = ? AND created_at = ? AND uid < ?))",
			*filter.CursorGroupSortKey,
			*filter.CursorGroupSortKey, *filter.CursorCreatedAt,
			*filter.CursorGroupSortKey, *filter.CursorCreatedAt, *filter.CursorUID,
		)
	}

	if filter.SortByTargetHost {
		if filter.CursorTargetHostKey == nil || filter.CursorTargetHostName == nil || filter.CursorUID == nil {
			return query
		}

		return query.Where(
			"("+targetHostSortKeyExpr+" > ?"+
				" OR ("+targetHostSortKeyExpr+" = ? AND COALESCE(name, '') > ?)"+
				" OR ("+targetHostSortKeyExpr+" = ? AND COALESCE(name, '') = ? AND uid > ?))",
			*filter.CursorTargetHostKey,
			*filter.CursorTargetHostKey, *filter.CursorTargetHostName,
			*filter.CursorTargetHostKey, *filter.CursorTargetHostName, *filter.CursorUID,
		)
	}

	if filter.CursorCreatedAt != nil && filter.CursorUID != nil {
		return query.Where(
			"(created_at < ? OR (created_at = ? AND uid < ?))",
			*filter.CursorCreatedAt, *filter.CursorCreatedAt, *filter.CursorUID,
		)
	}

	return query
}

// applyChecksOrdering applies the row ordering. sort=group loads in display
// order (group sort_order asc, ungrouped last via the COALESCE sentinel, then
// created_at DESC / uid DESC within a bucket) and selects the effective key so
// the service can encode it into the composite cursor. sort=targetHost loads
// targetHost ascending (checks with none of host/url/target last via the
// COALESCE sentinel), then name ascending, then uid ascending as the final
// tiebreaker. Default is unchanged.
func applyChecksOrdering(query *bun.SelectQuery, filter *models.ListChecksFilter) *bun.SelectQuery {
	if filter != nil && filter.SortByAttention {
		return db.ApplyAttentionOrdering(query, attentionSortExprs())
	}

	if filter != nil && filter.SortByGroup {
		return query.
			ColumnExpr("*").
			ColumnExpr(groupSortKeyExpr+" AS group_sort_key").
			OrderExpr(groupSortKeyExpr+" ASC").
			Order("created_at DESC", "uid DESC")
	}

	if filter != nil && filter.SortByTargetHost {
		return query.
			ColumnExpr("*").
			ColumnExpr(targetHostSortKeyExpr + " AS target_host_sort_key").
			OrderExpr(targetHostSortKeyExpr + " ASC").
			OrderExpr("COALESCE(name, '') ASC").
			Order("uid ASC")
	}

	return query.Order("created_at DESC", "uid DESC")
}

// applyChecksFilter adds the filter-field predicates (labels, group, search,
// type, internal, status) of a ListChecksFilter to a checks query. ListChecks
// and the label suggestion queries share it so the two can never disagree on
// which checks match.
func applyChecksFilter(
	query *bun.SelectQuery, orgUID string, filter *models.ListChecksFilter,
) *bun.SelectQuery {
	for key, value := range filter.Labels {
		query = query.Where(`uid IN (
			SELECT cl.check_uid FROM check_labels cl
			JOIN labels l ON l.uid = cl.label_uid
			WHERE l.organization_uid = ? AND l.key = ? AND l.value = ? AND l.deleted_at IS NULL
		)`, orgUID, key, value)
	}

	if filter.CheckGroupUID != nil {
		if *filter.CheckGroupUID == "none" {
			query = query.Where("check_group_uid IS NULL")
		} else {
			// A group selects the checks of its sub-groups too (spec 2026-12-08-02).
			query = query.Where("check_group_uid IN ("+db.CheckGroupSubtreeSQL("?")+")", *filter.CheckGroupUID)
		}
	}

	query = applyCheckSearchFilter(query, filter.Query)
	query = applyCheckTypeFilter(query, filter.Types)

	// Default: hide internal checks.
	internalVal := "false"
	if filter.Internal != nil {
		internalVal = *filter.Internal
	}

	switch internalVal {
	case "all":
	case "true":
		query = query.Where("internal = TRUE")
	default:
		query = query.Where("internal = FALSE")
	}

	switch {
	case len(filter.Statuses) > 0 && filter.StatusDisabled:
		query = query.Where("(enabled = TRUE AND status IN (?)) OR enabled = FALSE", bun.List(filter.Statuses))
	case len(filter.Statuses) > 0:
		query = query.Where("enabled = TRUE AND status IN (?)", bun.List(filter.Statuses))
	case filter.StatusDisabled:
		query = query.Where("enabled = FALSE")
	}

	query = db.ApplyCheckMarkerFilters(query, filter)

	return applyTemplateFilter(query, filter.Template, internalVal)
}

// applyTemplateFilter keeps the check templates out unless asked for (spec
// 2026-12-17-30). Internal "all" is the "every row" sentinel of system
// callers, which keep them.
func applyTemplateFilter(query *bun.SelectQuery, template *bool, internalVal string) *bun.SelectQuery {
	switch {
	case template != nil && *template:
		return query.Where("uid IN (" + db.TemplateCheckUIDsSQL + ")")
	case template != nil || internalVal != "all":
		return query.Where(db.NotTemplateCheckSQL("uid"))
	default:
		return query
	}
}

// restrictToMatchingChecks limits a check_labels query (alias cl) to the live
// checks matching filter. A nil filter keeps every live check.
func (s *Service) restrictToMatchingChecks(
	stmt *bun.SelectQuery, orgUID string, filter *models.ListChecksFilter,
) *bun.SelectQuery {
	sub := s.db.NewSelect().
		Model((*models.Check)(nil)).
		Column("uid").
		Where("organization_uid = ?", orgUID).
		Where("deleted_at IS NULL")

	if filter != nil {
		sub = applyChecksFilter(sub, orgUID, filter)
	}

	return stmt.Where("cl.check_uid IN (?)", sub)
}

func (s *Service) ListChecks(
	ctx context.Context, orgUID string, filter *models.ListChecksFilter,
) ([]*models.Check, int64, error) {
	var checks []*models.Check

	query := s.db.NewSelect().
		Model(&checks).
		Where("organization_uid = ?", orgUID).
		Where("deleted_at IS NULL")

	countQuery := s.db.NewSelect().
		Model((*models.Check)(nil)).
		Where("organization_uid = ?", orgUID).
		Where("deleted_at IS NULL")

	if filter != nil {
		query = applyChecksFilter(query, orgUID, filter)
		countQuery = applyChecksFilter(countQuery, orgUID, filter)

		// Apply cursor (keyset) — composite for sort=group, two-part otherwise.
		query = applyChecksCursor(query, filter)

		// Apply limit
		if filter.Limit > 0 {
			query = query.Limit(filter.Limit + 1)
		}
	}

	query = applyChecksOrdering(query, filter)

	total, err := countQuery.Count(ctx)
	if err != nil {
		return nil, 0, err
	}

	err = query.Scan(ctx)

	return checks, int64(total), err
}

// UpdateCheck applies a partial update. A write touching the definition runs
// in a transaction that also records the check's version history (spec
// 2026-10-03-06); runtime- and secret-only writes skip it.
func (s *Service) UpdateCheck(ctx context.Context, uid string, update *models.CheckUpdate) error {
	if !db.CheckDefinitionTouched(update) {
		return s.updateCheck(ctx, s.db, uid, update)
	}

	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := db.EnsureCheckVersionBaseline(ctx, tx, uid); err != nil {
			return err
		}

		// A renamed template takes the checks made from it along, in the
		// same transaction (spec 2026-12-17-30).
		if update.Slug != nil {
			if err := db.FollowTemplateRename(ctx, tx, uid, *update.Slug); err != nil {
				return err
			}
		}

		if err := s.updateCheck(ctx, tx, uid, update); err != nil {
			return err
		}

		_, err := db.RecordCheckVersion(ctx, tx, uid)

		return err
	})
}

//nolint:cyclop // long but flat: one branch per optional column
func (s *Service) updateCheck(ctx context.Context, idb bun.IDB, uid string, update *models.CheckUpdate) error {
	query := idb.NewUpdate().
		Model((*models.Check)(nil)).
		Where("uid = ?", uid).
		Where("deleted_at IS NULL").
		Set("updated_at = ?", time.Now())

	if update.CheckGroupUID != nil {
		if *update.CheckGroupUID == "" {
			query = query.Set("check_group_uid = NULL")
		} else {
			query = query.Set("check_group_uid = ?", *update.CheckGroupUID)
		}
	}

	if update.Name != nil {
		query = query.Set("name = ?", *update.Name)
	}

	if update.Slug != nil {
		query = query.Set("slug = ?", *update.Slug)
	}

	if update.Description != nil {
		query = query.Set("description = ?", *update.Description)
	}

	if update.Type != nil {
		query = query.Set("type = ?", *update.Type)
	}

	if update.Config != nil {
		query = query.Set("config = ?", *update.Config)
	}

	if update.ConfigPrivate != nil {
		query = query.Set("config_private = ?", *update.ConfigPrivate)
	} else if update.ClearConfigPrivate {
		query = query.Set("config_private = NULL")
	}

	if update.ConfigPrivateKeys != nil {
		query = query.Set("config_private_keys = ?", *update.ConfigPrivateKeys)
	} else if update.ClearConfigPrivate {
		query = query.Set("config_private_keys = NULL")
	}

	if update.ConfigSealed != nil {
		query = query.Set("config_sealed = ?", *update.ConfigSealed)
	} else if update.ClearConfigSealed {
		query = query.Set("config_sealed = NULL")
	}

	if update.Enabled != nil {
		query = setCheckEnabled(query, *update.Enabled)
	}

	if update.Internal != nil {
		query = query.Set("internal = ?", *update.Internal)
	}

	if update.Period != nil {
		query = query.Set("period = ?", *update.Period)
	}

	query = applyPlacementPg(query, update)
	query = applyAdaptiveAndIncidentTrackingPg(query, update)

	switch {
	case update.ClearEscalationPolicyUID:
		query = query.Set("escalation_policy_uid = NULL")
	case update.EscalationPolicyUID != nil:
		query = query.Set("escalation_policy_uid = ?", *update.EscalationPolicyUID)
	}

	_, err := query.Exec(ctx)

	return err
}

// applyPlacementPg sets the region list and the placement-intent columns
// (spec 2026-09-25-06).
func applyPlacementPg(query *bun.UpdateQuery, update *models.CheckUpdate) *bun.UpdateQuery {
	if update.Regions != nil {
		query = query.Set("regions = ?", pgdialect.Array(*update.Regions))
	}

	if update.Placement != nil {
		query = query.Set("placement = ?", *update.Placement)
	}

	switch {
	case update.ClearRegionCount:
		query = query.Set("region_count = NULL")
	case update.RegionCount != nil:
		query = query.Set("region_count = ?", *update.RegionCount)
	}

	switch {
	case update.ClearRegionPool:
		query = query.Set("region_pool = NULL")
	case update.RegionPool != nil:
		query = query.Set("region_pool = ?", pgdialect.Array(*update.RegionPool))
	}

	// Multi-region quorum (spec 2026-09-25-10).
	switch {
	case update.ClearSampleState:
		query = query.Set("sample_state = NULL")
	case update.SampleState != nil:
		query = query.Set("sample_state = ?", *update.SampleState)
	}

	switch {
	case update.ClearFailQuorum:
		query = query.Set("fail_quorum = NULL")
	case update.FailQuorum != nil:
		query = query.Set("fail_quorum = ?", *update.FailQuorum)
	}

	return query
}

// applyAdaptiveAndIncidentTrackingPg sets the adaptive-resolution and
// time-based incident-tracking columns on an UpdateCheck query. Extracted
// from UpdateCheck to keep that function under the funlen lint cap.
func applyAdaptiveAndIncidentTrackingPg(
	query *bun.UpdateQuery, update *models.CheckUpdate,
) *bun.UpdateQuery {
	switch {
	case update.ClearRegionSpread:
		query = query.Set("region_spread = NULL")
	case update.RegionSpread != nil:
		query = query.Set("region_spread = ?", *update.RegionSpread)
	}
	if update.ClearTracerouteOnFailure {
		query = query.Set("traceroute_on_failure = NULL")
	} else if update.TracerouteOnFailure != nil {
		query = query.Set("traceroute_on_failure = ?", *update.TracerouteOnFailure)
	}

	if update.ClearReminderInterval {
		query = query.Set("reminder_interval_seconds = NULL")
	} else if update.ReminderIntervalSeconds != nil {
		query = query.Set("reminder_interval_seconds = ?", *update.ReminderIntervalSeconds)
	}

	if update.ReopenCooldownMultiplier != nil {
		query = query.Set("reopen_cooldown_multiplier = ?", *update.ReopenCooldownMultiplier)
	}
	if update.FlappingWindowSeconds != nil {
		query = query.Set("flapping_window_seconds = ?", *update.FlappingWindowSeconds)
	}
	if update.FlapBackoffFactor != nil {
		query = query.Set("flap_backoff_factor = ?", *update.FlapBackoffFactor)
	}
	if update.MaxRecoveryMultiplier != nil {
		query = query.Set("max_recovery_multiplier = ?", *update.MaxRecoveryMultiplier)
	}
	if update.ConfirmationPeriodSeconds != nil {
		query = query.Set("confirmation_period_seconds = ?", *update.ConfirmationPeriodSeconds)
	}
	if update.RecoveryPeriodSeconds != nil {
		query = query.Set("recovery_period_seconds = ?", *update.RecoveryPeriodSeconds)
	}

	return applyDegradedFieldsPg(query, update)
}

// applyDegradedFieldsPg sets the degraded-detection configuration and the two
// evaluator-owned state columns (spec 2026-09-22-03). Every one of them is
// explicitly pointer-gated: a PATCH that does not mention degraded_failures must
// not rewrite it, and the evaluator's stamp writes must not disturb the config.
func applyDegradedFieldsPg(query *bun.UpdateQuery, update *models.CheckUpdate) *bun.UpdateQuery {
	if update.DegradedFailures != nil {
		query = query.Set("degraded_failures = ?", *update.DegradedFailures)
	}
	if update.DegradedFailuresWindow != nil {
		query = query.Set("degraded_failures_window = ?", *update.DegradedFailuresWindow)
	}
	if update.DegradedSlow != nil {
		query = query.Set("degraded_slow = ?", *update.DegradedSlow)
	}
	if update.DegradedSlowWindow != nil {
		query = query.Set("degraded_slow_window = ?", *update.DegradedSlowWindow)
	}
	if update.SlowThresholdMs != nil {
		query = query.Set("slow_threshold_ms = ?", *update.SlowThresholdMs)
	}
	if update.DegradedEnabled != nil {
		query = query.Set("degraded_enabled = ?", *update.DegradedEnabled)
	}
	if update.Inverted != nil {
		query = query.Set("inverted = ?", *update.Inverted)
	}

	if update.DegradedEvaluatedAt != nil {
		query = query.Set("degraded_evaluated_at = ?", *update.DegradedEvaluatedAt)
	}

	return query
}

// DeleteCheck soft-deletes a check and, in the same transaction, resolves
// every active incident on it with resolution_type = 'check_deleted' (spec
// 2026-10-08-02). Doing it here rather than in each caller makes "no active
// incident outlives its check" impossible to bypass: org deletion and the test
// API call this directly. Already-resolved incidents are left untouched.
func (s *Service) DeleteCheck(ctx context.Context, uid string) error {
	now := time.Now()

	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if _, err := tx.NewUpdate().
			Model((*models.Check)(nil)).
			Where("uid = ?", uid).
			Set("deleted_at = ?", now).
			Exec(ctx); err != nil {
			return err
		}

		// A declared incident stays open when a check it covers is deleted:
		// only its target row goes (spec 2026-12-07-01, Decision 10).
		if _, err := tx.NewUpdate().
			Model((*models.Incident)(nil)).
			Where("check_uid = ?", uid).
			Where("state = ?", models.IncidentStateActive).
			Where("source <> ?", models.IncidentSourceDeclared).
			Where("deleted_at IS NULL").
			Set("state = ?", models.IncidentStateResolved).
			Set("resolved_at = ?", now).
			Set("resolution_type = ?", models.ResolutionTypeCheckDeleted).
			Set("updated_at = ?", now).
			Exec(ctx); err != nil {
			return err
		}

		// Its knowledge goes with it (spec 2026-12-11-11).
		if err := db.SoftDeleteKnowledgeOfScope(ctx, tx, "check_uid", uid); err != nil {
			return err
		}

		return db.DetachDeletedTargets(ctx, tx, "check_uid", uid, db.TargetsRemovedCheckDeleted)
	})
}

// GetCheckIncludingDeleted loads a check by UID within an organization,
// soft-deleted or not. For the few readers that must still name a check after
// it was deleted: the "check deleted" resolved notification and the guard that
// stops an in-flight result opening an incident on a deleted check.
func (s *Service) GetCheckIncludingDeleted(ctx context.Context, orgUID, checkUID string) (*models.Check, error) {
	// A declared incident may carry no check (spec 2026-11-29-04): answer
	// "not found" without a query that PostgreSQL would reject as a bad uuid.
	if checkUID == "" {
		return nil, sql.ErrNoRows
	}

	check := new(models.Check)

	err := s.db.NewSelect().
		Model(check).
		Where("uid = ?", checkUID).
		Where("organization_uid = ?", orgUID).
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return check, nil
}

// PurgeCheck hard-deletes the check row; every child table that references
// checks(uid) with on delete cascade goes with it. Used only by the
// compensating delete for a half-created check (spec 2026-09-10-01).
func (s *Service) PurgeCheck(ctx context.Context, uid string) error {
	_, err := s.db.NewDelete().
		Model((*models.Check)(nil)).
		Where("uid = ?", uid).
		Exec(ctx)

	return err
}

// CheckJob operations

// RequestCheckCapture records a pending "Capture now" request on one job row
// and makes it due at requestedAt (spec 2026-09-25-34).
func (s *Service) RequestCheckCapture(ctx context.Context, jobUID string, requestedAt time.Time) error {
	res, err := s.db.NewUpdate().
		Model((*models.CheckJob)(nil)).
		Set("capture_requested_at = ?", requestedAt).
		Set("scheduled_at = ?", requestedAt).
		Set("effective_scheduled_at = ?", requestedAt).
		Set("updated_at = ?", requestedAt).
		Where("uid = ?", jobUID).
		Exec(ctx)
	if err != nil {
		return err
	}

	rows, err := res.RowsAffected()
	if err != nil {
		return err
	}

	if rows == 0 {
		return sql.ErrNoRows
	}

	return nil
}

// RequestCheckRun makes one job row due at requestedAt, or parks the request
// on a leased job for its release (db.RequestCheckRunOn).
func (s *Service) RequestCheckRun(ctx context.Context, jobUID string, requestedAt time.Time) error {
	return db.RequestCheckRunOn(ctx, s.db, jobUID, requestedAt)
}

// RecordCheckCaptureFailure records a "Capture now" request that produced no
// screenshot (spec 2026-09-27-01).
func (s *Service) RecordCheckCaptureFailure(
	ctx context.Context, jobUID string, requestedAt time.Time, reason string,
) error {
	_, err := s.db.NewUpdate().
		Model((*models.CheckJob)(nil)).
		Set("capture_failed_request_at = ?", requestedAt).
		Set("capture_failure_reason = ?", reason).
		Where("uid = ?", jobUID).
		Exec(ctx)

	return err
}

// CaptureCheckConfigBaseline stores a region's first change-detection
// baseline (spec 2026-10-03-04). See the db.Service contract.
func (s *Service) CaptureCheckConfigBaseline(
	ctx context.Context, checkUID, key string, values []string,
) (bool, error) {
	if key == "" || strings.ContainsAny(key, `"\\`) {
		return false, fmt.Errorf("%w: %q", db.ErrInvalidBaselineKey, key)
	}

	encoded, err := json.Marshal(values)
	if err != nil {
		return false, fmt.Errorf("encode baseline: %w", err)
	}

	var written bool

	err = s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		res, execErr := tx.NewRaw(
			"UPDATE checks SET config = jsonb_set(COALESCE(config, '{}'::jsonb), '{baseline}', "+
				"(CASE WHEN jsonb_typeof(config->'baseline') = 'object' THEN config->'baseline' "+
				"ELSE '{}'::jsonb END) || jsonb_build_object(?::text, ?::jsonb)), updated_at = ? "+
				"WHERE uid = ? AND deleted_at IS NULL AND config->>'detect_changes' = 'true' "+
				"AND (CASE WHEN jsonb_typeof(config->'baseline'->?::text) = 'array' "+
				"THEN jsonb_array_length(config->'baseline'->?::text) ELSE 0 END) = 0",
			key, string(encoded), time.Now(), checkUID, key, key,
		).Exec(ctx)
		if execErr != nil {
			return fmt.Errorf("capture baseline: %w", execErr)
		}

		rows, rowsErr := res.RowsAffected()
		if rowsErr != nil {
			return rowsErr
		}

		if rows == 0 {
			return nil
		}

		written = true

		// The jobs hold a materialized copy of the config. Copying the row's
		// CURRENT config (not a value computed here) keeps every job in step
		// whatever order concurrent captures commit in.
		if _, execErr = tx.NewRaw(
			"UPDATE check_jobs SET config = (SELECT config FROM checks WHERE uid = ?), updated_at = ? "+
				"WHERE check_uid = ?",
			checkUID, time.Now(), checkUID,
		).Exec(ctx); execErr != nil {
			return fmt.Errorf("propagate baseline to check jobs: %w", execErr)
		}

		return nil
	})

	return written, err
}

// PatchCheckConfig adds the absent keys of a result's config patch to a check's
// config. See the db.Service contract.
func (s *Service) PatchCheckConfig(ctx context.Context, checkUID string, patch map[string]any) (bool, error) {
	var written bool

	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		var check models.Check

		query := tx.NewSelect().Model(&check).Column("uid", "config").
			Where("uid = ?", checkUID).Where("deleted_at IS NULL").
			For("UPDATE")

		if err := query.Scan(ctx); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}

			return fmt.Errorf("read check config: %w", err)
		}

		merged, changed := db.MergeConfigPatch(check.Config, patch)
		if !changed {
			return nil
		}

		if _, err := tx.NewUpdate().Model((*models.Check)(nil)).
			Set("config = ?", models.JSONMap(merged)).Set("updated_at = ?", time.Now()).
			Where("uid = ?", checkUID).Exec(ctx); err != nil {
			return fmt.Errorf("patch check config: %w", err)
		}

		if _, err := tx.NewRaw(
			"UPDATE check_jobs SET config = (SELECT config FROM checks WHERE uid = ?), updated_at = ? "+
				"WHERE check_uid = ?",
			checkUID, time.Now(), checkUID,
		).Exec(ctx); err != nil {
			return fmt.Errorf("propagate config patch to check jobs: %w", err)
		}

		written = true

		return nil
	})

	return written, err
}

func (s *Service) ListCheckJobsByCheckUID(ctx context.Context, checkUID string) ([]*models.CheckJob, error) {
	var jobs []*models.CheckJob

	err := s.db.NewSelect().
		Model(&jobs).
		Where("check_uid = ?", checkUID).
		Scan(ctx)

	return jobs, err
}

func (s *Service) DeleteCheckJob(ctx context.Context, uid string) error {
	_, err := s.db.NewDelete().
		Model((*models.CheckJob)(nil)).
		Where("uid = ?", uid).
		Exec(ctx)

	return err
}

func (s *Service) CreateCheckJob(ctx context.Context, job *models.CheckJob) error {
	_, err := s.db.NewInsert().Model(job).Exec(ctx)

	return err
}

// Label operations

func (s *Service) GetOrCreateLabel(ctx context.Context, orgUID, key, value string) (*models.Label, error) {
	// Try to get existing label
	label := new(models.Label)
	err := s.db.NewSelect().
		Model(label).
		Where("organization_uid = ?", orgUID).
		Where("key = ?", key).
		Where("value = ?", value).
		Where("deleted_at IS NULL").
		Scan(ctx)

	if err == nil {
		return label, nil
	}

	if !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("failed to query label: %w", err)
	}

	// Create new label
	label = models.NewLabel(orgUID, key, value)
	_, err = s.db.NewInsert().Model(label).Exec(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to create label: %w", err)
	}

	return label, nil
}

// RewriteTemplateRefLabels rewrites the template references of every
// organization in a transaction (see db.RewriteTemplateRefLabels).
func (s *Service) RewriteTemplateRefLabels(ctx context.Context, oldRef, newRef string, prefix bool) (int, error) {
	changed := 0

	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		var err error

		changed, err = db.RewriteTemplateRefLabels(ctx, tx, oldRef, newRef, prefix)

		return err
	})

	return changed, err
}

// ListChecksWithLabel returns the live checks of every organization carrying
// the label key=value (see db.ListChecksWithLabel).
func (s *Service) ListChecksWithLabel(ctx context.Context, key, value string) ([]*models.Check, error) {
	return db.ListChecksWithLabel(ctx, s.db, key, value)
}

func (s *Service) SetCheckLabels(ctx context.Context, checkUID string, labelUIDs []string) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		// Labels are part of the check's versioned definition (spec
		// 2026-10-03-06).
		if err := db.EnsureCheckVersionBaseline(ctx, tx, checkUID); err != nil {
			return err
		}

		if err := s.replaceCheckLabels(ctx, tx, checkUID, labelUIDs); err != nil {
			return err
		}

		_, err := db.RecordCheckVersion(ctx, tx, checkUID)

		return err
	})
}

func (s *Service) replaceCheckLabels(ctx context.Context, tx bun.Tx, checkUID string, labelUIDs []string) error {
	// Delete existing labels
	_, err := tx.NewDelete().
		Model((*models.CheckLabel)(nil)).
		Where("check_uid = ?", checkUID).
		Exec(ctx)
	if err != nil {
		return fmt.Errorf("failed to delete existing check labels: %w", err)
	}

	// Insert new labels
	if len(labelUIDs) > 0 {
		checkLabels := make([]*models.CheckLabel, len(labelUIDs))
		for i, labelUID := range labelUIDs {
			checkLabels[i] = models.NewCheckLabel(checkUID, labelUID)
		}
		_, err = tx.NewInsert().Model(&checkLabels).Exec(ctx)
		if err != nil {
			return fmt.Errorf("failed to insert check labels: %w", err)
		}
	}

	return nil
}

func (s *Service) GetLabelsForCheck(ctx context.Context, checkUID string) ([]*models.Label, error) {
	var labels []*models.Label
	err := s.db.NewSelect().
		Model(&labels).
		Join("JOIN check_labels cl ON cl.label_uid = label.uid").
		Where("cl.check_uid = ?", checkUID).
		Where("label.deleted_at IS NULL").
		Order("label.key", "label.value").
		Scan(ctx)

	return labels, err
}

func (s *Service) GetLabelsForChecks(ctx context.Context, checkUIDs []string) (map[string][]*models.Label, error) {
	if len(checkUIDs) == 0 {
		return make(map[string][]*models.Label), nil
	}

	type labelWithCheck struct {
		models.Label
		CheckUID string `bun:"check_uid"`
	}

	var results []labelWithCheck
	err := s.db.NewSelect().
		ColumnExpr("label.*").
		ColumnExpr("cl.check_uid").
		TableExpr("labels AS label").
		Join("JOIN check_labels cl ON cl.label_uid = label.uid").
		Where("cl.check_uid IN (?)", bun.List(checkUIDs)).
		Where("label.deleted_at IS NULL").
		Order("label.key", "label.value").
		Scan(ctx, &results)
	if err != nil {
		return nil, fmt.Errorf("failed to get labels for checks: %w", err)
	}

	labelMap := make(map[string][]*models.Label)
	for i := range results {
		result := &results[i]
		label := &models.Label{
			UID:             result.UID,
			OrganizationUID: result.OrganizationUID,
			Key:             result.Key,
			Value:           result.Value,
			CreatedAt:       result.CreatedAt,
			DeletedAt:       result.DeletedAt,
		}
		labelMap[result.CheckUID] = append(labelMap[result.CheckUID], label)
	}

	return labelMap, nil
}

// ListDistinctLabelKeys returns distinct label keys used by checks in the org,
// sorted by usage count DESC then key ASC. Filters by case-insensitive prefix
// on key when query != "". Excludes orphaned (un-attached) labels.
func (s *Service) ListDistinctLabelKeys(
	ctx context.Context, orgUID, query string, limit int, filter *models.ListChecksFilter,
) ([]models.LabelSuggestion, error) {
	type row struct {
		Value string `bun:"value"`
		Count int    `bun:"count"`
	}

	stmt := s.db.NewSelect().
		TableExpr("labels AS label").
		ColumnExpr("label.key AS value").
		ColumnExpr("COUNT(DISTINCT cl.check_uid) AS count").
		Join("JOIN check_labels cl ON cl.label_uid = label.uid").
		Where("label.organization_uid = ?", orgUID).
		Where("label.deleted_at IS NULL").
		GroupExpr("label.key").
		OrderExpr("count DESC, label.key ASC").
		Limit(limit)

	stmt = s.restrictToMatchingChecks(stmt, orgUID, filter)

	if query != "" {
		stmt = stmt.Where("label.key ILIKE ?", query+"%")
	}

	var rows []row
	if err := stmt.Scan(ctx, &rows); err != nil {
		return nil, fmt.Errorf("failed to list distinct label keys: %w", err)
	}

	out := make([]models.LabelSuggestion, len(rows))
	for i, r := range rows {
		out[i] = models.LabelSuggestion{Value: r.Value, Count: r.Count}
	}

	return out, nil
}

// ListDistinctLabelValues returns distinct values for a given label key in
// the org, sorted by usage count DESC then value ASC. Filters by
// case-insensitive prefix on value when query != "". Excludes orphaned labels.
func (s *Service) ListDistinctLabelValues(
	ctx context.Context, orgUID, key, query string, limit int, filter *models.ListChecksFilter,
) ([]models.LabelSuggestion, error) {
	type row struct {
		Value string `bun:"value"`
		Count int    `bun:"count"`
	}

	stmt := s.db.NewSelect().
		TableExpr("labels AS label").
		ColumnExpr("label.value AS value").
		ColumnExpr("COUNT(DISTINCT cl.check_uid) AS count").
		Join("JOIN check_labels cl ON cl.label_uid = label.uid").
		Where("label.organization_uid = ?", orgUID).
		Where("label.key = ?", key).
		Where("label.deleted_at IS NULL").
		GroupExpr("label.value").
		OrderExpr("count DESC, label.value ASC").
		Limit(limit)

	stmt = s.restrictToMatchingChecks(stmt, orgUID, filter)

	if query != "" {
		stmt = stmt.Where("label.value ILIKE ?", query+"%")
	}

	var rows []row
	if err := stmt.Scan(ctx, &rows); err != nil {
		return nil, fmt.Errorf("failed to list distinct label values: %w", err)
	}

	out := make([]models.LabelSuggestion, len(rows))
	for i, r := range rows {
		out[i] = models.LabelSuggestion{Value: r.Value, Count: r.Count}
	}

	return out, nil
}

// Result operations

// CreateResults inserts many raw results in a single statement. See the
// db.Service declaration for why it exists and why it does not chunk.
func (s *Service) CreateResults(ctx context.Context, results []*models.Result) error {
	if len(results) == 0 {
		return nil
	}

	_, err := s.db.NewInsert().Model(&results).Exec(ctx)

	return err
}

func (s *Service) CreateResult(ctx context.Context, result *models.Result) error {
	_, err := s.db.NewInsert().Model(result).Exec(ctx)
	return err
}

// UpsertAggregatedResult replaces any existing aggregated row for the same
// bucket key (organization_uid, check_uid, coalesce(region,”), period_type,
// period_start) with the given result, in one transaction. This keeps
// re-aggregation idempotent (exactly one row per bucket) even when region is
// NULL — where the unique index treats NULLs as distinct. See spec
// 2026-07-11-16.
func (s *Service) UpsertAggregatedResult(ctx context.Context, result *models.Result) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		return upsertAggregatedResultTx(ctx, tx, result)
	})
}

// upsertAggregatedResultTx replaces any existing aggregated row for the same
// bucket key (organization_uid, check_uid, coalesce(region,”), period_type,
// period_start) with result, using the given transaction. Shared by
// UpsertAggregatedResult and CompactResults so both stay idempotent on the
// bucket key even when region is NULL (spec 2026-07-11-16).
func upsertAggregatedResultTx(ctx context.Context, tx bun.Tx, result *models.Result) error {
	// Never regress an archived bucket (spec 2026-11-28-02): a bucket compacted
	// again after a late row keeps archived = true even when archiving was
	// switched off in between, since its earlier detail is still in the files.
	if result.Archived == nil || !*result.Archived {
		wasArchived, err := tx.NewSelect().
			Model((*models.Result)(nil)).
			Where("organization_uid = ?", result.OrganizationUID).
			Where("check_uid = ?", result.CheckUID).
			Where("period_type = ?", result.PeriodType).
			Where("period_start = ?", result.PeriodStart).
			Where("COALESCE(region, '') = COALESCE(?, '')", result.Region).
			Where("archived = ?", true).
			Exists(ctx)
		if err != nil {
			return err
		}

		if wasArchived {
			archived := true
			result.Archived = &archived
		}
	}

	if _, err := tx.NewDelete().
		Model((*models.Result)(nil)).
		Where("organization_uid = ?", result.OrganizationUID).
		Where("check_uid = ?", result.CheckUID).
		Where("period_type = ?", result.PeriodType).
		Where("period_start = ?", result.PeriodStart).
		Where("COALESCE(region, '') = COALESCE(?, '')", result.Region).
		Exec(ctx); err != nil {
		return err
	}

	_, err := tx.NewInsert().Model(result).Exec(ctx)

	return err
}

func (s *Service) SaveResultWithStatusTracking(ctx context.Context, result *models.Result) error {
	_, err := s.db.NewInsert().Model(result).Exec(ctx)

	return err
}

// HasRawResultWithMessageID reports whether a raw result for the check already
// carries output.messageId == messageID, among rows with period_start >=
// since. The migration-free idempotency backstop for inbound email (spec
// 2026-08-22-01); see the db.Service doc for why the caller must bound the
// window. `output->>'messageId'` is the JSONB twin of SQLite's json_extract.
//
// The leading organization_uid / check_uid / period_start clauses match
// results_raw_idx exactly, so the JSONB comparison only ever runs over the
// check's recent rows — it is not an index the planner can reach without the
// org column, which is why the caller passes one.
func (s *Service) HasRawResultWithMessageID(
	ctx context.Context, orgUID, checkUID, messageID string, since time.Time,
) (bool, error) {
	if messageID == "" {
		return false, nil
	}

	return s.db.NewSelect().
		Model((*models.Result)(nil)).
		Where("organization_uid = ?", orgUID).
		Where("check_uid = ?", checkUID).
		Where("period_type = ?", models.PeriodTypeRaw).
		Where("period_start >= ?", since).
		Where("output->>'messageId' = ?", messageID).
		Exists(ctx)
}

func (s *Service) GetResult(ctx context.Context, uid string) (*models.Result, error) {
	result := new(models.Result)

	err := s.db.NewSelect().
		Model(result).
		Where("uid = ?", uid).
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return result, nil
}

// CountResultsByPeriodType returns the total row count in `results` grouped
// by period_type (raw/hour/day/month), across every organization. Deliberately
// table-wide and uncached: this is only ever called by the periodic gauge
// sampler tied to the aggregation job's own cadence
// (internal/jobs/jobtypes/job_aggregation.go), never per-request — a
// table-wide COUNT(*) is exactly what results cannot afford on every page
// load (spec 2026-08-17-04 §3).
func (s *Service) CountResultsByPeriodType(ctx context.Context) (map[string]int64, error) {
	var rows []struct {
		PeriodType string `bun:"period_type"`
		Count      int64  `bun:"count"`
	}

	if err := s.db.NewSelect().
		Model((*models.Result)(nil)).
		ColumnExpr("period_type").
		ColumnExpr("COUNT(*) AS count").
		Group("period_type").
		Scan(ctx, &rows); err != nil {
		return nil, err
	}

	counts := make(map[string]int64, len(rows))
	for _, row := range rows {
		counts[row.PeriodType] = row.Count
	}

	return counts, nil
}

func (s *Service) ListResults(
	ctx context.Context, filter *models.ListResultsFilter,
) (*models.ListResultsResponse, error) {
	var results []*models.Result

	if err := listResultsQuery(s.db, &results, filter).Scan(ctx); err != nil {
		return nil, err
	}

	// No total count: results is the largest table in the system, and an
	// unbounded COUNT(*) on every page load is exactly what this endpoint
	// cannot afford (spec 2026-08-18-04).
	return &models.ListResultsResponse{
		Results: results,
	}, nil
}

// listResultsQuery builds the statement ListResults runs, so the plan tests
// EXPLAIN the production statement instead of a transcription of it.
//
// A filter that names raw AND a rollup tier, or no tier at all, matches neither
// partial index on `results` (see applyPeriodTypeFilter): as one SELECT it scans
// the whole table, whatever the check. Such a filter reads each side in its own
// branch, with the same conditions, order, cursor and limit, and merges the two.
// A row in the overall first N is in the first N of its own side, so the merged
// page is exactly the page the single SELECT returned.
//
// It is one UNION ALL statement rather than two queries: both branches share one
// snapshot, so a compaction committing in between can neither hide a bucket nor
// return it twice (raw rows and the rollup that replaced them).
//
// The gain is for a list scoped to some checks, or to a small organization. A
// list with no check filter on an organization that owns most of the table still
// scans it, once per side.
func listResultsQuery(
	idb bun.IDB, dest *[]*models.Result, filter *models.ListResultsFilter,
) *bun.SelectQuery {
	if models.PeriodTypesTierSide(filter.PeriodTypes) != models.PeriodTierMixed {
		return applyResultsFilter(selectResults(idb, dest, filter), filter)
	}

	// The check info is joined once, on the merged page.
	raw := *filter
	raw.PeriodTypes = []string{models.PeriodTypeRaw}
	raw.IncludeCheckInfo = false

	rollup := *filter
	rollup.PeriodTypes = models.RollupPeriodTypes(filter.PeriodTypes)
	rollup.IncludeCheckInfo = false

	var branchRows []*models.Result

	rawBranch := applyResultsFilter(selectResults(idb, &branchRows, filter), &raw)
	// Explicit side: with no tier requested, rollup.PeriodTypes is empty and adds
	// no condition of its own.
	rollupBranch := applyResultsFilter(selectResults(idb, &branchRows, filter), &rollup).
		Where("result.period_type != ?", models.PeriodTypeRaw)

	// Each branch is wrapped in a SELECT because SQLite rejects an ORDER BY or a
	// LIMIT directly inside a UNION ALL member.
	query := selectResults(idb, dest, filter).
		ModelTableExpr("(SELECT * FROM (?) AS raw_side UNION ALL SELECT * FROM (?) AS rollup_side) AS result",
			rawBranch, rollupBranch)

	return applyResultsPage(query, filter)
}

// selectResults starts a results SELECT with the projection the filter asks for.
// Count-only readers opt out of the two JSON blob columns entirely (spec
// 2026-07-24-02 §5): they are by far the widest part of a results row and
// nothing in those code paths reads them.
func selectResults(idb bun.IDB, dest *[]*models.Result, filter *models.ListResultsFilter) *bun.SelectQuery {
	query := idb.NewSelect().Model(dest)
	if filter.SkipBlobs {
		query = query.ExcludeColumn("metrics", "output")
	}

	return query
}

// applyPeriodTypeFilter narrows a results SELECT to the requested aggregation
// tiers, restating which side of the raw/rollup split they sit on.
//
// That restatement is redundant and load-bearing: both useful indexes on
// `results` are PARTIAL and split on `period_type = 'raw'`
// (results_raw_idx WHERE period_type = 'raw', results_aggregated_idx WHERE
// period_type != 'raw'), and an index is only eligible when the query's WHERE
// implies the index's own predicate. Postgres derives that implication from an
// IN list on its own; SQLite does not, and scans the whole table even for
// `period_type IN ('raw')`. Adding the side explicitly — only when every
// requested tier sits on ONE side — makes the query seekable on both backends
// at zero selectivity cost.
//
// A list straddling the split gets nothing added, because nothing true can be
// added: such a query is unservable by either index. listResultsQuery splits it
// into one branch per side before it gets here (spec 2026-08-22-04).
func applyPeriodTypeFilter(query *bun.SelectQuery, periodTypes []string) *bun.SelectQuery {
	if len(periodTypes) == 0 {
		return query
	}

	query = query.Where("result.period_type IN (?)", bun.List(periodTypes))

	switch models.PeriodTypesTierSide(periodTypes) {
	case models.PeriodTierRaw:
		query = query.Where("result.period_type = ?", models.PeriodTypeRaw)
	case models.PeriodTierRollup:
		query = query.Where("result.period_type != ?", models.PeriodTypeRaw)
	case models.PeriodTierMixed:
	}

	return query
}

// applyResultsFilter narrows a results SELECT by filter. Shared by ListResults
// and CompactResults so both read exactly the same rows for a bucket.
//
// Every column reference below is qualified with the "result" alias (bun's
// default alias for the results model) because IncludeCheckInfo can add a
// JOIN against `checks`, and results/checks share several column names (uid,
// organization_uid, status, created_at) — left unqualified, those become
// ambiguous the moment the join is present. Qualifying unconditionally keeps
// one code path for both cases instead of two.
func applyResultsFilter(query *bun.SelectQuery, filter *models.ListResultsFilter) *bun.SelectQuery {
	query = query.Where("result.organization_uid = ?", filter.OrganizationUID)

	// Filter by multiple check UIDs
	if len(filter.CheckUIDs) > 0 {
		query = query.Where("result.check_uid IN (?)", bun.List(filter.CheckUIDs))
	}

	// Filter by check types (requires subquery to checks table)
	if len(filter.CheckTypes) > 0 {
		//nolint:lll // Long SQL query for readability
		query = query.Where("result.check_uid IN (SELECT uid FROM checks WHERE organization_uid = ? AND type IN (?) AND deleted_at IS NULL)",
			filter.OrganizationUID, bun.List(filter.CheckTypes))
	}

	// Filter by multiple regions
	if len(filter.Regions) > 0 {
		query = query.Where("result.region IN (?)", bun.List(filter.Regions))
	}
	// Filter by multiple period types
	query = applyPeriodTypeFilter(query, filter.PeriodTypes)

	// Filter by multiple statuses
	if len(filter.Statuses) > 0 {
		query = query.Where("result.status IN (?)", bun.List(filter.Statuses))
	}

	// Exclude statuses (e.g. lifecycle markers in aggregation discovery). A NULL
	// status is never a marker, so it stays included.
	if len(filter.ExcludeStatuses) > 0 {
		query = query.Where("(result.status IS NULL OR result.status NOT IN (?))", bun.List(filter.ExcludeStatuses))
	}

	// Skip rows whose check has been hard-deleted (FK-orphan rows). A no-op here
	// by FK construction (Postgres cannot hold orphans), kept for parity with
	// SQLite and defense in depth. See RequireCheckExists.
	if filter.RequireCheckExists {
		query = query.Where("result.check_uid IN (SELECT uid FROM checks)")
	}

	// Time range filters
	if filter.PeriodStartAfter != nil {
		query = query.Where("result.period_start >= ?", *filter.PeriodStartAfter)
	}

	if filter.PeriodEndBefore != nil {
		query = query.Where("result.period_start < ?", *filter.PeriodEndBefore)
	}

	// Cursor-based pagination, as a row-value comparison rather than the
	// equivalent `(period_start < ?) OR (period_start = ? AND uid < ?)`. The OR
	// form is semantically identical but plans as a BitmapOr plus a full sort of
	// everything before the cursor; the row-value form is a single index range
	// scan whose start point is the cursor itself, so page N costs the same as
	// page 1 (spec 2026-08-22-04 §4). Row-value comparison follows the ORDER BY
	// (period_start DESC, uid DESC) exactly, which is what makes it seekable.
	if filter.CursorTimestamp != nil && filter.CursorUID != nil {
		query = query.Where("(result.period_start, result.uid) < (?, ?)",
			*filter.CursorTimestamp, *filter.CursorUID)
	}

	return applyResultsPage(query, filter)
}

// applyResultsPage adds the order, the optional check info and the limit: the
// part of a results SELECT that does not narrow which rows match.
func applyResultsPage(query *bun.SelectQuery, filter *models.ListResultsFilter) *bun.SelectQuery {
	query = query.
		Order("result.period_start DESC").
		Order("result.uid DESC")

	// Only join `checks` when the caller explicitly asked for check info via
	// with=checkSlug,checkName (needsCheckInfo in the results service) — most
	// callers of ListResults/CompactResults (aggregation work-discovery,
	// availability computation, uptime bars) don't and shouldn't pay for a
	// join they never read. A single LEFT JOIN here costs one query total,
	// independent of page size — cheaper than a second batch round-trip
	// (db.Service.GetChecksByUIDs, the pattern the incidents list endpoint
	// uses) for what is a straight 1:1 FK lookup, and keeps the results page
	// itself transactionally consistent with the join. LEFT JOIN (not INNER):
	// a result whose check was hard-deleted must still come back on the page
	// with nil CheckSlug/CheckName rather than silently vanishing (see
	// RequireCheckExists above for why an orphaned check_uid is possible at
	// all).
	if filter.IncludeCheckInfo {
		query = query.
			ColumnExpr("result.*").
			ColumnExpr("c.slug AS check_slug").
			ColumnExpr("c.name AS check_name").
			Join("LEFT JOIN checks AS c ON c.uid = result.check_uid")
	}

	// Apply limit
	if filter.Limit > 0 {
		query = query.Limit(filter.Limit)
	}

	return query
}

// GetResultNeighbors returns the next-older and next-newer UIDs relative to
// the pivot, scoped to organization+check+periodType (and optionally
// regions). See db.Service for the full contract.
func (s *Service) GetResultNeighbors(
	ctx context.Context, orgUID, checkUID, periodType string, regions []string,
	pivotStart time.Time, pivotUID string,
) (string, string, error) {
	prevUID, prevErr := s.resultNeighborUID(
		ctx, orgUID, checkUID, periodType, regions,
		"(period_start < ?) OR (period_start = ? AND uid < ?)", pivotStart, pivotUID,
		"period_start DESC", "uid DESC")
	if prevErr != nil {
		return "", "", prevErr
	}

	nextUID, nextErr := s.resultNeighborUID(
		ctx, orgUID, checkUID, periodType, regions,
		"(period_start > ?) OR (period_start = ? AND uid > ?)", pivotStart, pivotUID,
		"period_start ASC", "uid ASC")
	if nextErr != nil {
		return "", "", nextErr
	}

	return prevUID, nextUID, nil
}

// resultNeighborUID runs one directional (older or newer) neighbor lookup —
// the shared half of GetResultNeighbors — and maps sql.ErrNoRows to an empty
// UID (boundary reached) rather than propagating it.
func (s *Service) resultNeighborUID(
	ctx context.Context, orgUID, checkUID, periodType string, regions []string,
	sideCondition string, pivotStart time.Time, pivotUID string,
	orderByStart, orderByUID string,
) (string, error) {
	query := s.db.NewSelect().
		Model((*models.Result)(nil)).
		Column("uid").
		Where("organization_uid = ?", orgUID).
		Where("check_uid = ?", checkUID).
		Where("period_type = ?", periodType).
		Where(sideCondition, pivotStart, pivotStart, pivotUID).
		Order(orderByStart).
		Order(orderByUID).
		Limit(1)

	if len(regions) > 0 {
		query = query.Where("region IN (?)", bun.List(regions))
	}

	var neighbor models.Result

	err := query.Scan(ctx, &neighbor)

	switch {
	case err == nil:
		return neighbor.UID, nil
	case errors.Is(err, sql.ErrNoRows):
		return "", nil
	default:
		return "", err
	}
}

func (s *Service) DeleteResults(ctx context.Context, orgUID string, resultUIDs []string) (int64, error) {
	if len(resultUIDs) == 0 {
		return 0, nil
	}

	result, err := s.db.NewDelete().
		Model((*models.Result)(nil)).
		Where("organization_uid = ?", orgUID).
		Where("uid IN (?)", bun.List(resultUIDs)).
		Exec(ctx)
	if err != nil {
		return 0, err
	}

	return result.RowsAffected()
}

// ResetCheckHistory implements db.Service. The queries are shared with the
// other engine in the db package.
func (s *Service) ResetCheckHistory(
	ctx context.Context, orgUID, checkUID string, before time.Time, dryRun bool,
) (*models.CheckHistoryReset, error) {
	return db.ResetCheckHistory(ctx, s.db, orgUID, checkUID, before, dryRun)
}

// CompactResults implements db.Service — see that interface for the full
// contract. Fetch → aggregate (Go) → upsert rollup → delete sources all run in
// one transaction, so any failure rolls the whole thing back and the bucket
// stays fully raw.
func (s *Service) CompactResults(
	ctx context.Context, filter *models.ListResultsFilter, aggregate models.AggregateResultsFunc,
) (models.CompactResultsOutcome, error) {
	var outcome models.CompactResultsOutcome

	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		// 1. Read the source rows for this bucket inside the transaction, using
		// exactly the same filter as ListResults.
		var sources []*models.Result
		if scanErr := applyResultsFilter(tx.NewSelect().Model(&sources), filter).Scan(ctx); scanErr != nil {
			return scanErr
		}

		outcome = models.CompactResultsOutcome{Fetched: len(sources)}
		if len(sources) == 0 {
			return nil // Nothing to compact.
		}

		// 2. Compute the rollup and the source UIDs to delete (pure Go).
		rollup, sourceUIDs, aggErr := aggregate(sources)
		if aggErr != nil {
			return aggErr
		}

		outcome.SourceCount = len(sourceUIDs)

		// A marker-only bucket (no measurable rows) has nothing to roll up: leave
		// the sources in place and commit without writing.
		if rollup == nil || len(sourceUIDs) == 0 {
			return nil
		}

		// 3. Upsert the rollup idempotently on the bucket key.
		if upErr := upsertAggregatedResultTx(ctx, tx, rollup); upErr != nil {
			return upErr
		}

		// Test-only: prove the transaction rolls the upsert back on a later error.
		if s.compactFailpoint != nil {
			if fpErr := s.compactFailpoint(ctx); fpErr != nil {
				return fpErr
			}
		}

		// 4. Delete exactly the measurable source rows read in this transaction.
		res, delErr := tx.NewDelete().
			Model((*models.Result)(nil)).
			Where("organization_uid = ?", filter.OrganizationUID).
			Where("uid IN (?)", bun.List(sourceUIDs)).
			Exec(ctx)
		if delErr != nil {
			return delErr
		}

		deleted, raErr := res.RowsAffected()
		if raErr != nil {
			return raErr
		}

		outcome.DeletedCount = deleted
		outcome.Compacted = true

		return nil
	})
	if err != nil {
		return models.CompactResultsOutcome{}, err
	}

	return outcome, nil
}

func (s *Service) GetLastResultForChecks(
	ctx context.Context, orgUID string, checkUIDs []string,
) (map[string]*models.Result, error) {
	if len(checkUIDs) == 0 {
		return make(map[string]*models.Result), nil
	}

	var results []*models.Result

	// One index descent per check, instead of one scan of the org's whole raw
	// history. The driving side unnests the requested uids; the LATERAL side
	// is an (organization_uid, check_uid) equality lookup ordered by
	// period_start DESC LIMIT 1, which is exactly the leading-column shape of
	// results_raw_idx (organization_uid, check_uid, period_start desc) WHERE
	// period_type = 'raw' — so the index supplies both the filter and the
	// ordering and nothing is ever sorted.
	//
	// The former DISTINCT ON form could not use that index at scale: with a
	// check_uid IN (...) list covering most of the table the planner correctly
	// preferred a sequential scan, then sorted every matching raw row to disk
	// (spec 2026-08-09-07: 1690 ms and 24 MB of temp spill for 356 checks,
	// versus 47 ms and zero spill here). The returned rows are identical: the
	// newest raw row per requested check, at most one each.
	//
	// The status filter excludes only ResultStatusCreated (spec 2026-08-18-03):
	// a "created" row means an attempt started, not that the check was
	// checked, so it must never win "last checked" over an older terminal
	// row — or leave a fresh check reading "Last checked" at all when the only
	// row it has is its own creation marker (CreateCheck's one-time "Check
	// created" row, the observed source of the bug).
	//
	// ResultStatusRunning is deliberately NOT excluded here despite also being
	// a models.ResultStatus.IsLifecycleMarker() value: heartbeat checks
	// (handlers/heartbeat) use "running" as a legitimate, externally-reported,
	// possibly long-lived status — "the monitored job started and hasn't
	// pinged again yet" — that the API is meant to surface as the check's
	// current/last result, not hide (spec 2026-08-18-03 discovered this via
	// TestReceiveHeartbeat*RunningStatus regressing). Excluding it here would
	// wrongly hide a heartbeat's genuine "running" report. Nothing else in the
	// codebase ever writes a raw row with status=running, so this exclusion is
	// narrower than IsLifecycleMarker() on purpose, for this one call site
	// only — availability math (RawAvailability, the hour rollup, the
	// uptimebar union) is unaffected and still excludes Running via
	// IsLifecycleMarker() as before.
	//
	// A reaped row (ResultStatusAbandoned, written by the reaper) is
	// also deliberately NOT excluded: once terminal it is a legitimate, if
	// uninformative, last-checked entry. Only an OPEN `created` marker is
	// hidden here — "an attempt started" is not "the check was checked".
	query := `
		SELECT r.*
		FROM unnest(?::uuid[]) AS cu(uid)
		CROSS JOIN LATERAL (
			SELECT res.*
			FROM results AS res
			WHERE res.organization_uid = ?
				AND res.check_uid = cu.uid
				AND res.period_type = 'raw'
				AND (res.status IS NULL OR res.status != ?)
			ORDER BY res.period_start DESC
			LIMIT 1
		) AS r
	`

	err := s.db.NewRaw(query, pgdialect.Array(checkUIDs), orgUID, int(models.ResultStatusCreated)).Scan(ctx, &results)
	if err != nil {
		return nil, err
	}

	// Convert to map for easy lookup — the LATERAL LIMIT 1 already guarantees
	// at most one row per check_uid.
	resultMap := make(map[string]*models.Result)
	for _, result := range results {
		resultMap[result.CheckUID] = result
	}

	return resultMap, nil
}

// lastSignalForChecksQuery is the SQL behind GetLastSignalForChecks, kept as a
// package constant so the EXPLAIN test plans exactly what production runs.
//
// It is GetLastResultForChecks's query plus one predicate,
// `res.worker_uid IS NULL`, and that single predicate is the whole point
// (spec 2026-09-02-03). A passive check's raw history interleaves two kinds
// of row:
//
//   - SIGNAL rows, written at ingest by handlers/heartbeat's recordBeat and
//     handlers/emailcheck — neither constructor sets worker_uid or region;
//   - EVALUATION rows, written every period by
//     the jobs node's checkworker.PassiveEvaluator through DirectBackend.SubmitResult, which
//     always stamps worker_uid.
//
// The evaluator asks "when did the last beat land?". Answering it with the
// newest row of ANY origin makes the evaluator read its own previous output
// from the second tick after a beat onwards: `elapsed` then measures the gap
// between two consecutive evaluations (≈ period ± claim jitter) instead of
// the gap since the beat, so overdue detection is a coin flip, lastSignalAt
// reports the previous evaluation's timestamp, and the stale-run branch
// (elapsed > 2×period on a Running row) can never be reached because each
// evaluation re-anchors the Running timestamp on itself.
//
// A second predicate, on `output.evaluation`, backs the first up (spec
// 2026-09-25-04). Evaluations are written by the jobs node's
// checkworker.PassiveEvaluator, whose own workers row stamps worker_uid, but
// results.worker_uid is ON DELETE SET NULL: an evaluation whose worker row
// was deleted used to read back as a signal. Every evaluation row declares
// itself with `evaluation: true` and no ingest path ever writes it, so the
// pair holds even for those orphans. It is applied as the index is walked,
// like the worker_uid one.
//
// `created` is excluded for the same reason as in lastResult: CreateCheck's
// one-time "Check created" marker has no worker_uid either, and "the check
// was created" is not a signal. Reaper rows (ResultStatusAbandoned) are
// worker-written and drop out via the worker_uid predicate on their own.
//
// The descent rides results_raw_idx (organization_uid, check_uid,
// period_start desc) WHERE period_type = 'raw', which supplies the equality
// and the ordering but NOT the worker_uid predicate: that is applied as the
// index is walked, so the lookup costs one row visited per evaluation row
// written since the last signal. A check that is beating normally pays
// nothing (the newest raw row IS the beat); a check that has gone silent pays
// a walk that grows with its silence, bounded by raw retention.
//
// There is deliberately NO dedicated partial index on (…) WHERE
// worker_uid IS NULL, because measurement said the walk is not costing
// anything yet: on prod the walk depth was 0 (0.12 ms), and even the worst
// silent check on dev walked 1118 rows at 10.5 ms and 477 page reads. Weighed
// against another index on `results` — the hottest insert path in the
// product — that was not worth paying for one check. Revisit when passive
// checks are numerous or routinely silent for long stretches: the fix is one
// migration adding
//
//	create index results_raw_signal_idx
//	  on results (organization_uid, check_uid, period_start desc)
//	  where period_type = 'raw' and worker_uid is null;
//
// which is tiny (it holds only ingest rows and creation markers) and makes
// this lookup O(1) regardless of how long the check has been silent.
const lastSignalForChecksQuery = `
	SELECT r.*
	FROM unnest(?::uuid[]) AS cu(uid)
	CROSS JOIN LATERAL (
		SELECT res.*
		FROM results AS res
		WHERE res.organization_uid = ?
			AND res.check_uid = cu.uid
			AND res.period_type = 'raw'
			AND res.worker_uid IS NULL
			AND (res.status IS NULL OR res.status != ?)
			AND NOT coalesce(res.output @> '{"evaluation": true}'::jsonb, false)
		ORDER BY res.period_start DESC
		LIMIT 1
	) AS r
`

// GetLastSignalForChecks returns the newest inbound-signal raw row per
// requested check. See the db.Service interface doc and
// lastSignalForChecksQuery for why this is deliberately not the same thing as
// GetLastResultForChecks.
func (s *Service) GetLastSignalForChecks(
	ctx context.Context, orgUID string, checkUIDs []string,
) (map[string]*models.Result, error) {
	if len(checkUIDs) == 0 {
		return make(map[string]*models.Result), nil
	}

	var results []*models.Result

	err := s.db.NewRaw(lastSignalForChecksQuery, pgdialect.Array(checkUIDs), orgUID,
		int(models.ResultStatusCreated)).Scan(ctx, &results)
	if err != nil {
		return nil, err
	}

	// The LATERAL LIMIT 1 already guarantees at most one row per check_uid.
	resultMap := make(map[string]*models.Result)
	for _, result := range results {
		resultMap[result.CheckUID] = result
	}

	return resultMap, nil
}

// abandonedResultLifecycleStatuses is the raw statuses ReapAbandonedResults
// scans for: ResultStatusCreated only, and only on rows a worker wrote
// (worker_uid set). CreateCheck's one-time "Check created" marker also sits
// in that status but carries no worker_uid, and is never a candidate.
// ResultStatusRunning is deliberately EXCLUDED even though
// models.ResultStatus.IsLifecycleMarker() also treats it as a lifecycle
// marker: heartbeat checks (handlers/heartbeat) write "running" as a
// legitimate, externally-reported, possibly long-lived status ("the
// monitored job started and hasn't pinged again yet") with no check_jobs
// period/lease relationship for AbandonedResultThreshold to measure against
// — reaping it would finalize a heartbeat's genuine in-progress report into a
// fake error the moment its own period math (which does not apply to it)
// says it should have finished (spec 2026-08-18-03, discovered via
// TestReceiveHeartbeat*RunningStatus regressing during implementation).
func abandonedResultLifecycleStatuses() []int {
	return []int{int(models.ResultStatusCreated)}
}

// ReapAbandonedResults finalizes raw results stuck in a lifecycle-marker
// status well past any plausible execution window for their check. See the
// db.Service interface doc for the contract.
//
// There is no proactive check_jobs lease sweep to piggyback on here (spec
// 2026-08-18-03, resolved from the code as instructed): check_jobs leases are
// only ever reclaimed lazily, inside ClaimJobs's own SELECT, when a worker
// happens to ask for work in that job's scope — never on a timer against the
// whole table. More fundamentally, nothing in this codebase ties an open raw
// result row to a check_jobs lease at all: the one persistent status=created
// row is CreateCheck's one-time "Check created" marker, written outside any
// claim/lease flow. So this has to be its own sweep, over `results` directly,
// keyed off each row's own check's period rather than any check_jobs state.
func (s *Service) ReapAbandonedResults(ctx context.Context) (models.ReapAbandonedResultsOutcome, error) {
	var candidates []*models.Result

	// idx_results_lifecycle_pending (period_start) WHERE period_type='raw' AND
	// status = 1 backs this: `results` is the largest table in the system, and
	// a periodic sweep for a handful of stuck marker rows must never fall back
	// to scanning it. The partial predicate is what does the work here — no
	// other index leads with anything this query filters on (results_raw_idx
	// leads with organization_uid), so without it the 5-minute sweep degrades
	// to scanning every raw row. status = 2 (running) is deliberately outside
	// the index: heartbeat checks report it as a legitimate long-lived state,
	// so it is neither reaped nor worth carrying here.
	err := s.db.NewSelect().
		Model(&candidates).
		Column("uid", "check_uid", "status", "period_start", "region").
		Where("period_type = 'raw'").
		Where("status IN (?)", bun.List(abandonedResultLifecycleStatuses())).
		// CreateCheck's one-time "Check created" marker is not an execution
		// attempt: no worker opened it, so none can have abandoned it. It
		// stays `created` for good (lifecycle markers are preserved, see
		// job_aggregation's lifecycleMarkerStatuses). Without this predicate
		// every new check's marker was reaped into a fake abandoned row and
		// a WARN (solidping-business#112).
		Where("worker_uid IS NOT NULL").
		Scan(ctx)
	if err != nil {
		return models.ReapAbandonedResultsOutcome{}, fmt.Errorf("failed to list abandoned-result candidates: %w", err)
	}

	outcome := models.ReapAbandonedResultsOutcome{Candidates: len(candidates)}
	if len(candidates) == 0 {
		return outcome, nil
	}

	periods, err := s.checkPeriodsFor(ctx, candidates)
	if err != nil {
		return models.ReapAbandonedResultsOutcome{}, fmt.Errorf("failed to fetch check periods: %w", err)
	}

	now := time.Now()

	for _, candidate := range candidates {
		period, ok := periods[candidate.CheckUID]
		if !ok {
			// Check hard-deleted since; nothing reads its "last checked" any
			// more, and it will never be joinable again — leave it alone.
			continue
		}

		if now.Sub(candidate.PeriodStart) < models.AbandonedResultThreshold(period) {
			continue // still inside the plausible execution window
		}

		claimed, claimErr := s.claimAbandonedResult(ctx, candidate)
		if claimErr != nil {
			slog.WarnContext(ctx, "failed to reap abandoned result", "result_uid", candidate.UID, "error", claimErr)

			continue
		}

		if claimed {
			outcome.CountReaped(candidate.Region)
		}
	}

	return outcome, nil
}

// checkPeriodsFor batch-fetches the period of every distinct check referenced
// by candidates, in one query. A check_uid absent from the returned map has
// been hard-deleted since the candidate row was written.
func (s *Service) checkPeriodsFor(ctx context.Context, candidates []*models.Result) (map[string]time.Duration, error) {
	seen := make(map[string]struct{}, len(candidates))
	checkUIDs := make([]string, 0, len(candidates))

	for _, candidate := range candidates {
		if _, ok := seen[candidate.CheckUID]; ok {
			continue
		}

		seen[candidate.CheckUID] = struct{}{}
		checkUIDs = append(checkUIDs, candidate.CheckUID)
	}

	var checks []*models.Check

	if err := s.db.NewSelect().
		Model(&checks).
		Column("uid", "period").
		Where("uid IN (?)", bun.List(checkUIDs)).
		Scan(ctx); err != nil {
		return nil, err
	}

	periods := make(map[string]time.Duration, len(checks))
	for _, check := range checks {
		periods[check.UID] = time.Duration(check.Period)
	}

	return periods, nil
}

// abandonedResultOutput is the output payload written on a reaped result: a
// human message (checkerdef.OutputKeyError, the conventional key every other
// error-result writer uses) plus a machine-readable "reason" so a reaped row
// stays distinguishable from a genuine error by output alone, mirroring the
// stuck-job reaper's "reason":"stuck_timeout" convention.
func abandonedResultOutput() models.JSONMap {
	return models.JSONMap{
		checkerdef.OutputKeyError: "No result was ever reported for this attempt — the worker likely crashed, " +
			"restarted, or lost its lease before finishing. Excluded from availability.",
		"reason": "abandoned",
	}
}

// claimAbandonedResult atomically flips one candidate to a terminal
// ResultStatusAbandoned row, re-asserting its current status in the WHERE
// clause so a concurrent transition (another reaper replica, or the row
// somehow being legitimately finalized between the SELECT and here) is a
// no-op rather than a clobber — same guard shape as jobsvc.ReapStuckJobs.
// Returns false when the row had already moved.
//
// The status IS the marker (spec 2026-08-18-10): 9 is terminal, so it never
// re-enters the created-only candidate scan above, and it is excluded from
// availability by models.ResultStatus.ExcludedFromAvailability without any
// second column for a reader to have to know about.
func (s *Service) claimAbandonedResult(ctx context.Context, candidate *models.Result) (bool, error) {
	if candidate.Status == nil {
		return false, nil
	}

	res, err := s.db.NewUpdate().
		Model((*models.Result)(nil)).
		Set("status = ?", int(models.ResultStatusAbandoned)).
		Set("output = ?", abandonedResultOutput()).
		Where("uid = ?", candidate.UID).
		Where("status = ?", *candidate.Status).
		Exec(ctx)
	if err != nil {
		return false, err
	}

	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}

	return n > 0, nil
}

// Job operations

func (s *Service) CreateJob(ctx context.Context, job *models.Job) error {
	_, err := s.db.NewInsert().Model(job).Exec(ctx)
	return err
}

func (s *Service) GetJob(ctx context.Context, uid string) (*models.Job, error) {
	job := new(models.Job)

	err := s.db.NewSelect().
		Model(job).
		Where("uid = ?", uid).
		Where("deleted_at IS NULL").
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return job, nil
}

func (s *Service) ListJobs(ctx context.Context, orgUID *string, limit int) ([]*models.Job, error) {
	var jobs []*models.Job

	query := s.db.NewSelect().
		Model(&jobs).
		Where("deleted_at IS NULL").
		Order("created_at DESC")

	if orgUID != nil {
		query = query.Where("organization_uid = ?", *orgUID)
	}

	if limit > 0 {
		query = query.Limit(limit)
	}

	err := query.Scan(ctx)

	return jobs, err
}

func (s *Service) UpdateJob(ctx context.Context, uid string, update models.JobUpdate) error {
	query := s.db.NewUpdate().
		Model((*models.Job)(nil)).
		Where("uid = ?", uid).
		Where("deleted_at IS NULL").
		Set("updated_at = ?", time.Now())

	if update.Config != nil {
		query = query.Set("config = ?", *update.Config)
	}

	if update.RetryCount != nil {
		query = query.Set("retry_count = ?", *update.RetryCount)
	}

	if update.ScheduledAt != nil {
		query = query.Set("scheduled_at = ?", *update.ScheduledAt)
	}

	if update.Status != nil {
		query = query.Set("status = ?", *update.Status)
	}

	if update.Output != nil {
		query = query.Set("output = ?", *update.Output)
	}

	if update.PreviousJobUID != nil {
		query = query.Set("previous_job_uid = ?", *update.PreviousJobUID)
	}

	_, err := query.Exec(ctx)

	return err
}

func (s *Service) DeleteJob(ctx context.Context, uid string) error {
	_, err := s.db.NewUpdate().
		Model((*models.Job)(nil)).
		Where("uid = ?", uid).
		Set("deleted_at = ?", time.Now()).
		Exec(ctx)

	return err
}

// SoftDeleteFinishedJobs marks up to `limit` terminal jobs done before `before`
// as soft-deleted (jobs_cleanup stage 1). Select-then-update keeps the batch
// bounded regardless of how bun renders a LIMIT-in-UPDATE.
func (s *Service) SoftDeleteFinishedJobs(ctx context.Context, before time.Time, limit int) (int64, error) {
	var uids []string

	err := s.db.NewSelect().
		Model((*models.Job)(nil)).
		Column("uid").
		Where("status IN (?)", bun.List(models.FinishedJobStatuses())).
		Where("deleted_at IS NULL").
		Where("updated_at < ?", before).
		Limit(limit).
		Scan(ctx, &uids)
	if err != nil {
		return 0, fmt.Errorf("failed to select finished jobs to soft-delete: %w", err)
	}

	if len(uids) == 0 {
		return 0, nil
	}

	res, err := s.db.NewUpdate().
		Model((*models.Job)(nil)).
		Set("deleted_at = ?", time.Now()).
		Where("uid IN (?)", bun.List(uids)).
		Where("deleted_at IS NULL").
		Exec(ctx)
	if err != nil {
		return 0, fmt.Errorf("failed to soft-delete finished jobs: %w", err)
	}

	count, _ := res.RowsAffected()

	return count, nil
}

// DeleteSoftDeletedJobs physically deletes up to `limit` jobs soft-deleted
// before `before`, skipping any still referenced by another job's
// previous_job_uid so the retry-chain FK never trips (jobs_cleanup stage 2).
func (s *Service) DeleteSoftDeletedJobs(ctx context.Context, before time.Time, limit int) (int64, error) {
	var uids []string

	err := s.db.NewSelect().
		Model((*models.Job)(nil)).
		Column("uid").
		Where("deleted_at IS NOT NULL").
		Where("deleted_at < ?", before).
		Where("uid NOT IN (SELECT previous_job_uid FROM jobs WHERE previous_job_uid IS NOT NULL)").
		Limit(limit).
		Scan(ctx, &uids)
	if err != nil {
		return 0, fmt.Errorf("failed to select soft-deleted jobs to delete: %w", err)
	}

	if len(uids) == 0 {
		return 0, nil
	}

	res, err := s.db.NewDelete().
		Model((*models.Job)(nil)).
		Where("uid IN (?)", bun.List(uids)).
		Exec(ctx)
	if err != nil {
		return 0, fmt.Errorf("failed to delete soft-deleted jobs: %w", err)
	}

	count, _ := res.RowsAffected()

	return count, nil
}

// Incident operations

// applyIncidentSetFields walks the non-clear pointer fields and writes the
// corresponding Set() calls. Split out of UpdateIncident so the caller stays
// under the cyclop limit.
func applyIncidentSetFields(query *bun.UpdateQuery, update *models.IncidentUpdate) *bun.UpdateQuery {
	type setter struct {
		col string
		val any
	}

	setters := []setter{
		{"region", update.Region},
		{"state", update.State},
		{"resolved_at", update.ResolvedAt},
		{"resolved_by", update.ResolvedBy},
		{"resolution_type", update.ResolutionType},
		{"escalated_at", update.EscalatedAt},
		{"acknowledged_at", update.AcknowledgedAt},
		{"acknowledged_by", update.AcknowledgedBy},
		{"snoozed_until", update.SnoozedUntil},
		{"snoozed_by", update.SnoozedBy},
		{"snooze_reason", update.SnoozeReason},
		{"failure_count", update.FailureCount},
		{"relapse_count", update.RelapseCount},
		{"flap_level", update.FlapLevel},
		{"last_reopened_at", update.LastReopenedAt},
		{"title", update.Title},
		{"description", update.Description},
		{"details", update.Details},
		{"caused_by_incident_uid", update.CausedByIncidentUID},
		{"paging_suppressed", update.PagingSuppressed},
		{"postmortem", update.Postmortem},
		{"postmortem_updated_at", update.PostmortemUpdatedAt},
		{"postmortem_updated_by", update.PostmortemUpdatedBy},
	}

	for i := range setters {
		query = applyIncidentSet(query, setters[i].col, setters[i].val)
	}

	return query
}

// applyIncidentSet writes a single Set() if the pointer is non-nil. The
// switch covers every concrete pointer type used in IncidentUpdate.
func applyIncidentSet(query *bun.UpdateQuery, column string, value any) *bun.UpdateQuery {
	switch typed := value.(type) {
	case *string:
		if typed != nil {
			return query.Set(column+" = ?", *typed)
		}
	case *time.Time:
		if typed != nil {
			return query.Set(column+" = ?", *typed)
		}
	case *int:
		if typed != nil {
			return query.Set(column+" = ?", *typed)
		}
	case *models.IncidentState:
		if typed != nil {
			return query.Set(column+" = ?", *typed)
		}
	case *models.JSONMap:
		if typed != nil {
			return query.Set(column+" = ?", *typed)
		}
	case *bool:
		if typed != nil {
			return query.Set(column+" = ?", *typed)
		}
	}

	return query
}

// applyClearFields applies the Clear* boolean fields from IncidentUpdate to set columns to NULL.
func applyClearFields(query *bun.UpdateQuery, update *models.IncidentUpdate) *bun.UpdateQuery {
	if update.ClearResolvedAt {
		query = query.Set("resolved_at = NULL")
	}
	if update.ClearResolvedBy {
		query = query.Set("resolved_by = NULL")
	}
	if update.ClearResolutionType {
		query = query.Set("resolution_type = NULL")
	}
	if update.ClearAcknowledgedAt {
		query = query.Set("acknowledged_at = NULL")
	}
	if update.ClearAcknowledgedBy {
		query = query.Set("acknowledged_by = NULL")
	}
	if update.ClearSnoozedUntil {
		query = query.Set("snoozed_until = NULL")
	}
	if update.ClearSnoozedBy {
		query = query.Set("snoozed_by = NULL")
	}
	if update.ClearSnoozeReason {
		query = query.Set("snooze_reason = NULL")
	}
	if update.ClearCausedByIncidentUID {
		query = query.Set("caused_by_incident_uid = NULL")
	}
	return query
}

// CreateIncident inserts an incident, claiming its short per-org number first.
// The retry-on-collision loop lives in db.CreateIncidentWithNumber so both
// engines behave identically.
func (s *Service) CreateIncident(ctx context.Context, incident *models.Incident) error {
	return s.createIncident(ctx, s.db, incident)
}

// createIncident runs the numbered insert on idb: the shared pool, or the
// transaction of CreateIncidentOnLiveCheck. Inside a transaction each attempt
// runs under its own savepoint, so a number collision rolls back that attempt
// only and the retry loop goes on in the same transaction (on PostgreSQL a
// failed statement otherwise aborts the whole transaction).
func (s *Service) createIncident(ctx context.Context, idb bun.IDB, incident *models.Incident) error {
	nextNumber := func(ctx context.Context, orgUID string) (int64, error) {
		return s.nextIncidentNumber(ctx, idb, orgUID)
	}

	return db.CreateIncidentWithNumber(ctx, incident, nextNumber, func(ctx context.Context) error {
		tx, inTx := idb.(bun.Tx)
		if !inTx {
			_, err := idb.NewInsert().Model(incident).Exec(ctx)

			return err
		}

		return tx.RunInTx(ctx, nil, func(ctx context.Context, sp bun.Tx) error {
			_, err := sp.NewInsert().Model(incident).Exec(ctx)

			return err
		})
	})
}

// CreateIncidentOnLiveCheck inserts the incident only if its check is live,
// serialized against DeleteCheck (spec 2026-12-03-02). See withLiveCheckLock.
func (s *Service) CreateIncidentOnLiveCheck(ctx context.Context, incident *models.Incident) (bool, error) {
	return s.withLiveCheckLock(ctx, incident.CheckUID, func(ctx context.Context, tx bun.Tx) error {
		return s.createIncident(ctx, tx, incident)
	})
}

// ReopenIncidentOnLiveCheck applies a reopen update only if the check is live,
// serialized against DeleteCheck (spec 2026-12-03-02). See withLiveCheckLock.
func (s *Service) ReopenIncidentOnLiveCheck(
	ctx context.Context, checkUID, incidentUID string, update *models.IncidentUpdate,
) (bool, error) {
	return s.withLiveCheckLock(ctx, checkUID, func(ctx context.Context, tx bun.Tx) error {
		return s.updateIncident(ctx, tx, incidentUID, update)
	})
}

// withLiveCheckLock runs locked in a transaction that first takes a FOR SHARE
// lock on the check row, provided the check is not soft-deleted. It reports
// whether the check was live (false: locked was not called, no error).
//
// DeleteCheck's UPDATE checks takes the row's exclusive lock, so the two
// serialize: an open that arrives during a delete waits for its commit and
// then no longer sees a live row; a delete that arrives during an open waits
// for the open's commit, and its following incident UPDATE (a later statement,
// a fresh snapshot at READ COMMITTED) sees and resolves the new incident. A
// plain read before the insert, or an INSERT ... WHERE EXISTS, leaks an
// active incident on a deleted check (spec 2026-12-03-02).
//
// locked must only use tx: a write to the check row through the pool would wait on
// this very lock.
func (s *Service) withLiveCheckLock(
	ctx context.Context, checkUID string, locked func(ctx context.Context, tx bun.Tx) error,
) (bool, error) {
	live := false

	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		var one int

		query := tx.NewSelect().
			Model((*models.Check)(nil)).
			ColumnExpr("1").
			Where("uid = ?", checkUID).
			Where("deleted_at IS NULL").
			For("SHARE")

		if err := query.Scan(ctx, &one); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}

			return err
		}

		live = true

		return locked(ctx, tx)
	})
	if err != nil {
		return false, err
	}

	return live, nil
}

// nextIncidentNumber returns MAX(number)+1 for an organization. Soft-deleted
// rows are deliberately counted: a number is never reused.
func (s *Service) nextIncidentNumber(ctx context.Context, idb bun.IDB, orgUID string) (int64, error) {
	var next int64

	err := idb.NewSelect().
		Model((*models.Incident)(nil)).
		ColumnExpr("COALESCE(MAX(number), 0) + 1").
		Where("organization_uid = ?", orgUID).
		Scan(ctx, &next)

	return next, err
}

// GetIncidentByNumber resolves the short `#42` reference within an
// organization. The unique index on (organization_uid, number) makes this a
// single-row lookup.
func (s *Service) GetIncidentByNumber(ctx context.Context, orgUID string, number int64) (*models.Incident, error) {
	incident := new(models.Incident)

	err := s.db.NewSelect().
		Model(incident).
		Where("organization_uid = ?", orgUID).
		Where("number = ?", number).
		Where("deleted_at IS NULL").
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return incident, nil
}

func (s *Service) GetIncident(ctx context.Context, orgUID, uid string) (*models.Incident, error) {
	incident := new(models.Incident)

	err := s.db.NewSelect().
		Model(incident).
		Where("organization_uid = ?", orgUID).
		Where("uid = ?", uid).
		Where("deleted_at IS NULL").
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return incident, nil
}

func (s *Service) FindActiveIncidentByCheckUID(ctx context.Context, checkUID string) (*models.Incident, error) {
	incident := new(models.Incident)

	// Matched on incidents.check_uid alone. Group incidents are historical
	// (spec 2026-08-24-14): the OR-branch that also matched an
	// incident_member_checks row is gone, because that binding is exactly how
	// a check's own failure disappeared into another check's incident — the
	// prod check joined a stale nonprod group incident, and its page showed no
	// incident at all. The v0.18.0 migration resolves every remaining active
	// group incident, so nothing can be reached through a member row anyway.
	//
	// Restricted to check incidents: a burn incident carries a representative
	// check purely so channel/escalation resolution has an anchor, and if this
	// lookup returned one the check-result state machine would read a burning
	// SLO as "this check is already down" and stop opening real incidents for
	// it (spec 2026-08-21-08).
	err := s.db.NewSelect().
		Model(incident).
		Where("kind = ?", models.IncidentKindCheck).
		// A declared incident (spec 2026-11-29-04) is a human's: the check pipeline
		// never matches, bumps, reopens or auto-resolves it.
		Where("source = ?", models.IncidentSourceCheck).
		Where("state = ?", models.IncidentStateActive).
		Where("deleted_at IS NULL").
		Where("check_uid = ?", checkUID).
		Limit(1).
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return incident, nil
}

func (s *Service) FindRecentlyResolvedIncidentByCheckUID(
	ctx context.Context, checkUID string, since time.Time,
) (*models.Incident, error) {
	incident := new(models.Incident)

	err := s.db.NewSelect().
		Model(incident).
		// Check incidents only — see FindActiveIncidentByCheckUID.
		Where("kind = ?", models.IncidentKindCheck).
		// A declared incident (spec 2026-11-29-04) is a human's: the check pipeline
		// never matches, bumps, reopens or auto-resolves it.
		Where("source = ?", models.IncidentSourceCheck).
		Where("check_uid = ?", checkUID).
		Where("check_group_uid IS NULL").
		Where("state = ?", models.IncidentStateResolved).
		Where("resolved_at >= ?", since).
		// DeleteCheck resolved it: the check is gone, it must never come back
		// (spec 2026-12-03-02).
		Where("resolution_type IS DISTINCT FROM ?", models.ResolutionTypeCheckDeleted).
		Where("deleted_at IS NULL").
		Order("resolved_at DESC").
		Limit(1).
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return incident, nil
}

// ListIncidentMemberChecks returns all member rows for a group incident.
func (s *Service) ListIncidentMemberChecks(
	ctx context.Context, incidentUID string,
) ([]*models.IncidentMemberCheck, error) {
	var members []*models.IncidentMemberCheck

	err := s.db.NewSelect().
		Model(&members).
		Where("incident_uid = ?", incidentUID).
		Order("first_failure_at ASC").
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return members, nil
}

// ListIncidentMemberChecksByIncidentUIDs returns member rows for several
// group incidents at once, grouped by incident UID. A single batched query
// replaces one ListIncidentMemberChecks call per group incident on a
// response page. Unlike GetChecksByUIDs, incidentUIDs is NOT chunked: it is
// at most one entry per incident on the page, and the page itself is capped
// by base.ParsePageLimit (100) — nowhere near either engine's bound-parameter
// ceiling.
func (s *Service) ListIncidentMemberChecksByIncidentUIDs(
	ctx context.Context, incidentUIDs []string,
) (map[string][]*models.IncidentMemberCheck, error) {
	if len(incidentUIDs) == 0 {
		return make(map[string][]*models.IncidentMemberCheck), nil
	}

	var members []*models.IncidentMemberCheck
	err := s.db.NewSelect().
		Model(&members).
		Where("incident_uid IN (?)", bun.List(incidentUIDs)).
		Order("incident_uid ASC", "first_failure_at ASC").
		Scan(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list incident member checks by incident uids: %w", err)
	}

	membersByIncident := make(map[string][]*models.IncidentMemberCheck)
	for _, member := range members {
		membersByIncident[member.IncidentUID] = append(membersByIncident[member.IncidentUID], member)
	}

	return membersByIncident, nil
}

// GetIncidentMemberCheck returns a single member row, or sql.ErrNoRows.
func (s *Service) GetIncidentMemberCheck(
	ctx context.Context, incidentUID, checkUID string,
) (*models.IncidentMemberCheck, error) {
	member := new(models.IncidentMemberCheck)

	err := s.db.NewSelect().
		Model(member).
		Where("incident_uid = ?", incidentUID).
		Where("check_uid = ?", checkUID).
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return member, nil
}

// UpsertIncidentMemberCheck inserts or updates a member row.
func (s *Service) UpsertIncidentMemberCheck(ctx context.Context, member *models.IncidentMemberCheck) error {
	_, err := s.db.NewInsert().
		Model(member).
		On("CONFLICT (incident_uid, check_uid) DO UPDATE").
		Set("last_failure_at = EXCLUDED.last_failure_at").
		Set("failure_count = EXCLUDED.failure_count").
		Set("currently_failing = EXCLUDED.currently_failing").
		Set("last_recovery_at = EXCLUDED.last_recovery_at").
		Exec(ctx)

	return err
}

// UpdateIncidentMemberCheck applies a partial update to a member row.
func (s *Service) UpdateIncidentMemberCheck(
	ctx context.Context, incidentUID, checkUID string, update *models.IncidentMemberUpdate,
) error {
	query := s.db.NewUpdate().
		Model((*models.IncidentMemberCheck)(nil)).
		Where("incident_uid = ?", incidentUID).
		Where("check_uid = ?", checkUID)

	hasUpdate := false

	if update.LastFailureAt != nil {
		query = query.Set("last_failure_at = ?", *update.LastFailureAt)
		hasUpdate = true
	}

	if update.LastRecoveryAt != nil {
		query = query.Set("last_recovery_at = ?", *update.LastRecoveryAt)
		hasUpdate = true
	}

	if update.FailureCount != nil {
		query = query.Set("failure_count = ?", *update.FailureCount)
		hasUpdate = true
	}

	if update.CurrentlyFailing != nil {
		query = query.Set("currently_failing = ?", *update.CurrentlyFailing)
		hasUpdate = true
	}

	if !hasUpdate {
		return nil
	}

	_, err := query.Exec(ctx)

	return err
}

// CountFailingIncidentMembers returns the number of members with currently_failing = true.
func (s *Service) CountFailingIncidentMembers(ctx context.Context, incidentUID string) (int, error) {
	count, err := s.db.NewSelect().
		Model((*models.IncidentMemberCheck)(nil)).
		Where("incident_uid = ?", incidentUID).
		Where("currently_failing = TRUE").
		Count(ctx)

	return count, err
}

// applyIncidentsCheckFilter narrows to the incidents of filter.CheckUIDs and,
// with IncludeCoveringDeclared, to the declared incidents covering one of
// them directly or through its group (spec 2026-12-07-01).
func applyIncidentsCheckFilter(query *bun.SelectQuery, filter *models.ListIncidentsFilter) *bun.SelectQuery {
	if !filter.IncludeCoveringDeclared {
		return query.Where("check_uid IN (?)", bun.List(filter.CheckUIDs))
	}

	return query.Where(
		"(check_uid IN (?) OR (source = ? AND uid IN ("+
			"SELECT t.incident_uid FROM incident_targets AS t WHERE t.check_uid IN (?) "+
			"OR EXISTS (SELECT 1 FROM checks AS c WHERE c.uid IN (?) "+
			"AND c.check_group_uid IN ("+db.CheckGroupSubtreeSQL("t.check_group_uid")+")))))",
		bun.List(filter.CheckUIDs), models.IncidentSourceDeclared,
		bun.List(filter.CheckUIDs), bun.List(filter.CheckUIDs),
	)
}

// applyIncidentsFilter applies every ListIncidentsFilter predicate except
// cursor and limit, so the list query and the COUNT query built from the
// same filter can never drift apart.
func applyIncidentsFilter(query *bun.SelectQuery, filter *models.ListIncidentsFilter) *bun.SelectQuery {
	query = query.
		Where("organization_uid = ?", filter.OrganizationUID).
		Where("deleted_at IS NULL")

	if len(filter.CheckUIDs) > 0 {
		query = applyIncidentsCheckFilter(query, filter)
	}

	if filter.CheckGroupUID != "" {
		query = query.Where("check_group_uid IN ("+db.CheckGroupSubtreeSQL("?")+")", filter.CheckGroupUID)
	}

	if filter.MemberCheckUID != "" {
		// Match per-check incidents with this check_uid OR group incidents that
		// include the check (currently or historically).
		query = query.Where(
			"(check_uid = ? OR uid IN ("+
				"SELECT incident_uid FROM incident_member_checks WHERE check_uid = ?))",
			filter.MemberCheckUID, filter.MemberCheckUID,
		)
	}

	if len(filter.States) > 0 {
		query = query.Where("state IN (?)", bun.List(filter.States))
	}

	// Empty Kinds means every kind, deliberately: the dashboard's incident
	// list shows burn alerts next to check outages. Only the callers that
	// derive DOWNTIME from incidents narrow it.
	if len(filter.Kinds) > 0 {
		query = query.Where("kind IN (?)", bun.List(filter.Kinds))
	}

	if filter.Since != nil {
		query = query.Where("started_at >= ?", *filter.Since)
	}

	if filter.Until != nil {
		query = query.Where("started_at < ?", *filter.Until)
	}

	if filter.ActiveSince != nil {
		query = query.Where("(resolved_at IS NULL OR resolved_at >= ?)", *filter.ActiveSince)
	}

	if filter.HideSuppressed {
		query = query.Where("paging_suppressed = ?", false)
	}

	if filter.AckedOnly {
		// Acked = active with non-NULL acknowledged_at. Snoozed-but-not-yet
		// expired counts as snoozed, not just acked, so exclude it here.
		query = query.
			Where("acknowledged_at IS NOT NULL").
			Where("(snoozed_until IS NULL OR snoozed_until <= ?)", time.Now())
	}

	if filter.SnoozedOnly {
		query = query.Where("snoozed_until > ?", time.Now())
	}

	if filter.CausedByUID != "" {
		query = query.Where("caused_by_incident_uid = ?", filter.CausedByUID)
	}

	return query
}

func (s *Service) ListIncidents(
	ctx context.Context, filter *models.ListIncidentsFilter,
) ([]*models.Incident, int64, error) {
	var incidents []*models.Incident

	order := []string{"started_at DESC", "uid DESC"}
	cmp := "<"

	if filter.Ascending {
		order = []string{"started_at ASC", "uid ASC"}
		cmp = ">"
	}

	query := applyIncidentsFilter(
		s.db.NewSelect().Model(&incidents).Order(order...),
		filter,
	)

	countQuery := applyIncidentsFilter(s.db.NewSelect().Model((*models.Incident)(nil)), filter)

	if filter.CursorTimestamp != nil {
		if filter.CursorUID != nil {
			query = query.Where("(started_at "+cmp+" ? OR (started_at = ? AND uid "+cmp+" ?))",
				*filter.CursorTimestamp, *filter.CursorTimestamp, *filter.CursorUID)
		} else {
			query = query.Where("started_at "+cmp+" ?", *filter.CursorTimestamp)
		}
	}

	if filter.SettledBefore != nil {
		query = query.Where("started_at < ?", *filter.SettledBefore)
	}

	if filter.Limit > 0 {
		query = query.Limit(filter.Limit)
	}

	total, err := countQuery.Count(ctx)
	if err != nil {
		return nil, 0, err
	}

	err = query.Scan(ctx)

	return incidents, int64(total), err
}

func (s *Service) UpdateIncident(ctx context.Context, uid string, update *models.IncidentUpdate) error {
	return s.updateIncident(ctx, s.db, uid, update)
}

func (s *Service) updateIncident(ctx context.Context, idb bun.IDB, uid string, update *models.IncidentUpdate) error {
	query := idb.NewUpdate().
		Model((*models.Incident)(nil)).
		Where("uid = ?", uid).
		Where("deleted_at IS NULL").
		Set("updated_at = ?", time.Now())

	query = applyIncidentSetFields(query, update)
	query = applyClearFields(query, update)

	_, err := query.Exec(ctx)

	return err
}

func (s *Service) CountActiveIncidentsByCheckUID(ctx context.Context, checkUID string) (int, error) {
	count, err := s.db.NewSelect().
		Model((*models.Incident)(nil)).
		Where("check_uid = ?", checkUID).
		Where("state = ?", models.IncidentStateActive).
		Where("deleted_at IS NULL").
		Count(ctx)

	return count, err
}

func (s *Service) ListExpiredSnoozedIncidents(ctx context.Context, now time.Time) ([]*models.Incident, error) {
	var incidents []*models.Incident

	err := s.db.NewSelect().
		Model(&incidents).
		// Unsnoozing schedules a reminder, which notifies: an incident of a
		// deleted organization must not be woken up.
		Join("JOIN organizations AS o ON o.uid = incident.organization_uid").
		Where("incident.state = ?", models.IncidentStateActive).
		Where("incident.snoozed_until IS NOT NULL").
		Where("incident.snoozed_until <= ?", now).
		Where("incident.deleted_at IS NULL").
		Where("o.deleted_at IS NULL").
		Order("incident.snoozed_until ASC").
		Scan(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list expired snoozed incidents: %w", err)
	}

	return incidents, nil
}

// ClaimIncidentReminder is the compare-and-set that lets exactly one reminder
// job send per interval (spec 2026-10-12-16). See db.Service.
func (s *Service) ClaimIncidentReminder(
	ctx context.Context, incidentUID string, expectedCount int, now time.Time,
) (bool, error) {
	result, err := s.db.NewUpdate().
		Model((*models.Incident)(nil)).
		Set("reminder_count = reminder_count + 1").
		Set("last_reminder_at = ?", now).
		Set("updated_at = ?", now).
		Where("uid = ?", incidentUID).
		Where("reminder_count = ?", expectedCount).
		Where("resolved_at IS NULL").
		Where("acknowledged_at IS NULL").
		Where("(snoozed_until IS NULL OR snoozed_until <= ?)", now).
		Where("deleted_at IS NULL").
		Exec(ctx)
	if err != nil {
		return false, fmt.Errorf("failed to claim incident reminder: %w", err)
	}

	rows, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("failed to read claimed reminder rows: %w", err)
	}

	return rows == 1, nil
}

// UpdateCheckStatusAndClocks writes the check's status, streak,
// status_changed_at and both incident clocks in a single atomic UPDATE,
// replacing the former separate UpdateCheckStatus + UpdateCheckIncidentClocks
// round-trips. See sqlite.go for the tri-state semantics.
func (s *Service) UpdateCheckStatusAndClocks(
	ctx context.Context,
	checkUID string,
	status models.CheckStatus,
	streak int,
	statusChangedAt *time.Time,
	clocks models.IncidentClockUpdate,
) error {
	query := s.db.NewUpdate().
		Model((*models.Check)(nil)).
		Where("uid = ?", checkUID).
		Where("deleted_at IS NULL").
		Set("status = ?", status).
		Set("status_streak = ?", streak).
		Set("updated_at = ?", time.Now())

	if statusChangedAt != nil {
		query = query.Set("status_changed_at = ?", *statusChangedAt)
	}

	if clocks.FirstFailureAt != nil {
		query = query.Set("first_failure_at = ?", *clocks.FirstFailureAt)
	} else if clocks.ClearFirstFailureAt {
		query = query.Set("first_failure_at = NULL")
	}
	if clocks.FirstSuccessSinceFailureAt != nil {
		query = query.Set("first_success_since_failure_at = ?", *clocks.FirstSuccessSinceFailureAt)
	} else if clocks.ClearFirstSuccessSinceFailureAt {
		query = query.Set("first_success_since_failure_at = NULL")
	}

	_, err := query.Exec(ctx)

	return err
}

// UpdateCheckFlapState persists the rolling flap counter and the last-outage
// timestamp on a check. Written only on the rare incident open/reopen — never
// on the per-result hot path. See spec 2026-06-30-07.
func (s *Service) UpdateCheckFlapState(
	ctx context.Context, checkUID string, flapCount int, lastOutageAt time.Time,
) error {
	_, err := s.db.NewUpdate().
		Model((*models.Check)(nil)).
		Where("uid = ?", checkUID).
		Where("deleted_at IS NULL").
		Set("flap_count = ?", flapCount).
		Set("last_outage_at = ?", lastOutageAt).
		Set("updated_at = ?", time.Now()).
		Exec(ctx)

	return err
}

// Event operations

func (s *Service) CreateEvent(ctx context.Context, event *models.Event) error {
	// Every event row passes through here, including the ones services build
	// by hand with models.NewEvent, so this is where an action taken under a
	// super-admin impersonation token is guaranteed to name the admin.
	audit.StampImpersonation(ctx, event)

	_, err := s.db.NewInsert().Model(event).Exec(ctx)
	return err
}

// ListEventsAcrossOrganizations is ListEvents without the organization
// predicate: the forward read of a server-wide audit stream. It runs on
// idx_events_created (created_at), like the org-scoped read without its
// leading column.
func (s *Service) ListEventsAcrossOrganizations(
	ctx context.Context, filter *models.ListEventsFilter,
) ([]*models.Event, error) {
	across := *filter
	across.AcrossOrganizations = true

	return s.ListEvents(ctx, &across)
}

func (s *Service) ListEvents(ctx context.Context, filter *models.ListEventsFilter) ([]*models.Event, error) {
	var events []*models.Event

	query := s.db.NewSelect().Model(&events)

	if !filter.AcrossOrganizations {
		query = query.Where("organization_uid = ?", filter.OrganizationUID)
	}

	// uid is part of the sort key, not decoration: the keyset cursor's
	// predicate is (created_at < ? OR (created_at = ? AND uid < ?)), which
	// only works if rows sharing a created_at have a DEFINED order. Without
	// this tie-break an audit trail — which bulk-inserts within the same
	// microsecond constantly — could skip events at a page boundary.
	if filter.Ascending {
		query = query.Order("created_at ASC", "uid ASC")
	} else {
		query = query.Order("created_at DESC", "uid DESC")
	}

	query = applyEventFilters(query, filter)

	if filter.CursorTimestamp != nil {
		cmp := "<"
		if filter.Ascending {
			cmp = ">"
		}

		if filter.CursorUID != nil {
			// The redundant `created_at >= cursor` bound is what lets the planner
			// start an index range scan at the cursor: the OR alone is opaque to
			// it and a stream far behind the head scanned (and discarded) every
			// older row (measured on 3M rows, spec 2026-12-16-07).
			cmpEq := cmp + "="
			query = query.Where("created_at "+cmpEq+" ?", *filter.CursorTimestamp).
				Where("(created_at "+cmp+" ? OR (created_at = ? AND uid "+cmp+" ?))",
					*filter.CursorTimestamp, *filter.CursorTimestamp, *filter.CursorUID)
		} else {
			query = query.Where("created_at "+cmp+" ?", *filter.CursorTimestamp)
		}
	}

	if filter.SettledBefore != nil {
		query = query.Where("created_at < ?", *filter.SettledBefore)
	}

	if filter.Limit > 0 {
		query = query.Limit(filter.Limit)
	}

	err := query.Scan(ctx)

	return events, err
}

// applyEventFilters folds the ListEvents predicates onto the query. Split out
// of ListEvents so that function stays inside the cyclomatic-complexity budget
// as the audit trail's filter set grows; it is a straight-line list of
// independent `if`s and carries no logic of its own.
func applyEventFilters(query *bun.SelectQuery, filter *models.ListEventsFilter) *bun.SelectQuery {
	if filter.IncidentUID != nil {
		query = query.Where("incident_uid = ?", *filter.IncidentUID)
	}

	if filter.CheckUID != nil {
		query = query.Where("check_uid = ?", *filter.CheckUID)
	}

	query = applyEventIncludes(query, filter)

	// Exclusions are ANDed on top and therefore cannot be argued away by any
	// caller-supplied include filter — this is what makes "auth events are
	// admin-only" hold for `?type=auth` as well as for an unfiltered listing.
	query = applyEventExclusions(query, filter)
	query = applyEventStreamFilters(query, filter)

	if filter.ActorType != nil {
		query = query.Where("actor_type = ?", *filter.ActorType)
	}

	if filter.ActorUID != nil {
		query = query.Where("actor_uid = ?", *filter.ActorUID)
	}

	if filter.SourceIP != nil {
		query = query.Where("source_ip = ?", *filter.SourceIP)
	}

	// The target is polymorphic, so it lives in the payload rather than in a
	// column of its own. jsonb's ->> is the Postgres half; the SQLite store
	// spells the identical predicate with json_extract.
	query = applyEventTargetFilters(query, filter)

	return query
}

// applyEventIncludes ORs the type include predicates inside one AND group:
// "?eventType=check.created&type=auth" means "either", not "both", which
// would be unsatisfiable. The AlsoTarget branch is how an audit stream always
// carries the events about its own integration (spec 2026-12-16-02 §5).
func applyEventIncludes(query *bun.SelectQuery, filter *models.ListEventsFilter) *bun.SelectQuery {
	alsoTarget := filter.AlsoTargetUID != "" && len(filter.AlsoTargetEventTypes) > 0
	if len(filter.EventTypes) == 0 && len(filter.EventTypePrefixes) == 0 && !alsoTarget {
		return query
	}

	return query.WhereGroup(" AND ", func(group *bun.SelectQuery) *bun.SelectQuery {
		if len(filter.EventTypes) > 0 {
			group = group.WhereOr("event_type IN (?)", bun.List(filter.EventTypes))
		}

		for _, prefix := range filter.EventTypePrefixes {
			group = group.WhereOr("event_type LIKE ? ESCAPE ?",
				models.EventTypeLikePattern(prefix), models.EventTypeLikeEscape)
		}

		if alsoTarget {
			group = group.WhereGroup(" OR ", func(own *bun.SelectQuery) *bun.SelectQuery {
				return own.
					Where("event_type IN (?)", bun.List(filter.AlsoTargetEventTypes)).
					Where("payload->>'target_uid' = ?", filter.AlsoTargetUID)
			})
		}

		return group
	})
}

// applyEventStreamFilters folds the audit-stream predicates: a uid list and
// the exact types that are never streamed.
func applyEventStreamFilters(query *bun.SelectQuery, filter *models.ListEventsFilter) *bun.SelectQuery {
	if len(filter.UIDs) > 0 {
		query = query.Where("uid IN (?)", bun.List(filter.UIDs))
	}

	if len(filter.ExcludeEventTypes) > 0 {
		query = query.Where("event_type NOT IN (?)", bun.List(filter.ExcludeEventTypes))
	}

	return query
}

// applyEventExclusions ANDs the hidden families onto the query. With
// OwnFailedLoginEmail set, the exclusion becomes
// `(NOT LIKE … AND NOT LIKE …) OR (auth.login_failed AND email = ?)`, wrapped
// in its own AND group: the one exception a member gets (their own failed
// sign-ins) stays an exception every other filter still narrows.
func applyEventExclusions(query *bun.SelectQuery, filter *models.ListEventsFilter) *bun.SelectQuery {
	if len(filter.ExcludeEventTypePrefixes) == 0 {
		return query
	}

	exclude := func(group *bun.SelectQuery) *bun.SelectQuery {
		for _, prefix := range filter.ExcludeEventTypePrefixes {
			group = group.Where("event_type NOT LIKE ? ESCAPE ?",
				models.EventTypeLikePattern(prefix), models.EventTypeLikeEscape)
		}

		return group
	}

	if filter.OwnFailedLoginEmail == "" {
		return exclude(query)
	}

	return query.WhereGroup(" AND ", func(group *bun.SelectQuery) *bun.SelectQuery {
		return group.
			WhereGroup(" AND ", exclude).
			WhereGroup(" OR ", func(own *bun.SelectQuery) *bun.SelectQuery {
				return own.
					Where("event_type = ?", models.EventTypeAuthLoginFailed).
					Where("lower(payload->>'email') = lower(?)", filter.OwnFailedLoginEmail)
			})
	})
}

// applyEventTargetFilters folds the polymorphic target predicates onto the
// query. Separate from applyEventFilters purely to keep both inside the
// cyclomatic-complexity budget; these are the ones that reach INTO the
// payload rather than into a column.
func applyEventTargetFilters(query *bun.SelectQuery, filter *models.ListEventsFilter) *bun.SelectQuery {
	if filter.TargetUID != nil {
		query = query.Where("payload->>'target_uid' = ?", *filter.TargetUID)
	}

	if filter.TargetType != nil {
		query = query.Where("payload->>'target_type' = ?", *filter.TargetType)
	}

	// One box, two things an operator might paste into it: the exact UID from
	// a URL, or the name they remember. ILIKE on the name half is what makes
	// the "name or UID" label true.
	if filter.TargetSearch != nil && *filter.TargetSearch != "" {
		query = query.WhereGroup(" AND ", func(group *bun.SelectQuery) *bun.SelectQuery {
			return group.
				WhereOr("payload->>'target_uid' = ?", *filter.TargetSearch).
				WhereOr("payload->>'target_name' ILIKE ? ESCAPE ?",
					models.LikeContainsPattern(*filter.TargetSearch), models.EventTypeLikeEscape)
		})
	}

	if filter.Since != nil {
		query = query.Where("created_at >= ?", *filter.Since)
	}

	if filter.Until != nil {
		query = query.Where("created_at < ?", *filter.Until)
	}

	return query
}

// UpdateEventPayload replaces one event's payload in place.
//
// events is otherwise strictly append-only; the single exception is
// auth.login_failed folding (spec 2026-08-21-09), where repeats of the same
// (org, email, IP) inside a short window bump a counter on the row that is
// already there instead of writing a new row per attempt. Anything else
// mutating an audit row would be a bug.
func (s *Service) UpdateEventPayload(ctx context.Context, uid string, payload models.JSONMap) error {
	_, err := s.db.NewUpdate().
		Model((*models.Event)(nil)).
		Set("payload = ?", payload).
		Where("uid = ?", uid).
		Exec(ctx)

	return err
}

// DeleteEventsBefore hard-deletes up to limit events created before the cutoff
// and reports how many rows went. Batched so a first sweep on a long-lived
// installation cannot hold one enormous transaction.
func (s *Service) DeleteEventsBefore(ctx context.Context, before time.Time, limit int) (int64, error) {
	if limit <= 0 {
		return 0, nil
	}

	res, err := s.db.NewDelete().
		Model((*models.Event)(nil)).
		Where("uid IN (?)",
			s.db.NewSelect().
				Model((*models.Event)(nil)).
				Column("uid").
				Where("created_at < ?", before).
				Order("created_at ASC").
				Limit(limit),
		).
		Exec(ctx)
	if err != nil {
		return 0, err
	}

	return res.RowsAffected()
}

// DeleteOrgEventsBefore hard-deletes up to limit events of one organization
// created before the cutoff (spec 2026-12-16-32: an organization that raised
// its audit retention is swept at its own horizon).
func (s *Service) DeleteOrgEventsBefore(
	ctx context.Context, orgUID string, before time.Time, limit int,
) (int64, error) {
	if limit <= 0 {
		return 0, nil
	}

	res, err := s.db.NewDelete().
		Model((*models.Event)(nil)).
		Where("uid IN (?)",
			s.db.NewSelect().
				Model((*models.Event)(nil)).
				Column("uid").
				Where("organization_uid = ?", orgUID).
				Where("created_at < ?", before).
				Order("created_at ASC").
				Limit(limit),
		).
		Exec(ctx)
	if err != nil {
		return 0, err
	}

	return res.RowsAffected()
}

// DeleteEventsBeforeExcludingOrgs is DeleteEventsBefore for every organization
// but the excluded ones. With no exclusion it is exactly DeleteEventsBefore,
// on the created_at index.
func (s *Service) DeleteEventsBeforeExcludingOrgs(
	ctx context.Context, before time.Time, excludedOrgUIDs []string, limit int,
) (int64, error) {
	if len(excludedOrgUIDs) == 0 {
		return s.DeleteEventsBefore(ctx, before, limit)
	}

	if limit <= 0 {
		return 0, nil
	}

	res, err := s.db.NewDelete().
		Model((*models.Event)(nil)).
		Where("uid IN (?)",
			s.db.NewSelect().
				Model((*models.Event)(nil)).
				Column("uid").
				Where("created_at < ?", before).
				Where("organization_uid NOT IN (?)", bun.List(excludedOrgUIDs)).
				Order("created_at ASC").
				Limit(limit),
		).
		Exec(ctx)
	if err != nil {
		return 0, err
	}

	return res.RowsAffected()
}

// GetStateEntry retrieves a state entry by organization and key.
func (s *Service) GetStateEntry(ctx context.Context, orgUID *string, key string) (*models.StateEntry, error) {
	entry := new(models.StateEntry)

	query := s.db.NewSelect().
		Model(entry).
		Where("key = ?", key).
		Where("deleted_at IS NULL").
		Where("(expires_at IS NULL OR expires_at > NOW())")

	if orgUID != nil {
		query = query.Where("organization_uid = ?", *orgUID)
	} else {
		query = query.Where("organization_uid IS NULL")
	}

	err := query.Scan(ctx)

	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil //nolint:nilnil // Entry not found is not an error
	}

	if err != nil {
		return nil, fmt.Errorf("failed to get state entry: %w", err)
	}

	return entry, nil
}

// SetStateEntry creates or updates a state entry.
//
// PostgreSQL (and SQLite) treat NULL values as distinct in UNIQUE
// constraints by default, so INSERT … ON CONFLICT(organization_uid, key)
// does not fire when organization_uid is NULL — duplicate global rows
// would silently accumulate. To keep callers' upsert intent honest we
// run an explicit UPDATE first when orgUID is nil; if no row matches we
// fall through to INSERT.
func (s *Service) SetStateEntry(
	ctx context.Context, orgUID *string, key string, value *models.JSONMap, ttl *time.Duration,
) error {
	now := time.Now()

	var expiresAt *time.Time
	if ttl != nil {
		ts := now.Add(*ttl)
		expiresAt = &ts
	}

	if orgUID == nil {
		res, err := s.db.NewUpdate().
			Model((*models.StateEntry)(nil)).
			Where("organization_uid IS NULL").
			Where("key = ?", key).
			Set("value = ?", value).
			Set("expires_at = ?", expiresAt).
			Set("updated_at = ?", now).
			Set("deleted_at = NULL").
			Exec(ctx)
		if err != nil {
			return fmt.Errorf("failed to update state entry: %w", err)
		}

		rows, _ := res.RowsAffected()
		if rows > 0 {
			return nil
		}
	}

	entry := models.NewStateEntry(orgUID, key)
	entry.Value = value
	entry.ExpiresAt = expiresAt

	_, err := s.db.NewInsert().
		Model(entry).
		On("CONFLICT (organization_uid, key) DO UPDATE").
		Set("value = EXCLUDED.value").
		Set("expires_at = EXCLUDED.expires_at").
		Set("updated_at = ?", now).
		Set("deleted_at = NULL").
		Exec(ctx)
	if err != nil {
		return fmt.Errorf("failed to set state entry: %w", err)
	}

	return nil
}

// DeleteStateEntry soft-deletes a state entry, returning whether a live row
// existed to delete (compare-and-set on deleted_at IS NULL): false means the
// entry was already deleted (or never existed) — a replay of a prior consume.
func (s *Service) DeleteStateEntry(ctx context.Context, orgUID *string, key string) (bool, error) {
	query := s.db.NewUpdate().
		Model((*models.StateEntry)(nil)).
		Set("deleted_at = ?", time.Now()).
		Where("key = ?", key).
		Where("deleted_at IS NULL")

	if orgUID != nil {
		query = query.Where("organization_uid = ?", *orgUID)
	} else {
		query = query.Where("organization_uid IS NULL")
	}

	res, err := query.Exec(ctx)
	if err != nil {
		return false, fmt.Errorf("failed to delete state entry: %w", err)
	}

	affected, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("failed to read delete state entry result: %w", err)
	}

	return affected > 0, nil
}

// GetUserStateEntry retrieves a user-scoped state entry by user and key.
//
// The org-scoped GetStateEntry above cannot serve this: passing a nil orgUID
// selects on `organization_uid IS NULL`, which matches every user's row at
// once. Scoping on user_uid is what makes one user's UI state invisible to
// another's.
func (s *Service) GetUserStateEntry(ctx context.Context, userUID, key string) (*models.StateEntry, error) {
	entry := new(models.StateEntry)

	err := s.db.NewSelect().
		Model(entry).
		Where("user_uid = ?", userUID).
		Where("organization_uid IS NULL").
		Where("key = ?", key).
		Where("deleted_at IS NULL").
		Where("(expires_at IS NULL OR expires_at > NOW())").
		Scan(ctx)

	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil //nolint:nilnil // Entry not found is not an error
	}

	if err != nil {
		return nil, fmt.Errorf("failed to get user state entry: %w", err)
	}

	return entry, nil
}

// SetUserStateEntry creates or updates a user-scoped state entry.
//
// The table's only unique constraint is (organization_uid, key), which does
// not cover user-scoped rows, so ON CONFLICT has nothing to fire on. Mirror
// the global-entry branch of SetStateEntry: UPDATE first (which also
// resurrects a soft-deleted row by clearing deleted_at), and INSERT only when
// no row matched.
func (s *Service) SetUserStateEntry(
	ctx context.Context, userUID, key string, value *models.JSONMap, ttl *time.Duration,
) error {
	now := time.Now()

	var expiresAt *time.Time

	if ttl != nil {
		ts := now.Add(*ttl)
		expiresAt = &ts
	}

	res, err := s.db.NewUpdate().
		Model((*models.StateEntry)(nil)).
		Where("user_uid = ?", userUID).
		Where("organization_uid IS NULL").
		Where("key = ?", key).
		Set("value = ?", value).
		Set("expires_at = ?", expiresAt).
		Set("updated_at = ?", now).
		Set("deleted_at = NULL").
		Exec(ctx)
	if err != nil {
		return fmt.Errorf("failed to update user state entry: %w", err)
	}

	if rows, _ := res.RowsAffected(); rows > 0 {
		return nil
	}

	entry := models.NewUserStateEntry(userUID, key)
	entry.Value = value
	entry.ExpiresAt = expiresAt

	if _, insertErr := s.db.NewInsert().Model(entry).Exec(ctx); insertErr != nil {
		return fmt.Errorf("failed to set user state entry: %w", insertErr)
	}

	return nil
}

// DeleteUserStateEntry soft-deletes a user-scoped state entry, returning
// whether a live row existed to delete.
func (s *Service) DeleteUserStateEntry(ctx context.Context, userUID, key string) (bool, error) {
	res, err := s.db.NewUpdate().
		Model((*models.StateEntry)(nil)).
		Set("deleted_at = ?", time.Now()).
		Where("user_uid = ?", userUID).
		Where("organization_uid IS NULL").
		Where("key = ?", key).
		Where("deleted_at IS NULL").
		Exec(ctx)
	if err != nil {
		return false, fmt.Errorf("failed to delete user state entry: %w", err)
	}

	affected, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("failed to read delete user state entry result: %w", err)
	}

	return affected > 0, nil
}

// ListStateEntries returns all entries matching the key prefix.
func (s *Service) ListStateEntries(
	ctx context.Context, orgUID *string, keyPrefix string,
) ([]*models.StateEntry, error) {
	var entries []*models.StateEntry

	query := s.db.NewSelect().
		Model(&entries).
		Where("deleted_at IS NULL").
		Where("(expires_at IS NULL OR expires_at > NOW())").
		Order("key")

	if orgUID != nil {
		query = query.Where("organization_uid = ?", *orgUID)
	} else {
		query = query.Where("organization_uid IS NULL")
	}

	if keyPrefix != "" {
		query = query.Where("key LIKE ?", keyPrefix+"%")
	}

	err := query.Scan(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list state entries: %w", err)
	}

	return entries, nil
}

// GetOrCreateStateEntry returns existing entry or creates new one.
func (s *Service) GetOrCreateStateEntry(
	ctx context.Context, orgUID *string, key string, defaultValue *models.JSONMap, ttl *time.Duration,
) (*models.StateEntry, bool, error) {
	// First, try to get existing entry
	existing, err := s.GetStateEntry(ctx, orgUID, key)
	if err != nil {
		return nil, false, err
	}

	if existing != nil {
		return existing, false, nil
	}

	// Entry doesn't exist, create it
	now := time.Now()
	entry := models.NewStateEntry(orgUID, key)
	entry.Value = defaultValue

	if ttl != nil {
		expiresAt := now.Add(*ttl)
		entry.ExpiresAt = &expiresAt
	}

	// Use ON CONFLICT DO NOTHING to handle race conditions
	res, err := s.db.NewInsert().
		Model(entry).
		On("CONFLICT (organization_uid, key) DO NOTHING").
		Exec(ctx)
	if err != nil {
		return nil, false, fmt.Errorf("failed to create state entry: %w", err)
	}

	rowsAffected, _ := res.RowsAffected()
	if rowsAffected == 0 {
		// Another process created it, fetch the existing entry
		existing, err = s.GetStateEntry(ctx, orgUID, key)
		if err != nil {
			return nil, false, err
		}

		return existing, false, nil
	}

	return entry, true, nil
}

// SetStateEntryIfNotExists creates entry only if key doesn't exist.
func (s *Service) SetStateEntryIfNotExists(
	ctx context.Context, orgUID *string, key string, value *models.JSONMap, ttl *time.Duration,
) (bool, error) {
	now := time.Now()
	entry := models.NewStateEntry(orgUID, key)
	entry.Value = value

	if ttl != nil {
		expiresAt := now.Add(*ttl)
		entry.ExpiresAt = &expiresAt
	}

	res, err := s.db.NewInsert().
		Model(entry).
		On("CONFLICT (organization_uid, key) DO NOTHING").
		Exec(ctx)
	if err != nil {
		return false, fmt.Errorf("failed to set state entry if not exists: %w", err)
	}

	rowsAffected, _ := res.RowsAffected()

	return rowsAffected > 0, nil
}

// BumpGlobalCounter atomically counts one attempt against the global counter
// at key (spec 2026-10-16-13).
//
// Postgres: the global rows have a NULL organization_uid, so the
// unique (organization_uid, key) constraint never fires for them and a
// SELECT … FOR UPDATE cannot lock a row that does not exist yet. The
// increment is therefore serialized per key with a transaction advisory lock
// (two-int4 form, class dblock.ClassGlobalCounter), released at commit.
func (s *Service) BumpGlobalCounter(
	ctx context.Context, key string, limit int, ttl time.Duration,
) (bool, error) {
	limited := false

	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if _, err := tx.NewRaw("SELECT pg_advisory_xact_lock(?, hashtext(?))",
			dblock.ClassGlobalCounter, key).Exec(ctx); err != nil {
			return fmt.Errorf("lock counter %q: %w", key, err)
		}

		now := time.Now()

		var live []*models.StateEntry
		if err := tx.NewSelect().Model(&live).
			Where("organization_uid IS NULL").
			Where("key = ?", key).
			Where("deleted_at IS NULL").
			Where("(expires_at IS NULL OR expires_at > ?)", now).
			Scan(ctx); err != nil {
			return fmt.Errorf("read counter %q: %w", key, err)
		}

		count := 0
		for _, entry := range live {
			count = max(count, models.CounterValue(entry))
		}

		if count >= limit {
			limited = true

			return nil
		}

		value := models.NewCounterValue(count + 1)
		expiresAt := now.Add(ttl)

		res, err := tx.NewUpdate().Model((*models.StateEntry)(nil)).
			Where("organization_uid IS NULL").
			Where("key = ?", key).
			Set("value = ?", value).
			Set("expires_at = ?", expiresAt).
			Set("updated_at = ?", now).
			Set("deleted_at = NULL").
			Exec(ctx)
		if err != nil {
			return fmt.Errorf("bump counter %q: %w", key, err)
		}

		if rows, _ := res.RowsAffected(); rows > 0 {
			return nil
		}

		entry := models.NewStateEntry(nil, key)
		entry.Value = value
		entry.ExpiresAt = &expiresAt

		if _, err := tx.NewInsert().Model(entry).Exec(ctx); err != nil {
			return fmt.Errorf("seed counter %q: %w", key, err)
		}

		return nil
	})
	if err != nil {
		return false, err
	}

	return limited, nil
}

// RaiseGlobalCounter atomically raises the global counter at key to value
// when its live value is below it (spec 2026-11-03-03). Serialized like
// BumpGlobalCounter.
func (s *Service) RaiseGlobalCounter(
	ctx context.Context, key string, value int, ttl time.Duration,
) (bool, error) {
	raised := false

	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if _, err := tx.NewRaw("SELECT pg_advisory_xact_lock(?, hashtext(?))",
			dblock.ClassGlobalCounter, key).Exec(ctx); err != nil {
			return fmt.Errorf("lock counter %q: %w", key, err)
		}

		now := time.Now()

		var live []*models.StateEntry
		if err := tx.NewSelect().Model(&live).
			Where("organization_uid IS NULL").
			Where("key = ?", key).
			Where("deleted_at IS NULL").
			Where("(expires_at IS NULL OR expires_at > ?)", now).
			Scan(ctx); err != nil {
			return fmt.Errorf("read counter %q: %w", key, err)
		}

		for _, entry := range live {
			if models.CounterValue(entry) >= value {
				return nil
			}
		}

		raised = true
		newValue := models.NewCounterValue(value)
		expiresAt := now.Add(ttl)

		res, err := tx.NewUpdate().Model((*models.StateEntry)(nil)).
			Where("organization_uid IS NULL").
			Where("key = ?", key).
			Set("value = ?", newValue).
			Set("expires_at = ?", expiresAt).
			Set("updated_at = ?", now).
			Set("deleted_at = NULL").
			Exec(ctx)
		if err != nil {
			return fmt.Errorf("raise counter %q: %w", key, err)
		}

		if rows, _ := res.RowsAffected(); rows > 0 {
			return nil
		}

		entry := models.NewStateEntry(nil, key)
		entry.Value = newValue
		entry.ExpiresAt = &expiresAt

		if _, err := tx.NewInsert().Model(entry).Exec(ctx); err != nil {
			return fmt.Errorf("seed counter %q: %w", key, err)
		}

		return nil
	})
	if err != nil {
		return false, err
	}

	return raised, nil
}

// AdmitFixedWindows atomically counts one event against every window, or
// against none (spec 2026-09-25-34, "Capture now").
//
// Postgres: every counter row is created if missing (ON CONFLICT DO NOTHING),
// then locked with SELECT … FOR UPDATE in key order, so concurrent admissions
// on the same counter queue behind each other and each sees the previous one's
// write.
func (s *Service) AdmitFixedWindows(
	ctx context.Context, orgUID string, windows []models.FixedWindow, now time.Time,
) (int, time.Duration, error) {
	order := make([]int, len(windows))
	for i := range order {
		order[i] = i
	}

	// A stable lock order across callers, so two admissions sharing counters
	// can never deadlock.
	slices.SortFunc(order, func(a, b int) int { return strings.Compare(windows[a].Key, windows[b].Key) })

	refused := -1

	var retryAfter time.Duration

	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		entries := make([]*models.StateEntry, len(windows))

		for _, idx := range order {
			placeholder := models.NewStateEntry(&orgUID, windows[idx].Key)
			placeholder.ExpiresAt = &now

			if _, err := tx.NewInsert().Model(placeholder).
				On("CONFLICT (organization_uid, key) DO NOTHING").Exec(ctx); err != nil {
				return fmt.Errorf("seed window %q: %w", windows[idx].Key, err)
			}

			entry := new(models.StateEntry)
			query := tx.NewSelect().Model(entry).
				Where("organization_uid = ?", orgUID).
				Where("key = ?", windows[idx].Key)
			query = query.For("UPDATE")

			if err := query.Scan(ctx); err != nil {
				return fmt.Errorf("lock window %q: %w", windows[idx].Key, err)
			}

			entries[idx] = entry
		}

		counts := make([]int, len(windows))
		starts := make([]time.Time, len(windows))

		for idx := range windows {
			window := &windows[idx]
			counts[idx], starts[idx] = window.FixedWindowState(entries[idx], now)

			if counts[idx] >= window.Limit {
				refused = idx
				retryAfter = starts[idx].Add(window.Window).Sub(now)

				return nil
			}
		}

		for idx := range windows {
			window := &windows[idx]
			value := models.FixedWindowValue(counts[idx]+1, starts[idx])
			expiresAt := starts[idx].Add(window.Window)

			if _, err := tx.NewUpdate().Model((*models.StateEntry)(nil)).
				Set("value = ?", &value).
				Set("expires_at = ?", expiresAt).
				Set("updated_at = ?", now).
				Set("deleted_at = NULL").
				Where("uid = ?", entries[idx].UID).
				Exec(ctx); err != nil {
				return fmt.Errorf("count window %q: %w", window.Key, err)
			}
		}

		return nil
	})
	if err != nil {
		return 0, 0, err
	}

	return refused, retryAfter, nil
}

// DeleteExpiredStateEntries removes entries past their expires_at.
func (s *Service) DeleteExpiredStateEntries(ctx context.Context) (int64, error) {
	res, err := s.db.NewUpdate().
		Model((*models.StateEntry)(nil)).
		Set("deleted_at = ?", time.Now()).
		Where("expires_at < NOW()").
		Where("expires_at IS NOT NULL").
		Where("deleted_at IS NULL").
		Exec(ctx)
	if err != nil {
		return 0, fmt.Errorf("failed to delete expired state entries: %w", err)
	}

	count, _ := res.RowsAffected()

	return count, nil
}

// GetSystemParameter retrieves a system parameter by key.
// Returns (nil, nil) if not found - this is intentional to distinguish
// "not found" from actual errors.
//
//nolint:nilnil // Returning (nil, nil) for "not found" is intentional
func (s *Service) GetSystemParameter(ctx context.Context, key string) (*models.Parameter, error) {
	param := new(models.Parameter)

	err := s.db.NewSelect().
		Model(param).
		Where("organization_uid IS NULL").
		Where("key = ?", key).
		Where("deleted_at IS NULL").
		Scan(ctx)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}

		return nil, fmt.Errorf("failed to get system parameter: %w", err)
	}

	return param, nil
}

// SetSystemParameter creates or updates a system parameter.
func (s *Service) SetSystemParameter(ctx context.Context, key string, value any, secret bool) error {
	// Check if parameter exists
	existing, err := s.GetSystemParameter(ctx, key)
	if err != nil {
		return err
	}

	now := time.Now()
	jsonValue := models.ParameterValue(value)

	if existing != nil {
		// Update existing parameter
		_, err = s.db.NewUpdate().
			Model((*models.Parameter)(nil)).
			Set("value = ?", jsonValue).
			Set("secret = ?", secret).
			Set("updated_at = ?", now).
			Where("uid = ?", existing.UID).
			Exec(ctx)
		if err != nil {
			return fmt.Errorf("failed to update system parameter: %w", err)
		}

		return nil
	}

	// Create new parameter
	param := models.NewSystemParameter(key, jsonValue, secret)

	_, err = s.db.NewInsert().
		Model(param).
		Exec(ctx)
	if err != nil {
		return fmt.Errorf("failed to create system parameter: %w", err)
	}

	return nil
}

// GetOrCreateSystemParameter returns the existing system parameter for key, or
// atomically creates it holding value. The bool reports whether this caller is
// the one that created it.
//
// The insert rides the partial unique index parameters_system_key_idx
// (key WHERE deleted_at IS NULL AND organization_uid IS NULL) with ON CONFLICT
// DO NOTHING, then re-reads on a lost race — the GetOrCreateStateEntry pattern.
// A read-then-write would let concurrent pods each persist their own generated
// value; here every loser adopts the winner's.
func (s *Service) GetOrCreateSystemParameter(
	ctx context.Context, key string, value any, secret bool,
) (*models.Parameter, bool, error) {
	existing, err := s.GetSystemParameter(ctx, key)
	if err != nil {
		return nil, false, err
	}

	if existing != nil {
		return existing, false, nil
	}

	param := models.NewSystemParameter(key, models.ParameterValue(value), secret)

	res, err := s.db.NewInsert().
		Model(param).
		On("CONFLICT (key) WHERE deleted_at IS NULL AND organization_uid IS NULL DO NOTHING").
		Exec(ctx)
	if err != nil {
		return nil, false, fmt.Errorf("failed to create system parameter: %w", err)
	}

	rowsAffected, _ := res.RowsAffected()
	if rowsAffected == 0 {
		// Another process won the race: adopt ITS value, never ours.
		existing, err = s.GetSystemParameter(ctx, key)
		if err != nil {
			return nil, false, err
		}

		return existing, false, nil
	}

	return param, true, nil
}

// DeleteSystemParameter soft-deletes a system parameter.
func (s *Service) DeleteSystemParameter(ctx context.Context, key string) error {
	res, err := s.db.NewUpdate().
		Model((*models.Parameter)(nil)).
		Set("deleted_at = ?", time.Now()).
		Where("organization_uid IS NULL").
		Where("key = ?", key).
		Where("deleted_at IS NULL").
		Exec(ctx)
	if err != nil {
		return fmt.Errorf("failed to delete system parameter: %w", err)
	}

	rowsAffected, _ := res.RowsAffected()
	if rowsAffected == 0 {
		return sql.ErrNoRows
	}

	return nil
}

// ListSystemParameters returns all system parameters.
func (s *Service) ListSystemParameters(ctx context.Context) ([]*models.Parameter, error) {
	var params []*models.Parameter

	err := s.db.NewSelect().
		Model(&params).
		Where("organization_uid IS NULL").
		Where("deleted_at IS NULL").
		Order("key ASC").
		Scan(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list system parameters: %w", err)
	}

	return params, nil
}

// Organization Parameter operations

// ListOrgParametersByKey returns all org-scoped parameters with a specific key.
func (s *Service) ListOrgParametersByKey(ctx context.Context, key string) ([]*models.Parameter, error) {
	var params []*models.Parameter

	err := s.db.NewSelect().
		Model(&params).
		Where("organization_uid IS NOT NULL").
		Where("key = ?", key).
		Where("deleted_at IS NULL").
		Scan(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list org parameters by key: %w", err)
	}

	return params, nil
}

// ListOrgParameters returns every live parameter owned by one organization,
// ordered by key.
func (s *Service) ListOrgParameters(ctx context.Context, orgUID string) ([]*models.Parameter, error) {
	var params []*models.Parameter

	err := s.db.NewSelect().
		Model(&params).
		Where("organization_uid = ?", orgUID).
		Where("deleted_at IS NULL").
		Order("key ASC").
		Scan(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list org parameters: %w", err)
	}

	return params, nil
}

// GetOrgParameter retrieves an org-scoped parameter by orgUID and key.
func (s *Service) GetOrgParameter(ctx context.Context, orgUID, key string) (*models.Parameter, error) {
	param := new(models.Parameter)

	err := s.db.NewSelect().
		Model(param).
		Where("organization_uid = ?", orgUID).
		Where("key = ?", key).
		Where("deleted_at IS NULL").
		Scan(ctx)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil //nolint:nilnil // Not found is not an error
		}

		return nil, fmt.Errorf("failed to get org parameter: %w", err)
	}

	return param, nil
}

// SetOrgParameter creates or updates an org-scoped parameter.
func (s *Service) SetOrgParameter(ctx context.Context, orgUID, key string, value any, secret bool) error {
	existing, err := s.GetOrgParameter(ctx, orgUID, key)
	if err != nil {
		return err
	}

	now := time.Now()
	jsonValue := models.ParameterValue(value)

	if existing != nil {
		_, err = s.db.NewUpdate().
			Model((*models.Parameter)(nil)).
			Set("value = ?", jsonValue).
			Set("secret = ?", secret).
			Set("updated_at = ?", now).
			Where("uid = ?", existing.UID).
			Exec(ctx)
		if err != nil {
			return fmt.Errorf("failed to update org parameter: %w", err)
		}

		return nil
	}

	param := models.NewParameter(orgUID, key, jsonValue)
	param.Secret = &secret

	_, err = s.db.NewInsert().
		Model(param).
		Exec(ctx)
	if err != nil {
		return fmt.Errorf("failed to create org parameter: %w", err)
	}

	return nil
}

// DeleteOrgParameter soft-deletes an org-scoped parameter.
func (s *Service) DeleteOrgParameter(ctx context.Context, orgUID, key string) error {
	_, err := s.db.NewUpdate().
		Model((*models.Parameter)(nil)).
		Set("deleted_at = ?", time.Now()).
		Where("organization_uid = ?", orgUID).
		Where("key = ?", key).
		Where("deleted_at IS NULL").
		Exec(ctx)
	if err != nil {
		return fmt.Errorf("failed to delete org parameter: %w", err)
	}

	return nil
}

// IntegrationConnection operations

// CreateChannel creates a new integration connection.
func (s *Service) CreateChannel(ctx context.Context, conn *models.Integration) error {
	_, err := s.db.NewInsert().Model(conn).Exec(ctx)
	return err
}

// GetChannel retrieves an integration connection by UID.
func (s *Service) GetChannel(ctx context.Context, uid string) (*models.Integration, error) {
	conn := new(models.Integration)

	err := s.db.NewSelect().
		Model(conn).
		Where("uid = ?", uid).
		Where("deleted_at IS NULL").
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return conn, nil
}

// GetChannelByProperty retrieves a connection by a settings property.
func (s *Service) GetChannelByProperty(
	ctx context.Context, connType, propertyName, propertyValue string,
) (*models.Integration, error) {
	conn := new(models.Integration)

	err := s.db.NewSelect().
		Model(conn).
		Where("type = ?", connType).
		Where("settings->>? = ?", propertyName, propertyValue).
		Where("deleted_at IS NULL").
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return conn, nil
}

// GetChannelByPropertyForOrg is the org-scoped variant of
// GetChannelByProperty — same settings-property lookup, additionally
// filtered to a single organization so a workspace connected to several
// orgs resolves to that org's own row.
func (s *Service) GetChannelByPropertyForOrg(
	ctx context.Context, orgUID, connType, propertyName, propertyValue string,
) (*models.Integration, error) {
	conn := new(models.Integration)

	err := s.db.NewSelect().
		Model(conn).
		Where("organization_uid = ?", orgUID).
		Where("type = ?", connType).
		Where("settings->>? = ?", propertyName, propertyValue).
		Where("deleted_at IS NULL").
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return conn, nil
}

// ListChannelsByProperty returns every non-deleted connection matching a
// settings property, across ALL organizations, ordered created_at ASC
// (oldest first). See db.Service for the callers (uninstall fan-out and the
// inbound-routing deterministic fallback).
func (s *Service) ListChannelsByProperty(
	ctx context.Context, connType, propertyName, propertyValue string,
) ([]*models.Integration, error) {
	conns := make([]*models.Integration, 0)

	err := s.db.NewSelect().
		Model(&conns).
		Where("type = ?", connType).
		Where("settings->>? = ?", propertyName, propertyValue).
		Where("deleted_at IS NULL").
		Order("created_at ASC").
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return conns, nil
}

// ListChannels lists integration connections with optional filtering. An
// empty filter.OrganizationUID lists across ALL organizations — used by
// CountInstalledTeams, which needs a global view of Slack connections.
// Every other caller passes a real org UID, so this is a no-op for them.
func (s *Service) ListChannels(
	ctx context.Context, filter *models.ListIntegrationsFilter,
) ([]*models.Integration, error) {
	var connections []*models.Integration

	query := s.db.NewSelect().
		Model(&connections).
		Where("deleted_at IS NULL").
		Order("created_at DESC")

	if filter.OrganizationUID != "" {
		query = query.Where("organization_uid = ?", filter.OrganizationUID)
	}

	if filter.Type != nil {
		query = query.Where("type = ?", *filter.Type)
	}

	if filter.Enabled != nil {
		query = query.Where("enabled = ?", *filter.Enabled)
	}

	err := query.Scan(ctx)

	return connections, err
}

// UpdateChannel updates an integration connection.
func (s *Service) UpdateChannel(
	ctx context.Context, uid string, update *models.IntegrationUpdate,
) error {
	query := s.db.NewUpdate().
		Model((*models.Integration)(nil)).
		Where("uid = ?", uid).
		Where("deleted_at IS NULL").
		Set("updated_at = ?", time.Now())

	if update.Name != nil {
		query = query.Set("name = ?", *update.Name)
	}

	if update.Enabled != nil {
		query = query.Set("enabled = ?", *update.Enabled)
	}

	if update.IsDefault != nil {
		query = query.Set("is_default = ?", *update.IsDefault)
	}

	if update.Settings != nil {
		query = query.Set("settings = ?", *update.Settings)
	}

	if update.Slug != nil {
		query = query.Set("slug = ?", *update.Slug)
	}

	if update.ManagedBy != nil {
		query = query.Set("managed_by = ?", *update.ManagedBy)
	}

	switch {
	case update.ClearSettingsPrivate:
		query = query.Set("settings_private = NULL").
			Set("settings_private_keys = NULL")
	case update.SettingsPrivate != nil:
		query = query.Set("settings_private = ?", *update.SettingsPrivate)
		if update.SettingsPrivateKeys != nil {
			query = query.Set("settings_private_keys = ?", *update.SettingsPrivateKeys)
		}
	}

	_, err := query.Exec(ctx)

	return err
}

// DeleteChannel soft-deletes an integration connection.
func (s *Service) DeleteChannel(ctx context.Context, uid string) error {
	_, err := s.db.NewUpdate().
		Model((*models.Integration)(nil)).
		Set("deleted_at = ?", time.Now()).
		Where("uid = ?", uid).
		Where("deleted_at IS NULL").
		Exec(ctx)

	return err
}

// CheckConnection operations

// CreateCheckConnection creates a new check-connection relationship.
func (s *Service) CreateCheckConnection(ctx context.Context, conn *models.CheckConnection) error {
	_, err := s.db.NewInsert().Model(conn).Exec(ctx)
	return err
}

// DeleteCheckConnection deletes a check-connection relationship.
func (s *Service) DeleteCheckConnection(ctx context.Context, checkUID, connectionUID string) error {
	_, err := s.db.NewDelete().
		Model((*models.CheckConnection)(nil)).
		Where("check_uid = ?", checkUID).
		Where("integration_uid = ?", connectionUID).
		Exec(ctx)

	return err
}

// ListChannelsForCheck returns all connections associated with a check.
func (s *Service) ListChannelsForCheck(
	ctx context.Context, checkUID string,
) ([]*models.Integration, error) {
	var connections []*models.Integration

	err := s.db.NewSelect().
		Model(&connections).
		Join("INNER JOIN check_channels cc ON cc.integration_uid = integration.uid").
		Where("cc.check_uid = ?", checkUID).
		Where("integration.deleted_at IS NULL").
		Order("integration.created_at DESC").
		Scan(ctx)

	return connections, err
}

// SetCheckConnections replaces all connections for a check.
func (s *Service) SetCheckConnections(ctx context.Context, checkUID string, connectionUIDs []string) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		// Get the check to retrieve organization_uid
		var check models.Check
		if err := tx.NewSelect().
			Model(&check).
			Where("uid = ?", checkUID).
			Scan(ctx); err != nil {
			return err
		}

		// Delete existing connections
		if _, err := tx.NewDelete().
			Model((*models.CheckConnection)(nil)).
			Where("check_uid = ?", checkUID).
			Exec(ctx); err != nil {
			return err
		}

		// Insert new connections
		for _, connUID := range connectionUIDs {
			checkConn := models.NewCheckConnection(checkUID, connUID, check.OrganizationUID)
			if _, err := tx.NewInsert().Model(checkConn).Exec(ctx); err != nil {
				return err
			}
		}

		return nil
	})
}

// ListDefaultChannels returns all default connections for an organization.
func (s *Service) ListDefaultChannels(
	ctx context.Context, orgUID string,
) ([]*models.Integration, error) {
	var connections []*models.Integration

	err := s.db.NewSelect().
		Model(&connections).
		Where("organization_uid = ?", orgUID).
		Where("is_default = ?", true).
		Where("enabled = ?", true).
		Where("deleted_at IS NULL").
		Order("created_at DESC").
		Scan(ctx)

	return connections, err
}

// UpdateCheckConnection updates settings for a check-connection.
func (s *Service) UpdateCheckConnection(
	ctx context.Context, checkUID, connectionUID string, update *models.CheckConnectionUpdate,
) error {
	query := s.db.NewUpdate().
		Model((*models.CheckConnection)(nil)).
		Where("check_uid = ?", checkUID).
		Where("integration_uid = ?", connectionUID).
		Set("updated_at = ?", time.Now())

	if update.Settings != nil {
		query = query.Set("settings = ?", update.Settings)
	}

	result, err := query.Exec(ctx)
	if err != nil {
		return err
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return err
	}

	if rowsAffected == 0 {
		return sql.ErrNoRows
	}

	return nil
}

// GetCheckConnection retrieves a specific check-connection with settings.
func (s *Service) GetCheckConnection(
	ctx context.Context, checkUID, connectionUID string,
) (*models.CheckConnection, error) {
	var checkConn models.CheckConnection

	err := s.db.NewSelect().
		Model(&checkConn).
		Where("check_uid = ?", checkUID).
		Where("integration_uid = ?", connectionUID).
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return &checkConn, nil
}

// ListCheckConnectionsWithSettings returns all check-connections for a check including settings.
func (s *Service) ListCheckConnectionsWithSettings(
	ctx context.Context, checkUID string,
) ([]*models.CheckConnection, error) {
	var ccs []*models.CheckConnection

	err := s.db.NewSelect().
		Model(&ccs).
		Where("check_uid = ?", checkUID).
		Order("created_at ASC").
		Scan(ctx)

	return ccs, err
}

// --- StatusPage operations ---

// CreateStatusPage inserts a new status page.
func (s *Service) CreateStatusPage(ctx context.Context, page *models.StatusPage) error {
	_, err := s.db.NewInsert().Model(page).Exec(ctx)

	return err
}

// CreateStatusPageWithDefaultSection inserts a status page, its default
// section, and every initial resource in ONE transaction — see db.Service for
// the atomicity contract.
func (s *Service) CreateStatusPageWithDefaultSection(
	ctx context.Context,
	page *models.StatusPage,
	section *models.StatusPageSection,
	resources []*models.StatusPageResource,
) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if _, err := tx.NewInsert().Model(page).Exec(ctx); err != nil {
			return fmt.Errorf("insert status page: %w", err)
		}

		if _, err := tx.NewInsert().Model(section).Exec(ctx); err != nil {
			return fmt.Errorf("insert default section: %w", err)
		}

		for _, resource := range resources {
			if _, err := tx.NewInsert().Model(resource).Exec(ctx); err != nil {
				return fmt.Errorf("insert status page resource: %w", err)
			}
		}

		return nil
	})
}

// GetStatusPage retrieves a status page by UID within an organization.
func (s *Service) GetStatusPage(ctx context.Context, orgUID, uid string) (*models.StatusPage, error) {
	page := new(models.StatusPage)

	err := s.db.NewSelect().
		Model(page).
		Where("uid = ?", uid).
		Where("organization_uid = ?", orgUID).
		Where("deleted_at IS NULL").
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return page, nil
}

// GetStatusPageBySlug retrieves a status page by slug within an organization.
func (s *Service) GetStatusPageBySlug(ctx context.Context, orgUID, slug string) (*models.StatusPage, error) {
	page := new(models.StatusPage)

	err := s.db.NewSelect().
		Model(page).
		Where("slug = ?", slug).
		Where("organization_uid = ?", orgUID).
		Where("deleted_at IS NULL").
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return page, nil
}

// GetStatusPageByUidOrSlug retrieves a status page by UID or slug.
func (s *Service) GetStatusPageByUidOrSlug(
	ctx context.Context, orgUID, identifier string,
) (*models.StatusPage, error) {
	page := new(models.StatusPage)

	query := s.db.NewSelect().
		Model(page).
		Where("organization_uid = ?", orgUID).
		Where("deleted_at IS NULL")

	if _, err := uuid.Parse(identifier); err == nil {
		query = query.Where("uid = ?", identifier)
	} else {
		query = query.Where("slug = ?", identifier)
	}

	if err := query.Scan(ctx); err != nil {
		return nil, err
	}

	return page, nil
}

// GetStatusPageByCustomDomain retrieves the single live status page bound to a
// custom domain. The custom_domain column is globally unique among live rows,
// so at most one row matches.
func (s *Service) GetStatusPageByCustomDomain(ctx context.Context, domain string) (*models.StatusPage, error) {
	page := new(models.StatusPage)

	err := s.db.NewSelect().
		Model(page).
		Where("custom_domain = ?", domain).
		Where("deleted_at IS NULL").
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return page, nil
}

// ListStatusPagesWithCustomDomain lists every live status page (all orgs) with
// a custom domain set — the periodic re-verify job's work list.
func (s *Service) ListStatusPagesWithCustomDomain(ctx context.Context) ([]*models.StatusPage, error) {
	var pages []*models.StatusPage

	err := s.db.NewSelect().
		Model(&pages).
		Where("custom_domain IS NOT NULL").
		Where("deleted_at IS NULL").
		Order("created_at ASC").
		Scan(ctx)

	return pages, err
}

// CountStatusPagesWithCustomDomain counts an org's live pages with a custom
// domain set.
func (s *Service) CountStatusPagesWithCustomDomain(ctx context.Context, orgUID string) (int, error) {
	return s.db.NewSelect().
		Model((*models.StatusPage)(nil)).
		Where("organization_uid = ?", orgUID).
		Where("custom_domain IS NOT NULL").
		Where("deleted_at IS NULL").
		Count(ctx)
}

// GetDefaultStatusPage retrieves the default status page for an organization.
func (s *Service) GetDefaultStatusPage(ctx context.Context, orgUID string) (*models.StatusPage, error) {
	page := new(models.StatusPage)

	err := s.db.NewSelect().
		Model(page).
		Where("organization_uid = ?", orgUID).
		Where("is_default = ?", true).
		Where("deleted_at IS NULL").
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return page, nil
}

// ListStatusPages lists all status pages for an organization.
func (s *Service) ListStatusPages(ctx context.Context, orgUID string) ([]*models.StatusPage, error) {
	var pages []*models.StatusPage

	err := s.db.NewSelect().
		Model(&pages).
		Where("organization_uid = ?", orgUID).
		Where("deleted_at IS NULL").
		Order("created_at DESC").
		Scan(ctx)

	return pages, err
}

// applyStatusPageAccessColumns adds the visibility-adjacent columns (spec
// 2026-08-21-07) to an UpdateStatusPage query. Split out of UpdateStatusPage
// purely to keep that already-long one-branch-per-column function under the
// statement budget.
// applyStatusPagePublicationColumns sets the incident-publication settings: the
// auto-publish trio (spec 2026-08-19-08) and the degraded-incident opt-in (spec
// 2026-09-22-03). Split out of UpdateStatusPage to keep it under the funlen cap.
func applyStatusPagePublicationColumnsPg(
	query *bun.UpdateQuery, update *models.StatusPageUpdate,
) *bun.UpdateQuery {
	if update.AutoPublish != nil {
		query = query.Set("auto_publish = ?", *update.AutoPublish)
	}

	if update.AutoPublishDelaySeconds != nil {
		query = query.Set("auto_publish_delay_seconds = ?", *update.AutoPublishDelaySeconds)
	}

	if update.AutoResolve != nil {
		query = query.Set("auto_resolve = ?", *update.AutoResolve)
	}

	if update.PublishDegraded != nil {
		query = query.Set("publish_degraded = ?", *update.PublishDegraded)
	}

	if update.MaintenanceUpcomingDays != nil {
		query = query.Set("maintenance_upcoming_days = ?", *update.MaintenanceUpcomingDays)
	}

	if update.MaintenancePastDays != nil {
		query = query.Set("maintenance_past_days = ?", *update.MaintenancePastDays)
	}

	return query
}

func applyStatusPageAccessColumns(
	query *bun.UpdateQuery, update *models.StatusPageUpdate,
) *bun.UpdateQuery {
	query = applyStatusPageKioskColumn(query, update)

	if update.PasswordHash == nil {
		return query
	}

	// An empty hash means "this page is no longer password protected" and is
	// stored as NULL, never as '': a '' hash would compare against nothing and
	// would read back as hasPassword=true.
	if *update.PasswordHash == "" {
		return query.Set("password_hash = NULL")
	}

	return query.Set("password_hash = ?", *update.PasswordHash)
}

// applyStatusPageKioskColumn writes the kiosk token hash (spec 2026-08-29-08).
// Same three-state contract as the password hash above, and NULL for the empty
// string for the same reason: a ” hash would match nothing yet read back as
// "this page has a kiosk token", leaving an operator staring at a revoke
// button for a credential that does not exist.
func applyStatusPageKioskColumn(
	query *bun.UpdateQuery, update *models.StatusPageUpdate,
) *bun.UpdateQuery {
	if update.KioskTokenHash == nil {
		return query
	}

	if *update.KioskTokenHash == "" {
		return query.Set("kiosk_token_hash = NULL")
	}

	return query.Set("kiosk_token_hash = ?", *update.KioskTokenHash)
}

// applyStatusPageLanguage writes the default language. "" clears it: stored as
// NULL, never as an empty string.
func applyStatusPageLanguage(query *bun.UpdateQuery, update *models.StatusPageUpdate) *bun.UpdateQuery {
	if update.Language == nil {
		return query
	}

	if *update.Language == "" {
		return query.Set("language = NULL")
	}

	return query.Set("language = ?", *update.Language)
}

// UpdateStatusPage updates a status page by UID. The optional-column branches
// that used to make this exceed the complexity cap now live in the
// applyStatusPage*Columns helpers below.
func (s *Service) UpdateStatusPage(ctx context.Context, uid string, update *models.StatusPageUpdate) error {
	query := s.db.NewUpdate().
		Model((*models.StatusPage)(nil)).
		Where("uid = ?", uid).
		Where("deleted_at IS NULL").
		Set("updated_at = ?", time.Now())

	if update.Name != nil {
		query = query.Set("name = ?", *update.Name)
	}

	if update.Slug != nil {
		query = query.Set("slug = ?", *update.Slug)
	}

	if update.Description != nil {
		query = query.Set("description = ?", *update.Description)
	}

	if update.Visibility != nil {
		query = query.Set("visibility = ?", *update.Visibility)
	}

	if update.IsDefault != nil {
		query = query.Set("is_default = ?", *update.IsDefault)
	}

	if update.Enabled != nil {
		query = query.Set("enabled = ?", *update.Enabled)
	}

	if update.ShowAvailability != nil {
		query = query.Set("show_availability = ?", *update.ShowAvailability)
	}

	if update.ShowResponseTime != nil {
		query = query.Set("show_response_time = ?", *update.ShowResponseTime)
	}

	query = setOptionalInt(query, "refresh_interval_seconds", update.RefreshIntervalSeconds)

	if update.HistoryDays != nil {
		query = query.Set("history_days = ?", *update.HistoryDays)
	}

	if update.HistoryPeriod != nil {
		query = query.Set("history_period = ?", *update.HistoryPeriod)
	}

	query = applyStatusPageLanguage(query, update)

	if update.ManagedBy != nil {
		query = query.Set("managed_by = ?", *update.ManagedBy)
	}

	query = applyStatusPagePublicationColumnsPg(query, update)

	query = applyStatusPageAccessColumns(query, update)

	if update.CustomCSS != nil {
		// An empty stylesheet is stored as NULL, not '': the appearance editor
		// clears the field by submitting an empty textarea, and "no custom CSS"
		// must read back as nil so status0 renders no <style> element at all.
		if *update.CustomCSS == "" {
			query = query.Set("custom_css = NULL")
		} else {
			query = query.Set("custom_css = ?", *update.CustomCSS)
		}
	}

	query = applyStatusPageSettings(query, update)

	_, err := query.Exec(ctx)

	return err
}

// applyStatusPageSettings writes the `settings` column for an update.
//
// HideBranding lives in `settings -> branding -> hideBranding`, so it and a
// whole-column Settings overwrite target the SAME column. Postgres refuses two
// assignments to one column in a single UPDATE, so when both are present the
// flag is folded into the value in Go and written once — which makes the
// illegal statement unreachable rather than merely unlikely.
func applyStatusPageSettings(
	query *bun.UpdateQuery, update *models.StatusPageUpdate,
) *bun.UpdateQuery {
	if update.Settings != nil {
		// The service layer has already applied the no-deep-merge
		// section-replace-or-reset semantics; this is a whole-column overwrite.
		return query.Set("settings = ?", foldHideBranding(*update.Settings, update.HideBranding))
	}

	if update.HideBranding == nil {
		return query
	}

	return query.Set(brandingSettingsMergePG, models.HideBrandingSectionPatch(*update.HideBranding))
}

// foldHideBranding applies a pending white-label opt-in onto a whole-column
// settings value, so the two never become two assignments to one column.
func foldHideBranding(settings models.StatusPageSettings, hide *bool) models.StatusPageSettings {
	if hide == nil {
		return settings
	}

	branding := models.BrandingSettings{}
	if settings.Branding != nil {
		branding = *settings.Branding
	}

	branding.HideBranding = *hide
	settings.Branding = &branding

	return settings
}

// brandingSettingsMergePG is the two-level JSON merge that writes the
// `branding` section without touching its siblings.
//
// The nesting is load-bearing. A one-level `settings || '{"branding": ...}'`
// would REPLACE the whole branding object — the same last-write-wins clobber
// this merge exists to avoid, just one level down. `||` is shallow in Postgres,
// so the inner concatenation has to be spelled out.
const brandingSettingsMergePG = "settings = settings || jsonb_build_object(" +
	"'branding', coalesce(settings->'branding', '{}'::jsonb) || ?::jsonb)"

// UpdateStatusPageBranding replaces the `branding` section of settings in one
// write. Every transition (upload, replace, clear, white-label opt-in) goes
// through here, and the section is written WHOLE — a nil file UID travels as an
// explicit JSON null rather than being omitted, which is what guarantees a
// cleared asset stops being publicly reachable immediately.
//
// The merge happens in SQL, never as a read-modify-write in Go: reading
// StatusPageSettings, mutating .Branding and writing the struct back would
// clobber a concurrent `availability` threshold change.
func (s *Service) UpdateStatusPageBranding(
	ctx context.Context, uid string, update *models.StatusPageBrandingUpdate,
) error {
	patch, err := update.BrandingPatchJSON()
	if err != nil {
		return err
	}

	_, err = s.db.NewUpdate().
		Model((*models.StatusPage)(nil)).
		Set(brandingSettingsMergePG, patch).
		Set("updated_at = ?", time.Now()).
		Where("uid = ?", uid).
		Where("deleted_at IS NULL").
		Exec(ctx)

	return err
}

// UpdateStatusPageCustomDomain overwrites every custom-domain column in one
// write. All lifecycle transitions (set, clear, verify-now, re-verify) go
// through here, so nil pointers write SQL NULL verbatim.
func (s *Service) UpdateStatusPageCustomDomain(
	ctx context.Context, uid string, update *models.StatusPageCustomDomainUpdate,
) error {
	_, err := s.db.NewUpdate().
		Model((*models.StatusPage)(nil)).
		Where("uid = ?", uid).
		Where("deleted_at IS NULL").
		Set("custom_domain = ?", update.Domain).
		Set("custom_domain_token = ?", update.Token).
		Set("custom_domain_verified_at = ?", update.VerifiedAt).
		Set("custom_domain_checked_at = ?", update.CheckedAt).
		Set("custom_domain_failures = ?", update.Failures).
		Set("custom_domain_state = ?", customDomainState(update)).
		Set("custom_domain_successes = ?", update.Successes).
		Set("custom_domain_grace_since = ?", update.GraceSince).
		Set("custom_domain_last_check = ?", update.LastCheck).
		Set("updated_at = ?", time.Now()).
		Exec(ctx)

	return err
}

// customDomainState normalizes the lifecycle state an update carries. The zero
// value ("") is not a legal state: a caller that forgot the field means "no
// domain", never "keep whatever was there" — this is a whole-row overwrite and
// silently preserving a stale `active` would keep a cleared domain servable.
func customDomainState(update *models.StatusPageCustomDomainUpdate) string {
	if models.ValidCustomDomainState(update.State) {
		return update.State
	}

	return models.CustomDomainStateNone
}

// DeleteStatusPage soft-deletes a status page.
func (s *Service) DeleteStatusPage(ctx context.Context, uid string) error {
	_, err := s.db.NewUpdate().
		Model((*models.StatusPage)(nil)).
		Where("uid = ?", uid).
		Set("deleted_at = ?", time.Now()).
		Exec(ctx)

	return err
}

// --- StatusPageSection operations ---

// CreateStatusPageSection inserts a new section.
func (s *Service) CreateStatusPageSection(ctx context.Context, section *models.StatusPageSection) error {
	_, err := s.db.NewInsert().Model(section).Exec(ctx)

	return err
}

// GetStatusPageSection retrieves a section by UID within a status page.
func (s *Service) GetStatusPageSection(
	ctx context.Context, pageUID, uid string,
) (*models.StatusPageSection, error) {
	section := new(models.StatusPageSection)

	err := s.db.NewSelect().
		Model(section).
		Where("uid = ?", uid).
		Where("status_page_uid = ?", pageUID).
		Where("deleted_at IS NULL").
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return section, nil
}

// GetStatusPageSectionBySlug retrieves a section by slug within a status page.
func (s *Service) GetStatusPageSectionBySlug(
	ctx context.Context, pageUID, slug string,
) (*models.StatusPageSection, error) {
	section := new(models.StatusPageSection)

	err := s.db.NewSelect().
		Model(section).
		Where("slug = ?", slug).
		Where("status_page_uid = ?", pageUID).
		Where("deleted_at IS NULL").
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return section, nil
}

// ListStatusPageSections lists all sections for a status page, ordered by position.
func (s *Service) ListStatusPageSections(
	ctx context.Context, pageUID string,
) ([]*models.StatusPageSection, error) {
	var sections []*models.StatusPageSection

	err := s.db.NewSelect().
		Model(&sections).
		Where("status_page_uid = ?", pageUID).
		Where("deleted_at IS NULL").
		Order("position ASC", "created_at ASC").
		Scan(ctx)

	return sections, err
}

// MaxStatusPageSectionPosition returns the largest position currently used by
// any non-deleted section in the given status page, or 0 if no sections exist.
// Callers add 1 to append a new section at the end.
func (s *Service) MaxStatusPageSectionPosition(
	ctx context.Context, pageUID string,
) (int, error) {
	var maxPosition int

	err := s.db.NewSelect().
		Model((*models.StatusPageSection)(nil)).
		ColumnExpr("COALESCE(MAX(position), 0)").
		Where("status_page_uid = ?", pageUID).
		Where("deleted_at IS NULL").
		Scan(ctx, &maxPosition)

	return maxPosition, err
}

// UpdateStatusPageSection updates a section by UID.
func (s *Service) UpdateStatusPageSection(
	ctx context.Context, uid string, update *models.StatusPageSectionUpdate,
) error {
	query := s.db.NewUpdate().
		Model((*models.StatusPageSection)(nil)).
		Where("uid = ?", uid).
		Where("deleted_at IS NULL").
		Set("updated_at = ?", time.Now())

	if update.Name != nil {
		query = query.Set("name = ?", *update.Name)
	}

	if update.Slug != nil {
		query = query.Set("slug = ?", *update.Slug)
	}

	if update.Position != nil {
		query = query.Set("position = ?", *update.Position)
	}

	if update.Settings != nil && update.Settings.CollapsedByDefault != nil {
		query = query.Set("collapsed_by_default = ?", *update.Settings.CollapsedByDefault)
	}

	if update.Settings != nil {
		query = query.Set("settings = settings || ?::jsonb", update.Settings.PatchJSON())
	}

	// SetSelector is what distinguishes "leave the membership rule alone" from
	// "clear it" — a nil Selector with SetSelector true turns a dynamic section
	// back into a hand-curated one.
	if update.SetSelector {
		query = query.Set("selector = ?", update.Selector)
	}

	_, err := query.Exec(ctx)

	return err
}

// ListSelectorSectionPageUIDs returns the UIDs of every live status page in the
// organization that the reconciler has to revisit after a check write: a page
// owning at least one live selector-bearing section, or a live aggregate
// resource (spec 2026-12-06-02). Pages with neither are never loaded, which is
// what keeps a check create cheap in the overwhelmingly common case of an org
// that uses none.
func (s *Service) ListSelectorSectionPageUIDs(ctx context.Context, orgUID string) ([]string, error) {
	var pageUIDs []string

	err := s.db.NewSelect().
		Model((*models.StatusPageSection)(nil)).
		ColumnExpr("DISTINCT status_page_section.status_page_uid").
		Join("JOIN status_pages AS sp ON sp.uid = status_page_section.status_page_uid").
		Where("sp.organization_uid = ?", orgUID).
		Where("sp.deleted_at IS NULL").
		Where("status_page_section.deleted_at IS NULL").
		WhereGroup(" AND ", func(q *bun.SelectQuery) *bun.SelectQuery {
			return q.
				Where("status_page_section.selector IS NOT NULL").
				WhereOr(`EXISTS (SELECT 1 FROM status_page_resources AS spr
					WHERE spr.section_uid = status_page_section.uid AND spr.selector IS NOT NULL)`)
		}).
		Scan(ctx, &pageUIDs)
	if err != nil {
		return nil, err
	}

	return pageUIDs, nil
}

// DeleteStatusPageSection soft-deletes a section.
func (s *Service) DeleteStatusPageSection(ctx context.Context, uid string) error {
	_, err := s.db.NewUpdate().
		Model((*models.StatusPageSection)(nil)).
		Where("uid = ?", uid).
		Set("deleted_at = ?", time.Now()).
		Exec(ctx)

	return err
}

// --- StatusPageResource operations ---

// CreateStatusPageResource inserts a new resource.
func (s *Service) CreateStatusPageResource(
	ctx context.Context, resource *models.StatusPageResource,
) error {
	_, err := s.db.NewInsert().Model(resource).Exec(ctx)

	return err
}

// CreateStatusPageResources atomically removes the given selector-managed
// rows of a section and inserts the new resources: all or nothing.
func (s *Service) CreateStatusPageResources(
	ctx context.Context, sectionUID string, dropUIDs []string, resources []*models.StatusPageResource,
) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if len(dropUIDs) > 0 {
			if _, err := tx.NewDelete().
				Model((*models.StatusPageResource)(nil)).
				Where("section_uid = ?", sectionUID).
				Where("uid IN (?)", bun.List(dropUIDs)).
				Exec(ctx); err != nil {
				return err
			}
		}

		for _, resource := range resources {
			if _, err := tx.NewInsert().Model(resource).Exec(ctx); err != nil {
				return err
			}
		}

		return nil
	})
}

// GetStatusPageResource retrieves a resource by UID within a section.
func (s *Service) GetStatusPageResource(
	ctx context.Context, sectionUID, uid string,
) (*models.StatusPageResource, error) {
	resource := new(models.StatusPageResource)

	err := s.db.NewSelect().
		Model(resource).
		Where("uid = ?", uid).
		Where("section_uid = ?", sectionUID).
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return resource, nil
}

// ListStatusPageResources lists all resources for a section, ordered by position.
func (s *Service) ListStatusPageResources(
	ctx context.Context, sectionUID string,
) ([]*models.StatusPageResource, error) {
	var resources []*models.StatusPageResource

	err := s.db.NewSelect().
		Model(&resources).
		Where("section_uid = ?", sectionUID).
		Order("position ASC", "created_at ASC").
		Scan(ctx)

	return resources, err
}

// MaxStatusPageResourcePosition returns the largest position currently used by
// any resource in the given section, or 0 if no resources exist. Callers add 1
// to append a new resource at the end.
func (s *Service) MaxStatusPageResourcePosition(
	ctx context.Context, sectionUID string,
) (int, error) {
	var maxPosition int

	err := s.db.NewSelect().
		Model((*models.StatusPageResource)(nil)).
		ColumnExpr("COALESCE(MAX(position), 0)").
		Where("section_uid = ?", sectionUID).
		Scan(ctx, &maxPosition)

	return maxPosition, err
}

// ReorderStatusPageResources rewrites the position of every resource in the
// section so that orderedUIDs[i] gets position i+1. Done in a single
// transaction; the caller is responsible for validating that orderedUIDs
// exactly matches the section's current resource set.
func (s *Service) ReorderStatusPageResources(
	ctx context.Context, sectionUID string, orderedUIDs []string,
) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		now := time.Now()
		for i, uid := range orderedUIDs {
			res, err := tx.NewUpdate().
				Model((*models.StatusPageResource)(nil)).
				Where("uid = ?", uid).
				Where("section_uid = ?", sectionUID).
				Set("position = ?", i+1).
				Set("updated_at = ?", now).
				Exec(ctx)
			if err != nil {
				return err
			}
			rows, _ := res.RowsAffected()
			if rows == 0 {
				return fmt.Errorf("%w: resource %q section %q", errResourceNotInSection, uid, sectionUID)
			}
		}

		return nil
	})
}

// ReorderStatusPageSections rewrites the position of every section in the
// page so that orderedUIDs[i] gets position i+1. Done in a single
// transaction; the caller is responsible for validating that orderedUIDs
// exactly matches the page's current section set.
func (s *Service) ReorderStatusPageSections(
	ctx context.Context, statusPageUID string, orderedUIDs []string,
) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		now := time.Now()
		for i, uid := range orderedUIDs {
			res, err := tx.NewUpdate().
				Model((*models.StatusPageSection)(nil)).
				Where("uid = ?", uid).
				Where("status_page_uid = ?", statusPageUID).
				Set("position = ?", i+1).
				Set("updated_at = ?", now).
				Exec(ctx)
			if err != nil {
				return err
			}
			rows, _ := res.RowsAffected()
			if rows == 0 {
				return fmt.Errorf("%w: section %q page %q", errSectionNotInPage, uid, statusPageUID)
			}
		}

		return nil
	})
}

// UpdateStatusPageResource updates a resource by UID, scoped to its section.
// It returns sql.ErrNoRows when no resource of that UID lives in the section.
// Switching a resource away from the aggregate kind deletes its member rows in
// the same transaction.
func (s *Service) UpdateStatusPageResource(
	ctx context.Context, sectionUID, uid string, update *models.StatusPageResourceUpdate,
) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		query := tx.NewUpdate().
			Model((*models.StatusPageResource)(nil)).
			Where("uid = ?", uid).
			Where("section_uid = ?", sectionUID).
			Set("updated_at = ?", time.Now())

		if update.PublicName != nil {
			query = query.Set("public_name = ?", *update.PublicName)
		}

		if update.Explanation != nil {
			query = query.Set("explanation = ?", *update.Explanation)
		}

		if update.Position != nil {
			query = query.Set("position = ?", *update.Position)
		}

		// Three-state override: SetAutoPublish is what distinguishes "reset to
		// inherit" (nil value) from "leave alone" (flag not set).
		if update.SetAutoPublish {
			query = query.Set("auto_publish = ?", update.AutoPublish)
		}

		// Switching target kind always writes ALL THREE columns so the
		// exactly-one constraint holds (specs 2026-08-01-03, 2026-12-06-02).
		if update.SetTarget {
			query = query.
				Set("check_uid = ?", update.CheckUID).
				Set("check_group_uid = ?", update.CheckGroupUID).
				Set("selector = ?", update.Selector)
		}

		res, err := query.Exec(ctx)
		if err != nil {
			return err
		}

		affected, err := res.RowsAffected()
		if err != nil {
			return err
		}

		if affected == 0 {
			return sql.ErrNoRows
		}

		if update.SetTarget && update.Selector == nil {
			if _, err := tx.NewDelete().
				Model((*models.StatusPageResourceMember)(nil)).
				Where("resource_uid = ?", uid).
				Exec(ctx); err != nil {
				return err
			}
		}

		return nil
	})
}

// ListStatusPageResourceMembers returns the member check UIDs of each of the
// given aggregate resources, keyed by resource UID, sorted by check UID. With
// enabledOnly, deleted and disabled checks are left out (the members a
// roll-up counts); without it every member row is returned.
func (s *Service) ListStatusPageResourceMembers(
	ctx context.Context, resourceUIDs []string, enabledOnly bool,
) (map[string][]string, error) {
	out := make(map[string][]string)
	if len(resourceUIDs) == 0 {
		return out, nil
	}

	var rows []*models.StatusPageResourceMember

	query := s.db.NewSelect().
		Model(&rows).
		Where("sprm.resource_uid IN (?)", bun.List(resourceUIDs)).
		Order("sprm.resource_uid ASC", "sprm.check_uid ASC")

	if enabledOnly {
		query = query.
			Join("JOIN checks AS c ON c.uid = sprm.check_uid").
			Where("c.deleted_at IS NULL").
			Where("c.enabled = ?", true)
	}

	if err := query.Scan(ctx); err != nil {
		return nil, fmt.Errorf("list status page resource members: %w", err)
	}

	for _, row := range rows {
		out[row.ResourceUID] = append(out[row.ResourceUID], row.CheckUID)
	}

	return out, nil
}

// GetStatusPageResourceMemberStatusCounts returns, per aggregate resource, a
// count of its enabled non-deleted member checks by status: the same filters
// as GetCheckGroupStatusCounts, so an aggregate rolls up exactly like a group.
func (s *Service) GetStatusPageResourceMemberStatusCounts(
	ctx context.Context, orgUID string, resourceUIDs []string,
) (map[string]map[models.CheckStatus]int, error) {
	counts := make(map[string]map[models.CheckStatus]int)
	if len(resourceUIDs) == 0 {
		return counts, nil
	}

	type row struct {
		ResourceUID string             `bun:"resource_uid"`
		Status      models.CheckStatus `bun:"status"`
		Count       int                `bun:"count"`
	}

	var rows []row

	err := s.db.NewSelect().
		TableExpr("status_page_resource_members AS m").
		Join("JOIN checks AS c ON c.uid = m.check_uid").
		ColumnExpr("m.resource_uid AS resource_uid").
		ColumnExpr("c.status AS status").
		ColumnExpr("COUNT(*) AS count").
		Where("m.resource_uid IN (?)", bun.List(resourceUIDs)).
		Where("c.organization_uid = ?", orgUID).
		Where("c.deleted_at IS NULL").
		Where("c.enabled = ?", true).
		GroupExpr("m.resource_uid, c.status").
		Scan(ctx, &rows)
	if err != nil {
		return nil, fmt.Errorf("get status page resource member status counts: %w", err)
	}

	for i := range rows {
		r := &rows[i]
		if counts[r.ResourceUID] == nil {
			counts[r.ResourceUID] = make(map[models.CheckStatus]int)
		}

		counts[r.ResourceUID][r.Status] = r.Count
	}

	return counts, nil
}

// UpdateStatusPageResourceMembers adds and removes member checks of one
// aggregate resource in a single transaction. Adding a member that is already
// there is a no-op.
func (s *Service) UpdateStatusPageResourceMembers(
	ctx context.Context, resourceUID string, add, remove []string,
) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if len(remove) > 0 {
			if _, err := tx.NewDelete().
				Model((*models.StatusPageResourceMember)(nil)).
				Where("resource_uid = ?", resourceUID).
				Where("check_uid IN (?)", bun.List(remove)).
				Exec(ctx); err != nil {
				return err
			}
		}

		if len(add) == 0 {
			return nil
		}

		now := time.Now()
		rows := make([]*models.StatusPageResourceMember, len(add))

		for i, checkUID := range add {
			rows[i] = &models.StatusPageResourceMember{ResourceUID: resourceUID, CheckUID: checkUID, CreatedAt: now}
		}

		_, err := tx.NewInsert().Model(&rows).On("CONFLICT DO NOTHING").Exec(ctx)

		return err
	})
}

// DeleteStatusPageResource hard-deletes a resource, scoped to its section.
// It returns sql.ErrNoRows when no resource of that UID lives in the section.
func (s *Service) DeleteStatusPageResource(ctx context.Context, sectionUID, uid string) error {
	res, err := s.db.NewDelete().
		Model((*models.StatusPageResource)(nil)).
		Where("uid = ?", uid).
		Where("section_uid = ?", sectionUID).
		Exec(ctx)
	if err != nil {
		return err
	}

	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}

	if affected == 0 {
		return sql.ErrNoRows
	}

	return nil
}

// CheckGroup operations

func (s *Service) CreateCheckGroup(ctx context.Context, group *models.CheckGroup) error {
	_, err := s.db.NewInsert().Model(group).Exec(ctx)

	return err
}

func (s *Service) GetCheckGroup(ctx context.Context, orgUID, uid string) (*models.CheckGroup, error) {
	group := new(models.CheckGroup)

	err := s.db.NewSelect().
		Model(group).
		ColumnExpr("check_group.*").
		ColumnExpr(`(SELECT COUNT(*) FROM checks
			WHERE checks.check_group_uid = check_group.uid
			AND checks.deleted_at IS NULL) AS check_count`).
		Where("uid = ?", uid).
		Where("organization_uid = ?", orgUID).
		Where("deleted_at IS NULL").
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return group, nil
}

// GetCheckGroupsByUIDs returns the requested check groups keyed by UID, in a
// single batched query (absent UIDs simply have no entry). Unlike
// GetChecksByUIDs, groupUIDs is NOT chunked: at most one entry per group
// incident on the page, itself capped by base.ParsePageLimit (100) — nowhere
// near either engine's bound-parameter ceiling.
func (s *Service) GetCheckGroupsByUIDs(
	ctx context.Context, orgUID string, groupUIDs []string,
) (map[string]*models.CheckGroup, error) {
	if len(groupUIDs) == 0 {
		return make(map[string]*models.CheckGroup), nil
	}

	var groups []*models.CheckGroup
	err := s.db.NewSelect().
		Model(&groups).
		Where("uid IN (?)", bun.List(groupUIDs)).
		Where("organization_uid = ?", orgUID).
		Where("deleted_at IS NULL").
		Scan(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get check groups by uids: %w", err)
	}

	groupMap := make(map[string]*models.CheckGroup, len(groups))
	for _, group := range groups {
		groupMap[group.UID] = group
	}

	return groupMap, nil
}

func (s *Service) GetCheckGroupBySlug(ctx context.Context, orgUID, slug string) (*models.CheckGroup, error) {
	group := new(models.CheckGroup)

	err := s.db.NewSelect().
		Model(group).
		ColumnExpr("check_group.*").
		ColumnExpr(`(SELECT COUNT(*) FROM checks
			WHERE checks.check_group_uid = check_group.uid
			AND checks.deleted_at IS NULL) AS check_count`).
		Where("slug = ?", slug).
		Where("organization_uid = ?", orgUID).
		Where("deleted_at IS NULL").
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return group, nil
}

func (s *Service) GetCheckGroupByUidOrSlug(
	ctx context.Context, orgUID, identifier string,
) (*models.CheckGroup, error) {
	if _, err := uuid.Parse(identifier); err == nil {
		return s.GetCheckGroup(ctx, orgUID, identifier)
	}

	return s.GetCheckGroupBySlug(ctx, orgUID, identifier)
}

func (s *Service) ListCheckGroups(ctx context.Context, orgUID string) ([]*models.CheckGroup, error) {
	var groups []*models.CheckGroup

	err := s.db.NewSelect().
		Model(&groups).
		ColumnExpr("check_group.*").
		ColumnExpr(`(SELECT COUNT(*) FROM checks
			WHERE checks.check_group_uid = check_group.uid
			AND checks.deleted_at IS NULL) AS check_count`).
		Where("check_group.organization_uid = ?", orgUID).
		Where("check_group.deleted_at IS NULL").
		Order("check_group.sort_order ASC", "check_group.name ASC").
		Scan(ctx)

	return groups, err
}

// GetCheckGroupStatusCounts returns, per check group, a count of enabled
// non-deleted member checks by status (spec 2026-08-01-01). One GROUP BY
// query over checks, dialect-neutral (no ILIKE, no Postgres-only syntax) so
// the same implementation works against SQLite.
func (s *Service) GetCheckGroupStatusCounts(
	ctx context.Context, orgUID string,
) (map[string]map[models.CheckStatus]int, error) {
	type row struct {
		CheckGroupUID string             `bun:"check_group_uid"`
		Status        models.CheckStatus `bun:"status"`
		Count         int                `bun:"count"`
	}

	var rows []row

	// A check counts for its group and for every group above it (spec
	// 2026-12-08-02): with 3 levels at most, those are its group, the
	// group's parent and the parent's parent.
	err := s.db.NewSelect().
		TableExpr("checks AS c").
		Join("JOIN check_groups AS g ON g.uid = c.check_group_uid").
		Join("LEFT JOIN check_groups AS p ON p.uid = g.parent_uid").
		Join("JOIN check_groups AS a ON a.uid IN (g.uid, g.parent_uid, p.parent_uid)").
		ColumnExpr("a.uid AS check_group_uid").
		ColumnExpr("c.status AS status").
		ColumnExpr("COUNT(*) AS count").
		Where("c.organization_uid = ?", orgUID).
		Where("c.deleted_at IS NULL").
		Where("c.enabled = ?", true).
		Where("a.deleted_at IS NULL").
		GroupExpr("a.uid, c.status").
		Scan(ctx, &rows)
	if err != nil {
		return nil, fmt.Errorf("get check group status counts: %w", err)
	}

	counts := make(map[string]map[models.CheckStatus]int)

	for i := range rows {
		r := &rows[i]
		if counts[r.CheckGroupUID] == nil {
			counts[r.CheckGroupUID] = make(map[models.CheckStatus]int)
		}

		counts[r.CheckGroupUID][r.Status] = r.Count
	}

	return counts, nil
}

// GetCheckStatusCounts returns the org-wide (status, enabled) histogram of
// checks (spec 2026-08-02-06) as a single GROUP BY — never a load-all-and-count,
// so it stays correct and cheap past the 100-row page clamp of the list
// endpoint. Dialect-neutral, byte-identical in intent to the SQLite twin.
//
// The predicate deliberately mirrors what the dashboard's checks list shows:
// non-deleted AND non-internal. Internal checks are hidden by the list
// endpoint's default `internal=false` filter, so counting them here would make
// the KPI tiles disagree with the list the user can open. Disabled checks ARE
// counted (the enabled flag is a grouping dimension, not a filter) because the
// dashboard's down/hard-down tiles filter on status alone.
//
// A non-nil filter narrows the histogram with applyChecksFilter, the predicate
// ListChecks uses, so the counters of a filtered dashboard always describe the
// rows its list shows (spec 2026-12-18-12). The scope stays non-internal
// (db.CheckStatsScope).
func (s *Service) GetCheckStatusCounts(
	ctx context.Context, orgUID string, filter *models.ListChecksFilter,
) ([]models.CheckStatusCount, error) {
	var rows []models.CheckStatusCount

	query := s.db.NewSelect().
		TableExpr("checks").
		ColumnExpr("status").
		ColumnExpr("enabled").
		ColumnExpr("COUNT(*) AS count").
		ColumnExpr("COUNT(sample_state) AS samples").
		ColumnExpr("MIN(created_at) AS oldest_created_at").
		Where("organization_uid = ?", orgUID).
		Where("deleted_at IS NULL")

	err := applyChecksFilter(query, orgUID, db.CheckStatsScope(filter)).
		GroupExpr("status, enabled").
		Scan(ctx, &rows)
	if err != nil {
		return nil, fmt.Errorf("get check status counts: %w", err)
	}

	return rows, nil
}

// GetOrgAvailability returns the org's combined (success, countable-total)
// tally over each trailing window [now-window, now), in the order of windows
// (spec 2026-08-26-09, extended by 2026-11-09-02 for the dashboard's 24h / 7d /
// 30d selector). It is the query behind the dashboard's availability KPI.
//
// TWO tier-aligned SQL aggregates, run concurrently, mirroring uptimebar's split
// (uptimebar/window.go) and for the same reason: `results` has exactly two
// useful indexes and both are PARTIAL (period_type = 'raw' vs. <> 'raw'), so a
// predicate straddling both tiers forces a full scan. Each half rides its own
// partial index and computes every window at once with one conditional SUM per
// window, so asking for three windows still costs two queries:
//
//   - rollup rows (hour, day, month) already encode CountsAsUp into
//     successful_checks/total_checks (the aggregation job folds warning into
//     "up" when it writes the bucket), so this tier is a plain SUM. With the
//     default retention a 24h window only meets hour rows, a 7d one hour rows
//     and possibly the newest day rows, a 30d one day rows as well.
//   - `raw` rows are folded with the same predicate as models.RawAvailability
//     (ExcludedFromAvailability excludes lifecycle markers + abandoned;
//     CountsAsUp counts up + warning) — done in SQL, not by loading rows into
//     Go, because an org's trailing day of raw data can be the bulk of
//     everything it has.
//
// A rollup row counts iff its period_start falls inside the window, the same
// edge rule as uptimebar.WindowAvailability: a day row straddling the left
// edge of a 7d or 30d window is left out.
//
// The tiers are disjoint by construction — the aggregation job deletes the
// rows it rolls up in the same transaction — so summing them never
// double-counts.
func (s *Service) GetOrgAvailability(
	ctx context.Context, orgUID string, now time.Time, windows []time.Duration,
) ([]models.AvailabilityCounts, error) {
	return s.availabilityCounts(ctx, orgUID, nil, now, windows)
}

// GetChecksAvailability is GetOrgAvailability restricted to the given checks
// of the org (spec 2026-12-16-21). An empty list reads nothing.
func (s *Service) GetChecksAvailability(
	ctx context.Context, orgUID string, checkUIDs []string, now time.Time, windows []time.Duration,
) ([]models.AvailabilityCounts, error) {
	if len(checkUIDs) == 0 {
		return make([]models.AvailabilityCounts, len(windows)), nil
	}

	return s.availabilityCounts(ctx, orgUID, bun.List(checkUIDs), now, windows)
}

// GetMatchingChecksAvailability is GetOrgAvailability restricted to the
// non-deleted, non-internal checks matching filter (spec 2026-12-18-12). The
// restriction is a sub-select on checks with applyChecksFilter, the predicate
// of ListChecks, never a literal list of UIDs.
func (s *Service) GetMatchingChecksAvailability(
	ctx context.Context, orgUID string, filter *models.ListChecksFilter, now time.Time, windows []time.Duration,
) ([]models.AvailabilityCounts, error) {
	matching := s.db.NewSelect().
		TableExpr("checks").
		Column("uid").
		Where("organization_uid = ?", orgUID).
		Where("deleted_at IS NULL")

	return s.availabilityCounts(ctx, orgUID, applyChecksFilter(matching, orgUID, db.CheckStatsScope(filter)), now, windows)
}

// availabilityCounts is GetOrgAvailability's body; a non-nil checkScope (a
// bun.List of UIDs or a sub-select of check UIDs) restricts both tiers to
// those checks.
func (s *Service) availabilityCounts(
	ctx context.Context, orgUID string, checkScope any, now time.Time, windows []time.Duration,
) ([]models.AvailabilityCounts, error) {
	out := make([]models.AvailabilityCounts, len(windows))
	if len(windows) == 0 {
		return out, nil
	}

	widest := windows[0]
	for _, window := range windows[1:] {
		widest = max(widest, window)
	}

	tiers := orgAvailabilityTiers(s.db, orgUID, checkScope, now.Add(-widest), now)

	for _, window := range windows {
		since := now.Add(-window)

		for i := range tiers {
			tiers[i].query = tiers[i].addWindow(tiers[i].query, since)
		}
	}

	sums, err := scanAvailabilityTiers(ctx, tiers, len(windows))
	if err != nil {
		return nil, err
	}

	for idx := range windows {
		lo, hi := 2*idx, 2*idx+1
		out[idx] = models.AvailabilityCounts{
			Success:      sums[tierRollup][lo] + sums[tierRaw][lo],
			Total:        sums[tierRollup][hi] + sums[tierRaw][hi],
			MaintSuccess: sums[tierRollupMaint][lo] + sums[tierRawMaint][lo],
			MaintTotal:   sums[tierRollupMaint][hi] + sums[tierRawMaint][hi],
		}
	}

	return out, nil
}

// The four aggregates behind GetOrgAvailability, in orgAvailabilityTiers order.
const (
	tierRollup = iota
	tierRaw
	tierRollupMaint
	tierRawMaint
)

// availabilityTier is one aggregate of GetOrgAvailability: its base query and
// how it adds the (success, total) pair of one window.
type availabilityTier struct {
	name      string
	query     *bun.SelectQuery
	addWindow func(query *bun.SelectQuery, since time.Time) *bun.SelectQuery
}

// orgAvailabilityTiers builds GetOrgAvailability's four aggregates over
// [start, end). Each rides its own partial covering index, so each is an
// index-only scan:
//
//   - rollup / raw: every countable row (results_aggregated_org_period_idx /
//     results_raw_org_period_idx, migration 048);
//   - rollup / raw maintenance: the subset recorded during an active
//     maintenance window (results_aggregated_org_maint_idx /
//     results_raw_org_maint_idx, migration 057), tiny next to the others.
//
// The maintenance subset is read by its own queries rather than as more sums
// of the first two: those would need the maintenance columns, which the 048
// indexes do not carry, and turn both index-only scans into heap scans. Whether
// the subset counts is the caller's uptimebar.Policy (spec 2026-12-10-01).
func orgAvailabilityTiers(
	db bun.IDB, orgUID string, checkScope any, start, end time.Time,
) []availabilityTier {
	base := func(rawTier bool) *bun.SelectQuery {
		query := db.NewSelect().
			TableExpr("results").
			Where("organization_uid = ?", orgUID).
			Where("period_start >= ?", start).
			Where("period_start < ?", end)

		// A check subset (GetChecksAvailability, or the sub-select of
		// GetMatchingChecksAvailability) still rides the same indexes: they
		// all start with (organization_uid, check_uid).
		if checkScope != nil {
			query = query.Where("check_uid IN (?)", checkScope)
		}

		if rawTier {
			// Same rows the CASE sums skip; stated so the partial index is eligible.
			return query.Where("period_type = ?", models.PeriodTypeRaw).
				Where("status NOT IN (?, ?, ?)", int(models.ResultStatusCreated),
					int(models.ResultStatusRunning), int(models.ResultStatusAbandoned))
		}

		return query.Where("period_type != ?", models.PeriodTypeRaw)
	}

	rollupSums := func(success, total string) func(*bun.SelectQuery, time.Time) *bun.SelectQuery {
		return func(query *bun.SelectQuery, since time.Time) *bun.SelectQuery {
			return query.
				ColumnExpr("COALESCE(SUM(CASE WHEN period_start >= ? THEN "+success+" ELSE 0 END), 0)", since).
				ColumnExpr("COALESCE(SUM(CASE WHEN period_start >= ? THEN "+total+" ELSE 0 END), 0)", since)
		}
	}

	rawSums := func(query *bun.SelectQuery, since time.Time) *bun.SelectQuery {
		return query.
			ColumnExpr(
				"COALESCE(SUM(CASE WHEN period_start >= ? AND status IN (?, ?) THEN 1 ELSE 0 END), 0)",
				since, int(models.ResultStatusUp), int(models.ResultStatusWarning),
			).
			ColumnExpr("COALESCE(SUM(CASE WHEN period_start >= ? THEN 1 ELSE 0 END), 0)", since)
	}

	return []availabilityTier{
		tierRollup: {
			name: "rollup",
			// Redundant for the sums (a row without checks adds 0) but it is what
			// makes the partial results_aggregated_org_period_idx eligible.
			query:     base(false).Where("total_checks > 0"),
			addWindow: rollupSums("successful_checks", "total_checks"),
		},
		tierRaw: {name: "raw", query: base(true), addWindow: rawSums},
		tierRollupMaint: {
			name:      "rollup maintenance",
			query:     base(false).Where("maintenance_checks > 0"),
			addWindow: rollupSums("maintenance_successful_checks", "maintenance_checks"),
		},
		tierRawMaint: {
			name:      "raw maintenance",
			query:     base(true).Where("maintenance = ?", true),
			addWindow: rawSums,
		},
	}
}

// scanAvailabilityTiers runs GetOrgAvailability's aggregates concurrently and
// returns each one's sums (two per window). They are independent scans of
// `results`: on a large org the first two take seconds
// (fclairamb/solidping-business#140), and the wait is their max, not their sum.
func scanAvailabilityTiers(ctx context.Context, tiers []availabilityTier, windows int) ([][]int64, error) {
	sums := make([][]int64, len(tiers))
	group, groupCtx := errgroup.WithContext(ctx)

	for i := range tiers {
		sums[i] = make([]int64, 2*windows)
		dest := make([]any, 0, 2*windows)

		for j := range sums[i] {
			dest = append(dest, &sums[i][j])
		}

		group.Go(func() error {
			if err := tiers[i].query.Scan(groupCtx, dest...); err != nil {
				return fmt.Errorf("get org %s availability: %w", tiers[i].name, err)
			}

			return nil
		})
	}

	if err := group.Wait(); err != nil {
		return nil, err
	}

	return sums, nil
}

// ListCheckUIDsByGroup returns the UIDs of the group's enabled, non-deleted
// member checks — deliberately the same member predicate as
// GetCheckGroupStatusCounts so a group's rolled-up status and its aggregated
// availability always describe the same set of checks (spec 2026-08-01-03).
func (s *Service) ListCheckUIDsByGroup(
	ctx context.Context, orgUID, groupUID string,
) ([]string, error) {
	var uids []string

	err := s.db.NewSelect().
		TableExpr("checks").
		ColumnExpr("uid").
		Where("organization_uid = ?", orgUID).
		Where("check_group_uid IN ("+db.CheckGroupSubtreeSQL("?")+")", groupUID).
		Where("deleted_at IS NULL").
		Where("enabled = ?", true).
		Scan(ctx, &uids)
	if err != nil {
		return nil, fmt.Errorf("list check uids by group: %w", err)
	}

	return uids, nil
}

func (s *Service) UpdateCheckGroup(
	ctx context.Context, orgUID, uid string, update *models.CheckGroupUpdate,
) error {
	query := s.db.NewUpdate().
		Model((*models.CheckGroup)(nil)).
		Where("uid = ?", uid).
		Where("deleted_at IS NULL").
		Set("updated_at = ?", time.Now())

	if update.Name != nil {
		query = query.Set("name = ?", *update.Name)
	}

	if update.Slug != nil {
		query = query.Set("slug = ?", *update.Slug)
	}

	if update.Description != nil {
		query = query.Set("description = ?", *update.Description)
	}

	if update.SortOrder != nil {
		query = query.Set("sort_order = ?", *update.SortOrder)
	}

	switch {
	case update.ClearEscalationPolicyUID:
		query = query.Set("escalation_policy_uid = NULL")
	case update.EscalationPolicyUID != nil:
		query = query.Set("escalation_policy_uid = ?", *update.EscalationPolicyUID)
	}

	switch {
	case update.ClearParentUID:
		query = query.Set("parent_uid = NULL")
	case update.ParentUID != nil:
		query = query.Set("parent_uid = ?", *update.ParentUID)
	}

	if _, err := query.Exec(ctx); err != nil {
		return err
	}

	// If sort_order was changed, normalize all groups in the org with gap of 2
	if update.SortOrder != nil {
		return s.normalizeCheckGroupSortOrder(ctx, orgUID)
	}

	return nil
}

// normalizeCheckGroupSortOrder reassigns sort_order values with a gap of 2 for all groups in an org.
func (s *Service) normalizeCheckGroupSortOrder(ctx context.Context, orgUID string) error {
	var groups []*models.CheckGroup

	err := s.db.NewSelect().
		Model(&groups).
		Where("organization_uid = ?", orgUID).
		Where("deleted_at IS NULL").
		Order("sort_order ASC", "name ASC").
		Scan(ctx)
	if err != nil {
		return err
	}

	for i, group := range groups {
		newOrder := int16(i * 2)
		if group.SortOrder != newOrder {
			_, err = s.db.NewUpdate().
				Model((*models.CheckGroup)(nil)).
				Where("uid = ?", group.UID).
				Set("sort_order = ?", newOrder).
				Exec(ctx)
			if err != nil {
				return err
			}
		}
	}

	return nil
}

func (s *Service) DeleteCheckGroup(ctx context.Context, uid string) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		// The group's direct member checks lose it first (issue #1504): groups
		// are soft-deleted, so the FK's ON DELETE SET NULL never fires, and a
		// dangling check_group_uid left the dashboard rendering them under a
		// blank group. No deleted_at filter: the hard-delete the FK emulates
		// would have cleared soft-deleted members too. No check_versions entry:
		// this is a server-side repair of a group delete, not a user edit of the
		// check's definition.
		if _, err := tx.NewUpdate().
			Model((*models.Check)(nil)).
			Where("check_group_uid = ?", uid).
			Set("check_group_uid = NULL").
			Set("updated_at = ?", time.Now()).
			Exec(ctx); err != nil {
			return err
		}

		// Its sub-groups move up to its parent, or to the top level (spec
		// 2026-12-08-02). Groups are soft-deleted, so the foreign key's
		// on delete set null never fires.
		if _, err := tx.NewUpdate().
			Model((*models.CheckGroup)(nil)).
			Where("parent_uid = ?", uid).
			Where("deleted_at IS NULL").
			Set("parent_uid = (SELECT d.parent_uid FROM check_groups AS d WHERE d.uid = ?)", uid).
			Set("updated_at = ?", time.Now()).
			Exec(ctx); err != nil {
			return err
		}

		if _, err := tx.NewUpdate().
			Model((*models.CheckGroup)(nil)).
			Where("uid = ?", uid).
			Where("deleted_at IS NULL").
			Set("deleted_at = ?", time.Now()).
			Exec(ctx); err != nil {
			return err
		}

		// A team's right on the group ends with it (spec 2026-12-08-03).
		if err := db.RemoveEntityTeamLinksOn(ctx, tx, models.TeamEntityCheckGroup, uid); err != nil {
			return err
		}

		// Its knowledge goes with it (spec 2026-12-11-11).
		if err := db.SoftDeleteKnowledgeOfScope(ctx, tx, "check_group_uid", uid); err != nil {
			return err
		}

		// Groups are soft-deleted, so the foreign key cascade never fires: the
		// open declared incidents covering the group lose it here (spec
		// 2026-12-07-01, Decision 10).
		return db.DetachDeletedTargets(ctx, tx, "check_group_uid", uid, db.TargetsRemovedGroupDeleted)
	})
}

// CreateMaintenanceWindow inserts a new maintenance window.
func (s *Service) CreateMaintenanceWindow(ctx context.Context, window *models.MaintenanceWindow) error {
	_, err := s.db.NewInsert().Model(window).Exec(ctx)

	return err
}

// GetMaintenanceWindow retrieves a maintenance window by UID within an organization.
func (s *Service) GetMaintenanceWindow(
	ctx context.Context, orgUID, uid string,
) (*models.MaintenanceWindow, error) {
	window := new(models.MaintenanceWindow)

	err := s.db.NewSelect().
		Model(window).
		Where("uid = ?", uid).
		Where("organization_uid = ?", orgUID).
		Where("deleted_at IS NULL").
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return window, nil
}

// ListMaintenanceWindows lists maintenance windows for an organization with optional filtering.
func (s *Service) ListMaintenanceWindows(
	ctx context.Context, orgUID string, filter models.ListMaintenanceWindowsFilter,
) ([]*models.MaintenanceWindow, error) {
	var windows []*models.MaintenanceWindow

	query := s.db.NewSelect().
		Model(&windows).
		Where("organization_uid = ?", orgUID).
		Where("deleted_at IS NULL").
		Order("start_at DESC")

	now := time.Now()

	switch filter.Status {
	case "active":
		query = query.
			Where("start_at <= ?", now).
			Where("end_at > ?", now)
	case "upcoming":
		query = query.Where("start_at > ?", now)
	case "past":
		query = query.Where("end_at <= ?", now)
	}

	if filter.Limit > 0 {
		query = query.Limit(filter.Limit)
	}

	err := query.Scan(ctx)

	return windows, err
}

// UpdateMaintenanceWindow updates a maintenance window by UID.
func (s *Service) UpdateMaintenanceWindow(
	ctx context.Context, uid string, update *models.MaintenanceWindowUpdate,
) error {
	query := s.db.NewUpdate().
		Model((*models.MaintenanceWindow)(nil)).
		Where("uid = ?", uid).
		Where("deleted_at IS NULL").
		Set("updated_at = ?", time.Now())

	if update.Title != nil {
		query = query.Set("title = ?", *update.Title)
	}

	if update.ClearDescription {
		query = query.Set("description = NULL")
	} else if update.Description != nil {
		query = query.Set("description = ?", *update.Description)
	}

	if update.StartAt != nil {
		query = query.Set("start_at = ?", *update.StartAt)
	}

	if update.EndAt != nil {
		query = query.Set("end_at = ?", *update.EndAt)
	}

	if update.Recurrence != nil {
		query = query.Set("recurrence = ?", *update.Recurrence)
	}

	if update.ClearRecurrenceEnd {
		query = query.Set("recurrence_end = NULL")
	} else if update.RecurrenceEnd != nil {
		query = query.Set("recurrence_end = ?", *update.RecurrenceEnd)
	}

	if update.NotifySubscribers != nil {
		query = query.Set("notify_subscribers = ?", *update.NotifySubscribers)
	}

	if update.Slug != nil {
		query = query.Set("slug = ?", *update.Slug)
	}

	if update.ManagedBy != nil {
		query = query.Set("managed_by = ?", *update.ManagedBy)
	}

	_, err := query.Exec(ctx)

	return err
}

// DeleteMaintenanceWindow soft-deletes a maintenance window.
func (s *Service) DeleteMaintenanceWindow(ctx context.Context, orgUID, uid string) error {
	_, err := s.db.NewUpdate().
		Model((*models.MaintenanceWindow)(nil)).
		Where("uid = ?", uid).
		Where("organization_uid = ?", orgUID).
		Where("deleted_at IS NULL").
		Set("deleted_at = ?", time.Now()).
		Exec(ctx)

	return err
}

// SetMaintenanceWindowChecks replaces the check associations for a maintenance window.
func (s *Service) SetMaintenanceWindowChecks(
	ctx context.Context, windowUID string, checkUIDs, checkGroupUIDs []string,
) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		// Delete existing associations
		_, err := tx.NewDelete().
			Model((*models.MaintenanceWindowCheck)(nil)).
			Where("maintenance_window_uid = ?", windowUID).
			Exec(ctx)
		if err != nil {
			return err
		}

		// Insert new check associations
		for _, checkUID := range checkUIDs {
			assoc := &models.MaintenanceWindowCheck{
				UID:                  uuid.New().String(),
				MaintenanceWindowUID: windowUID,
				CheckUID:             &checkUID,
				CreatedAt:            time.Now(),
			}
			if _, err := tx.NewInsert().Model(assoc).Exec(ctx); err != nil {
				return err
			}
		}

		// Insert new check group associations
		for _, groupUID := range checkGroupUIDs {
			assoc := &models.MaintenanceWindowCheck{
				UID:                  uuid.New().String(),
				MaintenanceWindowUID: windowUID,
				CheckGroupUID:        &groupUID,
				CreatedAt:            time.Now(),
			}
			if _, err := tx.NewInsert().Model(assoc).Exec(ctx); err != nil {
				return err
			}
		}

		return nil
	})
}

// ListMaintenanceWindowChecks lists all check associations for a maintenance window.
func (s *Service) ListMaintenanceWindowChecks(
	ctx context.Context, windowUID string,
) ([]*models.MaintenanceWindowCheck, error) {
	var checks []*models.MaintenanceWindowCheck

	err := s.db.NewSelect().
		Model(&checks).
		Where("maintenance_window_uid = ?", windowUID).
		Order("created_at ASC").
		Scan(ctx)

	return checks, err
}

// ListMaintenanceWindowsForCheck returns every non-deleted maintenance window
// linked to the check directly or via its group. See sqlite.go for the
// rationale (no start-time filter / no recurrence evaluation so a TTL cache can
// re-evaluate the rows at a later clock).
func (s *Service) ListMaintenanceWindowsForCheck(
	ctx context.Context, checkUID string,
) ([]*models.MaintenanceWindow, error) {
	var windows []*models.MaintenanceWindow

	err := s.db.NewSelect().
		Model(&windows).
		Where("deleted_at IS NULL").
		Where(`uid IN (
			SELECT mwc.maintenance_window_uid FROM maintenance_window_checks mwc
			WHERE mwc.check_uid = ?
			UNION
			SELECT mwc.maintenance_window_uid FROM maintenance_window_checks mwc
			JOIN checks c ON c.uid = ?
			WHERE mwc.check_group_uid IS NOT NULL AND c.check_group_uid IS NOT NULL
			AND c.check_group_uid IN (`+db.CheckGroupSubtreeSQL("mwc.check_group_uid")+`)
		)`, checkUID, checkUID).
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return windows, nil
}

// ListMaintenanceWindowsForCheckGroup returns every non-deleted maintenance
// window that puts the group in maintenance: one targeting the group directly,
// or one targeting any of its enabled, non-deleted member checks (spec
// 2026-08-01-03). Recurrence is not evaluated here — callers use
// models.IsActiveAt.
func (s *Service) ListMaintenanceWindowsForCheckGroup(
	ctx context.Context, groupUID string,
) ([]*models.MaintenanceWindow, error) {
	var windows []*models.MaintenanceWindow

	err := s.db.NewSelect().
		Model(&windows).
		Where("deleted_at IS NULL").
		Where(`uid IN (
			SELECT mwc.maintenance_window_uid FROM maintenance_window_checks mwc
			WHERE mwc.check_group_uid IS NOT NULL
			AND ? IN (`+db.CheckGroupSubtreeSQL("mwc.check_group_uid")+`)
			UNION
			SELECT mwc.maintenance_window_uid FROM maintenance_window_checks mwc
			JOIN checks c ON c.uid = mwc.check_uid
			WHERE c.check_group_uid IN (`+db.CheckGroupSubtreeSQL("?")+`)
			AND c.deleted_at IS NULL AND c.enabled = ?
		)`, groupUID, groupUID, true).
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return windows, nil
}

// SetMaintenanceWindowStatusPages replaces the status pages a window is
// published on.
func (s *Service) SetMaintenanceWindowStatusPages(
	ctx context.Context, windowUID string, statusPageUIDs []string,
) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if _, err := tx.NewDelete().
			Model((*models.MaintenanceWindowStatusPage)(nil)).
			Where("maintenance_window_uid = ?", windowUID).
			Exec(ctx); err != nil {
			return err
		}

		now := time.Now()

		for _, pageUID := range statusPageUIDs {
			link := &models.MaintenanceWindowStatusPage{
				MaintenanceWindowUID: windowUID,
				StatusPageUID:        pageUID,
				CreatedAt:            now,
			}
			if _, err := tx.NewInsert().Model(link).Exec(ctx); err != nil {
				return err
			}
		}

		return nil
	})
}

// ListMaintenanceWindowStatusPageUIDs returns the pages a window is published on.
func (s *Service) ListMaintenanceWindowStatusPageUIDs(
	ctx context.Context, windowUID string,
) ([]string, error) {
	uids := []string{}

	err := s.db.NewSelect().
		TableExpr("maintenance_window_status_pages AS mwsp").
		ColumnExpr("mwsp.status_page_uid").
		Join("JOIN status_pages sp ON sp.uid = mwsp.status_page_uid").
		Where("mwsp.maintenance_window_uid = ?", windowUID).
		Where("sp.deleted_at IS NULL").
		Order("mwsp.status_page_uid").
		Scan(ctx, &uids)
	if err != nil {
		return nil, err
	}

	return uids, nil
}

// ListMaintenanceWindowsForStatusPage returns every non-deleted window published on the page.
func (s *Service) ListMaintenanceWindowsForStatusPage(
	ctx context.Context, statusPageUID string,
) ([]*models.MaintenanceWindow, error) {
	var windows []*models.MaintenanceWindow

	err := s.db.NewSelect().
		Model(&windows).
		Where("deleted_at IS NULL").
		Where(`uid IN (
			SELECT mwsp.maintenance_window_uid FROM maintenance_window_status_pages mwsp
			WHERE mwsp.status_page_uid = ?
		)`, statusPageUID).
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return windows, nil
}

// ClaimMaintenanceWindowNotification marks the window's subscribers as notified
// when that has not happened yet, and reports whether this call did it.
func (s *Service) ClaimMaintenanceWindowNotification(
	ctx context.Context, windowUID string, at time.Time,
) (bool, error) {
	res, err := s.db.NewUpdate().
		Model((*models.MaintenanceWindow)(nil)).
		Set("subscribers_notified_at = ?", at).
		Where("uid = ?", windowUID).
		Where("deleted_at IS NULL").
		Where("subscribers_notified_at IS NULL").
		Exec(ctx)
	if err != nil {
		return false, err
	}

	affected, err := res.RowsAffected()
	if err != nil {
		return false, err
	}

	return affected > 0, nil
}

// CreateFile inserts a new file row.
func (s *Service) CreateFile(ctx context.Context, file *models.File) error {
	_, err := s.db.NewInsert().Model(file).Exec(ctx)

	return err
}

// GetFile retrieves a file by UID for an organization, excluding soft-deleted rows.
func (s *Service) GetFile(ctx context.Context, orgUID, uid string) (*models.File, error) {
	file := new(models.File)

	err := s.db.NewSelect().
		Model(file).
		Where("uid = ?", uid).
		Where("organization_uid = ?", orgUID).
		Where("deleted_at IS NULL").
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return file, nil
}

// GetFileAny retrieves a file by UID without org scoping. Used by the public
// signed-URL handler — the signature already proves authorization.
func (s *Service) GetFileAny(ctx context.Context, uid string) (*models.File, error) {
	file := new(models.File)

	err := s.db.NewSelect().
		Model(file).
		Where("uid = ?", uid).
		Where("deleted_at IS NULL").
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return file, nil
}

// ListFiles returns files for an organization with optional substring search on name.
func (s *Service) ListFiles(
	ctx context.Context, orgUID string, filter models.ListFilesFilter,
) ([]*models.File, int64, error) {
	var files []*models.File

	query := s.db.NewSelect().
		Model(&files).
		Where("organization_uid = ?", orgUID).
		Where("deleted_at IS NULL").
		Order("created_at DESC")

	if filter.Q != "" {
		query = query.Where("name ILIKE ?", "%"+filter.Q+"%")
	}

	query = applyFileTopicFilter(query, filter)

	total, err := query.Count(ctx)
	if err != nil {
		return nil, 0, err
	}

	if filter.Limit > 0 {
		query = query.Limit(filter.Limit)
	}

	if filter.Offset > 0 {
		query = query.Offset(filter.Offset)
	}

	err = query.Scan(ctx)

	return files, int64(total), err
}

// DeleteFile soft-deletes a file by UID, scoped to org.
func (s *Service) DeleteFile(ctx context.Context, orgUID, uid string) error {
	res, err := s.db.NewUpdate().
		Model((*models.File)(nil)).
		Where("uid = ?", uid).
		Where("organization_uid = ?", orgUID).
		Where("deleted_at IS NULL").
		Set("deleted_at = ?", time.Now()).
		Exec(ctx)
	if err != nil {
		return err
	}

	rows, err := res.RowsAffected()
	if err != nil {
		return err
	}

	if rows == 0 {
		return sql.ErrNoRows
	}

	return nil
}

// CreateMembershipRequest inserts a new pending request.
func (s *Service) CreateMembershipRequest(ctx context.Context, request *models.MembershipRequest) error {
	_, err := s.db.NewInsert().Model(request).Exec(ctx)

	return err
}

// UpdateMembershipRequest persists status / decision changes.
func (s *Service) UpdateMembershipRequest(
	ctx context.Context, request *models.MembershipRequest,
) error {
	request.UpdatedAt = time.Now()

	_, err := s.db.NewUpdate().
		Model(request).
		WherePK().
		Exec(ctx)

	return err
}

// GetMembershipRequest fetches a request by UID with relations.
func (s *Service) GetMembershipRequest(
	ctx context.Context, uid string,
) (*models.MembershipRequest, error) {
	request := new(models.MembershipRequest)

	err := s.db.NewSelect().
		Model(request).
		Relation("Organization").
		Relation("User").
		Where("membership_request.uid = ?", uid).
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return request, nil
}

// GetMembershipRequestByOrgAndUser returns the (org,user) row if any.
func (s *Service) GetMembershipRequestByOrgAndUser(
	ctx context.Context, orgUID, userUID string,
) (*models.MembershipRequest, error) {
	request := new(models.MembershipRequest)

	err := s.db.NewSelect().
		Model(request).
		Where("organization_uid = ?", orgUID).
		Where("user_uid = ?", userUID).
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return request, nil
}

// ListMembershipRequests returns requests matching the filter, ordered by
// most recently created first.
func (s *Service) ListMembershipRequests(
	ctx context.Context, filter models.ListMembershipRequestsFilter,
) ([]*models.MembershipRequest, error) {
	var requests []*models.MembershipRequest

	query := s.db.NewSelect().
		Model(&requests).
		Relation("Organization").
		Relation("User").
		Order("membership_request.created_at DESC")

	if filter.OrganizationUID != "" {
		query = query.Where("membership_request.organization_uid = ?", filter.OrganizationUID)
	}
	if filter.UserUID != "" {
		query = query.Where("membership_request.user_uid = ?", filter.UserUID)
	}
	if filter.Status != "" {
		query = query.Where("membership_request.status = ?", filter.Status)
	}
	if filter.Limit > 0 {
		query = query.Limit(filter.Limit)
	}
	if filter.Offset > 0 {
		query = query.Offset(filter.Offset)
	}

	if err := query.Scan(ctx); err != nil {
		return nil, err
	}

	return requests, nil
}

// ApproveMembershipRequest commits the request status change AND the new
// membership row in a single transaction.
func (s *Service) ApproveMembershipRequest(
	ctx context.Context,
	request *models.MembershipRequest,
	member *models.OrganizationMember,
) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		request.UpdatedAt = time.Now()

		if _, err := tx.NewUpdate().Model(request).WherePK().Exec(ctx); err != nil {
			return err
		}

		if _, err := tx.NewInsert().Model(member).Exec(ctx); err != nil {
			return err
		}

		return nil
	})
}

// GetOrgEntitlements fetches the entitlement row for an org. Returns
// (nil, nil) when no row exists — the resolver merges defaults instead
// of erroring.
func (s *Service) GetOrgEntitlements(
	ctx context.Context, orgUID string,
) (*models.OrgEntitlements, error) {
	row := new(models.OrgEntitlements)

	err := s.db.NewSelect().
		Model(row).
		Where("organization_uid = ?", orgUID).
		Scan(ctx)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil //nolint:nilnil // documented sentinel
		}

		return nil, err
	}

	return row, nil
}

// UpsertOrgEntitlements writes the entitlement row + audit row in one tx.
func (s *Service) UpsertOrgEntitlements(
	ctx context.Context, ent *models.OrgEntitlements, audit *models.OrgEntitlementAudit,
) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		ent.UpdatedAt = time.Now()

		_, err := tx.NewInsert().
			Model(ent).
			On("CONFLICT (organization_uid) DO UPDATE").
			Set("payload = EXCLUDED.payload").
			Set("external_ref = EXCLUDED.external_ref").
			Set("expires_at = EXCLUDED.expires_at").
			Set("last_synced_at = EXCLUDED.last_synced_at").
			Set("metadata = EXCLUDED.metadata").
			Set("updated_at = EXCLUDED.updated_at").
			Exec(ctx)
		if err != nil {
			return err
		}

		if _, err := tx.NewInsert().Model(audit).Exec(ctx); err != nil {
			return err
		}

		return nil
	})
}

// CreateOrgEntitlementAudit inserts a standalone audit row (no entitlements
// write). Used by the suppression path, where the record exists precisely
// because the stored row did not change.
func (s *Service) CreateOrgEntitlementAudit(
	ctx context.Context, audit *models.OrgEntitlementAudit,
) error {
	_, err := s.db.NewInsert().Model(audit).Exec(ctx)

	return err
}

// DeleteOrgEntitlements drops an org's entitlements row and records the audit
// in the same tx.
func (s *Service) DeleteOrgEntitlements(
	ctx context.Context, orgUID string, audit *models.OrgEntitlementAudit,
) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if _, err := tx.NewDelete().
			Model((*models.OrgEntitlements)(nil)).
			Where("organization_uid = ?", orgUID).
			Exec(ctx); err != nil {
			return err
		}

		if _, err := tx.NewInsert().Model(audit).Exec(ctx); err != nil {
			return err
		}

		return nil
	})
}

// ListOrgEntitlementAudits returns audit rows for an org, newest first.
func (s *Service) ListOrgEntitlementAudits(
	ctx context.Context, filter models.ListOrgEntitlementAuditsFilter,
) ([]*models.OrgEntitlementAudit, error) {
	var rows []*models.OrgEntitlementAudit

	query := s.db.NewSelect().
		Model(&rows).
		Order("org_entitlement_audit.created_at DESC")

	if filter.OrganizationUID != "" {
		query = query.Where("organization_uid = ?", filter.OrganizationUID)
	}
	if filter.Limit > 0 {
		query = query.Limit(filter.Limit)
	}
	if filter.Offset > 0 {
		query = query.Offset(filter.Offset)
	}

	if err := query.Scan(ctx); err != nil {
		return nil, err
	}

	// bun leaves the destination slice nil when nothing matched, and this list
	// is serialized straight onto the API as a JSON array. A nil slice marshals
	// to `null`, which is not an empty list — it is a value every caller has to
	// guard before touching `.length`. Hand back an empty slice instead so an
	// org with no entitlement history is an empty trail, not a missing one.
	if rows == nil {
		rows = []*models.OrgEntitlementAudit{}
	}

	return rows, nil
}

// CountMembersForOrg counts every organization member, regardless of how
// they joined (SSO, invitation, email). Used by the entitlements service
// to enforce MaxUsers at every membership-creation path.
func (s *Service) CountMembersForOrg(ctx context.Context, orgUID string) (int, error) {
	var count int

	err := s.db.NewSelect().
		Table("organization_members").
		ColumnExpr("COUNT(DISTINCT organization_members.user_uid)").
		Where("organization_members.organization_uid = ?", orgUID).
		Where("organization_members.user_uid NOT IN (SELECT uid FROM users WHERE agent_integration_uid IS NOT NULL)").
		Scan(ctx, &count)

	return count, err
}

// ListOrgCheckRates returns (uid, enabled, period, regions, type) for all
// non-deleted, non-internal checks of the given org. Used by the entitlements
// service to compute usage stats and enforce MaxChecks. No SQL arithmetic —
// the per-minute rate is summed in Go.
func (s *Service) ListOrgCheckRates(ctx context.Context, orgUID string) ([]models.CheckRate, error) {
	var rates []models.CheckRate

	err := s.db.NewSelect().
		Model((*models.Check)(nil)).
		Column("uid", "enabled", "period", "regions", "type", "config").
		Where("organization_uid = ?", orgUID).
		Where("deleted_at IS NULL").
		Where("internal = ?", false).
		Where(db.NotTemplateCheckSQL("uid")).
		Scan(ctx, &rates)
	if err != nil {
		return nil, fmt.Errorf("list org check rates: %w", err)
	}

	return rates, nil
}

// ListChecksWithStaleJobPeriods returns enabled, non-deleted checks that have
// at least one check_job whose period no longer matches the check's own period
// (spec 2026-07-20-05). The startup reconcile passes each to
// reconcileCheckJobs. The correlated aliases (cj/c) keep the period comparison
// unambiguous across both dialects; period is the canonical HH:MM:SS interval,
// so a split-period job (basePeriod × n) never equals its check's basePeriod.
func (s *Service) ListChecksWithStaleJobPeriods(ctx context.Context) ([]*models.Check, error) {
	var uids []string

	if err := s.db.NewSelect().
		ColumnExpr("DISTINCT cj.check_uid").
		TableExpr("check_jobs AS cj").
		Join("JOIN checks AS c ON c.uid = cj.check_uid").
		Where("c.deleted_at IS NULL").
		Where("c.enabled = ?", true).
		Where("cj.period <> c.period").
		Scan(ctx, &uids); err != nil {
		return nil, fmt.Errorf("list stale check job periods: %w", err)
	}

	if len(uids) == 0 {
		return nil, nil
	}

	var checks []*models.Check
	if err := s.db.NewSelect().
		Model(&checks).
		Where("uid IN (?)", bun.List(uids)).
		Where("deleted_at IS NULL").
		Scan(ctx); err != nil {
		return nil, fmt.Errorf("load stale checks: %w", err)
	}

	return checks, nil
}

// --- SLOs (spec 2026-08-20-01) ---------------------------------------------

// CreateSLO inserts a new service-level objective.
func (s *Service) CreateSLO(ctx context.Context, slo *models.SLO) error {
	_, err := s.db.NewInsert().Model(slo).Exec(ctx)

	return err
}

// GetSLO retrieves an SLO by UID within an organization.
func (s *Service) GetSLO(ctx context.Context, orgUID, uid string) (*models.SLO, error) {
	slo := new(models.SLO)

	err := s.db.NewSelect().
		Model(slo).
		Where("uid = ?", uid).
		Where("organization_uid = ?", orgUID).
		Where("deleted_at IS NULL").
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return slo, nil
}

// GetSLOBySlug retrieves an SLO by its per-org slug.
func (s *Service) GetSLOBySlug(ctx context.Context, orgUID, slug string) (*models.SLO, error) {
	slo := new(models.SLO)

	err := s.db.NewSelect().
		Model(slo).
		Where("slug = ?", slug).
		Where("organization_uid = ?", orgUID).
		Where("deleted_at IS NULL").
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return slo, nil
}

// ListSLOs lists an organization's SLOs.
func (s *Service) ListSLOs(
	ctx context.Context, orgUID string, filter models.ListSLOsFilter,
) ([]*models.SLO, error) {
	var slos []*models.SLO

	query := s.db.NewSelect().
		Model(&slos).
		Where("organization_uid = ?", orgUID).
		Where("deleted_at IS NULL").
		Order("name ASC")

	if filter.CheckUID != "" {
		query = query.Where("check_uid = ?", filter.CheckUID)
	}

	if filter.EnabledOnly {
		query = query.Where("enabled = ?", true)
	}

	if filter.Limit > 0 {
		query = query.Limit(filter.Limit)
	}

	err := query.Scan(ctx)

	return slos, err
}

// CountSLOs counts an organization's live SLOs.
func (s *Service) CountSLOs(ctx context.Context, orgUID string) (int, error) {
	return s.db.NewSelect().
		Model((*models.SLO)(nil)).
		Where("organization_uid = ?", orgUID).
		Where("deleted_at IS NULL").
		Count(ctx)
}

// ListSLOsForChecks returns the live SLOs scoped directly to any of the checks.
func (s *Service) ListSLOsForChecks(
	ctx context.Context, orgUID string, checkUIDs []string,
) ([]*models.SLO, error) {
	if len(checkUIDs) == 0 {
		return nil, nil
	}

	var slos []*models.SLO

	err := s.db.NewSelect().
		Model(&slos).
		Where("organization_uid = ?", orgUID).
		Where("deleted_at IS NULL").
		Where("check_uid IN (?)", bun.List(checkUIDs)).
		Scan(ctx)

	return slos, err
}

// UpdateSLO applies a partial update to an SLO.
func (s *Service) UpdateSLO(ctx context.Context, uid string, update models.SLOUpdate) error {
	query := s.db.NewUpdate().
		Model((*models.SLO)(nil)).
		Where("uid = ?", uid).
		Where("deleted_at IS NULL").
		Set("updated_at = ?", time.Now())

	if update.Name != nil {
		query = query.Set("name = ?", *update.Name)
	}

	if update.Slug != nil {
		query = query.Set("slug = ?", *update.Slug)
	}

	// Scope is an XOR at the schema level, so a scope change always writes
	// BOTH columns — setting one without clearing the other would violate the
	// constraint rather than silently producing a two-scoped SLO.
	if update.CheckUID != nil {
		query = query.Set("check_uid = ?", *update.CheckUID).Set("check_group_uid = ?", nil)
	} else if update.CheckGroupUID != nil {
		query = query.Set("check_group_uid = ?", *update.CheckGroupUID).Set("check_uid = ?", nil)
	}

	if update.TargetPct != nil {
		query = query.Set("target_pct = ?", *update.TargetPct)
	}

	if update.Timezone != nil {
		query = query.Set("timezone = ?", *update.Timezone)
	}

	if update.ExcludeMaintenance != nil {
		query = query.Set("exclude_maintenance = ?", *update.ExcludeMaintenance)
	}

	if update.Enabled != nil {
		query = query.Set("enabled = ?", *update.Enabled)
	}

	_, err := query.Exec(ctx)

	return err
}

// DeleteSLO soft-deletes an SLO.
func (s *Service) DeleteSLO(ctx context.Context, orgUID, uid string) error {
	_, err := s.db.NewUpdate().
		Model((*models.SLO)(nil)).
		Where("uid = ?", uid).
		Where("organization_uid = ?", orgUID).
		Where("deleted_at IS NULL").
		Set("deleted_at = ?", time.Now()).
		Exec(ctx)

	return err
}

// --- SLO burn-rate alert policies (spec 2026-08-21-08) ---------------------

// CreateSLOAlertPolicy inserts a new burn-rate alert policy.
func (s *Service) CreateSLOAlertPolicy(ctx context.Context, policy *models.SLOAlertPolicy) error {
	_, err := s.db.NewInsert().Model(policy).Exec(ctx)

	return err
}

// GetSLOAlertPolicy retrieves one policy by UID within an organization.
func (s *Service) GetSLOAlertPolicy(ctx context.Context, orgUID, uid string) (*models.SLOAlertPolicy, error) {
	policy := new(models.SLOAlertPolicy)

	err := s.db.NewSelect().
		Model(policy).
		Where("uid = ?", uid).
		Where("organization_uid = ?", orgUID).
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return policy, nil
}

// ListSLOAlertPolicies lists one SLO's policies, fast before slow so the API
// and the dashboard always render them in escalating order.
func (s *Service) ListSLOAlertPolicies(ctx context.Context, sloUID string) ([]*models.SLOAlertPolicy, error) {
	var policies []*models.SLOAlertPolicy

	err := s.db.NewSelect().
		Model(&policies).
		Where("slo_uid = ?", sloUID).
		Order("long_window_seconds ASC").
		Scan(ctx)

	return policies, err
}

// ListEnabledSLOAlertPolicies returns the burn evaluator's work queue.
//
// Joined to `slos` so a policy attached to a disabled or soft-deleted SLO is
// never evaluated: disabling the objective has to stop the paging, or "turn it
// off" would not mean what an operator expects.
//
// Ordered oldest-evaluated first (NULLs, i.e. never evaluated, first) so a
// bounded per-sweep limit still gives every policy a turn on a large install
// instead of starving the tail forever.
func (s *Service) ListEnabledSLOAlertPolicies(ctx context.Context, limit int) ([]*models.SLOAlertPolicy, error) {
	var policies []*models.SLOAlertPolicy

	query := s.db.NewSelect().
		Model(&policies).
		Join("JOIN slos ON slos.uid = slo_alert_policies.slo_uid").
		// Policies of a deleted organization are orphans: skip them, even
		// those left enabled by a deletion that predates disabling them.
		Join("JOIN organizations AS o ON o.uid = slo_alert_policies.organization_uid").
		Where("slo_alert_policies.enabled = ?", true).
		Where("slos.enabled = ?", true).
		Where("slos.deleted_at IS NULL").
		Where("o.deleted_at IS NULL").
		Order("slo_alert_policies.last_evaluated_at ASC NULLS FIRST")

	if limit > 0 {
		query = query.Limit(limit)
	}

	err := query.Scan(ctx)

	return policies, err
}

// UpdateSLOAlertPolicy applies a partial update. Nil fields are left alone.
func (s *Service) UpdateSLOAlertPolicy(
	ctx context.Context, uid string, update *models.SLOAlertPolicyUpdate,
) error {
	query := s.db.NewUpdate().
		Model((*models.SLOAlertPolicy)(nil)).
		Where("uid = ?", uid).
		Set("updated_at = ?", time.Now())

	if update.Enabled != nil {
		query = query.Set("enabled = ?", *update.Enabled)
	}

	if update.LongWindowSeconds != nil {
		query = query.Set("long_window_seconds = ?", *update.LongWindowSeconds)
	}

	if update.ShortWindowSeconds != nil {
		query = query.Set("short_window_seconds = ?", *update.ShortWindowSeconds)
	}

	if update.Threshold != nil {
		query = query.Set("threshold = ?", *update.Threshold)
	}

	if update.Severity != nil {
		query = query.Set("severity = ?", *update.Severity)
	}

	if update.MinSamples != nil {
		query = query.Set("min_samples = ?", *update.MinSamples)
	}

	if update.LastEvaluatedAt != nil {
		query = query.Set("last_evaluated_at = ?", *update.LastEvaluatedAt)
	}

	if update.ClearLastBurnRates {
		query = query.Set("last_long_burn_rate = NULL").Set("last_short_burn_rate = NULL")
	} else {
		if update.LastLongBurnRate != nil {
			query = query.Set("last_long_burn_rate = ?", *update.LastLongBurnRate)
		}

		if update.LastShortBurnRate != nil {
			query = query.Set("last_short_burn_rate = ?", *update.LastShortBurnRate)
		}
	}

	if update.ClearBelowThresholdSince {
		query = query.Set("below_threshold_since = NULL")
	} else if update.BelowThresholdSince != nil {
		query = query.Set("below_threshold_since = ?", *update.BelowThresholdSince)
	}

	_, err := query.Exec(ctx)

	return err
}

// FindActiveBurnIncident returns the open burn incident for one (SLO, policy).
func (s *Service) FindActiveBurnIncident(ctx context.Context, sloUID, policyUID string) (*models.Incident, error) {
	incident := new(models.Incident)

	err := s.db.NewSelect().
		Model(incident).
		Where("kind = ?", models.IncidentKindSLOBurn).
		Where("slo_uid = ?", sloUID).
		Where("slo_alert_policy_uid = ?", policyUID).
		Where("state = ?", models.IncidentStateActive).
		Where("deleted_at IS NULL").
		Limit(1).
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return incident, nil
}

// ListActiveBurnIncidentsForSLOs returns every open burn incident bound to any
// of the given SLOs — one query for a whole list page.
func (s *Service) ListActiveBurnIncidentsForSLOs(
	ctx context.Context, orgUID string, sloUIDs []string,
) ([]*models.Incident, error) {
	if len(sloUIDs) == 0 {
		return nil, nil
	}

	var incidents []*models.Incident

	err := s.db.NewSelect().
		Model(&incidents).
		Where("organization_uid = ?", orgUID).
		Where("kind = ?", models.IncidentKindSLOBurn).
		Where("slo_uid IN (?)", bun.List(sloUIDs)).
		Where("state = ?", models.IncidentStateActive).
		Where("deleted_at IS NULL").
		Scan(ctx)

	return incidents, err
}

// --- Report schedules (spec 2026-08-20-01) ---------------------------------

// CreateReportSchedule inserts a new report schedule.
func (s *Service) CreateReportSchedule(ctx context.Context, schedule *models.ReportSchedule) error {
	_, err := s.db.NewInsert().Model(schedule).Exec(ctx)

	return err
}

// GetReportSchedule retrieves a report schedule by UID within an organization.
func (s *Service) GetReportSchedule(ctx context.Context, orgUID, uid string) (*models.ReportSchedule, error) {
	schedule := new(models.ReportSchedule)

	err := s.db.NewSelect().
		Model(schedule).
		Where("uid = ?", uid).
		Where("organization_uid = ?", orgUID).
		Where("deleted_at IS NULL").
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return schedule, nil
}

// ListReportSchedules lists an organization's report schedules.
func (s *Service) ListReportSchedules(ctx context.Context, orgUID string) ([]*models.ReportSchedule, error) {
	var schedules []*models.ReportSchedule

	err := s.db.NewSelect().
		Model(&schedules).
		Where("organization_uid = ?", orgUID).
		Where("deleted_at IS NULL").
		Order("name ASC").
		Scan(ctx)

	return schedules, err
}

// ListEnabledReportSchedules returns every enabled schedule across all orgs.
func (s *Service) ListEnabledReportSchedules(ctx context.Context) ([]*models.ReportSchedule, error) {
	var schedules []*models.ReportSchedule

	err := s.db.NewSelect().
		Model(&schedules).
		// Schedules of a deleted organization are orphans: skip them.
		Join("JOIN organizations AS o ON o.uid = report_schedule.organization_uid").
		Where("report_schedule.enabled = ?", true).
		Where("report_schedule.deleted_at IS NULL").
		Where("o.deleted_at IS NULL").
		Order("report_schedule.uid ASC").
		Scan(ctx)

	return schedules, err
}

// UpdateReportSchedule applies a partial update to a report schedule.
func (s *Service) UpdateReportSchedule(
	ctx context.Context, uid string, update models.ReportScheduleUpdate,
) error {
	query := s.db.NewUpdate().
		Model((*models.ReportSchedule)(nil)).
		Where("uid = ?", uid).
		Where("deleted_at IS NULL").
		Set("updated_at = ?", time.Now())

	if update.Name != nil {
		query = query.Set("name = ?", *update.Name)
	}

	if update.Frequency != nil {
		query = query.Set("frequency = ?", *update.Frequency)
	}

	if update.Timezone != nil {
		query = query.Set("timezone = ?", *update.Timezone)
	}

	if update.Recipients != nil {
		query = query.Set("recipients = ?", jsonArray(*update.Recipients))
	}

	if update.CheckUIDs != nil {
		query = query.Set("check_uids = ?", jsonArray(*update.CheckUIDs))
	}

	if update.CheckGroupUIDs != nil {
		query = query.Set("check_group_uids = ?", jsonArray(*update.CheckGroupUIDs))
	}

	if update.IncludeSLOs != nil {
		query = query.Set("include_slos = ?", *update.IncludeSLOs)
	}

	if update.Enabled != nil {
		query = query.Set("enabled = ?", *update.Enabled)
	}

	_, err := query.Exec(ctx)

	return err
}

// DeleteReportSchedule soft-deletes a report schedule.
func (s *Service) DeleteReportSchedule(ctx context.Context, orgUID, uid string) error {
	_, err := s.db.NewUpdate().
		Model((*models.ReportSchedule)(nil)).
		Where("uid = ?", uid).
		Where("organization_uid = ?", orgUID).
		Where("deleted_at IS NULL").
		Set("deleted_at = ?", time.Now()).
		Exec(ctx)

	return err
}

// MarkReportScheduleRun claims a closed period for a schedule.
//
// The WHERE clause is the whole point: it only matches when the stored
// last_period_start is NULL or strictly older than the period being claimed,
// so two replicas that both notice the same closed period race into the same
// UPDATE and exactly one of them sees a row affected. That is what makes the
// report job safe under multi-replica claiming without leader election — the
// same reasoning as SELECT ... FOR UPDATE SKIP LOCKED elsewhere, expressed as
// an idempotency key instead of a lock.
func (s *Service) MarkReportScheduleRun(
	ctx context.Context, uid string, periodStart, runAt time.Time,
) (bool, error) {
	res, err := s.db.NewUpdate().
		Model((*models.ReportSchedule)(nil)).
		Where("uid = ?", uid).
		Where("deleted_at IS NULL").
		Where("last_period_start IS NULL OR last_period_start < ?", periodStart).
		Set("last_period_start = ?", periodStart).
		Set("last_run_at = ?", runAt).
		Exec(ctx)
	if err != nil {
		return false, err
	}

	affected, err := res.RowsAffected()
	if err != nil {
		return false, err
	}

	return affected > 0, nil
}

// jsonArray renders a possibly-nil slice as a JSON array literal for a partial
// UPDATE. It must be a marshaled string, not the Go slice: bun would otherwise
// render []string as a SQL array, which is not a JSON value on either dialect.
// A nil slice becomes `[]` rather than `null`, so an empty scope can never read
// back as "no scope" on one path and "org-wide" on another.
func jsonArray(values []string) string {
	if values == nil {
		return "[]"
	}

	data, err := json.Marshal(values)
	if err != nil {
		return "[]"
	}

	return string(data)
}

// RemoveRecipientFromReportSchedules drops an address from every one of the
// org's report schedules (spec 2026-08-20-01). Done in Go rather than in SQL
// because the recipients column is a JSON array on Postgres and a JSON string
// on SQLite, and one loop is easier to keep honest than two dialect-specific
// JSON mutations.
func (s *Service) RemoveRecipientFromReportSchedules(ctx context.Context, orgUID, email string) (int, error) {
	schedules, err := s.ListReportSchedules(ctx, orgUID)
	if err != nil {
		return 0, err
	}

	changed := 0

	for _, schedule := range schedules {
		kept := make([]string, 0, len(schedule.Recipients))
		removed := false

		for _, recipient := range schedule.Recipients {
			if strings.EqualFold(strings.TrimSpace(recipient), email) {
				removed = true

				continue
			}

			kept = append(kept, recipient)
		}

		if !removed {
			continue
		}

		if _, updateErr := s.db.NewUpdate().
			Model((*models.ReportSchedule)(nil)).
			Where("uid = ?", schedule.UID).
			Set("recipients = ?", jsonArray(kept)).
			Set("updated_at = ?", time.Now()).
			Exec(ctx); updateErr != nil {
			return changed, updateErr
		}

		changed++
	}

	return changed, nil
}

// applyFileTopicFilter narrows a files query to attachments. An exact Topic and
// a TopicPrefix are both honored when both are set; neither set leaves the
// query untouched, which is what keeps the historical "list every file"
// behavior intact for the dashboard's file browser.
//
// LIKE with an escaped prefix, not a raw concatenation: a topic is
// server-generated today, but the agent upload endpoint accepts one from the
// wire, and a `%` smuggled into a prefix would silently widen a REAP from one
// entity to a whole table.
func applyFileTopicFilter(query *bun.SelectQuery, filter models.ListFilesFilter) *bun.SelectQuery {
	if filter.Topic != "" {
		query = query.Where("topic = ?", filter.Topic)
	}

	if filter.TopicPrefix != "" {
		query = query.Where("topic LIKE ? ESCAPE '\\'", escapeLikePrefix(filter.TopicPrefix)+"%")
	}

	return query
}

// escapeLikePrefix neutralizes the LIKE wildcards in a literal prefix.
func escapeLikePrefix(prefix string) string {
	replacer := strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`)

	return replacer.Replace(prefix)
}

// DeleteFilesByTopicPrefix soft-deletes every live attachment of an org under a
// topic prefix and returns how many rows changed. A zero count is a normal
// answer (nothing was attached), never an error — the reaper runs on entities
// that may well have no attachments at all.
func (s *Service) DeleteFilesByTopicPrefix(ctx context.Context, orgUID, prefix string) (int, error) {
	if prefix == "" {
		// Defensive: an empty prefix would match every attachment in the org.
		return 0, nil
	}

	res, err := s.db.NewUpdate().
		Model((*models.File)(nil)).
		Where("organization_uid = ?", orgUID).
		Where("topic LIKE ? ESCAPE '\\'", escapeLikePrefix(prefix)+"%").
		Where("deleted_at IS NULL").
		Set("deleted_at = ?", time.Now()).
		Exec(ctx)
	if err != nil {
		return 0, err
	}

	rows, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}

	return int(rows), nil
}

// SumFileSizeByGroup returns the total bytes of live, topic-less files (feedback
// screenshots; attachments such as crawl reports always carry a topic) for orgUID whose
// file_uri contains a "/<group>/" path segment — see filestorage.BuildPath
// ("<orgUID>/<group>/<fileID>"), which every storage backend's URI embeds
// verbatim after its own scheme/bucket prefix. organization_uid already
// scopes the match to this org, so the LIKE only needs to find the group
// segment, not reconstruct the full path.
func (s *Service) SumFileSizeByGroup(ctx context.Context, orgUID, group string) (int64, error) {
	if group == "" {
		return 0, nil
	}

	var total sql.NullInt64

	err := s.db.NewSelect().
		Model((*models.File)(nil)).
		ColumnExpr("COALESCE(SUM(size), 0)").
		Where("organization_uid = ?", orgUID).
		Where("deleted_at IS NULL").
		Where("topic IS NULL").
		Where("file_uri LIKE ? ESCAPE '\\'", "%/"+escapeLikePrefix(group)+"/%").
		Scan(ctx, &total)
	if err != nil {
		return 0, err
	}

	return total.Int64, nil
}

// ListFilesByGroup returns live, topic-less files (feedback screenshots, never
// attachments such as crawl reports) of every organization under the given
// storage group, created before `before`, oldest first, capped at limit. The
// group is matched on its "/<group>/" URI path segment, as in
// SumFileSizeByGroup.
func (s *Service) ListFilesByGroup(
	ctx context.Context, group string, before time.Time, limit int,
) ([]*models.File, error) {
	if group == "" {
		return nil, nil
	}

	var files []*models.File

	query := s.db.NewSelect().
		Model(&files).
		Where("deleted_at IS NULL").
		Where("topic IS NULL").
		Where("file_uri LIKE ? ESCAPE '\\'", "%/"+escapeLikePrefix(group)+"/%").
		Where("created_at < ?", before).
		Order("created_at ASC")

	if limit > 0 {
		query = query.Limit(limit)
	}

	if err := query.Scan(ctx); err != nil {
		return nil, err
	}

	return files, nil
}

// ListAttachmentsByTopicPrefix returns live attachment rows across all orgs
// under a topic prefix, older than `before`, capped at limit. Cross-org because
// its only caller is the GC sweep.
func (s *Service) ListAttachmentsByTopicPrefix(
	ctx context.Context, prefix string, before time.Time, limit int,
) ([]*models.File, error) {
	if prefix == "" {
		return nil, nil
	}

	var files []*models.File

	query := s.db.NewSelect().
		Model(&files).
		Where("topic LIKE ? ESCAPE '\\'", escapeLikePrefix(prefix)+"%").
		Where("deleted_at IS NULL").
		Where("created_at < ?", before).
		Order("created_at ASC")

	if limit > 0 {
		query = query.Limit(limit)
	}

	if err := query.Scan(ctx); err != nil {
		return nil, err
	}

	return files, nil
}

// GetCheckAny retrieves a live check by UID without org scoping. Used by the
// `checks/<uid>/…` attachment authorizer, which derives the organization FROM
// the check rather than trusting the caller for it.
func (s *Service) GetCheckAny(ctx context.Context, uid string) (*models.Check, error) {
	check := new(models.Check)

	err := s.db.NewSelect().
		Model(check).
		Where("uid = ?", uid).
		Where("deleted_at IS NULL").
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return check, nil
}

// ListCheckScreenshotFiles returns a check's live screenshots (incident and
// check-scoped), newest first, capped at limit.
func (s *Service) ListCheckScreenshotFiles(
	ctx context.Context, orgUID, checkUID string, limit int,
) ([]*models.File, error) {
	var files []*models.File

	if err := s.checkScreenshotFilesQuery(&files, orgUID, checkUID, limit).Scan(ctx); err != nil {
		return nil, err
	}

	return files, nil
}

// checkScreenshotFilesQuery is ListCheckScreenshotFiles' SELECT, split out so
// the plan test EXPLAINs the exact statement production runs.
func (s *Service) checkScreenshotFilesQuery(
	dest *[]*models.File, orgUID, checkUID string, limit int,
) *bun.SelectQuery {
	query := s.db.NewSelect().
		Model(dest).
		Where("organization_uid = ?", orgUID).
		Where("deleted_at IS NULL").
		Where("topic IS NOT NULL").
		Where("details->>'checkUid' = ?", checkUID).
		WhereGroup(" AND ", func(q *bun.SelectQuery) *bun.SelectQuery {
			return q.
				WhereOr("topic LIKE ?", "incidents/%/screenshot").
				WhereOr("topic = ?", "checks/"+checkUID+"/screenshot")
		}).
		Order("created_at DESC")

	if limit > 0 {
		query = query.Limit(limit)
	}

	return query
}

// orphanAttachmentTables maps an attachment topic's entity segment to the
// table that owns it. A whitelist: the table name is spliced into SQL.
//
//nolint:gochecknoglobals // immutable lookup table
var orphanAttachmentTables = map[string]string{
	"incidents": "incidents",
	"checks":    "checks",
}

// uuidSegmentPattern is 36 single-character LIKE wildcards: the uid segment of
// a well-formed topic.
const uuidSegmentPattern = "____________________________________"

// ListOrphanAttachments returns live attachments whose entity row is gone,
// filtered by an anti-join so live entities never fill the page.
func (s *Service) ListOrphanAttachments(
	ctx context.Context, entity string, before time.Time, limit int,
) ([]*models.File, error) {
	table, ok := orphanAttachmentTables[entity]
	if !ok {
		return nil, fmt.Errorf("%w: %q", db.ErrUnknownAttachmentEntity, entity)
	}

	var files []*models.File

	// The uid segment starts right after "<entity>/" (1-based substr).
	uidStart := len(entity) + 2

	query := s.db.NewSelect().
		Model(&files).
		Where("?TableAlias.topic LIKE ?", entity+"/"+uuidSegmentPattern+"/%").
		Where("?TableAlias.deleted_at IS NULL").
		Where("?TableAlias.created_at < ?", before).
		Where("NOT EXISTS (SELECT 1 FROM "+table+" AS e"+
			" WHERE e.uid::text = substr(?TableAlias.topic, ?, 36)"+
			" AND e.organization_uid = ?TableAlias.organization_uid"+
			" AND e.deleted_at IS NULL)", uidStart).
		Order("created_at ASC")

	if limit > 0 {
		query = query.Limit(limit)
	}

	if err := query.Scan(ctx); err != nil {
		return nil, err
	}

	return files, nil
}

// GetIncidentAny retrieves an incident by UID without org scoping. Used by the
// attachment topic authorizer, which derives the organization FROM the incident
// rather than trusting the caller for it.
func (s *Service) GetIncidentAny(ctx context.Context, uid string) (*models.Incident, error) {
	incident := new(models.Incident)

	err := s.db.NewSelect().
		Model(incident).
		Where("uid = ?", uid).
		Where("deleted_at IS NULL").
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return incident, nil
}

// Check version history (spec 2026-10-03-06). The queries are shared with the
// other engine in the db package.

func (s *Service) ListCheckVersions(ctx context.Context, checkUID string, limit int) ([]*models.CheckVersion, error) {
	return db.ListCheckVersions(ctx, s.db, checkUID, limit)
}

func (s *Service) GetCheckVersion(ctx context.Context, checkUID string, version int) (*models.CheckVersion, error) {
	return db.GetCheckVersion(ctx, s.db, checkUID, version)
}

func (s *Service) GetLatestAppliedCheckVersion(ctx context.Context, checkUID string) (*models.CheckVersion, error) {
	return db.LatestAppliedCheckVersion(ctx, s.db, checkUID)
}

func (s *Service) ListCheckVersionsForPeriod(
	ctx context.Context, orgUID string, from, until time.Time,
) ([]*models.CheckVersion, error) {
	return db.ListCheckVersionsForPeriod(ctx, s.db, orgUID, from, until)
}

// ListCheckChannelLinks returns every check-channel link of the org.
func (s *Service) ListCheckChannelLinks(ctx context.Context, orgUID string) ([]*models.CheckConnection, error) {
	return db.ListCheckChannelLinks(ctx, s.db, orgUID)
}

func (s *Service) CreateCheckVersionProposal(ctx context.Context, row *models.CheckVersion) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		return db.CreateCheckVersionProposal(ctx, tx, row)
	})
}

func (s *Service) DecideCheckVersion(
	ctx context.Context, checkUID string, version int, status models.CheckVersionStatus, userUID string,
) error {
	return db.DecideCheckVersion(ctx, s.db, checkUID, version, status, userUID)
}

// workerCapacitySets returns the upsert SET fragments for the capacity a
// registration reported (spec 2026-12-08-01): nil fields are "not reported"
// and keep the stored value, same rule as capabilities.
func workerCapacitySets(reported *models.Worker) []string {
	var sets []string

	if reported.PoolSize != nil {
		sets = append(sets, "pool_size = EXCLUDED.pool_size")
	}

	if reported.FastLaneReserved != nil {
		sets = append(sets, "fast_lane_reserved = EXCLUDED.fast_lane_reserved")
	}

	if reported.MaxPoolHint != nil {
		sets = append(sets, "max_pool_hint = EXCLUDED.max_pool_hint")
	}

	return sets
}

// setOptionalInt adds `column = value` to an UPDATE when value is set.
func setOptionalInt(query *bun.UpdateQuery, column string, value *int) *bun.UpdateQuery {
	if value == nil {
		return query
	}

	return query.Set(column+" = ?", *value)
}

// setCheckEnabled sets a check's enabled flag and its disabled_at: the moment
// it was turned off, which a later edit of the disabled check must not move,
// and NULL once it is enabled again.
func setCheckEnabled(query *bun.UpdateQuery, enabled bool) *bun.UpdateQuery {
	query = query.Set("enabled = ?", enabled)
	if enabled {
		return query.Set("disabled_at = NULL")
	}

	return query.Set("disabled_at = COALESCE(disabled_at, ?)", time.Now())
}

// CreateSigningKey inserts a signing key (spec 2026-12-20-02).
func (s *Service) CreateSigningKey(ctx context.Context, key *models.SigningKey) error {
	return db.CreateSigningKey(ctx, s.db, key)
}

// ListSigningKeys lists the signing key ring.
func (s *Service) ListSigningKeys(ctx context.Context) ([]*models.SigningKey, error) {
	return db.ListSigningKeys(ctx, s.db)
}

// RotateSigningKey retires the active key and inserts next in its place.
func (s *Service) RotateSigningKey(
	ctx context.Context, next *models.SigningKey, now, verifyUntil time.Time,
) error {
	return db.RotateSigningKey(ctx, s.db, next, now, verifyUntil)
}

// SetSigningKeySecret replaces the stored secret of a key.
func (s *Service) SetSigningKeySecret(ctx context.Context, kid, secret string) error {
	return db.SetSigningKeySecret(ctx, s.db, kid, secret)
}

// DeleteSigningKey deletes a key and reports whether it existed.
func (s *Service) DeleteSigningKey(ctx context.Context, kid string) (bool, error) {
	return db.DeleteSigningKey(ctx, s.db, kid)
}

// DeleteExpiredSigningKeys deletes the retired keys past their verify_until.
func (s *Service) DeleteExpiredSigningKeys(ctx context.Context, now time.Time) (int, error) {
	return db.DeleteExpiredSigningKeys(ctx, s.db, now)
}

// CreateKnowledgeEntry inserts a knowledge entry (spec 2026-12-11-11).
func (s *Service) CreateKnowledgeEntry(ctx context.Context, entry *models.KnowledgeEntry) error {
	return db.CreateKnowledgeEntry(ctx, s.db, entry)
}

// GetKnowledgeEntry loads a live knowledge entry of the organization.
func (s *Service) GetKnowledgeEntry(ctx context.Context, orgUID, uid string) (*models.KnowledgeEntry, error) {
	return db.GetKnowledgeEntry(ctx, s.db, orgUID, uid)
}

// ListKnowledgeEntries lists the live knowledge entries matching the filter.
func (s *Service) ListKnowledgeEntries(
	ctx context.Context, filter *models.KnowledgeFilter,
) ([]*models.KnowledgeEntry, error) {
	return db.ListKnowledgeEntries(ctx, s.db, filter)
}

// UpdateKnowledgeEntry writes next over prev, keeping prev as a version.
func (s *Service) UpdateKnowledgeEntry(ctx context.Context, prev, next *models.KnowledgeEntry) error {
	return db.UpdateKnowledgeEntry(ctx, s.db, prev, next)
}

// DeleteKnowledgeEntry soft-deletes a knowledge entry.
func (s *Service) DeleteKnowledgeEntry(ctx context.Context, uid string) error {
	return db.DeleteKnowledgeEntry(ctx, s.db, uid)
}

// ListKnowledgeEntryVersions lists the previous versions of an entry.
func (s *Service) ListKnowledgeEntryVersions(
	ctx context.Context, entryUID string,
) ([]*models.KnowledgeEntryVersion, error) {
	return db.ListKnowledgeEntryVersions(ctx, s.db, entryUID)
}

// GetKnowledgeEntryVersion loads one previous version of an entry.
func (s *Service) GetKnowledgeEntryVersion(
	ctx context.Context, entryUID string, version int,
) (*models.KnowledgeEntryVersion, error) {
	return db.GetKnowledgeEntryVersion(ctx, s.db, entryUID, version)
}
