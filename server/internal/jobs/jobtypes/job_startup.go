package jobtypes

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkers/registry"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/defaults"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
	"github.com/fclairamb/solidping/server/internal/jobs/jobsvc"
	"github.com/fclairamb/solidping/server/internal/systemconfig"
	"github.com/fclairamb/solidping/server/internal/usage"
	"github.com/fclairamb/solidping/server/internal/utils/passwords"
	"github.com/fclairamb/solidping/server/internal/utils/timeutils"
)

// StartupJobDefinition is the factory for startup jobs.
type StartupJobDefinition struct{}

// Type returns the job type for startup jobs.
func (d *StartupJobDefinition) Type() jobdef.JobType {
	return jobdef.JobTypeStartup
}

// StartupJobConfig is the configuration for a startup job.
type StartupJobConfig struct{}

// CreateJobRun creates a new startup job run from the given configuration.
func (d *StartupJobDefinition) CreateJobRun(config json.RawMessage) (jobdef.JobRunner, error) {
	var cfg StartupJobConfig
	if err := json.Unmarshal(config, &cfg); err != nil {
		return nil, err
	}

	return &StartupJobRun{config: cfg}, nil
}

// StartupJobRun is an executable startup job instance.
type StartupJobRun struct {
	config StartupJobConfig

	// capabilityReport replaces egressreport.Current in tests.
	capabilityReport func(ctx context.Context) []string
}

// Run executes the startup job.
func (r *StartupJobRun) Run(ctx context.Context, jctx *jobdef.JobContext) error {
	log := jctx.Logger

	log.DebugContext(ctx, "Starting startup job")
	log.DebugContext(ctx, "Checking if default organization exists")

	if err := r.ensureDefaultOrganization(ctx, jctx); err != nil {
		return err
	}

	// The public live demo (spec 2026-09-06-02). Deliberately OUTSIDE
	// ensureDefaultOrganization: that function returns early the moment any
	// organization exists, which is the state every production database is in,
	// so a demo provisioned from inside it would only ever appear on a virgin
	// install — i.e. never where it is wanted. This is idempotent at every
	// step and a no-op when demo.enabled is false.
	if err := r.ensureDemoOrganization(ctx, jctx); err != nil {
		return err
	}

	// Ensure aggregation jobs exist for all organizations
	if err := r.ensureAggregationJobs(ctx, jctx); err != nil {
		return err
	}

	// Ensure state cleanup job exists (global, not per-org)
	if err := r.ensureStateCleanupJob(ctx, jctx); err != nil {
		return err
	}

	// Ensure snooze sweep job exists (global, not per-org)
	if err := r.ensureSnoozeSweepJob(ctx, jctx); err != nil {
		return err
	}

	// Ensure jobs cleanup job exists (global, not per-org). It self-reschedules
	// daily; this seeds the first run so the jobs table starts self-pruning.
	if err := r.ensureJobsCleanupJob(ctx, jctx); err != nil {
		return err
	}

	// Ensure the signing key maintenance job exists (spec 2026-12-20-02). It
	// self-reschedules hourly.
	r.ensureSigningKeyMaintenanceJob(ctx, jctx)

	// Ensure the daily scheduling review exists (spec 2026-12-08-01).
	r.ensureSchedulingReviewJob(ctx, jctx)

	// Ensure stuck-job reaper exists (global, not per-org). Running it at
	// startup gives an immediate first sweep after a deploy — exactly when
	// orphaned 'running' jobs appear.
	if err := r.ensureSupportCleanupJob(ctx, jctx); err != nil {
		return err
	}

	if err := r.ensureEventsCleanupJob(ctx, jctx); err != nil {
		return err
	}

	if err := r.ensureStuckJobReaperJob(ctx, jctx); err != nil {
		return err
	}

	// Ensure the custom-domain re-verification job exists (global). It
	// self-reschedules every 6h; this seeds the first run.
	if err := r.ensureCustomDomainVerifyJob(ctx, jctx); err != nil {
		return err
	}

	// Ensure the platform-agent GC job exists (global). It self-reschedules
	// every 6h; this seeds the first run so an enroll-on-boot fleet's dead
	// rows start being reaped.
	if err := r.ensureAgentGCJob(ctx, jctx); err != nil {
		return err
	}

	// Ensure the hourly outdated-agent sweep exists (global).
	r.ensureAgentOutdatedSweepJob(ctx, jctx)

	// Ensure the hourly previous-sealing-key sweep exists (global).
	r.ensureGlobalJob(ctx, jctx, jobdef.JobTypeAgentSealingKeySweep)

	// Ensure the abandoned-result reaper exists (global, not per-org). Running
	// it at startup gives an immediate first sweep after a deploy — exactly
	// when a check that's been quietly stuck on its creation marker for weeks
	// (spec 2026-08-18-03) would otherwise wait a full interval to be noticed.
	if err := r.ensureAbandonedResultReaperJob(ctx, jctx); err != nil {
		return err
	}

	// Every private location owns a liveness monitor (spec 2026-09-25-05).
	// Best effort: a failure here must not stop the node from starting.
	r.backfillPrivateLocationMonitors(ctx, jctx)

	return r.ensureGlobalSweeps(ctx, jctx)
}

