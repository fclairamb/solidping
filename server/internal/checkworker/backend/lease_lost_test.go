package backend_test

import (
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkworker/checkjobsvc"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/prommetrics"
)

// TestSubmitResultCountsLostLease wires spec 2026-11-11-06 end to end on the
// in-process path: a run whose lease expired and was re-claimed by a peer
// still stores its result, its release fails with ErrJobClaimedByAnother, and
// the loss is counted for the result's region and logged as a WARN.
//
//nolint:paralleltest // captureDefaultLogs swaps the process-global logger
func TestSubmitResultCountsLostLease(t *testing.T) {
	logs := captureDefaultLogs(t)
	be, _, dbSvc, ctx := newDirectBackend(t)

	org := newOrg(t, ctx, dbSvc, "lease-lost")
	check := seedJob(t, ctx, dbSvc, org, "lease-lost", publicOnly(), "")
	workerA := registerWorker(ctx, t, dbSvc, "wk-lease-a")
	workerB := registerWorker(ctx, t, dbSvc, "wk-lease-b")

	job := claimOne(ctx, t, be, workerA, check.UID)
	require.NotNil(t, job)
	require.NotNil(t, job.ClaimedAt)

	// The run outlives the lease and the peer re-claims the job.
	_, err := dbSvc.DB().NewUpdate().
		Model((*models.CheckJob)(nil)).
		Set("lease_expires_at = ?", time.Now().Add(-time.Second)).
		Where("uid = ?", job.UID).
		Exec(ctx)
	require.NoError(t, err)
	require.NotNil(t, claimOne(ctx, t, be, workerB, check.UID))

	region := "lease-lost-region"
	before := testutil.ToFloat64(prommetrics.CheckLeaseLost.WithLabelValues(region))

	req := submitReq()
	req.Region = &region

	err = be.SubmitResult(ctx, job, workerA, req)
	require.ErrorIs(t, err, checkjobsvc.ErrJobClaimedByAnother)

	require.InDelta(t, 1.0, testutil.ToFloat64(prommetrics.CheckLeaseLost.WithLabelValues(region))-before, 0)
	require.Contains(t, logs.String(), "Check lease lost")
	require.Contains(t, logs.String(), "missed_by=")
}

// TestLateResultOfTheSameWorker: a run that outlived its lease, while its own
// worker claimed the job again, stores its result and what its broker connection
// heard, and leaves the newer run's lease alone.
//
//nolint:paralleltest // captureDefaultLogs swaps the process-global logger
func TestLateResultOfTheSameWorker(t *testing.T) {
	logs := captureDefaultLogs(t)
	be, _, dbSvc, ctx := newDirectBackend(t)
	r := require.New(t)

	org := newOrg(t, ctx, dbSvc, "late-result")
	workerUID := registerWorker(ctx, t, dbSvc, "wk-late")
	broker := seedBrokerCheck(t, ctx, dbSvc, org, "plant-broker", true)
	heard := seedListenCheck(t, ctx, dbSvc, org, "line-1", broker.UID, "plant/line1/#")

	first := claimOne(ctx, t, be, workerUID, broker.UID)
	r.NotNil(first)

	expired := time.Now().Add(-time.Second)
	first.LeaseExpiresAt = &expired
	_, err := dbSvc.DB().NewUpdate().
		Model((*models.CheckJob)(nil)).
		Set("lease_expires_at = ?", expired).
		Where("uid = ?", first.UID).
		Exec(ctx)
	r.NoError(err)

	second := claimOne(ctx, t, be, workerUID, broker.UID)
	r.NotNil(second)

	req := submitReq()
	req.KeepsConnection = true
	req.Signals = []checkerdef.BrokerSignal{{
		CheckUID: heard.UID, ReceivedAt: time.Now(), Status: checkerdef.StatusUp, Messages: 1,
	}}
	r.ErrorIs(be.SubmitResult(ctx, first, workerUID, req), checkjobsvc.ErrJobReclaimedBySelf)

	stored, err := dbSvc.DB().NewSelect().Model((*models.Result)(nil)).
		Where("check_uid = ?", broker.UID).
		Where("worker_uid = ?", workerUID).
		Count(ctx)
	r.NoError(err)
	r.Equal(1, stored, "the late result is stored")

	signals, err := be.LastSignals(ctx, org.UID, []string{heard.UID})
	r.NoError(err)
	r.Contains(signals, heard.UID, "both runs share the connection: its messages are not lost")

	row, err := dbSvc.GetCheckJobByUID(ctx, first.UID)
	r.NoError(err)
	r.Equal(second.LeaseToken, row.LeaseToken)
	r.Equal(workerUID, *row.LeaseWorkerUID)

	r.Equal(1, strings.Count(logs.String(), "Check lease lost"))
	r.NotContains(logs.String(), "missed_by=-")

	r.NoError(be.SubmitResult(ctx, second, workerUID, submitReq()), "the newer run releases its own lease")
}
