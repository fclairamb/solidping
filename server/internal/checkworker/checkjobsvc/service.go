// Package checkjobsvc provides check job queue operations for the distributed check runner system.
package checkjobsvc

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkworker/scheduling"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/prommetrics"
	"github.com/fclairamb/solidping/server/internal/utils/timeutils"
)

// ErrJobClaimedByAnother is returned when a job has been claimed by another worker.
var ErrJobClaimedByAnother = errors.New("job may have been claimed by another worker")

// ErrJobReclaimedBySelf is the ErrJobClaimedByAnother of a run whose own worker
// claimed the job again: the run outlived its lease, and a newer run of the same
// process took over.
var ErrJobReclaimedBySelf = fmt.Errorf("claimed again by the same worker: %w", ErrJobClaimedByAnother)

// ErrJobGone is returned by a release when the job row no longer exists: the
// check was deleted or disabled, or the region removed, while the run was in
// flight (spec 2026-10-12-05). Its result is stored; there is nothing left to
// reschedule, so callers treat it as the normal end of that job.
var ErrJobGone = errors.New("job no longer exists")

// Lease names one claim of a job. The runners of a worker share its UID, so the
// worker alone does not tell a run that outlived its lease from the newer run
// that took the job over: the token does.
type Lease struct {
	JobUID    string
	WorkerUID string
	// Token is the job's LeaseToken as claimed. Empty for an agent that does
	// not send it back: the lease then matches on the worker alone.
	Token string
}

// LeaseOf is the lease workerUID took on job, which must be the claimed copy: a
// job read again from the database carries the lease it has now.
func LeaseOf(job *models.CheckJob, workerUID string) Lease {
	lease := Lease{JobUID: job.UID, WorkerUID: workerUID}
	if job.LeaseToken != nil {
		lease.Token = *job.LeaseToken
	}

	return lease
}

// owned restricts an update to the job while the lease still holds it.
func (l Lease) owned(update *bun.UpdateQuery) *bun.UpdateQuery {
	update = update.Where("uid = ?", l.JobUID).Where("lease_worker_uid = ?", l.WorkerUID)
	if l.Token != "" {
		update = update.Where("lease_token = ?", l.Token)
	}

	return update
}

// StickyJobs makes a job stay on one worker between runs (spec 2026-12-13-07):
// the job of a broker check sticks to the worker that keeps its connection.
type StickyJobs interface {
	// SetStickyWorker makes a leased job stick to stickyWorkerUID: until
	// scheduled_at plus the lease margin, no other worker claims it. nil frees
	// it. A no-op when lease no longer holds the job.
	SetStickyWorker(ctx context.Context, lease Lease, stickyWorkerUID *string) error

	// ClearStickyWorker frees every job that sticks to workerUID, and returns
	// how many. Called when a worker stops.
	ClearStickyWorker(ctx context.Context, workerUID string) (int, error)
}

// PostRunRelease is the release of a job whose run just ended.
type PostRunRelease interface {
	// ReleaseLeaseWithSchedulingState releases the lease, reschedules, and folds
	// the post-exec cost and delay signals into the row in the same write: it
	// stores the updated cost and delay EWMAs, the recomputed
	// effective_scheduled_at used for cost-aware, plan-weighted claim ordering
	// (spec 2026-06-30-09), and the hysteresis-classified lane (spec
	// 2026-07-01-03). No extra query on the hot path — it reuses the single
	// post-exec UPDATE. Callers without a fresh sample (rate-limit deferral,
	// reaper, remote backends) use ReleaseLease instead, which leaves the lane
	// unchanged.
	ReleaseLeaseWithSchedulingState(
		ctx context.Context,
		lease Lease,
		nextScheduledAt time.Time,
		costEWMAMs float64,
		delayEWMAMs float64,
		effectiveScheduledAt time.Time,
		lane uint8,
	) error

	// WithTx returns the service running its queries in tx, for a caller that
	// releases a lease in the transaction that saves the result.
	WithTx(tx bun.IDB) Service
}

// Service provides check job queue operations.
type Service interface {
	// ClaimJobs atomically claims due check jobs for the given worker with
	// per-lane reservation (spec 2026-07-01-03 D3/D6). fastLimit is the total
	// claim capacity (normally the worker's free runner slots). slowLimit is
	// the slow lane's reservation budget: a worker passing slowLimit =
	// (poolSize − fastLaneReserved) − busySlow guarantees slow jobs can never
	// occupy the reserved fast floor. The slow lane claims its budgeted share
	// FIRST (capped at min(slowLimit, fastLimit)); fast then fills every
	// remaining slot. Slow-first is load-bearing: fast claim-ahead keeps the
	// fast lane permanently eligible on fleets whose periods fit inside
	// maxAhead, so a leftovers-only slow allowance would be zero forever and
	// starve the slow lane outright. Both SELECTs run in one transaction.
	//
	// The bulk lane (website crawls) is never claimed here: a crawl run is a
	// worker task (spec 2026-10-22-03), materialized by workertasks.Claim.
	// Lease duration is calculated per job as scheduled_at + period + 30s.
	// Returns claimed jobs (nil if none available) plus a next-eligible hint:
	// how long until the earliest still-unleased job in scope becomes
	// claimable (0 = none within the hint horizon). The worker's fetcher
	// sleeps on that hint instead of a flat fallback poll, which is what
	// keeps sub-minute periods honest on an otherwise idle worker.
	ClaimJobs(
		ctx context.Context,
		workerUID string,
		region *string,
		fastLimit int,
		slowLimit int,
		maxAhead time.Duration,
	) ([]*models.CheckJob, time.Duration, error)

	// ClaimJobsForCheck atomically claims any due check_jobs rows for the
	// given checkUID. Used by the express runner that wakes up on
	// check.created events and bypasses the regular runner pool so a
	// freshly-created check produces its first real result without
	// queueing behind in-flight long-running checks.
	ClaimJobsForCheck(
		ctx context.Context,
		workerUID string,
		region *string,
		checkUID string,
	) ([]*models.CheckJob, error)

	// ClaimJobsForAgent atomically claims due jobs for a deported agent
	// (spec 2026-07-16-02, generalized by 2026-07-27-01). The scope is HARD in
	// both directions: the region always matches on exact equality — no prefix
	// matching, no NULL-region fallback — and an org agent additionally matches
	// exactly its own organization, so a compromised or misconfigured
	// tenant-private agent can never claim another org's or another region's
	// work. A system (platform-operated) agent serves a SHARED cloud region and
	// therefore claims that region across all orgs, exactly like the in-cluster
	// DirectBackend; see AgentScope, which fails closed on an ambiguous scope.
	//
	// checkUID, when non-empty, further pins the claim to one check (the agent
	// express path). No lane split applies (an agent pool is not the server's
	// fast/slow reservation); ordering stays cost-aware via
	// effective_scheduled_at. The second return is the same next-eligible hint
	// as ClaimJobs, computed over the agent's whole scope regardless of any
	// checkUID pin, so the agent's fetcher always learns when to come back.
	ClaimJobsForAgent(
		ctx context.Context,
		workerUID string,
		scope AgentScope,
		checkUID string,
		limit int,
		maxAhead time.Duration,
	) ([]*models.CheckJob, time.Duration, error)

	// ClaimPassiveJobs claims due passive (heartbeat, email) jobs for the jobs
	// node's passive evaluator — their ONLY claimer (spec 2026-09-25-04). Every
	// other claim (cloud workers, their express path, org and system agents)
	// excludes passive types, so a dead region can no longer silence a
	// dead-man's switch and an agent can no longer turn its evaluation into an
	// error.
	//
	// Scope: region IS NULL and a passive type, due now (no claim-ahead — the
	// evaluator does not sleep in-slot), unleased or lease expired. Rows are
	// locked FOR UPDATE SKIP LOCKED on Postgres and leased with the normal
	// lease (scheduled_at + period + 30s) inside one transaction, so two jobs
	// nodes can never evaluate the same tick twice. The second return is the
	// usual next-eligible hint over the same scope.
	ClaimPassiveJobs(
		ctx context.Context,
		workerUID string,
		limit int,
	) ([]*models.CheckJob, time.Duration, error)

	// ReleaseLease releases the lease and reschedules the job for next execution.
	// It folds in no fresh cost/delay sample (the probe was skipped, or ran on a
	// backend that does not measure cost), so it re-anchors effective_scheduled_at
	// to the new schedule; the cost offset is reapplied on the next
	// post-exec write via ReleaseLeaseWithSchedulingState.
	//
	// This is the *terminal* release: the attempt is over (an error result was
	// written, or the reaper gave up on a stuck job) and the job starts its next
	// period with a clean slate. A job that was merely DEFERRED — the per-org
	// rate limiter turned it away before the probe ran — must use
	// DeferLeaseRateLimited instead, or it loses the overdue-ness that earns it
	// priority next window.
	ReleaseLease(ctx context.Context, lease Lease, nextScheduledAt time.Time) error

	// DeferLeaseRateLimited releases the lease of a job the per-org
	// MaxChecksPerMinute gate turned away before it ran, advancing scheduled_at
	// to the next tick but DELIBERATELY PRESERVING effective_scheduled_at
	// (spec 2026-08-26-02).
	//
	// That one omitted assignment is the whole fairness mechanism. Claim order
	// is `ORDER BY effective_scheduled_at ASC`, so a job whose ordering key
	// stays pinned at the tick it missed keeps receding relative to now and
	// sorts ahead of its on-time org siblings in the next window. An org over
	// its cap therefore rotates the deficit round-robin instead of starving the
	// same deterministic-phase losers forever. Re-anchoring here (what
	// ReleaseLease does) is what let a 1-minute check go 7.5 hours without a
	// single execution while its org ran at full rate.
	//
	// No busy-loop risk: the claim predicate still gates on
	// `scheduled_at <= now + ahead`, so a deferred job cannot be re-claimed
	// inside the window it was just turned away from.
	//
	// cost_ewma_ms, delay_ewma_ms and lane are left untouched as well: the probe
	// never ran, so there is no sample to fold in, and the delay EWMA is the
	// diagnostic that exposed this pathology in production.
	DeferLeaseRateLimited(ctx context.Context, lease Lease, nextScheduledAt time.Time) error

	// StickyJobs: the jobs that stay on the worker holding their connection.
	StickyJobs

	// PostRunRelease: the release of a finished run, alone or in the
	// transaction that saves its result.
	PostRunRelease

	// ReleaseWorkerLeases frees every check-job lease workerUID holds that was
	// taken before claimedBefore (spec 2026-11-14-03). A restarted process
	// comes back under the same worker UID but does not know it holds those
	// leases, so without this nobody runs them until lease_expires_at, up to a
	// whole period later.
	//
	// The job becomes due at once: scheduled_at and effective_scheduled_at are
	// left alone, and the job is already overdue. A "Capture now" request the
	// lease carried goes back to pending, and a parked run request stays (no
	// probe answered either). lease_starts is kept, not reset: the lease ended
	// without a release, which is what the crash-loop counter counts, and the
	// next claim adds one to it. The multi-step pointers (step_run_*) are kept
	// too, like the stuck-job reaper does, so the next claim resumes the run.
	//
	// claimedBefore guards against a sibling sharing the slug (two pods with
	// the same SP_NODE_NAME during a rolling update): leases it claims after
	// this process started are never touched. A claim sets updated_at, so a
	// lease with updated_at at or after claimedBefore is left to expire.
	// Returns the number of jobs freed.
	ReleaseWorkerLeases(ctx context.Context, workerUID string, claimedBefore time.Time) (int, error)

	// ReleaseLeasesOnNewBoot records bootID, the random ID a deported agent
	// process sends on enroll and reconnect, on its workers row, and frees
	// the worker's leases (ReleaseWorkerLeases) only when it replaces a
	// DIFFERENT stored boot ID (spec 2026-11-14-03). A reconnect from the
	// same process (a network blip) keeps its in-flight leases, so the result
	// it submits afterwards is still accepted. An empty bootID (an agent too
	// old to send one) does nothing. A first report on a row that has none
	// only stores it: there is no way to tell whether the process changed.
	// Both writes share one transaction, so a failed release leaves the old
	// boot ID in place and the next connection tries again.
	ReleaseLeasesOnNewBoot(ctx context.Context, workerUID string, bootID string) (int, error)
}

