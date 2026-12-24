package checkjobsvc_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkworker/checkjobsvc"
	"github.com/fclairamb/solidping/server/internal/checkworker/scheduling"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// TestAgentClaimCapsTheSlowLane: an agent that sends its slow-lane budget gets
// at most that many slow jobs, the rest of its claim in fast jobs, as an
// in-process worker does (spec 2026-07-01-03 D3). Without a budget (an older
// agent) the lanes mix as before.
//
//nolint:paralleltest // shares database state, like its siblings in this package
func TestAgentClaimCapsTheSlowLane(t *testing.T) {
	dbSvc, ctx := setupTestDB(t)
	defer func() { _ = dbSvc.Close() }()

	r := require.New(t)
	org := createTestOrg(t, ctx, dbSvc)
	svc := checkjobsvc.NewService(dbSvc.DB())
	region := "@office"

	worker, err := dbSvc.RegisterOrUpdateWorker(ctx, models.NewWorker("agent-"+uuid.NewString()[:8], "Agent"))
	r.NoError(err)

	slow := map[string]bool{}

	for i := range 6 {
		job := createTypedPrivateJob(ctx, t, dbSvc, org.UID, "http", region)
		// The slow jobs are due first: an uncapped claim takes them first.
		lane, due := scheduling.LaneFast, time.Now().Add(-time.Minute)
		if i < 3 {
			lane, due = scheduling.LaneSlow, time.Now().Add(-2*time.Minute)
			slow[job.UID] = true
		}

		_, err = dbSvc.DB().NewUpdate().Model((*models.CheckJob)(nil)).
			Set("lane = ?", lane).Set("scheduled_at = ?", due).Set("effective_scheduled_at = ?", due).
			Where("uid = ?", job.UID).Exec(ctx)
		r.NoError(err)
	}

	claim := func(slowLimit *int) (int, int) {
		scope := checkjobsvc.AgentScope{OrgUID: org.UID, Region: region, SlowLimit: slowLimit}

		jobs, _, claimErr := svc.ClaimJobsForAgent(ctx, worker.UID, scope, "", 4, 5*time.Minute)
		r.NoError(claimErr)

		slowN := 0

		for _, job := range jobs {
			if slow[job.UID] {
				slowN++
			}

			r.NoError(svc.ReleaseLease(ctx, leaseBy(job.UID, worker.UID), time.Now().Add(-3*time.Minute)))
		}

		return slowN, len(jobs) - slowN
	}

	slowN, fastN := claim(nil)
	r.Equal(3, slowN, "an older agent gets every due job, slow ones first by due time")
	r.Equal(1, fastN)

	slowN, fastN = claim(new(1))
	r.Equal(1, slowN, "the slow lane stops at the budget")
	r.Equal(3, fastN, "fast jobs fill the rest of the claim")

	slowN, fastN = claim(new(0))
	r.Zero(slowN, "no slow budget, no slow job")
	r.Equal(3, fastN, "every fast job due")
}
