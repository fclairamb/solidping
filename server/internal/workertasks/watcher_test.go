package workertasks_test

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/notifier"
	"github.com/fclairamb/solidping/server/internal/workertasks"
)

// watchEnv is one service with its own kind (the Watcher reads the whole
// table: a kind per test keeps the tests apart), one org and one region.
type watchEnv struct {
	db     db.Service
	svc    *workertasks.Service
	events notifier.EventNotifier
	kind   string
	org    string
	region string
}

func newWatchEnv(t *testing.T, dbSvc db.Service, events notifier.EventNotifier, kind workertasks.TaskKind) *watchEnv {
	t.Helper()

	kind.Name = "w-" + uuid.NewString()[:8]

	svc := workertasks.NewService(dbSvc.DB())
	svc.RegisterKind(kind)
	svc.SetNotifier(events)

	org := models.NewOrganization("org-"+uuid.NewString()[:8], "Acme")
	require.NoError(t, dbSvc.CreateOrganization(t.Context(), org))

	return &watchEnv{
		db: dbSvc, svc: svc, events: events, kind: kind.Name, org: org.UID, region: "@w-" + uuid.NewString()[:6],
	}
}

// newTask builds a pending task of the env, on a job of its own.
func (e *watchEnv) newTask(t *testing.T, notBefore time.Time) *models.WorkerTask {
	t.Helper()

	job := models.NewJob(&e.org, "discovery")
	_, err := e.db.DB().NewInsert().Model(job).Exec(t.Context())
	require.NoError(t, err)

	task := models.NewWorkerTask(e.org, e.kind, e.region)
	task.JobUID = &job.UID
	task.NotBefore = notBefore

	return task
}

// create inserts a task through the service (it raises its event).
func (e *watchEnv) create(t *testing.T, notBefore time.Time) *models.WorkerTask {
	t.Helper()

	task := e.newTask(t, notBefore)
	require.NoError(t, e.svc.Create(t.Context(), task))

	return task
}

func (e *watchEnv) agent() *workertasks.WorkerIdentity {
	return &workertasks.WorkerIdentity{
		UID: uuid.NewString(), Region: e.region, OrgUID: e.org, IsAgent: true, Kinds: []string{e.kind}, Slots: 1,
	}
}

func (e *watchEnv) subscribe(t *testing.T) *workertasks.Subscription {
	t.Helper()

	sub := agentSub(e.svc, e.org, e.region)
	t.Cleanup(sub.Close)

	return sub
}

// watch runs a Watcher until the test ends.
func (e *watchEnv) watch(t *testing.T, configure func(*workertasks.Watcher)) {
	t.Helper()

	watcher := workertasks.NewWatcher(e.svc, e.events)
	if configure != nil {
		configure(watcher)
	}

	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})

	go func() {
		watcher.Run(ctx)
		close(stopped)
	}()

	t.Cleanup(func() {
		cancel()
		<-stopped
	})
}

// runWatcherSuite runs the Watcher tests against one engine and notifier.
func runWatcherSuite(t *testing.T, dbSvc db.Service, events notifier.EventNotifier) {
	t.Helper()

	for name, test := range map[string]func(*testing.T, db.Service, notifier.EventNotifier){
		"NotBeforeReached":   testWatcherNotBefore,
		"FailedSliceRetry":   testWatcherFailedSlice,
		"LeaseExpired":       testWatcherLeaseExpired,
		"DueWork":            testWatcherDueWork,
		"ForwardsEvents":     testWatcherForwardsEvents,
		"ResignalsUnclaimed": testWatcherResignals,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			test(t, dbSvc, events)
		})
	}
}

func TestWatcher_SQLite(t *testing.T) {
	t.Parallel()

	events := notifier.NewLocalEventNotifier()
	t.Cleanup(func() { _ = events.Close() })

	runWatcherSuite(t, newSQLiteDB(t), events)
}

// A task whose not_before is in the future is signaled when it is reached,
// not before: the Watcher sleeps until that deadline.
func testWatcherNotBefore(t *testing.T, dbSvc db.Service, events notifier.EventNotifier) {
	t.Helper()

	r := require.New(t)
	e := newWatchEnv(t, dbSvc, events, workertasks.TaskKind{})
	sub := e.subscribe(t)
	e.watch(t, nil)

	time.Sleep(50 * time.Millisecond)

	notBefore := time.Now().Add(600 * time.Millisecond)
	task := e.create(t, notBefore)

	expectNoSignal(t, sub, 300*time.Millisecond)
	r.Equal([]string{e.kind}, expectSignal(t, sub, 5*time.Second))
	r.False(time.Now().Before(notBefore), "signaled once not_before is reached")

	claim, err := e.svc.Claim(t.Context(), e.agent())
	r.NoError(err)
	r.Equal(task.UID, claim.UID)
}