// serviceImpl implements the Service interface.
type serviceImpl struct {
	// db is the database, or the transaction of a WithTx copy.
	db bun.IDB
	// leaseMargin is the slack added on top of max(period, check timeout)
	// when a lease is taken (SP_CHECKERS_LEASE_MARGIN, spec 2026-11-11-06).
	leaseMargin time.Duration
	// checkTimeout is the deployment's execution ceiling for a check that
	// sets no `timeout` of its own (SP_SCHEDULING_CHECK_TIMEOUT_MS).
	checkTimeout time.Duration
}

// DefaultLeaseMargin is the lease slack used when the deployment sets none.
const DefaultLeaseMargin = 30 * time.Second

// DefaultLeaseCheckTimeout is the execution ceiling the lease assumes for a
// check without its own `timeout` when the deployment sets none. It mirrors
// the default SP_SCHEDULING_CHECK_TIMEOUT_MS.
const DefaultLeaseCheckTimeout = 15 * time.Second

// MaxPerCheckTimeout is the clamp on a check's own `timeout` config value
// (spec 2026-07-11-05), shared by the worker's execution budget and the lease.
// It mirrors the uniform cap enforced at check create/update time; the
// defensive clamp keeps legacy stored configs written under the old 60s
// per-checker caps from extending the execution context past 31s.
const MaxPerCheckTimeout = 30 * time.Second

// CheckTimeoutConfigKey is the check-config key holding the optional
// per-check timeout duration string (spec 2026-07-11-05).
const CheckTimeoutConfigKey = "timeout"

// Option tunes a check job service.
type Option func(*serviceImpl)

// WithLeaseMargin sets the slack added to every lease. A non-positive value
// keeps DefaultLeaseMargin.
func WithLeaseMargin(margin time.Duration) Option {
	return func(s *serviceImpl) {
		if margin > 0 {
			s.leaseMargin = margin
		}
	}
}

// WithCheckTimeout sets the execution ceiling the lease assumes for a check
// without its own `timeout`. A non-positive value keeps
// DefaultLeaseCheckTimeout.
func WithCheckTimeout(timeout time.Duration) Option {
	return func(s *serviceImpl) {
		if timeout > 0 {
			s.checkTimeout = timeout
		}
	}
}

// NewService creates a new check job service.
func NewService(db *bun.DB, opts ...Option) Service {
	s := &serviceImpl{db: db, leaseMargin: DefaultLeaseMargin, checkTimeout: DefaultLeaseCheckTimeout}
	for _, opt := range opts {
		opt(s)
	}

	return s
}

// WithTx returns a copy of the service bound to tx.
func (s *serviceImpl) WithTx(tx bun.IDB) Service {
	bound := *s
	bound.db = tx

	return &bound
}

// PerCheckTimeout extracts the optional per-check `timeout` duration from a
// job's config. Returns (0, false) when the key is absent, not a duration
// string, or non-positive. Valid values are clamped at MaxPerCheckTimeout.
func PerCheckTimeout(config map[string]any) (time.Duration, bool) {
	raw, ok := config[CheckTimeoutConfigKey].(string)
	if !ok || raw == "" {
		return 0, false
	}

	duration, err := time.ParseDuration(raw)
	if err != nil || duration <= 0 {
		return 0, false
	}

	return min(duration, MaxPerCheckTimeout), true
}

// LeaseDuration is how long a lease taken on job lasts, counted from
// max(scheduled_at, now): max(period, check timeout) + margin (spec
// 2026-11-11-06). The check timeout is the job's own `timeout` when set,
// defaultTimeout otherwise. Sizing on the timeout too means a check whose
// probe may run longer than its period still owns its row until it releases
// it, and the margin absorbs the claim, result and release round-trips — the
// part a remote region with a slow database link pays on every run.
func LeaseDuration(job *models.CheckJob, defaultTimeout, margin time.Duration) time.Duration {
	timeout := defaultTimeout
	if perCheck, ok := PerCheckTimeout(job.Config); ok {
		timeout = perCheck
	}

	return max(time.Duration(job.Period), timeout) + margin
}

