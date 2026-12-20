package review

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkworker/scheduling"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// Options tunes a review run.
type Options struct {
	// Apply writes the planned moves; false is a dry run.
	Apply bool
	// PeakRatio and MaxMovesPercent: see Params and MaxMovesFor.
	PeakRatio       float64
	MaxMovesPercent float64
	// Cooldown keeps a recently moved check where it is.
	Cooldown time.Duration
	// LiveWithin is how recent a worker's heartbeat must be to count.
	LiveWithin time.Duration
}

// Report is what one review run found and did.
type Report struct {
	At time.Time `json:"at"`
	// Checks and MovableChecks count the checks reviewed.
	Checks        int  `json:"checks"`
	MovableChecks int  `json:"movableChecks"`
	Plan          Plan `json:"spread"`
	// Applied is how many moves were written (0 on a dry run).
	Applied int `json:"applied"`
	// Rescheduled counts the jobs whose next run moved with their check; the
	// others pick up the new phase at their next release.
	Rescheduled int            `json:"rescheduled"`
	DryRun      bool           `json:"dryRun"`
	Sizing      []RegionSizing `json:"sizing"`
}

// Run reviews every enabled check of the deployment: it plans the spread,
// writes it unless opts.Apply is false, then sizes each region against the
// spread profile.
func Run(ctx context.Context, idb *bun.DB, now time.Time, opts Options) (*Report, error) {
	opts = withDefaults(opts)

	checks, jobs, err := loadChecks(ctx, idb)
	if err != nil {
		return nil, err
	}

	inputs := Inputs(checks, jobs, now, opts.Cooldown)

	movable := 0

	for i := range inputs {
		if inputs[i].Movable {
			movable++
		}
	}

	plan := Spread(inputs, Params{
		PeakRatio: opts.PeakRatio,
		MaxMoves:  MaxMovesFor(movable, opts.MaxMovesPercent),
	})

	report := &Report{
		At:            now,
		Checks:        len(inputs),
		MovableChecks: movable,
		Plan:          plan,
		DryRun:        !opts.Apply,
	}

	if opts.Apply && len(plan.Moves) > 0 {
		byUID := make(map[string]*models.Check, len(checks))
		for _, check := range checks {
			byUID[check.UID] = check
		}

		for mi := range plan.Moves {
			move := &plan.Moves[mi]
			rescheduled, moveErr := applyMove(ctx, idb, byUID[move.CheckUID], jobs[move.CheckUID], move.To, now)
			if moveErr != nil {
				return report, moveErr
			}

			report.Applied++
			report.Rescheduled += rescheduled
		}
	}

	workers, err := loadWorkers(ctx, idb, now.Add(-opts.LiveWithin))
	if err != nil {
		return report, err
	}

	report.Sizing = Size(inputs, plan.Profiles, plan.SlowProfiles, workers)

	if err := nameOrganizations(ctx, idb, report.Sizing); err != nil {
		return report, err
	}

	return report, nil
}

func withDefaults(opts Options) Options {
	if opts.PeakRatio <= 1 {
		opts.PeakRatio = DefaultPeakRatio
	}

	if opts.MaxMovesPercent <= 0 {
		opts.MaxMovesPercent = DefaultMaxMovesPercent
	}

	if opts.Cooldown <= 0 {
		opts.Cooldown = DefaultCooldown
	}

	if opts.LiveWithin <= 0 {
		opts.LiveWithin = 10 * time.Minute
	}

	return opts
}

// loadChecks reads the enabled checks and their jobs, keyed by check UID.
func loadChecks(ctx context.Context, idb bun.IDB) ([]*models.Check, map[string][]*models.CheckJob, error) {
	var checks []*models.Check

	err := idb.NewSelect().
		Model(&checks).
		Column("uid", "type", "period", "regions", "region_spread", "phase_offset_seconds", "phase_offset_moved_at").
		Where("deleted_at IS NULL").
		Where("enabled = ?", true).
		Scan(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("load checks: %w", err)
	}

	var rows []*models.CheckJob

	err = idb.NewSelect().
		Model(&rows).
		Column("uid", "organization_uid", "check_uid", "region", "period", "lane", "cost_ewma_ms", "delay_ewma_ms",
			"scheduled_at", "effective_scheduled_at", "lease_worker_uid").
		Scan(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("load check jobs: %w", err)
	}

	jobs := make(map[string][]*models.CheckJob, len(checks))
	for _, j := range rows {
		jobs[j.CheckUID] = append(jobs[j.CheckUID], j)
	}

	return checks, jobs, nil
}