// A failed slice is signaled once its retry delay ran out.
func testWatcherFailedSlice(t *testing.T, dbSvc db.Service, events notifier.EventNotifier) {
	t.Helper()

	r := require.New(t)
	ctx := t.Context()
	e := newWatchEnv(t, dbSvc, events, workertasks.TaskKind{})
	task := e.create(t, time.Time{})

	worker := e.agent()
	_, err := e.svc.Claim(ctx, worker)
	r.NoError(err)
	r.NoError(e.svc.FailSlice(ctx, task.UID, worker.UID, "boom"))
	r.True(e.rowNotBefore(t, task.UID).After(time.Now().Add(30*time.Second)), "SliceRetryDelay applies")

	// The retry delay, shortened for the test.
	retryAt := time.Now().Add(500 * time.Millisecond)
	_, err = e.db.DB().NewUpdate().Model((*models.WorkerTask)(nil)).
		Set("not_before = ?", retryAt.UTC()).Where("uid = ?", task.UID).Exec(ctx)
	r.NoError(err)

	sub := e.subscribe(t)
	e.watch(t, nil)

	expectNoSignal(t, sub, 250*time.Millisecond)
	expectSignal(t, sub, 5*time.Second)
	r.False(time.Now().Before(retryAt))

	claim, err := e.svc.Claim(ctx, e.agent())
	r.NoError(err)
	r.Equal(task.UID, claim.UID)
	r.Equal(1, e.rowSliceFailures(t, task.UID))
}

func (e *watchEnv) row(t *testing.T, uid string) *models.WorkerTask {
	t.Helper()

	task := new(models.WorkerTask)
	require.NoError(t, e.db.DB().NewSelect().Model(task).Where("uid = ?", uid).Scan(t.Context()))

	return task
}

func (e *watchEnv) rowNotBefore(t *testing.T, uid string) time.Time {
	t.Helper()

	return e.row(t, uid).NotBefore
}

func (e *watchEnv) rowSliceFailures(t *testing.T, uid string) int {
	t.Helper()

	return e.row(t, uid).SliceFailures
}

// A task whose worker died is signaled to another agent once its lease
// expired, and that agent takes it.
func testWatcherLeaseExpired(t *testing.T, dbSvc db.Service, events notifier.EventNotifier) {
	t.Helper()

	r := require.New(t)
	ctx := t.Context()
	e := newWatchEnv(t, dbSvc, events, workertasks.TaskKind{})
	task := e.create(t, time.Time{})

	dead := e.agent()
	_, err := e.svc.Claim(ctx, dead)
	r.NoError(err)

	// The lease, shortened for the test.
	leaseEnd := time.Now().Add(500 * time.Millisecond)
	_, err = e.db.DB().NewUpdate().Model((*models.WorkerTask)(nil)).
		Set("lease_until = ?", leaseEnd.UTC()).Where("uid = ?", task.UID).Exec(ctx)
	r.NoError(err)

	sub := e.subscribe(t)
	e.watch(t, nil)

	expectNoSignal(t, sub, 250*time.Millisecond)
	expectSignal(t, sub, 5*time.Second)
	r.False(time.Now().Before(leaseEnd))

	other := e.agent()
	claim, err := e.svc.Claim(ctx, other)
	r.NoError(err)
	r.Equal(task.UID, claim.UID)
	r.Equal(other.UID, *e.row(t, task.UID).WorkerUID)
}