// ClaimJobs atomically claims check jobs using lease mechanism, one
// lane-filtered SELECT per lane inside a single transaction (spec
// 2026-07-01-03 D3/D6): fast first up to fastLimit (the total capacity), then
// slow up to min(slowLimit, fastLimit − claimed fast). Each SELECT is
// LIMIT-bounded and backed by its lane's partial index. Lease duration is
// calculated per job as max(scheduled_at, now) + max(period, timeout) +
// margin (LeaseDuration). Uses SELECT FOR UPDATE
// SKIP LOCKED on PostgreSQL for efficient row-level locking; optimistic
// locking on SQLite. SKIP LOCKED racing can only under-claim a lane, never
// breach the caller's slow cap.
func (s *serviceImpl) ClaimJobs(
	ctx context.Context,
	workerUID string,
	region *string,
	fastLimit int,
	slowLimit int,
	maxAhead time.Duration,
) ([]*models.CheckJob, time.Duration, error) {
	var jobs []*models.CheckJob
	var nextIn time.Duration
	now := time.Now()
	claimStart := time.Now()

	// Check if database is PostgreSQL
	_, isPostgres := s.db.Dialect().(*pgdialect.Dialect)

	cloudScope := func(query *bun.SelectQuery) *bun.SelectQuery {
		return applyCloudRegionScope(ctx, query, region)
	}

	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		jobs = nil
		nextIn = 0

		// Slow lane FIRST, capped by its reservation budget and the free
		// capacity. Order matters: with FetchMaxAhead-style claim-ahead, a
		// fleet whose fast periods fit inside the window keeps the fast lane
		// permanently eligible, so a fast-first claim fills every free slot
		// and a leftovers-only slow allowance computes to zero forever —
		// total slow-lane starvation (observed live: zero slow claims while
		// 41 slow jobs sat 11h overdue). Claiming slow up to its budget first
		// cannot starve fast: slowLimit is already bounded by
		// (poolSize − fastReserved) − busySlow, so the reserved fast floor is
		// untouchable regardless of claim order.
		slowN := slowLimit
		if slowN > fastLimit {
			slowN = fastLimit
		}
		if slowN > 0 {
			var slowJobs []*models.CheckJob
			if err := s.selectAvailableJobs(
				ctx, tx, &slowJobs, workerUID, region, scheduling.LaneSlow, slowN, maxAhead, now, isPostgres,
			); err != nil {
				return err
			}
			jobs = slowJobs
		}

		// Fast lane fills every remaining free slot (all of them when the
		// slow lane is idle — the reservation stays work-conserving).
		fastN := fastLimit - len(jobs)
		if fastN > 0 {
			var fastJobs []*models.CheckJob
			if err := s.selectAvailableJobs(
				ctx, tx, &fastJobs, workerUID, region, scheduling.LaneFast, fastN, maxAhead, now, isPostgres,
			); err != nil {
				return err
			}
			jobs = append(jobs, fastJobs...)
		}

		if len(jobs) > 0 {
			// Update each job with lease info
			if err := s.updateJobsWithLease(ctx, tx, jobs, workerUID, now, isPostgres); err != nil {
				return err
			}

			// Attach each job's check so the incident hot path can skip a
			// per-result GetCheck. Same tx so claim + fetch are one round-trip pair.
			if err := attachChecks(ctx, tx, jobs); err != nil {
				return err
			}
		}

		// The hint runs AFTER the lease writes so jobs claimed in this very
		// batch (their scheduled_at may still be up to claim-ahead in the
		// future) are excluded by the lease filter instead of producing an
		// immediate wasted re-poll.
		var hintErr error
		nextIn, hintErr = s.nextEligibleIn(ctx, tx, workerUID, now, maxAhead, cloudScope)

		return hintErr
	})
	prommetrics.RecordCheckStage("claim", time.Since(claimStart).Seconds())

	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nextIn, nil // No jobs available
		}

		return nil, 0, err
	}

	return jobs, nextIn, nil
}

// expressClaimLimit caps how many rows the express path may claim per
// check.created event. A check has at most one job per region; 4 leaves
// headroom for multi-region checks without unbounded scope.
const expressClaimLimit = 4

// ClaimJobsForCheck claims any due check_jobs rows for a specific check
// without consulting the rest of the queue. Reuses the same select +
// lease-update plumbing as ClaimJobs so lease semantics, lease_starts
// counting and SKIP LOCKED behavior are identical.
func (s *serviceImpl) ClaimJobsForCheck(
	ctx context.Context,
	workerUID string,
	region *string,
	checkUID string,
) ([]*models.CheckJob, error) {
	var jobs []*models.CheckJob
	now := time.Now()

	_, isPostgres := s.db.Dialect().(*pgdialect.Dialect)

	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := s.selectAvailableJobsForCheck(
			ctx, tx, &jobs, workerUID, region, checkUID, now, isPostgres,
		); err != nil {
			return err
		}

		if len(jobs) == 0 {
			return nil
		}

		if err := s.updateJobsWithLease(ctx, tx, jobs, workerUID, now, isPostgres); err != nil {
			return err
		}

		return attachChecks(ctx, tx, jobs)
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}

		return nil, err
	}

	return jobs, nil
}

// AgentScope is the claim scope of one enrolled agent. It exists so the
// widening a system agent needs (serving a shared cloud region across every
// org) can never happen by accident: an org agent's scope carries its OrgUID,
// and dropping the organization predicate requires System to be set explicitly.
type AgentScope struct {
	// OrgUID pins the claim to exactly one organization. It is empty ONLY for a
	// system agent.
	OrgUID string
	// Region is matched on exact equality for both kinds — never a prefix,
	// never a NULL-region fallback.
	Region string
	// System marks a platform-operated agent, whose scope is the region alone
	// (the same scope the in-cluster DirectBackend claims with). Tenant-private
	// agents leave it false.
	System bool
	// PluginTypes are the plugin check types the agent loaded (from its
	// capability report). A plugin-type job is only handed to an agent that
	// advertises its type (spec 2026-10-17-05 §17).
	PluginTypes []string
	// CheckTypes are the built-in check types the agent reported
	// (`check-type-*` capabilities). Empty means a legacy agent: it only gets
	// the frozen legacyCheckTypes.
	CheckTypes []string
	// Described is set when CheckTypes is all the agent runs, even when empty:
	// it comes from the agent's description.
	Described bool
	// NoICMP is set when the agent reported it cannot open an ICMP socket: it
	// is not handed icmp jobs (spec 2026-10-28-06).
	NoICMP bool
	// SlowLimit caps the slow-lane jobs of this claim, as LaneLimits does for
	// an in-process worker (spec 2026-07-01-03 D3): the agent computes it from
	// its pool, its fast-lane reserve and its slow jobs in flight. Nil: no cap
	// (an agent predating it), every lane in one claim as before.
	SlowLimit *int
}

// ErrInvalidAgentScope is returned when a claim scope is not a scope any agent
// can legitimately have. It fails the claim closed rather than widening it.
var ErrInvalidAgentScope = errors.New("invalid agent claim scope")

// validate fails closed on every scope that is not one of the two legitimate
// shapes: an org agent MUST carry an org, and a system agent must serve a real
// (non-private) cloud region — a system scope pointed at an `@org/region` slug
// would be a cross-tenant read, so it is rejected outright.
func (s AgentScope) validate() error { //nolint:gocritic // immutable scope
	if s.Region == "" {
		return fmt.Errorf("%w: empty region", ErrInvalidAgentScope)
	}

	if s.System {
		if s.OrgUID != "" {
			return fmt.Errorf("%w: a system agent has no organization", ErrInvalidAgentScope)
		}

		if strings.HasPrefix(s.Region, privateRegionPrefix) {
			return fmt.Errorf("%w: system agents may not serve private region %q", ErrInvalidAgentScope, s.Region)
		}

		return nil
	}

	if s.OrgUID == "" {
		return fmt.Errorf("%w: org agents must be scoped to an organization", ErrInvalidAgentScope)
	}

	return nil
}

// apply adds the scope's predicates to a check_jobs query. A system scope
// deliberately omits the organization predicate — that IS the generalization.
func (s AgentScope) apply(query *bun.SelectQuery) *bun.SelectQuery { //nolint:gocritic // immutable scope
	if !s.System {
		query = query.Where("organization_uid = ?", s.OrgUID)
	}

	types := s.CheckTypes
	if len(types) == 0 && !s.Described {
		types = legacyCheckTypes
	}

	query = checkTypeScope(excludePassiveTypes(query.Where("region = ?", s.Region)), types)

	return icmpScope(pluginTypeScope(query, s.PluginTypes), s.NoICMP)
}

