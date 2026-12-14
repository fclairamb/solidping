package backend_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkworker/backend"
	"github.com/fclairamb/solidping/server/internal/checkworker/scheduling"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// Listening through a broker check (spec 2026-12-13-07), server side.

// seedBrokerCheck creates an `mqtt` check and makes its job due.
//
//nolint:revive // Test helper, context parameter order matches the file's convention.
func seedBrokerCheck(
	t *testing.T, ctx context.Context, dbSvc db.Service, org *models.Organization, slug string, share bool,
) *models.Check {
	t.Helper()

	check := models.NewCheck(org.UID, slug, string(checkerdef.CheckTypeMQTT))
	check.Config = models.JSONMap{"host": "broker.acme.com"}

	if share {
		check.Config[checkerdef.ShareConnectionConfigKey] = true
	}

	require.NoError(t, dbSvc.CreateCheck(ctx, check))
	makeJobDue(ctx, t, dbSvc, check.UID, time.Second)

	return check
}

// makeJobDue moves the job of a check to `ago` in the past, unleased.
func makeJobDue(ctx context.Context, t *testing.T, dbSvc db.Service, checkUID string, ago time.Duration) {
	t.Helper()

	due := time.Now().Add(-ago)

	_, err := dbSvc.DB().NewUpdate().
		Model((*models.CheckJob)(nil)).
		Set("scheduled_at = ?", due).
		Set("effective_scheduled_at = ?", due).
		Set("lane = ?", scheduling.LaneFast).
		Where("check_uid = ?", checkUID).
		Exec(ctx)
	require.NoError(t, err)
}

//nolint:revive // Test helper, context parameter order matches the file's convention.
func seedListenCheck(
	t *testing.T, ctx context.Context, dbSvc db.Service, org *models.Organization, slug, brokerUID, topic string,
) *models.Check {
	t.Helper()

	check := models.NewCheck(org.UID, slug, string(checkerdef.CheckTypeMQTTListen))
	check.Config = models.JSONMap{checkerdef.BrokerCheckUIDConfigKey: brokerUID, "topic": topic}
	require.NoError(t, dbSvc.CreateCheck(ctx, check))

	return check
}

func stickyWorkerOf(ctx context.Context, t *testing.T, dbSvc db.Service, checkUID string) *string {
	t.Helper()

	job := new(models.CheckJob)
	require.NoError(t, dbSvc.DB().NewSelect().Model(job).Where("check_uid = ?", checkUID).Scan(ctx))

	return job.StickyWorkerUID
}

// The claimed job of a broker check carries its enabled listening checks, and
// nothing else does.
func TestClaimAttachesBrokerListeners(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	be, _, dbSvc, ctx := newDirectBackend(t)
	org := newOrg(t, ctx, dbSvc, "broker-claim")
	workerUID := registerWorker(ctx, t, dbSvc, "broker-claim-w")

	broker := seedBrokerCheck(t, ctx, dbSvc, org, "plant-broker", true)
	plain := seedBrokerCheck(t, ctx, dbSvc, org, "plain-mqtt", false)

	heard := seedListenCheck(t, ctx, dbSvc, org, "line-1", broker.UID, "plant/line1/#")
	paused := seedListenCheck(t, ctx, dbSvc, org, "line-2", broker.UID, "plant/line2/#")
	off := false
	r.NoError(dbSvc.UpdateCheck(ctx, paused.UID, &models.CheckUpdate{Enabled: &off}))

	other := seedBrokerCheck(t, ctx, dbSvc, org, "other-broker", true)
	seedListenCheck(t, ctx, dbSvc, org, "elsewhere", other.UID, "elsewhere/#")

	jobs, _, err := be.ClaimJobs(ctx, workerUID, nil, 10, 10, time.Minute)
	r.NoError(err)

	byCheck := map[string]*models.CheckJob{}
	for _, job := range jobs {
		byCheck[job.CheckUID] = job
	}

	r.Contains(byCheck, broker.UID)
	r.True(byCheck[broker.UID].KeepsConnection)
	r.Len(byCheck[broker.UID].BrokerListeners, 1, "enabled checks of this broker check only")
	r.Equal(heard.UID, byCheck[broker.UID].BrokerListeners[0].CheckUID)
	r.Equal("plant/line1/#", byCheck[broker.UID].BrokerListeners[0].Config["topic"])

	r.Contains(byCheck, plain.UID)
	r.False(byCheck[plain.UID].KeepsConnection, "an mqtt check that does not share keeps nothing")
	r.Empty(byCheck[plain.UID].BrokerListeners)

	r.NotContains(byCheck, heard.UID, "a listening check is passive: no worker claims it")
}