// backfillPrivateLocationMonitors creates the liveness monitor of every
// existing private location that has none (and whose org did not opt out),
// and removes a monitor whose location is gone. Idempotent.
func (r *StartupJobRun) backfillPrivateLocationMonitors(ctx context.Context, jctx *jobdef.JobContext) {
	if jctx.Services == nil || jctx.Services.PrivateLocationMonitors == nil {
		return
	}

	created, err := jctx.Services.PrivateLocationMonitors.BackfillPrivateLocationMonitors(ctx)
	if err != nil {
		jctx.Logger.WarnContext(ctx, "Private-location monitor backfill failed", "error", err)

		return
	}

	if created > 0 {
		jctx.Logger.InfoContext(ctx, "Created private-location liveness monitors", "count", created)
	}
}

// ensurePlatformWatchdogJob provisions the global platform watchdog. The job
// reads its own enable flag from the `platform_watchdog` system parameter, so
// it is provisioned unconditionally: a disabled watchdog costs one cheap job
// row per interval and turning it on becomes a parameter edit rather than a
// restart. CreateJob dedupes on type+config+org+pending, so a restart won't
// stack a duplicate.
func (r *StartupJobRun) ensurePlatformWatchdogJob(ctx context.Context, jctx *jobdef.JobContext) error {
	log := jctx.Logger

	if jctx.Services == nil || jctx.Services.Jobs == nil {
		log.DebugContext(ctx, "Skipping platform watchdog provisioning (services not available)")

		return nil
	}

	if _, err := jctx.Services.Jobs.CreateJob(
		ctx, "", string(jobdef.JobTypePlatformWatchdog), nil, nil,
	); err != nil {
		log.WarnContext(ctx, "Failed to create platform watchdog job (non-fatal)", "error", err)
	} else {
		log.DebugContext(ctx, "Ensured platform watchdog job exists")
	}

	return nil
}

// ensureGlobalSweeps seeds the first run of every GLOBAL (not per-org) sweep.
// Each one self-reschedules from then on, so this only has to exist once per
// process start — and each CreateJob dedupes on type+config+org+pending, so a
// restart never stacks duplicates.
//
// Split out of Run purely to keep it under the complexity cap: the list only
// grows, and "one more sweep to seed" must not mean "refactor Run again".
func (r *StartupJobRun) ensureGlobalSweeps(ctx context.Context, jctx *jobdef.JobContext) error {
	// Uptime reports: one sweep serves every org's schedules, hourly
	// (spec 2026-08-20-01).
	if err := r.ensureUptimeReportJob(ctx, jctx); err != nil {
		return err
	}

	// SLO burn-rate evaluation, every minute (spec 2026-08-21-08).
	if err := r.ensureSLOBurnEvalJob(ctx, jctx); err != nil {
		return err
	}

	// Degraded detection, every minute (spec 2026-09-22-03).
	if err := r.ensureDegradedEvalJob(ctx, jctx); err != nil {
		return err
	}

	// Audit streams, every 30 s (spec 2026-12-16-02).
	r.ensureGlobalJob(ctx, jctx, jobdef.JobTypeAuditStreamSweep)

	// Server-wide audit streams follow the configuration (spec 2026-12-16-07).
	reconcileSystemAuditStreams(ctx, jctx)

	// Check freshness, every minute (spec 2026-09-25-02).
	if err := r.ensureGlobalSweep(ctx, jctx, jobdef.JobTypeCheckFreshnessSweep, "check freshness sweep"); err != nil {
		return err
	}

	// Region liveness, every minute (spec 2026-09-25-03): a dark region is
	// reported within minutes, whatever the watchdog config says.
	if err := r.ensureGlobalSweep(ctx, jctx, jobdef.JobTypeRegionHealthSweep, "region health sweep"); err != nil {
		return err
	}

	// The anonymous usage ping (spec 2026-12-04-02), a no-op when it is off.
	r.ensureUsageJob(ctx, jctx)

	// The platform watchdog, hourly: an instance that went blind between two
	// deploys is reported on the first cycle after the restart rather than an
	// hour later (spec 2026-08-24-10).
	return r.ensurePlatformWatchdogJob(ctx, jctx)
}

// ensureGlobalSweep provisions one global self-rescheduling sweep. CreateJob
// dedupes on type+config+org+pending, so a restart won't stack a duplicate.
func (r *StartupJobRun) ensureGlobalSweep(
	ctx context.Context, jctx *jobdef.JobContext, jobType jobdef.JobType, what string,
) error {
	log := jctx.Logger

	if jctx.Services == nil || jctx.Services.Jobs == nil {
		log.DebugContext(ctx, "Skipping sweep provisioning (services not available)", "sweep", what)

		return nil
	}

	if _, err := jctx.Services.Jobs.CreateJob(ctx, "", string(jobType), nil, nil); err != nil {
		log.WarnContext(ctx, "Failed to create sweep job (non-fatal)", "sweep", what, "error", err)
	} else {
		log.DebugContext(ctx, "Ensured sweep job exists", "sweep", what)
	}

	return nil
}

