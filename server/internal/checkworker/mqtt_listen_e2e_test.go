package checkworker

import (
	"net"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkers/checkmqtt/mqtttest"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/egress"
	"github.com/fclairamb/solidping/server/internal/utils/timeutils"
)

// Listening through a broker check, end to end (spec 2026-12-13-07): a real
// worker runs the broker check against a broker, the server records what the
// listening check heard, and the jobs node's evaluator judges it. Nothing is
// mocked but the broker and the passing of time.

type listenE2E struct {
	t      *testing.T
	env    *passiveEvalEnv
	runner *CheckWorker
	judge  *PassiveEvaluator
	broker *models.Check
	listen *models.Check
}

func newListenE2E(t *testing.T, host string, port int) *listenE2E {
	t.Helper()

	env, ctx := newPassiveEvalEnv(t)

	runner := newEgressRunner(t, env.db)
	runner.egressGuard = egress.New(true) // the test broker listens on loopback

	worker := models.NewWorker("mq-"+uuid.New().String()[:8], "MQTT worker")
	_, err := env.db.DB().NewInsert().Model(worker).Exec(ctx)
	require.NoError(t, err)
	runner.setWorker(worker)

	t.Cleanup(func() { checkerdef.UnpinOwner(worker.UID) })

	broker := models.NewCheck(env.org.UID, "plant-broker", string(checkerdef.CheckTypeMQTT))
	broker.Config = models.JSONMap{
		"host": host, "port": float64(port), "timeout": "2s",
		checkerdef.ShareConnectionConfigKey: true,
	}
	require.NoError(t, env.db.CreateCheck(ctx, broker))

	listen := models.NewCheck(env.org.UID, "line-1", string(checkerdef.CheckTypeMQTTListen))
	listen.Period = timeutils.Duration(15 * time.Minute)
	listen.Config = models.JSONMap{
		checkerdef.BrokerCheckUIDConfigKey: broker.UID, "topic": "plant/line1/#",
	}
	require.NoError(t, env.db.CreateCheck(ctx, listen))

	return &listenE2E{
		t: t, env: env, runner: runner, judge: env.evaluator(t, "jobs-node"), broker: broker, listen: listen,
	}
}

// runBroker makes the broker check due, has the worker claim and run it, and
// returns the result it stored.
func (e *listenE2E) runBroker() *models.Result {
	e.t.Helper()

	ctx := e.env.ctx
	r := require.New(e.t)

	e.env.makeDue(e.t, e.broker)

	jobs, _, err := e.runner.backend.ClaimJobs(ctx, e.runner.getWorker().UID, nil, 10, 10, time.Minute)
	r.NoError(err)
	r.Len(jobs, 1, "the worker claims the broker check, and never the listening one")
	r.Equal(e.broker.UID, jobs[0].CheckUID)

	r.NoError(e.runner.executeJob(ctx, e.runner.logger, jobs[0]))

	result := new(models.Result)
	r.NoError(e.env.db.DB().NewSelect().Model(result).
		Where("check_uid = ?", e.broker.UID).
		Order("period_start DESC").Limit(1).Scan(ctx))

	return result
}

// judgeListen has the jobs node evaluate the listening check and returns the
// row it wrote.
func (e *listenE2E) judgeListen() *models.Result {
	e.t.Helper()

	r := require.New(e.t)

	e.env.makeDue(e.t, e.listen)

	evaluated, _, err := e.judge.RunOnce(e.env.ctx)
	r.NoError(err)
	r.Equal(1, evaluated)

	rows := e.env.evaluations(e.t, e.listen.UID)
	r.NotEmpty(rows)

	return rows[len(rows)-1]
}

// backdate moves, in the stored rows, the last message and the moment the
// broker check started listening `by` into the past: an hour of silence
// without an hour of test.
func (e *listenE2E) backdate(by time.Duration) {
	e.t.Helper()

	ctx := e.env.ctx
	r := require.New(e.t)
	past := time.Now().Add(-by).UTC().Format(time.RFC3339Nano)

	rewrite := func(checkUID string, keys ...string) {
		var rows []*models.Result
		r.NoError(e.env.db.DB().NewSelect().Model(&rows).Where("check_uid = ?", checkUID).Scan(ctx))

		for _, row := range rows {
			changed := false

			for _, key := range keys {
				if _, has := row.Output[key]; has {
					row.Output[key] = past
					changed = true
				}
			}

			if !changed {
				continue
			}

			_, err := e.env.db.DB().NewUpdate().Model((*models.Result)(nil)).
				Set("output = ?", row.Output).Where("uid = ?", row.UID).Exec(ctx)
			r.NoError(err)
		}
	}

	rewrite(e.listen.UID, checkerdef.OutputKeyReceivedAt)
	rewrite(e.broker.UID, checkerdef.OutputKeyConnectedSince, checkerdef.OutputKeyListeningSince)
}