// sealFingerprintsKey carries the X25519 recipient fingerprints a claiming
// agent can open.
type sealFingerprintsKey struct{}

// WithSealFingerprints returns a context for a claim by an agent that can open
// blobs sealed to these fingerprints: its own key and the region keys it
// advertises (spec 2026-11-08-01 §7). A sealed job is then only handed out if
// its blob lists one of them, so an agent never claims a job it cannot open.
// An empty list keeps every sealed job away; without it, no filter applies.
func WithSealFingerprints(ctx context.Context, fingerprints []string) context.Context {
	return context.WithValue(ctx, sealFingerprintsKey{}, fingerprints)
}

func sealFingerprintsFromContext(ctx context.Context) ([]string, bool) {
	fingerprints, ok := ctx.Value(sealFingerprintsKey{}).([]string)

	return fingerprints, ok
}

// sealScope keeps a sealed job away from an agent that is not one of its
// recipients. The fingerprints are matched as quoted strings inside the
// stored envelope's `fingerprints` array; only hex fingerprints are used, so
// no LIKE wildcard can widen the match.
func sealScope(ctx context.Context, query *bun.SelectQuery) *bun.SelectQuery {
	fingerprints, filtered := sealFingerprintsFromContext(ctx)
	if !filtered {
		return query
	}

	var valid []string

	for _, fp := range fingerprints {
		if isHexFingerprint(fp) {
			valid = append(valid, fp)
		}
	}

	return query.WhereGroup(" AND ", func(group *bun.SelectQuery) *bun.SelectQuery {
		group = group.WhereOr("config_sealed IS NULL").WhereOr("config_sealed = ''")

		for _, fp := range valid {
			group = group.WhereOr("config_sealed LIKE ?", `%"`+fp+`"%`)
		}

		return group
	})
}

// isHexFingerprint reports whether fp is a lowercase hex recipient fingerprint.
func isHexFingerprint(fp string) bool {
	if fp == "" || len(fp) > 64 {
		return false
	}

	for _, char := range fp {
		if (char < '0' || char > '9') && (char < 'a' || char > 'f') {
			return false
		}
	}

	return true
}

// excludePassiveTypes keeps passive (heartbeat, email) jobs out of every check
// worker and agent claim (spec 2026-09-25-04). They are evaluated on the jobs
// node only (ClaimPassiveJobs). Two failures motivated it:
//
//   - an agent cannot evaluate them (it has no database), so an agent that won
//     a passive job submitted an Error result every period and opened an
//     incident;
//   - a job pinned to a region died with that region, silencing the very
//     dead-man's switch whose job is to report that something stopped.
//
// Applied on the claim itself, not only at job creation, so a regional
// passive row that escaped the migration still never reaches a worker. A NULL
// type (never written today) stays claimable: `NULL NOT IN (...)` is NULL.
func excludePassiveTypes(query *bun.SelectQuery) *bun.SelectQuery {
	return query.WhereGroup(" AND ", func(q *bun.SelectQuery) *bun.SelectQuery {
		return q.
			WhereOr("type IS NULL").
			WhereOr("type NOT IN (?)", bun.List(checkerdef.PassiveCheckTypes()))
	})
}

// applyPassiveScope is the jobs-node claim scope: region-less passive jobs.
func applyPassiveScope(query *bun.SelectQuery) *bun.SelectQuery {
	return query.
		Where("region IS NULL").
		Where("type IN (?)", bun.List(checkerdef.PassiveCheckTypes()))
}

// privateRegionPrefix mirrors regions.PrivateRegionPrefix. It is duplicated as a
// single character rather than imported so this low-level claim package keeps
// depending on nothing but models (regions pulls in the whole db service).
const privateRegionPrefix = "@"

// applyCloudRegionScope adds the region predicate for the CLOUD claim lane (the
// in-process worker and its express variant). Two independent clauses, both
// load-bearing:
//
//   - private-region jobs are excluded OUTRIGHT. Since spec 2026-08-13-01 a
//     private region is stored org-relatively (`@aws-paris`), so it is unique
//     only WITHIN an org — and this lane deliberately carries no organization
//     predicate, because a cloud region is shared across every org. Excluding
//     `@…` in SQL is therefore what keeps the cloud lane out of tenant-private
//     work, rather than relying on the prefix match happening to fail. It also
//     closes the case of a worker with no configured region at all, which used
//     to drop the region predicate entirely and claim everything.
//   - within what remains, a NULL region means "any region" and a non-NULL one
//     prefix-matches the worker (SP_REGION=eu-fr-paris claims region=eu-fr).
func applyCloudRegionScope(ctx context.Context, query *bun.SelectQuery, region *string) *bun.SelectQuery {
	query = icmpScope(pluginTypeScope(query, PluginTypesFromContext(ctx)), noICMPFromContext(ctx))

	// Passive jobs belong to the jobs node, never to a region's workers.
	query = excludePassiveTypes(query)

	// A website crawl (bulk lane) runs as a worker task (spec 2026-10-22-03):
	// no runner claims it, and it never feeds the next-eligible hint.
	query = query.Where("lane <> ?", scheduling.LaneBulk)

	query = query.WhereGroup(" AND ", func(q *bun.SelectQuery) *bun.SelectQuery {
		return q.
			WhereOr("region IS NULL").
			WhereOr("region NOT LIKE ?", privateRegionPrefix+"%")
	})

	if region == nil {
		return query
	}

	return query.WhereGroup(" AND ", func(q *bun.SelectQuery) *bun.SelectQuery {
		return q.
			WhereOr("region IS NULL").
			WhereOr("? LIKE region || '%'", *region)
	})
}

// ClaimJobsForAgent claims due jobs hard-scoped by the agent's scope.
// See the interface doc — this is the deported-agent claim path and its scope
// is a security boundary, not a routing convenience.
func (s *serviceImpl) ClaimJobsForAgent(
	ctx context.Context,
	workerUID string,
	scope AgentScope, //nolint:gocritic // passed by value on purpose: the scope is immutable
	checkUID string,
	limit int,
	maxAhead time.Duration,
) ([]*models.CheckJob, time.Duration, error) {
	if err := scope.validate(); err != nil {
		return nil, 0, err
	}

	var jobs []*models.CheckJob
	var nextIn time.Duration

	now := time.Now()

	_, isPostgres := s.db.Dialect().(*pgdialect.Dialect)

	coarseAhead := maxAhead
	if coarseAhead > maxClaimAheadFloor {
		coarseAhead = maxClaimAheadFloor
	}

	// The hint deliberately ignores any checkUID pin: the agent's fetcher
	// wants to know when ANY of its jobs becomes claimable, even when this
	// particular claim was an express one pinned to a single check. It uses the
	// same scope as the claim, so a system agent's hint spans orgs too.
	agentScope := scope.apply

	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		jobs = nil
		nextIn = 0

		var selErr error
		jobs, selErr = selectAgentLanes(
			ctx, tx, scope, stickyClaim{workerUID: workerUID, margin: s.leaseMargin},
			checkUID, limit, maxAhead, coarseAhead, now, isPostgres,
		)
		if selErr != nil {
			return selErr
		}

		if len(jobs) > 0 {
			if err := s.updateJobsWithLease(ctx, tx, jobs, workerUID, now, isPostgres); err != nil {
				return err
			}

			if err := attachChecks(ctx, tx, jobs); err != nil {
				return err
			}
		}

		// After the lease writes, so this batch's claims are excluded (same
		// ordering rationale as ClaimJobs).
		var hintErr error
		nextIn, hintErr = s.nextEligibleIn(ctx, tx, workerUID, now, maxAhead, agentScope)

		return hintErr
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nextIn, nil
		}

		return nil, 0, err
	}

	return jobs, nextIn, nil
}

// passiveClaimMaxAhead is the passive evaluator's claim-ahead window: none. It
// claims what is due and evaluates it at once; there is no probe to line up
// with a phase-locked tick, so nothing gains from parking a claimed row.
const passiveClaimMaxAhead = time.Duration(0)