// Inputs turns checks and their jobs into review inputs. A job's phase is
// derived from its check exactly as the worker derives it, so the profile is
// the schedule the workers follow.
func Inputs(
	checks []*models.Check, jobs map[string][]*models.CheckJob, now time.Time, cooldown time.Duration,
) []CheckInput {
	out := make([]CheckInput, 0, len(checks))

	for _, check := range checks {
		period := time.Duration(check.Period)
		periodSeconds := int(period / time.Second)

		// A passive check is evaluated by the jobs node, not run by a
		// runner: it is no load for any region.
		if periodSeconds <= 0 || len(jobs[check.UID]) == 0 || checkerdef.CheckType(check.Type).IsPassive() {
			continue
		}

		spread := scheduling.RegionSpread(period, len(check.Regions), check.RegionSpreadDuration())
		input := CheckInput{
			UID:           check.UID,
			PeriodSeconds: periodSeconds,
			Jitter:        int(scheduling.PhaseJitter(check.UID, period, check.PhaseOffsetDuration()) / time.Second),
			MovedAt:       check.PhaseOffsetMovedAt,
			Movable:       movable(check, jobs[check.UID], now, cooldown),
		}

		for _, job := range jobs[check.UID] {
			if job.Lane == scheduling.LaneBulk {
				continue
			}

			region := ""
			if job.Region != nil {
				region = *job.Region
			}

			idx := scheduling.RegionIndex(job.Region, check.Regions)
			input.Jobs = append(input.Jobs, JobInput{
				Region:  RegionKey(job.OrganizationUID, region),
				Shift:   int(time.Duration(idx) * spread / time.Second),
				CostMs:  job.CostEWMAMs,
				DelayMs: job.DelayEWMAMs,
				Slow:    job.Lane == scheduling.LaneSlow,
			})
		}

		if len(input.Jobs) > 0 {
			out = append(out, input)
		}
	}

	return out
}

// movable says whether the review may move the check (spec 2026-12-08-01,
// "Excluded").
func movable(check *models.Check, jobs []*models.CheckJob, now time.Time, cooldown time.Duration) bool {
	if checkerdef.CheckType(check.Type).IsPassive() || checkerdef.CheckType(check.Type).IsMultiStep() {
		return false
	}

	periodSeconds := int(time.Duration(check.Period) / time.Second)
	if periodSeconds < MinMovablePeriodSeconds || MaxShift(periodSeconds) == 0 {
		return false
	}

	if check.PhaseOffsetMovedAt != nil && now.Sub(*check.PhaseOffsetMovedAt) < cooldown {
		return false
	}

	for _, job := range jobs {
		if job.Lane == scheduling.LaneBulk {
			return false
		}
	}

	return true
}

// applyMove pins the check's new phase and moves the next run of each of its
// idle jobs onto it. A job that is leased (running, or parked waiting for its
// run) is left alone: its release computes the next run from the new phase.
// A job whose next run would come more than period + MaxShift after its last
// one keeps its scheduled_at for this cycle, so a move never skips a run. The
// update is guarded on the lease alone: a worker that claims the job in
// between wins, and its release lands on the new phase anyway.
func applyMove(
	ctx context.Context, idb *bun.DB, check *models.Check, jobs []*models.CheckJob, offset int, now time.Time,
) (int, error) {
	if check == nil {
		return 0, nil
	}

	check.PhaseOffsetSeconds = &offset
	check.PhaseOffsetMovedAt = &now

	rescheduled := 0

	err := idb.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		_, err := tx.NewUpdate().
			Model((*models.Check)(nil)).
			Set("phase_offset_seconds = ?", offset).
			Set("phase_offset_moved_at = ?", now).
			Where("uid = ?", check.UID).
			Exec(ctx)
		if err != nil {
			return fmt.Errorf("pin phase of check %s: %w", check.UID, err)
		}

		for _, job := range jobs {
			moved, err := rescheduleJob(ctx, tx, check, job, now)
			if err != nil {
				return err
			}

			if moved {
				rescheduled++
			}
		}

		return nil
	})

	return rescheduled, err
}

