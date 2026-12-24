package checkjobsvc_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/checkworker/checkjobsvc"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/postgres"
	"github.com/fclairamb/solidping/server/internal/testsupport"
	"github.com/fclairamb/solidping/server/internal/utils/timeutils"
)

// stickyStore is what the sticky-claim scenario needs from a database layer,
// so the same assertions run on SQLite and on PostgreSQL.
type stickyStore interface {
	DB() *bun.DB
	CreateOrganization(ctx context.Context, org *models.Organization) error
	CreateCheck(ctx context.Context, check *models.Check) error
	CreateCheckJob(ctx context.Context, job *models.CheckJob) error
}

const stickyTestMargin = 30 * time.Second

type stickyScenario struct {
	t       *testing.T
	ctx     context.Context //nolint:containedctx // test scenario, lives for one test
	store   stickyStore
	svc     checkjobsvc.Service
	org     *models.Organization
	private string
}

func newStickyScenario(ctx context.Context, t *testing.T, store stickyStore, prefix string) *stickyScenario {
	t.Helper()

	org := models.NewOrganization(prefix+"org", "Sticky Org")
	require.NoError(t, store.CreateOrganization(ctx, org))

	return &stickyScenario{
		t:       t,
		ctx:     ctx,
		store:   store,
		svc:     checkjobsvc.NewService(store.DB(), checkjobsvc.WithLeaseMargin(stickyTestMargin)),
		org:     org,
		private: "@" + prefix + "org/site",
	}
}

func (s *stickyScenario) worker(slug string) *models.Worker {
	s.t.Helper()

	worker := models.NewWorker(slug, slug)
	_, err := s.store.DB().NewInsert().Model(worker).Exec(s.ctx)
	require.NoError(s.t, err)

	return worker
}

// job creates a due job (overdue by `overdue`), in the given region, that
// sticks to stickyWorkerUID when it is not empty.
func (s *stickyScenario) job(
	slug string, overdue time.Duration, region *string, stickyWorkerUID string,
) *models.CheckJob {
	s.t.Helper()

	check := models.NewCheck(s.org.UID, slug, "mqtt")
	check.Enabled = false // no auto-created job
	require.NoError(s.t, s.store.CreateCheck(s.ctx, check))

	scheduledAt := time.Now().Add(-overdue)
	job := models.NewCheckJob(s.org.UID, check.UID, timeutils.Duration(time.Minute))
	job.Type = "mqtt"
	job.Region = region
	job.ScheduledAt = &scheduledAt
	job.EffectiveScheduledAt = &scheduledAt

	if stickyWorkerUID != "" {
		job.StickyWorkerUID = &stickyWorkerUID
	}

	require.NoError(s.t, s.store.CreateCheckJob(s.ctx, job))

	return job
}

func (s *stickyScenario) stickyOf(jobUID string) *string {
	s.t.Helper()

	var job models.CheckJob

	require.NoError(s.t, s.store.DB().NewSelect().Model(&job).Where("uid = ?", jobUID).Scan(s.ctx))

	return job.StickyWorkerUID
}

func claimedUIDs(jobs []*models.CheckJob) map[string]bool {
	out := make(map[string]bool, len(jobs))
	for _, job := range jobs {
		out[job.UID] = true
	}

	return out
}