// ClaimPassiveJobs claims due passive jobs for the jobs node. See the
// interface doc.
func (s *serviceImpl) ClaimPassiveJobs(
	ctx context.Context,
	workerUID string,
	limit int,
) ([]*models.CheckJob, time.Duration, error) {
	if limit <= 0 {
		return nil, 0, nil
	}

	var jobs []*models.CheckJob
	var nextIn time.Duration

	now := time.Now()

	_, isPostgres := s.db.Dialect().(*pgdialect.Dialect)

	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		jobs = nil
		nextIn = 0

		query := applyPassiveScope(tx.NewSelect().Model(&jobs)).
			Where("scheduled_at <= ?", now).
			WhereGroup(" AND ", func(q *bun.SelectQuery) *bun.SelectQuery {
				return q.
					WhereOr("lease_expires_at IS NULL").
					WhereOr("lease_expires_at < ?", now)
			}).
			Order("scheduled_at ASC").
			Limit(limit)

		if isPostgres {
			query = query.For("UPDATE SKIP LOCKED")
		}

		if err := query.Scan(ctx); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}

		if len(jobs) > 0 {
			if err := s.updateJobsWithLease(ctx, tx, jobs, workerUID, now, isPostgres); err != nil {
				return err
			}

			if err := attachChecks(ctx, tx, jobs); err != nil {
				return err
			}
		}

		var hintErr error
		nextIn, hintErr = s.nextEligibleIn(ctx, tx, workerUID, now, passiveClaimMaxAhead, applyPassiveScope)

		return hintErr
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nextIn, nil
		}

		return nil, 0, err
	}

	return jobs, nextIn, nil
}

// selectAvailableJobsForAgent runs the agent claim's SELECT: hard-scoped by the
// agent's scope — always exact region (never NULL-region, never a prefix match,
// structurally the inverse of the cloud-worker path), plus the exact org for a
// tenant-private agent — optionally pinned to one check, then narrowed by the
// same per-job claim-ahead clamp as the in-process path (spec 2026-07-05-08 D3).
// agentLaneAny selects every lane an agent runs (all but bulk) in one query.
const agentLaneAny = -1

// selectAgentLanes selects an agent's claim. Without a slow cap it is one
// query over every lane, as before. With one it claims like ClaimJobs: the
// slow lane first, up to the cap, then the fast lane in the free slots left,
// so a burst of slow checks can never take the runners the agent keeps for
// fast ones.
func selectAgentLanes(
	ctx context.Context,
	tx bun.Tx,
	scope AgentScope, //nolint:gocritic // passed by value on purpose: the scope is immutable
	sticky stickyClaim,
	checkUID string,
	limit int,
	maxAhead time.Duration,
	coarseAhead time.Duration,
	now time.Time,
	isPostgres bool,
) ([]*models.CheckJob, error) {
	if scope.SlowLimit == nil {
		return selectAvailableJobsForAgent(
			ctx, tx, scope, sticky, checkUID, agentLaneAny, limit, maxAhead, coarseAhead, now, isPostgres)
	}

	var jobs []*models.CheckJob

	if slowN := min(max(*scope.SlowLimit, 0), limit); slowN > 0 {
		slow, err := selectAvailableJobsForAgent(
			ctx, tx, scope, sticky, checkUID, int(scheduling.LaneSlow), slowN, maxAhead, coarseAhead, now, isPostgres)
		if err != nil {
			return nil, err
		}

		jobs = slow
	}

	if fastN := limit - len(jobs); fastN > 0 {
		fast, err := selectAvailableJobsForAgent(
			ctx, tx, scope, sticky, checkUID, int(scheduling.LaneFast), fastN, maxAhead, coarseAhead, now, isPostgres)
		if err != nil {
			return nil, err
		}

		jobs = append(jobs, fast...)
	}

	return jobs, nil
}

// selectAvailableJobsForAgent selects up to limit claimable jobs of one lane,
// or of every lane but bulk with agentLaneAny.
func selectAvailableJobsForAgent(
	ctx context.Context,
	tx bun.Tx,
	scope AgentScope, //nolint:gocritic // passed by value on purpose: the scope is immutable
	sticky stickyClaim,
	checkUID string,
	lane int,
	limit int,
	maxAhead time.Duration,
	coarseAhead time.Duration,
	now time.Time,
	isPostgres bool,
) ([]*models.CheckJob, error) {
	var jobs []*models.CheckJob

	query := sealScope(ctx, scope.apply(tx.NewSelect().Model(&jobs))).
		// Multi-step slices never reach an agent (spec 2026-10-03-03): the
		// state is stored and read in-process only.
		Where("lane <> ?", scheduling.LaneBulk).
		Where("scheduled_at <= ?", now.Add(coarseAhead)).
		WhereGroup(" AND ", func(q *bun.SelectQuery) *bun.SelectQuery {
			return q.
				WhereOr("lease_expires_at IS NULL").
				WhereOr("lease_expires_at < ?", now)
		}).
		OrderExpr("effective_scheduled_at ASC").
		Limit(limit)

	query = stickyScope(query, sticky.workerUID, now, sticky.margin)

	if lane != agentLaneAny {
		query = query.Where("lane = ?", lane)
	}

	if checkUID != "" {
		query = query.Where("check_uid = ?", checkUID)
	}

	if isPostgres {
		query = query.For("UPDATE SKIP LOCKED")
	}

	if err := query.Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}

		return nil, err
	}

	filtered := jobs[:0]

	for _, job := range jobs {
		window := clampAhead(maxAhead, job.Period)
		if job.ScheduledAt == nil || !job.ScheduledAt.After(now.Add(window)) {
			filtered = append(filtered, job)
		}
	}

	return filtered, nil
}

// attachChecks fetches every claimed job's check in one batched SELECT inside
// the claim transaction and stitches each *models.Check onto job.Check. This
// amortizes the per-result GetCheck the incident hot path used to issue. A
// missing check (deleted between scheduling and claim) simply leaves job.Check
// nil; the worker falls back to GetCheck for that case. A scan failure is not
// fatal — leaving every Check nil degrades to the old per-result fetch path.
func attachChecks(ctx context.Context, tx bun.Tx, jobs []*models.CheckJob) error {
	checkUIDs := make([]string, 0, len(jobs))
	seen := make(map[string]struct{}, len(jobs))
	for _, j := range jobs {
		if _, ok := seen[j.CheckUID]; ok {
			continue
		}
		seen[j.CheckUID] = struct{}{}
		checkUIDs = append(checkUIDs, j.CheckUID)
	}

	var checks []*models.Check
	if err := tx.NewSelect().
		Model(&checks).
		Where("uid IN (?)", bun.List(checkUIDs)).
		Where("deleted_at IS NULL").
		Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}

		return fmt.Errorf("failed to batch-fetch checks for claimed jobs: %w", err)
	}

	byUID := make(map[string]*models.Check, len(checks))
	for _, c := range checks {
		byUID[c.UID] = c
	}

	for _, j := range jobs {
		j.Check = byUID[j.CheckUID]
	}

	return nil
}

// selectAvailableJobsForCheck mirrors selectAvailableJobs but pins the
// query to a single check_uid and ignores the maxAhead window — express
// claims only fire for events about a check that is, by definition,
// already due.
func (s *serviceImpl) selectAvailableJobsForCheck(
	ctx context.Context,
	tx bun.Tx,
	jobs *[]*models.CheckJob,
	workerUID string,
	region *string,
	checkUID string,
	now time.Time,
	isPostgres bool,
) error {
	query := tx.NewSelect().
		Model(jobs).
		Where("check_uid = ?", checkUID).
		Where("scheduled_at <= ?", now).
		WhereGroup(" AND ", func(q *bun.SelectQuery) *bun.SelectQuery {
			return q.
				WhereOr("lease_expires_at IS NULL").
				WhereOr("lease_expires_at < ?", now)
		}).
		Order("scheduled_at ASC").
		Limit(expressClaimLimit)

	query = stickyScope(query, workerUID, now, s.leaseMargin)
	query = applyCloudRegionScope(ctx, query, region)

	if isPostgres {
		query = query.For("UPDATE SKIP LOCKED")
	}

	if err := query.Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}

		return err
	}

	return nil
}

// maxClaimAheadFloor is the hard ceiling on how far ahead of "now" a claimed
// job may sleep in-runner before its scheduled_at (spec 2026-07-05-08 D3).
// Claim-ahead is what makes firing punctual (a runner claims slightly early
// and sleeps the remainder in-slot rather than missing the tick entirely),
// but the historical flat FetchMaxAhead default (5 minutes) let it consume
// most of the pool: with many short-period jobs (e.g. a check running per
// region every minute, one job per region — spec 2026-07-20-05), nearly every
// job is "due within 5 minutes" at any instant, so claim-ahead alone parked
// ~22 of 25 runners. Bounding it per job to at most half its own period (and
// never more than this floor) keeps the parked count near actual poll churn.
const maxClaimAheadFloor = 30 * time.Second