func rescheduleJob(
	ctx context.Context, tx bun.Tx, check *models.Check, job *models.CheckJob, now time.Time,
) (bool, error) {
	if job.LeaseWorkerUID != nil || job.ScheduledAt == nil || job.Lane == scheduling.LaneBulk {
		return false, nil
	}

	period := time.Duration(check.Period)
	jobPeriod := time.Duration(job.Period)
	spread := scheduling.RegionSpread(period, len(check.Regions), check.RegionSpreadDuration())
	next := scheduling.NextAlignedOffset(
		now, period, jobPeriod, check.UID, check.PhaseOffsetDuration(), job.Region, check.Regions, spread,
	)

	current := *job.ScheduledAt
	lastRun := current.Add(-jobPeriod)
	window := time.Duration(MaxShift(int(jobPeriod/time.Second))) * time.Second

	if next.Sub(lastRun) > jobPeriod+window || next.Equal(current) {
		return false, nil
	}

	query := tx.NewUpdate().
		Model((*models.CheckJob)(nil)).
		Set("scheduled_at = ?", next).
		Where("uid = ?", job.UID).
		Where("lease_worker_uid IS NULL")

	if job.EffectiveScheduledAt != nil {
		query = query.Set("effective_scheduled_at = ?", job.EffectiveScheduledAt.Add(next.Sub(current)))
	} else {
		query = query.Set("effective_scheduled_at = ?", next)
	}

	res, err := query.Exec(ctx)
	if err != nil {
		return false, fmt.Errorf("reschedule job %s: %w", job.UID, err)
	}

	n, _ := res.RowsAffected()

	return n > 0, nil
}

// loadWorkers reads the workers seen since the given instant. An agent's row
// carries no region for an org agent (the workers.region constraint refuses
// the private `@` prefix), so an agent's row takes the region of its agent.
func loadWorkers(ctx context.Context, idb bun.IDB, since time.Time) ([]WorkerCapacity, error) {
	var rows []*models.Worker

	err := idb.NewSelect().
		Model(&rows).
		Column("uid", "slug", "region", "pool_size", "fast_lane_reserved", "max_pool_hint").
		Where("deleted_at IS NULL").
		Where("last_active_at >= ?", since).
		Scan(ctx)
	if err != nil {
		return nil, fmt.Errorf("load workers: %w", err)
	}

	agentRegions, err := loadAgentRegions(ctx, idb)
	if err != nil {
		return nil, err
	}

	out := make([]WorkerCapacity, 0, len(rows))

	for _, worker := range rows {
		// A passive evaluator runs no check: it is not a region's capacity.
		if strings.HasPrefix(worker.Slug, models.PassiveWorkerSlugPrefix) {
			continue
		}

		region := ""
		if worker.Region != nil {
			region = *worker.Region
		}

		if agentRegion, ok := agentRegions[worker.Slug]; ok {
			region = agentRegion
		}

		out = append(out, WorkerCapacity{
			Region:           region,
			PoolSize:         worker.PoolSize,
			FastLaneReserved: worker.FastLaneReserved,
			MaxPoolHint:      worker.MaxPoolHint,
		})
	}

	return out, nil
}

// nameOrganizations fills the organization slug of each private region.
func nameOrganizations(ctx context.Context, idb bun.IDB, sizing []RegionSizing) error {
	var uids []string

	for i := range sizing {
		if sizing[i].OrganizationUID != "" {
			uids = append(uids, sizing[i].OrganizationUID)
		}
	}

	if len(uids) == 0 {
		return nil
	}

	var orgs []*models.Organization

	err := idb.NewSelect().Model(&orgs).Column("uid", "slug").Where("uid IN (?)", bun.List(uids)).Scan(ctx)
	if err != nil {
		return fmt.Errorf("load organizations: %w", err)
	}

	slugs := make(map[string]string, len(orgs))
	for _, org := range orgs {
		slugs[org.UID] = org.Slug
	}

	for i := range sizing {
		sizing[i].Organization = slugs[sizing[i].OrganizationUID]
	}

	return nil
}

// loadAgentRegions maps the workers slug of every agent to its region key.
func loadAgentRegions(ctx context.Context, idb bun.IDB) (map[string]string, error) {
	var rows []*models.Agent

	err := idb.NewSelect().
		Model(&rows).
		Column("uid", "organization_uid", "region").
		Where("deleted_at IS NULL").
		Scan(ctx)
	if err != nil {
		return nil, fmt.Errorf("load agents: %w", err)
	}

	out := make(map[string]string, len(rows))
	for _, agent := range rows {
		orgUID := ""
		if agent.OrganizationUID != nil {
			orgUID = *agent.OrganizationUID
		}

		out[agents.WorkerSlug(agent.UID)] = RegionKey(orgUID, agent.Region)
	}

	return out, nil
}