// What the listening checks heard becomes signal rows, written like a
// heartbeat beat, and only for the checks of this broker check.
func TestSubmitResultRecordsBrokerSignals(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	be, _, dbSvc, ctx := newDirectBackend(t)
	org := newOrg(t, ctx, dbSvc, "broker-signals")
	workerUID := registerWorker(ctx, t, dbSvc, "broker-signals-w")

	broker := seedBrokerCheck(t, ctx, dbSvc, org, "plant-broker", true)
	other := seedBrokerCheck(t, ctx, dbSvc, org, "other-broker", true)
	heard := seedListenCheck(t, ctx, dbSvc, org, "line-1", broker.UID, "plant/line1/#")
	failing := seedListenCheck(t, ctx, dbSvc, org, "line-2", broker.UID, "plant/line2/#")
	foreign := seedListenCheck(t, ctx, dbSvc, org, "elsewhere", other.UID, "elsewhere/#")

	job := claimOne(ctx, t, be, workerUID, broker.UID)
	r.NotNil(job)

	receivedAt := time.Now().Add(-20 * time.Second).UTC().Truncate(time.Millisecond)

	req := submitReq()
	req.KeepsConnection = true
	req.Signals = []checkerdef.BrokerSignal{
		{
			CheckUID: heard.UID, ReceivedAt: receivedAt, Status: checkerdef.StatusUp, Messages: 12,
			Output: map[string]any{"messageTopic": "plant/line1/temp", "message": "21.5"},
		},
		{CheckUID: failing.UID, ReceivedAt: receivedAt, Status: checkerdef.StatusDown, Messages: 1},
		// A run cannot speak for a check that listens through another check.
		{CheckUID: foreign.UID, ReceivedAt: receivedAt, Status: checkerdef.StatusUp, Messages: 1},
		{CheckUID: "no-such-check", ReceivedAt: receivedAt, Status: checkerdef.StatusUp, Messages: 1},
	}

	r.NoError(be.SubmitResult(ctx, job, workerUID, req))

	signals, err := be.LastSignals(ctx, org.UID, []string{heard.UID, failing.UID, foreign.UID})
	r.NoError(err)

	r.Contains(signals, heard.UID)
	row := signals[heard.UID]
	r.Nil(row.WorkerUID, "no worker on the row: that is what makes it a signal")
	r.Equal(int(checkerdef.StatusUp), *row.Status)
	r.Equal("plant/line1/temp", row.Output["messageTopic"])
	r.Equal("21.5", row.Output["message"])
	r.EqualValues(12, row.Output[checkerdef.OutputKeyMessagesSinceLastSignal])

	stored, ok := row.Output[checkerdef.OutputKeyReceivedAt].(string)
	r.True(ok)

	parsed, err := time.Parse(time.RFC3339Nano, stored)
	r.NoError(err)
	r.True(parsed.Equal(receivedAt), "the row keeps when the message arrived")

	r.Contains(signals, failing.UID)
	r.Equal(int(checkerdef.StatusDown), *signals[failing.UID].Status)

	r.NotContains(signals, foreign.UID)
}

// A worker that lost the job has lost the connection's turn: its signals are
// dropped with its release.
func TestSubmitResultDropsSignalsOfALostJob(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	be, _, dbSvc, ctx := newDirectBackend(t)
	org := newOrg(t, ctx, dbSvc, "broker-lost")
	holder := registerWorker(ctx, t, dbSvc, "broker-lost-holder")
	late := registerWorker(ctx, t, dbSvc, "broker-lost-late")

	broker := seedBrokerCheck(t, ctx, dbSvc, org, "plant-broker", true)
	heard := seedListenCheck(t, ctx, dbSvc, org, "line-1", broker.UID, "plant/line1/#")

	job := claimOne(ctx, t, be, holder, broker.UID)
	r.NotNil(job)

	signal := checkerdef.BrokerSignal{
		CheckUID: heard.UID, ReceivedAt: time.Now(), Status: checkerdef.StatusUp, Messages: 1,
	}

	// The late worker does not hold the lease.
	req := submitReq()
	req.KeepsConnection = true
	req.Signals = []checkerdef.BrokerSignal{signal}
	r.Error(be.SubmitResult(ctx, job, late, req))

	signals, err := be.LastSignals(ctx, org.UID, []string{heard.UID})
	r.NoError(err)
	r.NotContains(signals, heard.UID)
	r.Nil(stickyWorkerOf(ctx, t, dbSvc, broker.UID), "nor does it reserve the job")

	// Positive control: the same signal, from the worker that holds the job.
	req = submitReq()
	req.KeepsConnection = true
	req.Signals = []checkerdef.BrokerSignal{signal}
	r.NoError(be.SubmitResult(ctx, job, holder, req))

	signals, err = be.LastSignals(ctx, org.UID, []string{heard.UID})
	r.NoError(err)
	r.Contains(signals, heard.UID)
}