// clampAhead returns the eligibility window for one job: the smaller of the
// caller's maxAhead (the configured FetchMaxAhead), half the job's own
// period, and maxClaimAheadFloor. A job with a short period (e.g. a 1-minute
// check, now one full-period job per region — spec 2026-07-20-05) never parks
// for longer than it actually needs to bridge between polls; a job with a long
// period (e.g. 1 hour) is still bounded by the flat floor so a single
// slow-period job can't occupy a runner slot for minutes either.
//
// period <= 0 degrades to maxAhead unclamped (defensive only — check_jobs
// always carries a positive period).
func clampAhead(maxAhead time.Duration, period timeutils.Duration) time.Duration {
	window := maxAhead
	if window > maxClaimAheadFloor {
		window = maxClaimAheadFloor
	}

	p := time.Duration(period)
	if p > 0 && p/2 < window {
		window = p / 2
	}

	return window
}

// nextEligibleHorizon bounds how far ahead nextEligibleIn looks. The fetcher
// falls back to a flat poll (one minute) when no hint is returned, so a job
// whose eligibility is further out than fallback + the widest possible
// claim-ahead window (maxClaimAheadFloor) can never need a hint-driven wake —
// the fallback poll reaches it first.
const nextEligibleHorizon = time.Minute + maxClaimAheadFloor

// nextEligibleScanLimit caps the hint scan. Eligibility is scheduled_at minus
// a per-job window in [0, maxClaimAheadFloor], so scanning the first rows by
// scheduled_at can miss the true minimum by at most maxClaimAheadFloor — an
// error far below the flat fallback the hint replaces.
const nextEligibleScanLimit = 50

// minNextEligibleIn floors the hint so a job that is already claimable (e.g.
// clipped from this claim by its limit) yields a short positive wait instead
// of a zero/negative one that would spin the fetcher.
const minNextEligibleIn = 100 * time.Millisecond

// nextEligibleIn returns how long until the earliest still-unleased job in
// scope becomes claimable (its scheduled_at minus its per-job claim-ahead
// window), or 0 when no such job exists within nextEligibleHorizon. This is
// the fix for sub-minute periods on an idle worker (spec 2026-07-20-03): the
// fetcher's only periodic wake used to be a flat one-minute poll, and a 10s
// job — claimable only 5s (period/2) before it is due — was never claimable
// at the moment a completion woke the fetcher, so it ran once per minute.
// Scope is injected because the cloud claim (NULL/prefix region match) and
// the agent claim (hard org+region) gate rows differently.
func (s *serviceImpl) nextEligibleIn(
	ctx context.Context,
	tx bun.Tx,
	workerUID string,
	now time.Time,
	maxAhead time.Duration,
	scope func(*bun.SelectQuery) *bun.SelectQuery,
) (time.Duration, error) {
	var upcoming []*models.CheckJob

	query := tx.NewSelect().
		Model(&upcoming).
		Column("scheduled_at", "period").
		Where("scheduled_at > ?", now).
		Where("scheduled_at <= ?", now.Add(nextEligibleHorizon)).
		WhereGroup(" AND ", func(q *bun.SelectQuery) *bun.SelectQuery {
			return q.
				WhereOr("lease_expires_at IS NULL").
				WhereOr("lease_expires_at < ?", now)
		}).
		Order("scheduled_at ASC").
		Limit(nextEligibleScanLimit)

	// A job that sticks to another worker is not this worker's to wake up for.
	query = query.WhereGroup(" AND ", func(q *bun.SelectQuery) *bun.SelectQuery {
		return q.
			WhereOr("sticky_worker_uid IS NULL").
			WhereOr("sticky_worker_uid = ?", workerUID)
	})

	if err := scope(query).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, nil
		}

		return 0, err
	}

	var best time.Duration

	for _, job := range upcoming {
		if job.ScheduledAt == nil {
			continue
		}

		eligibleIn := job.ScheduledAt.Sub(now) - clampAhead(maxAhead, job.Period)
		if eligibleIn < minNextEligibleIn {
			eligibleIn = minNextEligibleIn
		}

		if best == 0 || eligibleIn < best {
			best = eligibleIn
		}
	}

	return best, nil
}

// selectAvailableJobs builds and executes the query to select available jobs
// in one lane. The lane filter matches the partial-index predicates of
// migration 009 (idx_check_jobs_claim_fast / _slow), so each lane's ordered
// scan stays index-backed.
//
// The claim-ahead window is bounded per job (spec 2026-07-05-08 D3): period
// is stored as a Postgres interval / SQLite text via timeutils.Duration, not
// a plain numeric column, so an exact per-row SQL comparison against
// min(maxAhead, period/2, 30s) would need dialect-specific interval
// arithmetic on both backends. Instead the SQL gate uses the coarser
// min(maxAhead, 30s) bound (tightening the historical flat 5-minute default
// for the common case on its own), and a Go-side post-filter immediately
// after Scan drops any row whose own tighter per-job clamp isn't satisfied
// yet — those rows were only SELECTed (and, on Postgres, row-locked for the
// transaction's duration by FOR UPDATE SKIP LOCKED) but are removed from the
// slice before the caller leases anything, so they are never claimed; the
// next poll picks them up once they're within their own window.
func (s *serviceImpl) selectAvailableJobs(
	ctx context.Context,
	tx bun.Tx,
	jobs *[]*models.CheckJob,
	workerUID string,
	region *string,
	lane uint8,
	limit int,
	maxAhead time.Duration,
	now time.Time,
	isPostgres bool,
) error {
	coarseAhead := maxAhead
	if coarseAhead > maxClaimAheadFloor {
		coarseAhead = maxClaimAheadFloor
	}

	query := tx.NewSelect().
		Model(jobs).
		// Cost-aware, plan-weighted claim (spec 2026-06-30-09 D2/Option A, gate
		// restored by spec 2026-07-01-02 D3): the eligibility gate is the real
		// scheduled_at — a due job is claimable immediately, no matter what its
		// stored effective_scheduled_at says — while the ordering key is
		// effective_scheduled_at (scheduled_at + bounded cost offset −
		// tier_credit), so deprioritization decides who wins a contended slot but
		// can never strand a job. The offset is clamped to MaxDeprioritizeOffset
		// (30s ≪ maxAhead), so no second gate on the effective time is needed.
		// The same ordering is what rotates a rate-limited org's deficit: a job
		// deferred by the per-org cap keeps its old effective_scheduled_at (see
		// DeferLeaseRateLimited) and so outranks its on-time siblings here.
		// scheduled_at is also what the Go runner sleeps until, so a job claimed
		// within the maxAhead window still fires on schedule. WFQ ordering
		// applies within the lane; the lane split itself is hard isolation
		// layered on top (spec 2026-07-01-03 D1).
		Where("lane = ?", lane).
		Where("scheduled_at <= ?", now.Add(coarseAhead)).
		WhereGroup(" AND ", func(q *bun.SelectQuery) *bun.SelectQuery {
			return q.
				WhereOr("lease_expires_at IS NULL").
				WhereOr("lease_expires_at < ?", now)
		}).
		OrderExpr("effective_scheduled_at ASC").
		Limit(limit)

	query = stickyScope(query, workerUID, now, s.leaseMargin)
	query = applyCloudRegionScope(ctx, query, region)

	// PostgreSQL: Use FOR UPDATE SKIP LOCKED for efficient row-level locking
	if isPostgres {
		query = query.For("UPDATE SKIP LOCKED")
	}

	if err := query.Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil // No jobs available
		}
		return err
	}

	// Per-job clamp (D3): drop any row whose own bound (min(maxAhead,
	// period/2, 30s)) is tighter than the coarse SQL gate just applied.
	filtered := (*jobs)[:0]

	for _, job := range *jobs {
		window := clampAhead(maxAhead, job.Period)
		if job.ScheduledAt == nil || !job.ScheduledAt.After(now.Add(window)) {
			filtered = append(filtered, job)
		}
	}

	*jobs = filtered

	return nil
}