// runStickyScenario is the sticky-claim contract of spec 2026-12-13-07: a job
// that sticks to a worker is claimed by that worker alone until it is one
// lease margin past due, on every claim path.
func runStickyScenario(ctx context.Context, t *testing.T, store stickyStore, prefix string) {
	t.Helper()

	scn := newStickyScenario(ctx, t, store, prefix)
	r := require.New(t)

	holder := scn.worker(prefix + "-holder")
	other := scn.worker(prefix + "-other")

	// ClaimJobs: the other worker gets the free job (positive control) and
	// not the sticky one that is only 5 s past due.
	freeJob := scn.job(prefix+"-free", 5*time.Second, nil, "")
	stickyFresh := scn.job(prefix+"-sticky-fresh", 5*time.Second, nil, holder.UID)

	jobs, _, err := scn.svc.ClaimJobs(ctx, other.UID, nil, 10, 10, time.Minute)
	r.NoError(err)

	claimed := claimedUIDs(jobs)
	r.True(claimed[freeJob.UID], "a job with no sticky worker is claimed as before")
	r.False(claimed[stickyFresh.UID], "a job that sticks to another worker is left to it")

	// ClaimJobsForCheck (the express path) honors it too.
	jobs, err = scn.svc.ClaimJobsForCheck(ctx, other.UID, nil, stickyFresh.CheckUID)
	r.NoError(err)
	r.Empty(jobs, "the express claim must not take a sticky job from its holder")

	// Its holder claims it.
	jobs, _, err = scn.svc.ClaimJobs(ctx, holder.UID, nil, 10, 10, time.Minute)
	r.NoError(err)
	r.True(claimedUIDs(jobs)[stickyFresh.UID], "the holder claims its sticky job")

	// Past scheduled_at + margin the holder is taken for dead: anyone claims.
	stickyLate := scn.job(prefix+"-sticky-late", stickyTestMargin+10*time.Second, nil, holder.UID)

	jobs, _, err = scn.svc.ClaimJobs(ctx, other.UID, nil, 10, 10, time.Minute)
	r.NoError(err)
	r.True(claimedUIDs(jobs)[stickyLate.UID], "a sticky job one margin past due is taken over")

	// ClaimJobsForAgent: same rule, in a private region.
	agentHolder := scn.worker(prefix + "-agent-holder")
	agentOther := scn.worker(prefix + "-agent-other")
	scope := checkjobsvc.AgentScope{OrgUID: scn.org.UID, Region: scn.private}

	agentFree := scn.job(prefix+"-agent-free", 5*time.Second, &scn.private, "")
	agentSticky := scn.job(prefix+"-agent-sticky", 5*time.Second, &scn.private, agentHolder.UID)

	jobs, _, err = scn.svc.ClaimJobsForAgent(ctx, agentOther.UID, scope, "", 10, time.Minute)
	r.NoError(err)

	claimed = claimedUIDs(jobs)
	r.True(claimed[agentFree.UID], "an agent claims a job with no sticky worker")
	r.False(claimed[agentSticky.UID], "an agent leaves a job that sticks to another one")

	jobs, _, err = scn.svc.ClaimJobsForAgent(ctx, agentHolder.UID, scope, "", 10, time.Minute)
	r.NoError(err)
	r.True(claimedUIDs(jobs)[agentSticky.UID], "the holding agent claims its sticky job")

	// SetStickyWorker: only the lease holder may change it.
	r.NoError(scn.svc.SetStickyWorker(ctx, leaseBy(freeJob.UID, holder.UID), &holder.UID))
	r.Nil(scn.stickyOf(freeJob.UID), "a worker that does not hold the lease cannot make a job stick")

	r.NoError(scn.svc.SetStickyWorker(ctx, leaseBy(freeJob.UID, other.UID), &other.UID))
	r.Equal(other.UID, *scn.stickyOf(freeJob.UID))

	r.NoError(scn.svc.SetStickyWorker(ctx, leaseBy(freeJob.UID, other.UID), nil))
	r.Nil(scn.stickyOf(freeJob.UID), "nil frees the job")

	// ClearStickyWorker frees every job of the worker, and only those.
	keptElsewhere := scn.job(prefix+"-kept-elsewhere", 0, nil, other.UID)

	cleared, err := scn.svc.ClearStickyWorker(ctx, holder.UID)
	r.NoError(err)
	r.Equal(2, cleared, "stickyFresh and stickyLate stuck to the holder")
	r.Nil(scn.stickyOf(stickyFresh.UID))
	r.Nil(scn.stickyOf(stickyLate.UID))
	r.Equal(other.UID, *scn.stickyOf(keptElsewhere.UID), "another worker's jobs keep their holder")
}

//nolint:paralleltest // the in-memory database is shared by the whole scenario
func TestStickyClaim(t *testing.T) {
	dbSvc, ctx := setupTestDB(t)
	defer func() { _ = dbSvc.Close() }()

	runStickyScenario(ctx, t, dbSvc, "sticky")
}

// TestStickyClaim_Postgres runs the same scenario on PostgreSQL, where the
// claim adds FOR UPDATE SKIP LOCKED. Skipped in -short mode.
func TestStickyClaim_Postgres(t *testing.T) {
	t.Parallel()

	if testing.Short() {
		t.Skip("skipping embedded-postgres test in -short mode")
	}

	ctx := t.Context()

	dbSvc, err := postgres.New(ctx, &postgres.Config{
		Embedded: true,
		Port:     15461,
		RunMode:  "test",
	})
	if err != nil {
		testsupport.PostgresUnavailable(t, err)
	}

	t.Cleanup(func() { _ = dbSvc.Close() })

	if initErr := dbSvc.Initialize(ctx); initErr != nil {
		testsupport.PostgresInitFailed(t, initErr)
	}

	runStickyScenario(ctx, t, dbSvc, "stickypg")
}