// ensureSLOBurnEvalJob provisions the global SLO burn-rate evaluation sweep.
// CreateJob dedupes on type+config+org+pending, so a restart won't stack a
// duplicate.
func (r *StartupJobRun) ensureSLOBurnEvalJob(ctx context.Context, jctx *jobdef.JobContext) error {
	log := jctx.Logger

	if jctx.Services == nil || jctx.Services.Jobs == nil {
		log.DebugContext(ctx, "Skipping SLO burn evaluation provisioning (services not available)")

		return nil
	}

	_, err := jctx.Services.Jobs.CreateJob(ctx, "", string(jobdef.JobTypeSLOBurnEval), nil, nil)
	if err != nil {
		log.WarnContext(ctx, "Failed to create SLO burn evaluation job (non-fatal)", "error", err)
	} else {
		log.DebugContext(ctx, "Ensured SLO burn evaluation job exists")
	}

	return nil
}

// ensureDegradedEvalJob provisions the global degraded-detection sweep.
// CreateJob dedupes on type+config+org+pending, so a restart won't stack a
// duplicate.
func (r *StartupJobRun) ensureDegradedEvalJob(ctx context.Context, jctx *jobdef.JobContext) error {
	log := jctx.Logger

	if jctx.Services == nil || jctx.Services.Jobs == nil {
		log.DebugContext(ctx, "Skipping degraded evaluation provisioning (services not available)")

		return nil
	}

	_, err := jctx.Services.Jobs.CreateJob(ctx, "", string(jobdef.JobTypeDegradedEval), nil, nil)
	if err != nil {
		log.WarnContext(ctx, "Failed to create degraded evaluation job (non-fatal)", "error", err)
	} else {
		log.DebugContext(ctx, "Ensured degraded evaluation job exists")
	}

	return nil
}

// ensureUptimeReportJob provisions the global uptime-report sweep. The job
// reschedules itself hourly; this just ensures the very first one exists.
// CreateJob dedupes on type+config+org+pending, so a restart won't stack a
// duplicate.
func (r *StartupJobRun) ensureUptimeReportJob(ctx context.Context, jctx *jobdef.JobContext) error {
	log := jctx.Logger

	if jctx.Services == nil || jctx.Services.Jobs == nil {
		log.DebugContext(ctx, "Skipping uptime report provisioning (services not available)")

		return nil
	}

	log.DebugContext(ctx, "Ensuring uptime report job exists")

	_, err := jctx.Services.Jobs.CreateJob(ctx, "", string(jobdef.JobTypeUptimeReport), nil, nil)
	if err != nil {
		log.WarnContext(ctx, "Failed to create uptime report job (non-fatal)", "error", err)
	} else {
		log.DebugContext(ctx, "Ensured uptime report job exists")
	}

	return nil
}

// ensureDefaultOrganization creates a default organization if none exists.
func (r *StartupJobRun) ensureDefaultOrganization(ctx context.Context, jctx *jobdef.JobContext) error {
	log := jctx.Logger

	// Check if any organizations exist
	count, err := jctx.DB.NewSelect().
		Model((*models.Organization)(nil)).
		Where("deleted_at IS NULL").
		Count(ctx)
	if err != nil {
		return fmt.Errorf("failed to count organizations: %w", err)
	}

	if count > 0 {
		log.DebugContext(ctx, "Organizations already exist, skipping default org creation", "count", count)

		return r.resetSeedAdminPassword(ctx, jctx)
	}

	log.DebugContext(ctx, "No organizations found, creating default organization")

	// Create default organization
	defaultOrg := models.NewOrganization(defaults.Organization, "")

	err = jctx.DBService.CreateOrganization(ctx, defaultOrg)
	if err != nil {
		return fmt.Errorf("failed to create default organization: %w", err)
	}

	log.InfoContext(ctx, "Created default organization", "uid", defaultOrg.UID, "slug", defaultOrg.Slug)

	// OIDC-only first boot (spec 2026-11-21-02): no password admin. The org
	// stays empty until the first SSO login from a super-admin group, which
	// makes that user its owner (OIDCOAuthService.syncGroupRoles).
	if groups, ok := oidcOnlyBootstrapGroups(ctx, jctx); ok {
		return r.seedOIDCOnly(ctx, jctx, defaultOrg, groups)
	}

	// Create admin user
	adminEmail := seedAdminEmail(jctx.AppConfig)

	adminPassword, source, err := seedAdminPassword(jctx.AppConfig)
	if err != nil {
		return err
	}

	// bcrypt, not the active argon2id policy: this password is hashed once per
	// install and lives only until the forced change below, so a 64 MiB argon2
	// derivation on every first boot buys nothing and doubled the first-boot
	// memory peak (spec 2026-10-12-04). The forced password change mints an
	// argon2id hash with the active policy.
	passwordHash, err := passwords.HashBcrypt(adminPassword)
	if err != nil {
		return fmt.Errorf("failed to hash admin password: %w", err)
	}

	adminUser := models.NewUser(adminEmail)
	adminUser.PasswordHash = &passwordHash
	adminUser.SuperAdmin = true
	// The first login can do nothing but rotate the password (spec
	// 2026-08-23-04), whatever the source of the seeded one: a generated
	// password went through a log line, SP_ADMIN_PASSWORD through a deployment
	// template, and defaults.Password is public.
	adminUser.MustChangePassword = true

	// Deliberately NOT captured as a user_signed_up product event (spec
	// 2026-08-02-08): this is the install-bootstrap admin seeded on every
	// fresh database, not a person signing up. Counting it would add one
	// phantom signup per install and per test-mode database reset.
	if createErr := jctx.DBService.CreateUser(ctx, adminUser); createErr != nil {
		return fmt.Errorf("failed to create admin user: %w", createErr)
	}

	log.InfoContext(ctx, "Created admin user", "uid", adminUser.UID, "email", adminEmail)

	if source == seedPasswordGenerated {
		// The only place the generated password ever appears: it is stored
		// hashed only, so this line cannot be reprinted (spec 2026-11-19-01).
		log.WarnContext(ctx, "First login: generated admin password, shown once, "+
			"you will be asked to change it. Lost it? Restart with SP_ADMIN_PASSWORD set.",
			"email", adminEmail,
			"password", adminPassword)
	}

	// Create the owner membership for the default organization. The seeded
	// admin is the org's founder, so it gets `owner` — the same role
	// CreateOrg and the login-path bootstrap hand whoever brings an org into
	// existence (spec 2026-08-08-11).
	membership := models.NewOrganizationMember(defaultOrg.UID, adminUser.UID, models.MemberRoleOwner)

	if createErr := jctx.DBService.CreateOrganizationMember(ctx, membership); createErr != nil {
		return fmt.Errorf("failed to create admin membership: %w", createErr)
	}

	log.DebugContext(ctx, "Created owner membership for default organization", "memberUID", membership.UID)

	// Load sample checks (none with SP_SAMPLE_CHECKS=false)
	if err := r.loadSampleChecks(ctx, jctx, defaultOrg.UID); err != nil {
		return fmt.Errorf("failed to load sample checks: %w", err)
	}

	return nil
}

