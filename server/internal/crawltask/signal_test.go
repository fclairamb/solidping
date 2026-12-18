package crawltask

import (
	"context"
	"encoding/json"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkworker/tasks"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/workertasks"
)

// signaledAgent is an agent's task client in-process: its claims go to the
// service as the agent, its signals are those its connection would forward.
type signaledAgent struct {
	svc      *workertasks.Service
	identity *workertasks.WorkerIdentity
	sub      *workertasks.Subscription

	mu         sync.Mutex
	firstClaim time.Time
	claims     atomic.Int32
}

func (a *signaledAgent) TaskSignals() <-chan []string { return a.sub.C() }
func (a *signaledAgent) SignalsTasks() bool           { return true }

func (a *signaledAgent) Claim(ctx context.Context, kinds []string) (*workertasks.Claim, error) {
	if a.claims.Add(1) == 1 {
		a.mu.Lock()
		a.firstClaim = time.Now()
		a.mu.Unlock()
	}

	identity := *a.identity
	identity.Kinds = kinds

	return a.svc.Claim(ctx, &identity)
}

func (a *signaledAgent) Heartbeat(ctx context.Context, uid string) error {
	_, err := a.svc.Heartbeat(ctx, uid, a.identity.UID)

	return err
}

func (a *signaledAgent) Step(ctx context.Context, uid string, req workertasks.StepRequest) error {
	return a.svc.Step(ctx, uid, a.identity.UID, req)
}

func (a *signaledAgent) Finish(ctx context.Context, uid string, body json.RawMessage) error {
	return a.svc.Finish(ctx, uid, a.identity.UID, body)
}

func (a *signaledAgent) Fail(ctx context.Context, uid, code string) error {
	return a.svc.FailSlice(ctx, uid, a.identity.UID, code)
}

// runSignaledCrawl: a crawl job that becomes due is signaled by the Watcher
// (only a claim materializes it, and nothing claims without a signal): the
// agent sends no claim before its due time, then runs the crawl.
func runSignaledCrawl(t *testing.T, dbSvc db.Service) {
	t.Helper()

	r := require.New(t)
	ctx := t.Context()
	h := newHarness(t, dbSvc, nil)
	region := "@sig-" + h.org.UID[:6]
	web := site(t, 2)

	check := h.crawl(h.org.UID, region, siteConfig(web.URL))
	since := time.Now()

	dueAt := time.Now().Add(700 * time.Millisecond).UTC()
	_, err := dbSvc.DB().NewUpdate().Model((*models.CheckJob)(nil)).
		Set("scheduled_at = ?", dueAt).Set("effective_scheduled_at = ?", dueAt).
		Where("check_uid = ?", check.UID).Exec(ctx)
	r.NoError(err)

	identity := agentWorker(h.org.UID, region)

	found, err := h.tasks.HasClaimable(ctx, identity)
	r.NoError(err)
	r.False(found, "not due yet")

	agent := &signaledAgent{
		svc: h.tasks, identity: identity,
		sub: h.tasks.Subscribe(func(sig workertasks.Signal) bool {
			return sig.MatchesAgent(h.org.UID, region)
		}),
	}
	t.Cleanup(agent.sub.Close)

	runCtx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	go workertasks.NewWatcher(h.tasks, nil).Run(runCtx)

	loop := &tasks.Loop{Client: agent, Executors: []tasks.Executor{h.exec}, Slots: 1}

	go loop.Run(runCtx)

	time.Sleep(300 * time.Millisecond)
	r.Zero(agent.claims.Load(), "no claim before the job is due")

	r.Eventually(func() bool { return len(h.results(check, since)) == 1 },
		10*time.Second, 20*time.Millisecond, "the crawl ran once signaled")

	agent.mu.Lock()
	first := agent.firstClaim
	agent.mu.Unlock()

	r.False(first.Before(dueAt), "the first claim followed the signal of the due job")

	found, err = h.tasks.HasClaimable(ctx, identity)
	r.NoError(err)
	r.False(found, "the next run is an hour away")
}

func TestSignaledCrawl_SQLite(t *testing.T) {
	t.Parallel()

	runSignaledCrawl(t, newSQLite(t))
}

// The Watcher's view of the crawl jobs: the due ones without a task, scoped
// to their org and region, and the next moment one becomes due.
func TestDueCrawlJobs(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	h := newHarness(t, newSQLite(t), nil)

	check := h.crawl(h.org.UID, "@dc1", models.JSONMap{"url": "https://www.acme.com/"})
	now := time.Now().UTC()

	due, next, err := h.srv.due(ctx, h.db.DB(), now)
	r.NoError(err)
	r.Len(due, 1)
	r.Equal(h.org.UID, due[0].Org)
	r.Equal("@dc1", due[0].Region)
	r.Nil(next)

	found, err := h.srv.hasDue(ctx, h.db.DB(), agentWorker(h.org.UID, "@dc1"))
	r.NoError(err)
	r.True(found)

	found, err = h.srv.hasDue(ctx, h.db.DB(), agentWorker(h.org.UID, "@dc2"))
	r.NoError(err)
	r.False(found, "another region")

	// Materialized: leased to its task, due again when the lease ends.
	agent := agentWorker(h.org.UID, "@dc1")
	claim := h.slice(agent)
	r.NotNil(claim)

	due, next, err = h.srv.due(ctx, h.db.DB(), time.Now().UTC())
	r.NoError(err)
	r.Empty(due, "a live task runs it")
	r.NotNil(next)
	r.True(next.After(time.Now().Add(time.Minute)), "the lease's end")

	// The run's end signals nothing to agents (the next run is an hour
	// away), and the next due time is the next period.
	sub := h.tasks.Subscribe(nil)
	t.Cleanup(sub.Close)

	h.runToEnd(agent, check)

	select {
	case kinds := <-sub.C():
		t.Fatalf("unexpected signal %v", kinds)
	case <-time.After(50 * time.Millisecond):
	}

	due, next, err = h.srv.due(ctx, h.db.DB(), time.Now().UTC())
	r.NoError(err)
	r.Empty(due)
	r.NotNil(next)
	r.WithinDuration(*h.job(check).ScheduledAt, *next, time.Second)

	// A "run now" parked during a run makes its end signal the job.
	h.due(check)

	claim = h.slice(agent)
	r.NotNil(claim)
	r.NoError(h.db.RequestCheckRun(ctx, h.job(check).UID, time.Now().UTC()))
	h.runToEnd(agent, check)

	select {
	case kinds := <-sub.C():
		r.Equal([]string{Kind}, kinds)
	case <-time.After(time.Second):
		t.Fatal("the parked run now was not signaled")
	}
}

// The Watcher's queries report a broken table instead of hiding it.
func TestDueCrawlJobsErrors(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	h := newHarness(t, newSQLite(t), nil)

	_, err := h.db.DB().ExecContext(ctx, "ALTER TABLE check_jobs RENAME TO check_jobs_gone")
	r.NoError(err)

	_, _, err = h.srv.due(ctx, h.db.DB(), time.Now().UTC())
	r.Error(err)

	_, err = h.srv.nextDue(ctx, h.db.DB(), time.Now().UTC())
	r.Error(err)

	_, err = h.srv.hasDue(ctx, h.db.DB(), agentWorker(h.org.UID, "@dc1"))
	r.Error(err)

	_, err = h.tasks.Claim(ctx, agentWorker(h.org.UID, "@dc1"))
	r.Error(err, "materialize fails")

	r.Empty(regionOf(&models.CheckJob{}), "a job without a region")
}