// The job of a broker check stays with the worker that keeps its connection,
// until that worker lets it go or stops running it.
func TestSubmitResultMakesTheJobStick(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	be, _, dbSvc, ctx := newDirectBackend(t)
	org := newOrg(t, ctx, dbSvc, "broker-sticky")
	holder := registerWorker(ctx, t, dbSvc, "broker-sticky-holder")
	peer := registerWorker(ctx, t, dbSvc, "broker-sticky-peer")

	broker := seedBrokerCheck(t, ctx, dbSvc, org, "plant-broker", true)

	job := claimOne(ctx, t, be, holder, broker.UID)
	r.NotNil(job)

	req := submitReq()
	req.KeepsConnection = true
	r.NoError(be.SubmitResult(ctx, job, holder, req))

	sticky := stickyWorkerOf(ctx, t, dbSvc, broker.UID)
	r.NotNil(sticky)
	r.Equal(holder, *sticky)

	// Due, and the peer asks first: the job is not for it.
	makeJobDue(ctx, t, dbSvc, broker.UID, time.Second)
	r.Nil(claimOne(ctx, t, be, peer, broker.UID))

	job = claimOne(ctx, t, be, holder, broker.UID)
	r.NotNil(job, "the holder claims its job")
	r.NotNil(job.StickyWorkerUID)

	// The run could not keep its connection: the job is free again.
	r.NoError(be.SubmitResult(ctx, job, holder, submitReq()))
	r.Nil(stickyWorkerOf(ctx, t, dbSvc, broker.UID))

	makeJobDue(ctx, t, dbSvc, broker.UID, time.Second)

	job = claimOne(ctx, t, be, peer, broker.UID)
	r.NotNil(job, "any worker takes a job nobody holds")

	req = submitReq()
	req.KeepsConnection = true
	r.NoError(be.SubmitResult(ctx, job, peer, req))
	r.Equal(peer, *stickyWorkerOf(ctx, t, dbSvc, broker.UID))

	// The peer stops: its jobs are freed at once.
	freed, err := be.ReleaseStickyJobs(ctx, peer)
	r.NoError(err)
	r.Equal(1, freed)
	r.Nil(stickyWorkerOf(ctx, t, dbSvc, broker.UID))
}

func saveBrokerResult(
	ctx context.Context, t *testing.T, dbSvc db.Service, check *models.Check,
	uid, region string, status checkerdef.Status, age time.Duration, output models.JSONMap,
) {
	t.Helper()

	code := int(status)
	at := time.Now().Add(-age)

	require.NoError(t, dbSvc.SaveResultWithStatusTracking(ctx, &models.Result{
		UID: uid, OrganizationUID: check.OrganizationUID, CheckUID: check.UID,
		PeriodType: models.PeriodTypeRaw, PeriodStart: at, Region: &region, Status: &code,
		Metrics: models.JSONMap{}, Output: output, CreatedAt: at,
	}))
}

func TestBrokerCoverage(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	be, _, dbSvc, ctx := newDirectBackend(t)
	org := newOrg(t, ctx, dbSvc, "broker-coverage")

	broker := seedBrokerCheck(t, ctx, dbSvc, org, "plant-broker", true)
	period := time.Duration(broker.Period)
	now := time.Now()

	since := now.Add(-time.Hour).UTC().Format(time.RFC3339Nano)
	kept := models.JSONMap{checkerdef.OutputKeyConnectedSince: since}

	saveBrokerResult(ctx, t, dbSvc, broker, "eu-old", "eu", checkerdef.StatusDown, period, models.JSONMap{})
	saveBrokerResult(ctx, t, dbSvc, broker, "eu-new", "eu", checkerdef.StatusUp, time.Second, kept)
	saveBrokerResult(ctx, t, dbSvc, broker, "us-new", "us", checkerdef.StatusDown, 2*time.Second, models.JSONMap{})
	// Too old to stand for anything.
	saveBrokerResult(ctx, t, dbSvc, broker, "ap-old", "ap", checkerdef.StatusUp, 10*period, kept)

	coverage, err := be.BrokerCoverage(ctx, org.UID, broker.UID, now)
	r.NoError(err)
	r.NotNil(coverage)
	r.Equal("plant-broker", coverage.Name)
	r.True(coverage.Enabled)
	r.True(coverage.Shares)
	r.Equal(period, coverage.Period)

	latest := map[string]string{}
	for _, row := range coverage.Latest {
		latest[*row.Region] = row.UID
	}

	r.Equal(map[string]string{"eu": "eu-new", "us": "us-new"}, latest, "the newest result of each region")

	plain := seedBrokerCheck(t, ctx, dbSvc, org, "plain-mqtt", false)

	coverage, err = be.BrokerCoverage(ctx, org.UID, plain.UID, now)
	r.NoError(err)
	r.False(coverage.Shares)

	r.NoError(dbSvc.DeleteCheck(ctx, plain.UID))

	gone, err := be.BrokerCoverage(ctx, org.UID, plain.UID, now)
	r.NoError(err)
	r.Nil(gone, "a deleted broker check is an answer, not a failure")
}

var _ backend.BrokerCoverageReader = (*backend.DirectBackend)(nil)