// seedOIDCOnly finishes an OIDC-only first boot: no admin, the bootstrap
// marker breakGlassAdmin keys on, and the sample checks.
func (r *StartupJobRun) seedOIDCOnly(
	ctx context.Context, jctx *jobdef.JobContext, org *models.Organization, groups []string,
) error {
	jctx.Logger.InfoContext(ctx, "OIDC-only mode: no password admin seeded, waiting for the first SSO login "+
		"from a super-admin group", "groups", groups, "org", org.Slug)

	if err := jctx.DBService.SetSystemParameter(ctx, paramOIDCOnlyBootstrap, true, false); err != nil {
		return fmt.Errorf("failed to record the OIDC-only bootstrap: %w", err)
	}

	if err := r.loadSampleChecks(ctx, jctx, org.UID); err != nil {
		return fmt.Errorf("failed to load sample checks: %w", err)
	}

	return nil
}

// oidcOnlyBootstrapGroups reports whether the first boot skips the password
// super admin: local login is enforced off (it fails open, and so seeds the
// admin, while no SSO provider is available), the generic OIDC provider is
// configured, and auth.oidc.super_admin_groups names at least one group.
func oidcOnlyBootstrapGroups(ctx context.Context, jctx *jobdef.JobContext) ([]string, bool) {
	cfg := jctx.AppConfig
	if cfg == nil || !cfg.OIDC.Configured() {
		return nil, false
	}

	groups := cfg.OIDC.SuperAdminGroupList()
	if len(groups) == 0 {
		return nil, false
	}

	if systemconfig.ResolveLocalLogin(ctx, jctx.DBService, cfg).Enabled {
		return nil, false
	}

	return groups, true
}

// loadSampleChecks creates sample checks for the organization if not already loaded.
// Uses a parameter to track whether samples have been loaded for this organization.
func (r *StartupJobRun) loadSampleChecks(ctx context.Context, jctx *jobdef.JobContext, orgUID string) error {
	log := jctx.Logger

	runMode := os.Getenv("SP_RUN_MODE")

	// Check parameter to see if samples were already loaded
	paramKey := "samples.loaded"

	param, err := jctx.DBService.GetOrgParameter(ctx, orgUID, paramKey)
	if err != nil {
		return fmt.Errorf("failed to check samples.loaded parameter: %w", err)
	}

	if param != nil {
		if loaded, ok := param.Value["value"].(bool); ok && loaded {
			log.DebugContext(ctx, "Samples already loaded, skipping", "org_uid", orgUID)

			return nil
		}
	}

	// Determine sample type based on run mode
	var sampleType checkerdef.ListSampleOptionType
	switch runMode {
	case "demo":
		sampleType = checkerdef.Demo
	case "test":
		sampleType = checkerdef.Test
	default:
		sampleType = checkerdef.Default
	}

	// SP_SAMPLE_CHECKS=false: start with an empty organization. Normal mode
	// only, the test and demo seeds are what the E2E suite and the demo run on.
	// The org is still marked as seeded, so turning the variable back on later
	// does not add the samples to an instance that is already in use.
	if sampleType == checkerdef.Default && !jctx.AppConfig.SampleChecks() {
		log.InfoContext(ctx, "Sample checks disabled by "+config.EnvSampleChecks+", skipping", "org_uid", orgUID)

		if err := jctx.DBService.SetOrgParameter(ctx, orgUID, paramKey, true, false); err != nil {
			return fmt.Errorf("failed to set samples.loaded parameter: %w", err)
		}

		return nil
	}

	log.DebugContext(ctx, "Loading sample checks")

	baseURL := os.Getenv("SP_SERVER_BASE_URL")
	if baseURL == "" {
		baseURL = "http://localhost:4000"
	}

	opts := &checkerdef.ListSampleOptions{Type: sampleType, BaseURL: baseURL}

	// A Default seed this server cannot run is not created (#1513).
	available := r.seedCapabilities(ctx, jctx, sampleType)

	// Load samples from all checkers
	checkTypes := checkerdef.ListCheckTypes(opts)
	sampleCount := 0

	for _, checkType := range checkTypes {
		count, loadErr := r.loadSamplesForChecker(ctx, jctx, orgUID, checkType, opts, available)
		if loadErr != nil {
			return loadErr
		}

		sampleCount += count
	}

	log.InfoContext(ctx, "Loaded sample checks", "total", sampleCount)

	// Mark samples as loaded
	if err := jctx.DBService.SetOrgParameter(ctx, orgUID, paramKey, true, false); err != nil {
		return fmt.Errorf("failed to set samples.loaded parameter: %w", err)
	}

	return nil
}