// updateJobsWithLease updates each job with lease information.
func (s *serviceImpl) updateJobsWithLease(
	ctx context.Context,
	tx bun.Tx,
	jobs []*models.CheckJob,
	workerUID string,
	now time.Time,
	isPostgres bool,
) error {
	for _, job := range jobs {
		if err := s.updateSingleJobLease(ctx, tx, job, workerUID, now, isPostgres); err != nil {
			return err
		}
	}

	return nil
}

// updateSingleJobLease updates a single job with lease information.
func (s *serviceImpl) updateSingleJobLease(
	ctx context.Context,
	tx bun.Tx,
	job *models.CheckJob,
	workerUID string,
	now time.Time,
	isPostgres bool,
) error {
	// Lease expiration: max(scheduled_at, now) + max(period, timeout) +
	// margin (spec 2026-11-11-06). The clock is read per row, not at the
	// start of the claim: on a slow database link the claim transaction
	// itself costs one round-trip per job, and that time must not come out
	// of the lease.
	claimedAt := time.Now()
	latest := *job.ScheduledAt
	if claimedAt.After(latest) {
		latest = claimedAt
	}
	leaseExpiresAt := latest.Add(LeaseDuration(job, s.checkTimeout, s.leaseMargin))

	// Update the job
	leaseToken := uuid.NewString()
	update := tx.NewUpdate().
		Model((*models.CheckJob)(nil)).
		Set("lease_worker_uid = ?", workerUID).
		Set("lease_token = ?", leaseToken).
		Set("lease_expires_at = ?", leaseExpiresAt).
		Set("lease_starts = lease_starts + 1").
		Set("updated_at = ?", now).
		Where("uid = ?", job.UID)

	// A pending "Capture now" request (spec 2026-09-25-34) is CONSUMED by this
	// claim: it moves to capture_claimed_at (the request THIS lease carries,
	// which the result submission checks before honoring an OnDemand marker)
	// in the same transaction as the lease, while `job` keeps the value it was
	// selected with — that in-memory copy is what tells the worker to force the
	// capture. Only touched when the selected row carried one, so a request
	// that lands between the select and this update on an unflagged row
	// survives for the next claim. SET reads the pre-update value on both
	// engines, so the move is one statement.
	//
	// A claim WITHOUT a pending request clears capture_claimed_at: a value left
	// behind by a lease that ended without a release (worker crash, lease
	// expiry) must never let this new run's onDemand marker be honored.
	if job.CaptureRequestedAt != nil {
		update = update.
			Set("capture_claimed_at = capture_requested_at").
			Set("capture_requested_at = NULL")
	} else {
		update = update.Set("capture_claimed_at = NULL")
	}

	// A claim that starts a fresh run answers any parked run request (spec
	// 2026-10-12-05): it is left over from a lease that ended without a
	// release (worker crash, lease expiry), and that run's release would
	// otherwise schedule one more run for it. A slice that continues a
	// multi-step run keeps it: the run started before the request.
	if job.StepRunUID == nil {
		update = update.Set("run_requested_at = NULL")
	}

	result, err := update.Exec(ctx)
	if err != nil {
		return fmt.Errorf("failed to update check job %s: %w", job.UID, err)
	}

	// For SQLite: Verify the update succeeded (optimistic locking)
	if !isPostgres {
		rows, err := result.RowsAffected()
		if err != nil {
			return err
		}

		if rows == 0 {
			// Job was claimed by another runner, return error to trigger retry
			return sql.ErrNoRows
		}
	}

	// Update the job object with new lease info for return
	job.LeaseWorkerUID = &workerUID
	job.LeaseExpiresAt = &leaseExpiresAt
	job.LeaseToken = &leaseToken
	job.ClaimedAt = &claimedAt
	job.LeaseStarts++
	job.UpdatedAt = now

	// The in-memory copy matches the row: this lease carries a request only
	// if the claim consumed one.
	job.CaptureClaimedAt = job.CaptureRequestedAt

	if job.StepRunUID == nil {
		job.RunRequestedAt = nil
	}

	return nil
}

// stickyClaim is what a claim needs to honor sticky jobs: who claims, and how
// long past scheduled_at a sticky job waits for its holder.
type stickyClaim struct {
	workerUID string
	margin    time.Duration
}

// stickyScope keeps a claim away from the jobs that stick to another worker
// (spec 2026-12-13-07). The job of a broker check sticks to the worker that
// holds its kept connection: any other worker may take it only once it is
// margin past due, which is what a dead or saturated holder looks like. A job
// with no sticky worker (every other job) passes on the first branch.
func stickyScope(query *bun.SelectQuery, workerUID string, now time.Time, margin time.Duration) *bun.SelectQuery {
	return query.WhereGroup(" AND ", func(q *bun.SelectQuery) *bun.SelectQuery {
		return q.
			WhereOr("sticky_worker_uid IS NULL").
			WhereOr("sticky_worker_uid = ?", workerUID).
			WhereOr("scheduled_at < ?", now.Add(-margin))
	})
}

// SetStickyWorker makes the job stick to stickyWorkerUID, or frees it when
// stickyWorkerUID is nil. Only the worker that holds the lease may change it.
func (s *serviceImpl) SetStickyWorker(
	ctx context.Context, lease Lease, stickyWorkerUID *string,
) error {
	_, err := lease.owned(s.db.NewUpdate().
		Model((*models.CheckJob)(nil)).
		Set("sticky_worker_uid = ?", stickyWorkerUID)).
		Exec(ctx)
	if err != nil {
		return fmt.Errorf("failed to set the sticky worker: %w", err)
	}

	return nil
}

// ClearStickyWorker frees every job that sticks to workerUID and returns how
// many, so that a worker that stops hands its broker checks over at once.
func (s *serviceImpl) ClearStickyWorker(ctx context.Context, workerUID string) (int, error) {
	result, err := s.db.NewUpdate().
		Model((*models.CheckJob)(nil)).
		Set("sticky_worker_uid = NULL").
		Where("sticky_worker_uid = ?", workerUID).
		Exec(ctx)
	if err != nil {
		return 0, fmt.Errorf("failed to clear the sticky worker: %w", err)
	}

	rows, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("failed to get rows affected: %w", err)
	}

	return int(rows), nil
}

// ReleaseLease releases the lease and reschedules the job.
// Resets lease_starts to 0 since the attempt is over.
//
// This variant does not touch cost_ewma_ms; it keeps effective_scheduled_at in
// step with the new schedule by anchoring it to nextScheduledAt (no cost sample
// to apply). Used by the stuck-job reaper, dispatch-time error results, and
// remote backends that have no fresh duration to fold in.
//
// NOT the rate-limit deferral — that path is DeferLeaseRateLimited, which keeps
// the ordering key where it was so the deficit rotates (spec 2026-08-26-02).
func (s *serviceImpl) ReleaseLease(
	ctx context.Context,
	lease Lease,
	nextScheduledAt time.Time,
) error {
	now := time.Now()
	update := s.db.NewUpdate().
		Model((*models.CheckJob)(nil)).
		Set("lease_worker_uid = NULL").
		Set("lease_expires_at = NULL").
		Set("lease_token = NULL").
		Set("lease_starts = 0"). // Reset since the attempt is over
		Set(pendingRequestOr("scheduled_at"), nextScheduledAt).
		// Re-anchor the ordering key to the new schedule so a released job does
		// not keep an effective deadline from a stale (earlier) schedule. The
		// cost offset is reapplied on the next post-exec write.
		Set(pendingRequestOr("effective_scheduled_at"), nextScheduledAt).
		// The run this lease carried is over: its request is spent.
		Set("capture_claimed_at = NULL").
		// A run request parked under this lease is now honored by the due
		// time above (spec 2026-10-12-05).
		Set("run_requested_at = NULL").
		Set("updated_at = ?", now)

	return s.execRelease(ctx, lease, update)
}