// A kind's due work (a crawl job reaching its scheduled_at) is signaled when
// it becomes due: no task exists before a claim materializes it.
func testWatcherDueWork(t *testing.T, dbSvc db.Service, events notifier.EventNotifier) {
	t.Helper()

	r := require.New(t)
	dueAt := time.Now().Add(500 * time.Millisecond)

	var org, region atomic.Value

	e := newWatchEnv(t, dbSvc, events, workertasks.TaskKind{
		Due: &workertasks.DueHooks{List: func(
			_ context.Context, _ bun.IDB, now time.Time,
		) ([]workertasks.DueWork, *time.Time, error) {
			if now.Before(dueAt) {
				return nil, &dueAt, nil
			}

			orgUID, _ := org.Load().(string)
			regionName, _ := region.Load().(string)

			return []workertasks.DueWork{{Org: orgUID, Region: regionName, Key: "job-1"}}, nil, nil
		}},
	})
	org.Store(e.org)
	region.Store(e.region)

	sub := e.subscribe(t)
	e.watch(t, nil)

	expectNoSignal(t, sub, 250*time.Millisecond)
	r.Equal([]string{e.kind}, expectSignal(t, sub, 5*time.Second))
	r.False(time.Now().Before(dueAt))
}

func TestWatcherWakesOnEvent_SQLite(t *testing.T) {
	t.Parallel()

	events := notifier.NewLocalEventNotifier()
	t.Cleanup(func() { _ = events.Close() })

	testWatcherWakesOnEvent(t, newSQLiteDB(t), events)
}

// The Watcher sleeps up to MaxSleep, and an event wakes it early: its pass
// then finds what the event announced. Any event wakes it: the test needs a
// notifier of its own.
func testWatcherWakesOnEvent(t *testing.T, dbSvc db.Service, events notifier.EventNotifier) {
	t.Helper()

	r := require.New(t)
	e := newWatchEnv(t, dbSvc, events, workertasks.TaskKind{})
	sub := e.subscribe(t)
	e.watch(t, func(w *workertasks.Watcher) { w.MaxSleep = time.Hour })

	time.Sleep(100 * time.Millisecond)

	// Inserted behind the service's back: no event, no signal.
	task := e.newTask(t, time.Time{})
	task.NotBefore = time.Now().UTC()
	_, err := e.db.DB().NewInsert().Model(task).Exec(t.Context())
	r.NoError(err)

	expectNoSignal(t, sub, 300*time.Millisecond)

	// A "later" event wakes the Watcher only; its pass finds the task.
	workertasks.Notify(t.Context(), events, workertasks.Signal{Org: e.org, Region: e.region, Kind: e.kind, Later: true})
	r.Equal([]string{e.kind}, expectSignal(t, sub, 5*time.Second))
}

// The events of every replica reach this replica's workers through its
// Watcher.
func testWatcherForwardsEvents(t *testing.T, dbSvc db.Service, events notifier.EventNotifier) {
	t.Helper()

	r := require.New(t)
	e := newWatchEnv(t, dbSvc, events, workertasks.TaskKind{})
	sub := e.subscribe(t)
	e.watch(t, func(w *workertasks.Watcher) { w.MaxSleep = time.Hour })

	time.Sleep(100 * time.Millisecond)

	workertasks.Notify(t.Context(), events, workertasks.Signal{Org: e.org, Region: e.region, Kind: "crawl"})
	r.Equal([]string{"crawl"}, expectSignal(t, sub, 5*time.Second))
}

// An unreadable event reaches every worker of the replica (its own notifier:
// it would reach the other tests' workers too).
func TestWatcherForwardsUnreadableEventToEveryone(t *testing.T) {
	t.Parallel()

	events := notifier.NewLocalEventNotifier()
	t.Cleanup(func() { _ = events.Close() })

	e := newWatchEnv(t, newSQLiteDB(t), events, workertasks.TaskKind{})
	sub := e.subscribe(t)
	e.watch(t, func(w *workertasks.Watcher) { w.MaxSleep = time.Hour })

	time.Sleep(100 * time.Millisecond)

	require.NoError(t, events.Notify(t.Context(), workertasks.EventAvailable, "garbage"))
	require.Nil(t, expectSignal(t, sub, 5*time.Second))
}

// Claimable work nobody takes is signaled again only after ResignalAfter.
func testWatcherResignals(t *testing.T, dbSvc db.Service, events notifier.EventNotifier) {
	t.Helper()

	e := newWatchEnv(t, dbSvc, events, workertasks.TaskKind{})
	task := e.newTask(t, time.Now().UTC())
	_, err := e.db.DB().NewInsert().Model(task).Exec(t.Context())
	require.NoError(t, err)

	sub := e.subscribe(t)
	e.watch(t, func(w *workertasks.Watcher) {
		w.MaxSleep = 50 * time.Millisecond
		w.ResignalAfter = 800 * time.Millisecond
	})

	expectSignal(t, sub, 5*time.Second)
	expectNoSignal(t, sub, 400*time.Millisecond)
	expectSignal(t, sub, 5*time.Second)
}