// loadSamplesForChecker loads sample checks for a specific checker type.
func (r *StartupJobRun) loadSamplesForChecker(
	ctx context.Context,
	jctx *jobdef.JobContext,
	orgUID string,
	checkType checkerdef.CheckType,
	opts *checkerdef.ListSampleOptions,
	available []string,
) (int, error) {
	log := jctx.Logger

	checker, found := registry.GetChecker(checkType)
	if !found {
		log.DebugContext(ctx, "Checker not found, skipping", "type", checkType)

		return 0, nil
	}

	// Check if checker implements CheckerSamplesProvider
	provider, found := checker.(checkerdef.CheckerSamplesProvider)
	if !found {
		log.DebugContext(ctx, "Checker does not provide samples, skipping", "type", checkType)

		return 0, nil
	}

	samples := provider.GetSampleConfigs(opts)
	log.DebugContext(ctx, "Loading samples for checker", "type", checkType, "count", len(samples))

	count := 0

	// Only a normal-mode first boot marks its seeds as samples (spec
	// 2026-12-16-21): the test and demo seeds keep their ordinary behavior.
	var sampleState *string
	if opts != nil && opts.Type == checkerdef.Default {
		pending := models.SampleStatePending
		sampleState = &pending
	}

	seeds := checkerdef.SamplesToSeed(opts, samples)
	for i := range seeds {
		if missing := missingSeedCapability(checkType, &seeds[i], available); missing != "" {
			logSkippedSeed(ctx, jctx, &seeds[i], missing)

			continue
		}

		if err := r.createSampleCheck(ctx, jctx, orgUID, checkType, checker, seeds[i], sampleState); err != nil {
			return count, err
		}

		count++
	}

	return count, nil
}

// createSampleCheck creates a single sample check in the database.
func (r *StartupJobRun) createSampleCheck(
	ctx context.Context,
	jctx *jobdef.JobContext,
	orgUID string,
	checkType checkerdef.CheckType,
	checker checkerdef.Checker,
	sample checkerdef.CheckSpec,
	sampleState *string,
) error {
	log := jctx.Logger

	// Use slug from the sample (sample prefix is added by the sample definition)
	slug := sample.Slug

	// Create check model
	check := models.NewCheck(orgUID, slug, string(checkType))
	check.Name = &sample.Name
	check.Config = sample.Config
	// Browser samples are created disabled: on a native install with Chromium
	// each run starts a Chrome, against a placeholder site that cannot pass.
	check.Enabled = !sample.NeedsBrowser
	check.Period = timeutils.Duration(sample.Period)
	check.SampleState = sampleState

	// Validate the sample config
	if validationErr := checker.Validate(&sample); validationErr != nil {
		log.DebugContext(ctx, "Sample config validation failed, skipping",
			"type", checkType, "name", sample.Name, "error", validationErr)

		return nil
	}

	// Create check in database
	if createErr := jctx.DBService.CreateCheck(ctx, check); createErr != nil {
		return fmt.Errorf("failed to create sample check %s: %w", slug, createErr)
	}

	log.DebugContext(ctx, "Created sample check", "type", checkType, "slug", slug, "name", sample.Name)

	// Emit check.created audit event
	event := newCheckCreatedEvent(orgUID, check, "startup_samples")
	if createErr := jctx.DBService.CreateEvent(ctx, event); createErr != nil {
		log.WarnContext(ctx, "Failed to create check.created event (non-fatal)", "error", createErr)
	}

	// Notify check runners to wake up and claim the new check immediately
	// This prevents the ~60 second delay on first startup
	if jctx.Services != nil && jctx.Services.EventNotifier != nil {
		if err := jctx.Services.EventNotifier.Notify(ctx, string(models.EventTypeCheckCreated), "{}"); err != nil {
			// Best-effort notification, log but don't fail the job
			log.WarnContext(ctx, "Failed to notify check runners (non-fatal)", "error", err)
		}
	}

	return nil
}

// newCheckCreatedEvent builds the check.created audit event that the seeding
// paths emit. Shared between the `default` sample loader and the demo catalog
// so the payload shape cannot drift between them; source names which one wrote
// the check.
func newCheckCreatedEvent(orgUID string, check *models.Check, source string) *models.Event {
	event := models.NewEvent(orgUID, models.EventTypeCheckCreated, models.ActorTypeSystem)
	event.CheckUID = &check.UID
	event.Payload = models.JSONMap{
		"check_uid":  check.UID,
		"check_slug": check.Slug,
		"check_name": check.Name,
		"check_type": check.Type,
		"source":     source,
	}

	return event
}