// DeferLeaseRateLimited releases the lease of a rate-limited job WITHOUT
// re-anchoring effective_scheduled_at (spec 2026-08-26-02).
//
// It is ReleaseLease minus one `Set`, and that omission is the entire
// anti-starvation fix. Because the claim orders by effective_scheduled_at ASC,
// a deferred job that keeps its missed tick as the ordering key grows more
// overdue with every window it loses, and therefore sorts ahead of its on-time
// org siblings the next time the org's token bucket has room. Under a
// permanently over-cap org the deficit rotates across all its checks instead of
// landing on the same UID-hash-phase losers forever (the production pathology:
// a 1-minute check with zero results for 7.5 hours while its org ran at rate).
//
// scheduled_at still advances to the next aligned tick, so the claim predicate
// (`scheduled_at <= now + ahead`) keeps a deferred job out of the window it was
// just turned away from — no busy loop, no thundering re-claim.
//
// cost_ewma_ms / delay_ewma_ms / lane are left untouched: no probe ran, so
// there is no sample to fold in, and the delay EWMA is telemetry that must not
// be reset by a deferral.
func (s *serviceImpl) DeferLeaseRateLimited(
	ctx context.Context,
	lease Lease,
	nextScheduledAt time.Time,
) error {
	update := s.db.NewUpdate().
		Model((*models.CheckJob)(nil)).
		Set("lease_worker_uid = NULL").
		Set("lease_expires_at = NULL").
		Set("lease_token = NULL").
		Set("lease_starts = 0"). // The probe never started; don't count it as a crash
		// A run request parked under this lease makes the job due at it, like
		// every other release (spec 2026-10-12-05).
		Set("scheduled_at = COALESCE(run_requested_at, ?)", nextScheduledAt).
		Set("run_requested_at = NULL").
		// The probe never ran, so a "Capture now" request this lease carried
		// goes back to pending instead of being lost (spec 2026-09-25-34).
		Set("capture_requested_at = COALESCE(capture_requested_at, capture_claimed_at)").
		Set("capture_claimed_at = NULL").
		// effective_scheduled_at is deliberately NOT set here. See the doc above.
		Set("updated_at = ?", time.Now())

	return s.execRelease(ctx, lease, update)
}

// ReleaseWorkerLeases frees the leases a previous process of workerUID left
// behind (spec 2026-11-14-03). See the interface for the column rules.
func (s *serviceImpl) ReleaseWorkerLeases(
	ctx context.Context,
	workerUID string,
	claimedBefore time.Time,
) (int, error) {
	return releaseWorkerLeases(ctx, s.db, workerUID, claimedBefore)
}

func releaseWorkerLeases(ctx context.Context, idb bun.IDB, workerUID string, claimedBefore time.Time) (int, error) {
	result, err := idb.NewUpdate().
		Model((*models.CheckJob)(nil)).
		Set("lease_worker_uid = NULL").
		Set("lease_expires_at = NULL").
		Set("lease_token = NULL").
		// lease_starts is deliberately kept: see the interface doc.
		// scheduled_at / effective_scheduled_at are kept: the job is overdue,
		// so it is due right away. run_requested_at is kept: no probe ran.
		Set("capture_requested_at = COALESCE(capture_requested_at, capture_claimed_at)").
		Set("capture_claimed_at = NULL").
		Set("updated_at = ?", time.Now()).
		Where("lease_worker_uid = ?", workerUID).
		Where("updated_at < ?", claimedBefore).
		Exec(ctx)
	if err != nil {
		return 0, fmt.Errorf("failed to release the worker's leases: %w", err)
	}

	rows, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("failed to get rows affected: %w", err)
	}

	return int(rows), nil
}

// maxBootIDLen caps the boot ID a client may store. The agent sends a UUID.
const maxBootIDLen = 64

// ReleaseLeasesOnNewBoot records the agent's boot ID and frees its leases
// when the process changed (spec 2026-11-14-03).
func (s *serviceImpl) ReleaseLeasesOnNewBoot(ctx context.Context, workerUID string, bootID string) (int, error) {
	if bootID == "" || len(bootID) > maxBootIDLen {
		return 0, nil
	}

	released := 0

	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		claimedBefore := time.Now()

		changed, err := tx.NewUpdate().
			Model((*models.Worker)(nil)).
			Set("boot_id = ?", bootID).
			Where("uid = ?", workerUID).
			Where("boot_id IS NOT NULL").
			Where("boot_id <> ?", bootID).
			Exec(ctx)
		if err != nil {
			return fmt.Errorf("failed to record the worker boot ID: %w", err)
		}

		rows, err := changed.RowsAffected()
		if err != nil {
			return fmt.Errorf("failed to get rows affected: %w", err)
		}

		if rows == 0 {
			// Same process, or the first boot ID this row ever saw.
			if _, firstErr := tx.NewUpdate().
				Model((*models.Worker)(nil)).
				Set("boot_id = ?", bootID).
				Where("uid = ?", workerUID).
				Where("boot_id IS NULL").
				Exec(ctx); firstErr != nil {
				return fmt.Errorf("failed to record the worker boot ID: %w", firstErr)
			}

			return nil
		}

		released, err = releaseWorkerLeases(ctx, tx, workerUID, claimedBefore)

		return err
	})
	if err != nil {
		return 0, err
	}

	return released, nil
}

// ReleaseLeaseWithSchedulingState releases the lease and folds the post-exec
// cost and delay signals — plus the hysteresis-classified lane (spec
// 2026-07-01-03 D2) — into the same UPDATE (spec 2026-06-30-09).
func (s *serviceImpl) ReleaseLeaseWithSchedulingState(
	ctx context.Context,
	lease Lease,
	nextScheduledAt time.Time,
	costEWMAMs float64,
	delayEWMAMs float64,
	effectiveScheduledAt time.Time,
	lane uint8,
) error {
	now := time.Now()
	update := s.db.NewUpdate().
		Model((*models.CheckJob)(nil)).
		Set("lease_worker_uid = NULL").
		Set("lease_expires_at = NULL").
		Set("lease_token = NULL").
		Set("lease_starts = 0"). // Reset since job completed
		Set(pendingRequestOr("scheduled_at"), nextScheduledAt).
		Set("cost_ewma_ms = ?", costEWMAMs).
		Set("delay_ewma_ms = ?", delayEWMAMs).
		Set(pendingRequestOr("effective_scheduled_at"), effectiveScheduledAt).
		Set("capture_claimed_at = NULL").
		Set("run_requested_at = NULL").
		Set("lane = ?", lane).
		Set("updated_at = ?", now)

	return s.execRelease(ctx, lease, update)
}

// pendingRequestOr builds a release `SET` for a schedule column that keeps a
// pending request due: a "Capture now" request (spec 2026-09-25-34) or a run
// request parked while the job was leased (run_requested_at, spec
// 2026-10-12-05). The request may have landed while this job was leased —
// claim-ahead parks a lease up to 30 s before the tick, and a run can last
// longer than that — and without this the release would push it a whole period
// out. A pending request schedules the job AT THE REQUEST TIME, which is in
// the past and therefore due at once. Binds one argument, the normal value.
//
// The columns come first so they give the COALESCE its type on both engines:
// a bound literal alone would make Postgres resolve it as text and refuse to
// assign it to a timestamptz column. The SET list reads the pre-update row, so
// clearing run_requested_at in the same statement is safe.
func pendingRequestOr(column string) string {
	return column + " = COALESCE(capture_requested_at, run_requested_at, ?)"
}

// execRelease runs a release UPDATE, limited to the job the lease still holds.
// When it no longer does, the error says why: ErrJobGone when the row was
// deleted, ErrJobReclaimedBySelf when the same worker claimed the job again,
// ErrJobClaimedByAnother otherwise.
func (s *serviceImpl) execRelease(ctx context.Context, lease Lease, update *bun.UpdateQuery) error {
	result, err := lease.owned(update).Exec(ctx)
	if err != nil {
		return fmt.Errorf("failed to release lease: %w", err)
	}

	rows, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to get rows affected: %w", err)
	}

	if rows > 0 {
		return nil
	}

	var current models.CheckJob

	err = s.db.NewSelect().
		Model(&current).
		Column("lease_worker_uid", "sticky_worker_uid").
		Where("uid = ?", lease.JobUID).
		Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrJobGone
	}

	if err != nil {
		return fmt.Errorf("failed to check the released job: %w", err)
	}

	// The newer run may be over already: a broker check's job then still sticks
	// to the worker that ran it.
	holder := current.LeaseWorkerUID
	if holder == nil {
		holder = current.StickyWorkerUID
	}

	if holder != nil && *holder == lease.WorkerUID {
		return fmt.Errorf("no rows updated: %w", ErrJobReclaimedBySelf)
	}

	return fmt.Errorf("no rows updated: %w", ErrJobClaimedByAnother)
}