func (e *listenE2E) stickyWorker() *string {
	e.t.Helper()

	job := new(models.CheckJob)
	require.NoError(e.t, e.env.db.DB().NewSelect().Model(job).
		Where("check_uid = ?", e.broker.UID).Scan(e.env.ctx))

	return job.StickyWorkerUID
}

func statusOf(t *testing.T, row *models.Result) checkerdef.Status {
	t.Helper()

	require.NotNil(t, row.Status)

	return checkerdef.Status(*row.Status)
}

//nolint:paralleltest // runs a whole worker and an evaluator on one database, step by step
func TestListenThroughBrokerCheckEndToEnd(t *testing.T) {
	r := require.New(t)

	broker := mqtttest.New()
	host, port := broker.Start(t, "127.0.0.1:0")

	e := newListenE2E(t, host, port)
	workerUID := e.runner.getWorker().UID
	key := checkerdef.PinnedKey(workerUID, e.broker.UID)

	// 1. The broker check connects, keeps its connection, and its job stays
	// with this worker.
	first := e.runBroker()
	r.Equal(checkerdef.StatusUp, statusOf(t, first), "output: %v", first.Output)
	r.Equal(false, first.Output["connectionReused"])
	r.EqualValues(1, first.Output[checkerdef.OutputKeyAttachedChecks])
	r.Contains(first.Output, checkerdef.OutputKeyConnectedSince)
	r.True(checkerdef.PinnedConnAlive(key))
	r.NotNil(e.stickyWorker())
	r.Equal(workerUID, *e.stickyWorker())

	// 2. A device publishes between two runs: the next run records it.
	broker.Publish("plant/line1/temp", "21.5")

	second := e.runBroker()
	r.Equal(true, second.Output["connectionReused"])
	r.Equal(1, broker.Connects(), "one connection for both runs")

	signals, err := e.runner.backend.LastSignals(e.env.ctx, e.env.org.UID, []string{e.listen.UID})
	r.NoError(err)
	r.Contains(signals, e.listen.UID, "the message became a signal of the listening check")
	r.Equal("plant/line1/temp", signals[e.listen.UID].Output["messageTopic"])

	verdict := e.judgeListen()
	r.Equal(checkerdef.StatusUp, statusOf(t, verdict), "output: %v", verdict.Output)
	r.Equal("Message on time", verdict.Output[outputKeyMessage])
	r.Equal(signals[e.listen.UID].UID, verdict.Output[outputKeyLastSignalResultUID])

	// 3. An hour of silence while the connection was listening: down.
	e.backdate(time.Hour)

	verdict = e.judgeListen()
	r.Equal(checkerdef.StatusDown, statusOf(t, verdict), "output: %v", verdict.Output)
	r.Contains(verdict.Output[outputKeyMessage], "No message on plant/line1/# for")
	r.NotContains(verdict.Output, checkerdef.OutputKeyBrokerCheckFailed)

	// 4. The broker goes away: the broker check is down, and the listening
	// check says nobody is listening. That is not the device's silence.
	broker.Stop()
	r.Eventually(func() bool { return !checkerdef.PinnedConnAlive(key) },
		5*time.Second, 10*time.Millisecond)

	lost := e.runBroker()
	r.NotEqual(checkerdef.StatusUp, statusOf(t, lost))
	r.Nil(e.stickyWorker(), "a run that keeps no connection frees its job")

	verdict = e.judgeListen()
	r.Equal(checkerdef.StatusError, statusOf(t, verdict), "output: %v", verdict.Output)
	r.Equal("Not listening: broker check plant-broker is down", verdict.Output[outputKeyMessage])
	r.Equal(true, verdict.Output[checkerdef.OutputKeyBrokerCheckFailed])

	// 5. The broker is back: the check listens again, and the hour before
	// the reconnection is not held against the device.
	broker.Start(t, net.JoinHostPort(host, strconv.Itoa(port)))

	back := e.runBroker()
	r.Equal(checkerdef.StatusUp, statusOf(t, back), "output: %v", back.Output)
	r.Equal(false, back.Output["connectionReused"])
	r.NotNil(e.stickyWorker())

	verdict = e.judgeListen()
	r.Equal(checkerdef.StatusUp, statusOf(t, verdict), "output: %v", verdict.Output)
	r.Equal("Listening on plant/line1/#", verdict.Output[outputKeyMessage])

	// 6. The worker stops: its connection is closed and its job is free.
	e.runner.releaseKeptConnections(t.Context())
	r.False(checkerdef.PinnedConnAlive(key))
	r.Nil(e.stickyWorker())
}