// ensureAggregationJobs gives every organization without a pending or running
// aggregation job a fresh one. An org whose chain is alive is left alone: see
// createMissingAggregationJobs for why a server start must not create a job
// next to a run in progress on another node.
func (r *StartupJobRun) ensureAggregationJobs(ctx context.Context, jctx *jobdef.JobContext) error {
	log := jctx.Logger

	// Skip if services are not available (e.g., in tests without full service setup)
	if jctx.Services == nil || jctx.Services.Jobs == nil {
		log.DebugContext(ctx, "Skipping aggregation job provisioning (services not available)")
		return nil
	}

	orgs, err := jctx.DBService.ListOrganizations(ctx)
	if err != nil {
		return fmt.Errorf("failed to list organizations: %w", err)
	}

	log.DebugContext(ctx, "Ensuring aggregation jobs exist for all organizations", "count", len(orgs))

	createMissingAggregationJobs(ctx, jctx, orgs)

	return nil
}

// ensureStateCleanupJob provisions a global state cleanup job.
func (r *StartupJobRun) ensureStateCleanupJob(ctx context.Context, jctx *jobdef.JobContext) error {
	log := jctx.Logger

	// Skip if services are not available (e.g., in tests without full service setup)
	if jctx.Services == nil || jctx.Services.Jobs == nil {
		log.DebugContext(ctx, "Skipping state cleanup job provisioning (services not available)")
		return nil
	}

	log.DebugContext(ctx, "Ensuring state cleanup job exists")

	// Create state cleanup job (empty org_uid = global job)
	_, err := jctx.Services.Jobs.CreateJob(ctx, "", string(jobdef.JobTypeStateCleanup), nil, nil)
	if err != nil {
		// Log error but don't fail the startup
		log.WarnContext(ctx, "Failed to create state cleanup job (non-fatal)", "error", err)
	} else {
		log.DebugContext(ctx, "Ensured state cleanup job exists")
	}

	return nil
}

// ensureSnoozeSweepJob provisions a global snooze sweep job. The job
// reschedules itself; this just ensures the very first one exists.
func (r *StartupJobRun) ensureSnoozeSweepJob(ctx context.Context, jctx *jobdef.JobContext) error {
	log := jctx.Logger

	if jctx.Services == nil || jctx.Services.Jobs == nil {
		log.DebugContext(ctx, "Skipping snooze sweep job provisioning (services not available)")
		return nil
	}

	log.DebugContext(ctx, "Ensuring snooze sweep job exists")

	_, err := jctx.Services.Jobs.CreateJob(ctx, "", string(jobdef.JobTypeSnoozeSweep), nil, nil)
	if err != nil {
		log.WarnContext(ctx, "Failed to create snooze sweep job (non-fatal)", "error", err)
	} else {
		log.DebugContext(ctx, "Ensured snooze sweep job exists")
	}

	return nil
}

// ensureJobsCleanupJob provisions a global jobs-cleanup job. The job
// reschedules itself daily; this just ensures the very first one exists.
// CreateJob dedupes on type+config+org+pending, so a restart won't stack a
// duplicate.
func (r *StartupJobRun) ensureJobsCleanupJob(ctx context.Context, jctx *jobdef.JobContext) error {
	log := jctx.Logger

	if jctx.Services == nil || jctx.Services.Jobs == nil {
		log.DebugContext(ctx, "Skipping jobs cleanup provisioning (services not available)")
		return nil
	}

	log.DebugContext(ctx, "Ensuring jobs cleanup job exists")

	_, err := jctx.Services.Jobs.CreateJob(ctx, "", string(jobdef.JobTypeJobsCleanup), nil, nil)
	if err != nil {
		log.WarnContext(ctx, "Failed to create jobs cleanup job (non-fatal)", "error", err)
	} else {
		log.DebugContext(ctx, "Ensured jobs cleanup job exists")
	}

	return nil
}

// ensureEventsCleanupJob provisions a global audit-retention sweeper. The job
// reschedules itself daily; this just ensures the very first one exists.
// CreateJob dedupes on type+config+org+pending, so a restart won't stack a
// duplicate.
func (r *StartupJobRun) ensureEventsCleanupJob(ctx context.Context, jctx *jobdef.JobContext) error {
	log := jctx.Logger

	if jctx.Services == nil || jctx.Services.Jobs == nil {
		log.DebugContext(ctx, "Skipping events cleanup provisioning (services not available)")

		return nil
	}

	log.DebugContext(ctx, "Ensuring events cleanup job exists")

	_, err := jctx.Services.Jobs.CreateJob(ctx, "", string(jobdef.JobTypeEventsCleanup), nil, nil)
	if err != nil {
		log.WarnContext(ctx, "Failed to create events cleanup job (non-fatal)", "error", err)
	} else {
		log.DebugContext(ctx, "Ensured events cleanup job exists")
	}

	return nil
}

// ensureStuckJobReaperJob provisions a global stuck-job reaper. The job
// reschedules itself; this just ensures the very first one exists.
func (r *StartupJobRun) ensureStuckJobReaperJob(ctx context.Context, jctx *jobdef.JobContext) error {
	log := jctx.Logger

	if jctx.Services == nil || jctx.Services.Jobs == nil {
		log.DebugContext(ctx, "Skipping stuck-job reaper provisioning (services not available)")
		return nil
	}

	log.DebugContext(ctx, "Ensuring stuck-job reaper exists")

	_, err := jctx.Services.Jobs.CreateJob(ctx, "", string(jobdef.JobTypeStuckJobReaper), nil, nil)
	if err != nil {
		log.WarnContext(ctx, "Failed to create stuck-job reaper job (non-fatal)", "error", err)
	} else {
		log.DebugContext(ctx, "Ensured stuck-job reaper exists")
	}

	return nil
}