// reconnectingNotifier is a local notifier whose transport "reconnects".
type reconnectingNotifier struct {
	*notifier.LocalEventNotifier

	reconnects chan struct{}
}

func (n *reconnectingNotifier) ReconnectEvents() <-chan struct{} { return n.reconnects }

// After the notifier's transport reconnected, events may have been lost:
// every worker of the replica is signaled.
func TestWatcherSignalsEveryoneOnReconnect(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	events := &reconnectingNotifier{
		LocalEventNotifier: notifier.NewLocalEventNotifier(),
		reconnects:         make(chan struct{}, 1),
	}
	t.Cleanup(func() { _ = events.Close() })

	e := newWatchEnv(t, newSQLiteDB(t), events, workertasks.TaskKind{})
	sub := e.subscribe(t)
	e.watch(t, func(w *workertasks.Watcher) { w.MaxSleep = time.Hour })

	time.Sleep(100 * time.Millisecond)
	expectNoSignal(t, sub, 50*time.Millisecond)

	events.reconnects <- struct{}{}
	r.Nil(expectSignal(t, sub, 5*time.Second))

	// A closed reconnect channel is dropped, never spun on.
	close(events.reconnects)
	time.Sleep(50 * time.Millisecond)
	expectNoSignal(t, sub, 50*time.Millisecond)
}

// A Watcher with no kind registered has nothing to watch; one without a
// notifier still runs on its deadlines.
func TestWatcherWithoutNotifier(t *testing.T) {
	t.Parallel()

	dbSvc := newSQLiteDB(t)

	idle := workertasks.NewWatcher(workertasks.NewService(dbSvc.DB()), nil)
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	idle.Run(ctx)
	cancel()

	e := newWatchEnv(t, dbSvc, nil, workertasks.TaskKind{})
	task := e.newTask(t, time.Now().UTC())
	_, err := e.db.DB().NewInsert().Model(task).Exec(t.Context())
	require.NoError(t, err)

	sub := e.subscribe(t)
	e.watch(t, nil)
	expectSignal(t, sub, 5*time.Second)
}

// A pass that fails (a broken table, a kind's due hook) signals nothing and
// keeps the Watcher running; a group that stops being claimable is forgotten,
// so its work is signaled again when it comes back.
func TestWatcherSurvivesErrorsAndForgetsGroups(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	dbSvc := newSQLiteDB(t)

	var failDue atomic.Bool

	failDue.Store(true)

	e := newWatchEnv(t, dbSvc, nil, workertasks.TaskKind{
		Due: &workertasks.DueHooks{List: func(
			context.Context, bun.IDB, time.Time,
		) ([]workertasks.DueWork, *time.Time, error) {
			if failDue.Load() {
				return nil, nil, errDue
			}

			return nil, nil, nil
		}},
	})
	task := e.newTask(t, time.Now().UTC())
	_, err := dbSvc.DB().NewInsert().Model(task).Exec(ctx)
	r.NoError(err)

	sub := e.subscribe(t)
	e.watch(t, func(w *workertasks.Watcher) { w.MaxSleep = 30 * time.Millisecond })

	// The due hook fails, the tasks are still signaled.
	expectSignal(t, sub, 5*time.Second)
	failDue.Store(false)

	// Claimed: the group is gone from the claimable work, and forgotten.
	claim, err := e.svc.Claim(ctx, e.agent())
	r.NoError(err)
	r.NotNil(claim)
	expectNoSignal(t, sub, 150*time.Millisecond)

	// Its worker dies: the same task is claimable again, and signaled.
	_, err = dbSvc.DB().NewUpdate().Model((*models.WorkerTask)(nil)).
		Set("lease_until = ?", time.Now().UTC().Add(-time.Second)).Where("uid = ?", task.UID).Exec(ctx)
	r.NoError(err)
	expectSignal(t, sub, 5*time.Second)

	// A broken table: the passes fail, nothing is signaled, nothing stops.
	_, err = dbSvc.DB().ExecContext(ctx, "ALTER TABLE worker_tasks RENAME TO worker_tasks_gone")
	r.NoError(err)
	expectNoSignal(t, sub, 150*time.Millisecond)

	_, err = dbSvc.DB().ExecContext(ctx, "ALTER TABLE worker_tasks_gone RENAME TO worker_tasks")
	r.NoError(err)
}