// ensureCustomDomainVerifyJob provisions the global custom-domain re-verify
// job. It reschedules itself every 6h; this just ensures the first one exists.
// CreateJob dedupes on type+config+org+pending, so a restart won't stack a
// duplicate.
func (r *StartupJobRun) ensureCustomDomainVerifyJob(ctx context.Context, jctx *jobdef.JobContext) error {
	log := jctx.Logger

	if jctx.Services == nil || jctx.Services.Jobs == nil {
		log.DebugContext(ctx, "Skipping custom-domain verify provisioning (services not available)")

		return nil
	}

	log.DebugContext(ctx, "Ensuring custom-domain verify job exists")

	_, err := jctx.Services.Jobs.CreateJob(ctx, "", string(jobdef.JobTypeCustomDomainVerify), nil, nil)
	if err != nil {
		log.WarnContext(ctx, "Failed to create custom-domain verify job (non-fatal)", "error", err)
	} else {
		log.DebugContext(ctx, "Ensured custom-domain verify job exists")
	}

	return nil
}

// ensureAgentOutdatedSweepJob provisions the first hourly outdated-agent sweep;
// the job reschedules itself. CreateJob dedupes on type+config+org+pending.
func (r *StartupJobRun) ensureAgentOutdatedSweepJob(ctx context.Context, jctx *jobdef.JobContext) {
	if jctx.Services == nil || jctx.Services.Jobs == nil {
		return
	}

	if _, err := jctx.Services.Jobs.CreateJob(
		ctx, "", string(jobdef.JobTypeAgentOutdatedSweep), nil, nil,
	); err != nil {
		jctx.Logger.WarnContext(ctx, "Failed to create agent outdated sweep job (non-fatal)", "error", err)
	}
}

// ensureGlobalJob provisions the first run of a global self-rescheduling job.
// CreateJob dedupes on type+config+org+pending.
func (r *StartupJobRun) ensureGlobalJob(ctx context.Context, jctx *jobdef.JobContext, jobType jobdef.JobType) {
	if jctx.Services == nil || jctx.Services.Jobs == nil {
		return
	}

	if _, err := jctx.Services.Jobs.CreateJob(ctx, "", string(jobType), nil, nil); err != nil {
		jctx.Logger.WarnContext(ctx, "Failed to create global job (non-fatal)", "type", string(jobType), "error", err)
	}
}

// ensureAgentGCJob provisions the global platform-agent GC job. It reschedules
// itself every 6h; this just ensures the very first one exists. CreateJob
// dedupes on type+config+org+pending, so a restart won't stack a duplicate.
func (r *StartupJobRun) ensureAgentGCJob(ctx context.Context, jctx *jobdef.JobContext) error {
	log := jctx.Logger

	if jctx.Services == nil || jctx.Services.Jobs == nil {
		log.DebugContext(ctx, "Skipping agent GC provisioning (services not available)")

		return nil
	}

	log.DebugContext(ctx, "Ensuring agent GC job exists")

	_, err := jctx.Services.Jobs.CreateJob(ctx, "", string(jobdef.JobTypeAgentGC), nil, nil)
	if err != nil {
		log.WarnContext(ctx, "Failed to create agent GC job (non-fatal)", "error", err)
	} else {
		log.DebugContext(ctx, "Ensured agent GC job exists")
	}

	return nil
}

// ensureAbandonedResultReaperJob provisions the global abandoned-result
// reaper. The job reschedules itself; this just ensures the very first one
// exists. CreateJob dedupes on type+config+org+pending, so a restart won't
// stack a duplicate.
func (r *StartupJobRun) ensureAbandonedResultReaperJob(ctx context.Context, jctx *jobdef.JobContext) error {
	log := jctx.Logger

	if jctx.Services == nil || jctx.Services.Jobs == nil {
		log.DebugContext(ctx, "Skipping abandoned-result reaper provisioning (services not available)")

		return nil
	}

	log.DebugContext(ctx, "Ensuring abandoned-result reaper exists")

	_, err := jctx.Services.Jobs.CreateJob(ctx, "", string(jobdef.JobTypeAbandonedResultReaper), nil, nil)
	if err != nil {
		log.WarnContext(ctx, "Failed to create abandoned-result reaper job (non-fatal)", "error", err)
	} else {
		log.DebugContext(ctx, "Ensured abandoned-result reaper exists")
	}

	return nil
}

// ensureSupportCleanupJob provisions the global support-retention sweeper. The
// job reschedules itself daily; this just makes sure the very first one exists.
// CreateJob dedupes on type+config+org+pending, so a restart does not stack
// duplicates.
func (r *StartupJobRun) ensureSupportCleanupJob(ctx context.Context, jctx *jobdef.JobContext) error {
	log := jctx.Logger

	if jctx.Services == nil || jctx.Services.Jobs == nil {
		log.DebugContext(ctx, "Skipping support cleanup provisioning (services not available)")

		return nil
	}

	if _, err := jctx.Services.Jobs.CreateJob(
		ctx, "", string(jobdef.JobTypeSupportCleanup), nil, nil,
	); err != nil {
		log.WarnContext(ctx, "Failed to create support cleanup job (non-fatal)", "error", err)
	} else {
		log.DebugContext(ctx, "Ensured support cleanup job exists")
	}

	return nil
}

// seedAdminEmail is the email of the first-start super admin: auth.admin_email
// (SP_ADMIN_EMAIL) when set, trimmed and lowercased, else defaults.Email
// (spec 2026-09-30-08).
func seedAdminEmail(cfg *config.Config) string {
	if cfg != nil {
		if email := strings.ToLower(strings.TrimSpace(cfg.Auth.AdminEmail)); email != "" {
			return email
		}
	}

	return defaults.Email
}

// usageFirstPingDelay is how long after enrolment the first usage ping goes.
const usageFirstPingDelay = 12 * time.Hour

// ensureUsageJob enrolls the install and schedules its first usage ping, when
// the ping is on. A pending usage job is left alone: CreateJob would move its
// scheduled_at, and a restart must not pull the next ping forward. Best effort.
func (r *StartupJobRun) ensureUsageJob(ctx context.Context, jctx *jobdef.JobContext) {
	if jctx.AppConfig == nil || jctx.DBService == nil || jctx.Services == nil || jctx.Services.Jobs == nil {
		return
	}

	log := jctx.Logger

	enabled, reason := usage.Enabled(jctx.AppConfig)
	if !enabled {
		log.InfoContext(ctx, "Anonymous usage ping is off", "reason", reason)

		return
	}

	now := jctx.ClockNow()

	identity, err := usage.EnsureIdentity(ctx, jctx.DBService, now)
	if err != nil {
		log.WarnContext(ctx, "Failed to enroll the usage ping (non-fatal)", "error", err)

		return
	}

	next, err := jctx.DBService.NextPendingGlobalJobAt(ctx, string(jobdef.JobTypeUsage))
	if err != nil {
		log.WarnContext(ctx, "Failed to look up the usage ping job (non-fatal)", "error", err)

		return
	}

	if next == nil {
		firstPing := identity.EnrolledAt.Add(usageFirstPingDelay)
		if firstPing.Before(now) {
			firstPing = now
		}

		if _, err = jctx.Services.Jobs.CreateJob(
			ctx, "", string(jobdef.JobTypeUsage), nil, &jobsvc.JobOptions{ScheduledAt: &firstPing},
		); err != nil {
			log.WarnContext(ctx, "Failed to schedule the usage ping (non-fatal)", "error", err)

			return
		}

		next = &firstPing
	}

	log.InfoContext(ctx, "Anonymous usage ping is on: one daily JSON of counts, versions and host facts, never user data",
		"nextPingAt", next.UTC().Format(time.RFC3339),
		"docs", config.DocsSiteURL+"configuration/usage-ping",
		"optOut", config.EnvUsageOptOut+"=true")
}

// ensureSchedulingReviewJob provisions the global daily scheduling review
// (spec 2026-12-08-01). The first run waits schedulingReviewFirstDelay, so the
// cost EWMAs of a freshly started deployment settle before it is judged. A
// pending or running review is left as it is: CreateJob's dedup would move a
// pending one to now + delay, and a deployment redeployed more often than that
// would then never review at all.
func (r *StartupJobRun) ensureSchedulingReviewJob(ctx context.Context, jctx *jobdef.JobContext) {
	if jctx.Services == nil || jctx.Services.Jobs == nil || jctx.DB == nil {
		return
	}

	queued, err := jctx.DB.NewSelect().
		Model((*models.Job)(nil)).
		Where("type = ?", string(jobdef.JobTypeSchedulingReview)).
		Where("status IN (?)", bun.List([]models.JobStatus{models.JobStatusPending, models.JobStatusRunning})).
		Where("deleted_at IS NULL").
		Exists(ctx)
	if err != nil {
		jctx.Logger.WarnContext(ctx, "Failed to look for a scheduling review job (non-fatal)", "error", err)

		return
	}

	if queued {
		return
	}

	scheduledAt := jctx.ClockNow().Add(schedulingReviewFirstDelay)

	_, err = jctx.Services.Jobs.CreateJob(ctx, "", string(jobdef.JobTypeSchedulingReview), nil, &jobsvc.JobOptions{
		ScheduledAt: &scheduledAt,
	})
	if err != nil {
		jctx.Logger.WarnContext(ctx, "Failed to create scheduling review job (non-fatal)", "error", err)
	}
}

// ensureSigningKeyMaintenanceJob provisions the global signing key maintenance job.
// CreateJob dedupes on type+config+org+pending, so a restart won't stack a
// duplicate.
func (r *StartupJobRun) ensureSigningKeyMaintenanceJob(ctx context.Context, jctx *jobdef.JobContext) {
	if jctx.Services == nil || jctx.Services.Jobs == nil {
		return
	}

	if _, err := jctx.Services.Jobs.CreateJob(
		ctx, "", string(jobdef.JobTypeSigningKeyMaintenance), nil, nil,
	); err != nil {
		jctx.Logger.WarnContext(ctx, "Failed to create signing key maintenance job (non-fatal)", "error", err)
	}
}
