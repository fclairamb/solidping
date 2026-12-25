package workertasks_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/notifier"
	"github.com/fclairamb/solidping/server/internal/workertasks"
)

// signalRecorder collects the hub's signals for one org and region.
type signalRecorder struct {
	ch chan recordedSignal
}

// recordedSignal is a signal and the moment the hub published it.
type recordedSignal struct {
	workertasks.Signal

	at time.Time
}

func recordSignals(t *testing.T, hub *workertasks.Hub, org, region string) *signalRecorder {
	t.Helper()

	rec := &signalRecorder{ch: make(chan recordedSignal, 64)}
	unsubscribe := hub.Subscribe(func(sig workertasks.Signal) {
		if sig.ForAgent(org, region) && !sig.IsAny() {
			select {
			case rec.ch <- recordedSignal{Signal: sig, at: time.Now()}:
			default:
			}
		}
	})
	t.Cleanup(unsubscribe)

	return rec
}

func (r *signalRecorder) next(t *testing.T, within time.Duration) workertasks.Signal {
	t.Helper()

	return r.nextRecorded(t, within).Signal
}

func (r *signalRecorder) nextRecorded(t *testing.T, within time.Duration) recordedSignal {
	t.Helper()

	select {
	case sig := <-r.ch:
		return sig
	case <-time.After(within):
		t.Fatal("no signal received")

		return recordedSignal{}
	}
}

func (r *signalRecorder) none(t *testing.T, during time.Duration) {
	t.Helper()

	select {
	case sig := <-r.ch:
		t.Fatalf("unexpected signal %+v", sig.Signal)
	case <-time.After(during):
	}
}

// startWatcher runs a watcher of e's service over events until the test ends.
func startWatcher(t *testing.T, e *env, events notifier.EventNotifier, maxSleep, resignal time.Duration) {
	t.Helper()

	watcher := workertasks.NewWatcher(e.svc, events)
	watcher.MaxSleep = maxSleep
	watcher.Resignal = resignal

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})

	go func() {
		watcher.Run(ctx)
		close(done)
	}()

	t.Cleanup(func() {
		cancel()
		<-done
	})
}

func privateRegion() string {
	return "@w-" + uuid.NewString()[:8]
}

func testClaimable(t *testing.T, e *env) {
	t.Helper()

	r := require.New(t)
	ctx := t.Context()

	org, other := e.org(t), e.org(t)
	region := privateRegion()
	identity := agent(org.UID, region)

	groups, _, err := e.svc.Claimable(ctx, identity)
	r.NoError(err)
	r.Empty(groups)

	task := e.checkTask(t, org.UID, region)

	groups, _, err = e.svc.Claimable(ctx, identity)
	r.NoError(err)
	r.Len(groups, 1)
	r.Equal(workertasks.Group{Org: org.UID, Region: region, Kind: fakeKind, Since: groups[0].Since}, groups[0])

	// Another org's agent, and another region, see nothing.
	groups, _, err = e.svc.Claimable(ctx, agent(other.UID, region))
	r.NoError(err)
	r.Empty(groups)

	groups, _, err = e.svc.Claimable(ctx, agent(org.UID, privateRegion()))
	r.NoError(err)
	r.Empty(groups)

	// A failed slice waits for its retry: not claimable, the next deadline.
	claim, err := e.svc.Claim(ctx, identity)
	r.NoError(err)
	r.Equal(task.UID, claim.UID)
	r.NoError(e.svc.FailSlice(ctx, claim.UID, identity.UID, "boom"))

	groups, next, err := e.svc.Claimable(ctx, identity)
	r.NoError(err)
	r.Empty(groups)
	r.WithinDuration(time.Now().Add(workertasks.SliceRetryDelay), next, 5*time.Second)

	// A claim whose worker died is claimable once its lease ran out.
	e.makeDue(t, task.UID)
	claim, err = e.svc.Claim(ctx, identity)
	r.NoError(err)

	groups, next, err = e.svc.Claimable(ctx, identity)
	r.NoError(err)
	r.Empty(groups)
	r.WithinDuration(time.Now().Add(workertasks.LeaseDuration), next, 5*time.Second)

	e.expireLease(t, claim.UID)

	groups, _, err = e.svc.Claimable(ctx, identity)
	r.NoError(err)
	r.Len(groups, 1)

	// Cloud tasks of several orgs fold into one group per region and kind.
	cloudRegion := "eu-" + uuid.NewString()[:8]
	e.checkTask(t, org.UID, cloudRegion)
	e.checkTask(t, other.UID, cloudRegion)

	groups, _, err = e.svc.Claimable(ctx, cloud(cloudRegion, 1))
	r.NoError(err)
	r.Len(groups, 1)
	r.Empty(groups[0].Org)
	r.Equal(cloudRegion, groups[0].Region)
}

func testWatcherRelaysEvents(t *testing.T, e *env) {
	t.Helper()

	r := require.New(t)
	events := notifier.NewLocalEventNotifier()
	t.Cleanup(func() { _ = events.Close() })

	e.svc.SetNotifier(events)

	org := e.org(t)
	region := privateRegion()
	rec := recordSignals(t, e.svc.Signals(), org.UID, region)

	// MaxSleep of an hour: only the event can wake the watcher.
	startWatcher(t, e, events, time.Hour, time.Hour)
	time.Sleep(50 * time.Millisecond)

	e.checkTask(t, org.UID, region)

	sig := rec.next(t, 2*time.Second)
	r.Equal(workertasks.Signal{Org: org.UID, Region: region, Kind: fakeKind}, sig)

	// A malformed event is dropped, the watcher keeps going.
	r.NoError(events.Notify(t.Context(), workertasks.EventTaskAvailable, "not json"))
	e.checkTask(t, org.UID, region)
	rec.next(t, 2*time.Second)
}

func testWatcherSleepsUntilDeadline(t *testing.T, e *env) {
	t.Helper()

	r := require.New(t)
	ctx := t.Context()
	events := notifier.NewLocalEventNotifier()
	t.Cleanup(func() { _ = events.Close() })

	e.svc.SetNotifier(events)

	org := e.org(t)
	region := privateRegion()
	rec := recordSignals(t, e.svc.Signals(), org.UID, region)

	startWatcher(t, e, events, time.Hour, time.Hour)
	time.Sleep(50 * time.Millisecond)

	// A task claimable in 400 ms: its event moves the watcher's wake-up, and
	// nobody is signaled before. The first signal's own time is compared with
	// the deadline: a quiet window counted from Create's return would overlap
	// the deadline whenever the insert is slow.
	check := models.NewCheck(org.UID, "c-"+uuid.NewString()[:8], "http")
	check.Enabled = false
	r.NoError(e.db.CreateCheck(ctx, check))

	task := models.NewWorkerTask(org.UID, fakeKind, region)
	task.CheckUID = &check.UID
	task.NotBefore = time.Now().Add(400 * time.Millisecond)
	r.NoError(e.svc.Create(ctx, task))

	sig := rec.nextRecorded(t, 3*time.Second)
	r.Equal(fakeKind, sig.Kind)
	r.False(sig.at.Before(task.NotBefore), "signaled %s before the deadline", task.NotBefore.Sub(sig.at))

	// The signal leads to the claim.
	claim, err := e.svc.Claim(ctx, agent(org.UID, region))
	r.NoError(err)
	r.Equal(task.UID, claim.UID)
}

func testWatcherSignalsExpiredLease(t *testing.T, e *env) {
	t.Helper()

	r := require.New(t)
	ctx := t.Context()

	org := e.org(t)
	region := privateRegion()
	dead := agent(org.UID, region)
	task := e.checkTask(t, org.UID, region)

	_, err := e.svc.Claim(ctx, dead)
	r.NoError(err)

	// The worker died: its lease runs out in 400 ms.
	leaseUntil := time.Now().UTC().Add(400 * time.Millisecond)
	_, err = e.db.DB().NewUpdate().Model((*models.WorkerTask)(nil)).
		Set("lease_until = ?", leaseUntil).
		Where("uid = ?", task.UID).Exec(ctx)
	r.NoError(err)

	rec := recordSignals(t, e.svc.Signals(), org.UID, region)
	startWatcher(t, e, nil, time.Hour, time.Hour)

	sig := rec.nextRecorded(t, 3*time.Second)
	r.False(sig.at.Before(leaseUntil), "signaled %s before the lease ended", leaseUntil.Sub(sig.at))

	claim, err := e.svc.Claim(ctx, agent(org.UID, region))
	r.NoError(err)
	r.Equal(task.UID, claim.UID)
}

func testWatcherResignals(t *testing.T, e *env) {
	t.Helper()

	org := e.org(t)
	region := privateRegion()
	e.checkTask(t, org.UID, region)

	// Nobody claims: one signal, then none until Resignal.
	rec := recordSignals(t, e.svc.Signals(), org.UID, region)
	startWatcher(t, e, nil, 20*time.Millisecond, time.Hour)

	rec.next(t, 2*time.Second)
	rec.none(t, 200*time.Millisecond)

	rec2 := recordSignals(t, e.svc.Signals(), org.UID, region)
	startWatcher(t, e, nil, 20*time.Millisecond, 50*time.Millisecond)

	rec2.next(t, 2*time.Second)
	rec2.next(t, 2*time.Second)
}

func testServiceAnnouncesStateChanges(t *testing.T, e *env) {
	t.Helper()

	r := require.New(t)
	ctx := t.Context()
	events := notifier.NewLocalEventNotifier()
	t.Cleanup(func() { _ = events.Close() })

	e.svc.SetNotifier(events)

	listened := events.Listen(workertasks.EventTaskAvailable)
	t.Cleanup(func() { events.Unlisten(workertasks.EventTaskAvailable, listened) })

	org := e.org(t)
	region := privateRegion()
	identity := agent(org.UID, region)

	// The next event of this test's org.
	next := func() workertasks.Signal {
		for {
			select {
			case payload := <-listened:
				var sig workertasks.Signal
				r.NoError(json.Unmarshal([]byte(payload), &sig))

				if sig.Org == org.UID {
					return sig
				}
			case <-time.After(2 * time.Second):
				t.Fatal("no event")
			}
		}
	}

	task := e.checkTask(t, org.UID, region)
	sig := next()
	r.Nil(sig.At)

	// A failed slice is announced for its retry time.
	_, err := e.svc.Claim(ctx, identity)
	r.NoError(err)
	r.NoError(e.svc.FailSlice(ctx, task.UID, identity.UID, "boom"))

	sig = next()
	r.NotNil(sig.At)
	r.WithinDuration(time.Now().Add(workertasks.SliceRetryDelay), *sig.At, 5*time.Second)

	// A deferral is announced for its new not_before.
	e.makeDue(t, task.UID)
	e.hooks.deferNext.Store(true)
	claim, err := e.svc.Claim(ctx, identity)
	r.NoError(err)
	r.Nil(claim)

	sig = next()
	r.NotNil(sig.At)
	r.WithinDuration(time.Now().Add(time.Hour), *sig.At, 5*time.Second)
}

func testHubWithoutNotifier(t *testing.T, e *env) {
	t.Helper()

	org := e.org(t)
	region := privateRegion()
	rec := recordSignals(t, e.svc.Signals(), org.UID, region)

	// No event bus: the service signals its own process directly.
	e.checkTask(t, org.UID, region)
	rec.next(t, time.Second)
}

// Reconnects is a notifier whose reconnects the test triggers.
type reconnecting struct {
	*notifier.LocalEventNotifier

	reconnects chan struct{}
}

func (n *reconnecting) ReconnectEvents() <-chan struct{} { return n.reconnects }

func TestWatcherSignalsEveryWorkerOnReconnect(t *testing.T) {
	t.Parallel()

	e := newEnv(t, newSQLiteDB(t))
	events := &reconnecting{LocalEventNotifier: notifier.NewLocalEventNotifier(), reconnects: make(chan struct{}, 1)}
	t.Cleanup(func() { _ = events.Close() })

	anyCh := make(chan struct{}, 4)
	t.Cleanup(e.svc.Signals().Subscribe(func(sig workertasks.Signal) {
		if sig.IsAny() {
			anyCh <- struct{}{}
		}
	}))

	startWatcher(t, e, events, time.Hour, time.Hour)
	events.reconnects <- struct{}{}

	select {
	case <-anyCh:
	case <-time.After(2 * time.Second):
		t.Fatal("no signal after the reconnect")
	}

	close(events.reconnects)
	time.Sleep(20 * time.Millisecond)
}

func TestSignalScopes(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	private := workertasks.Signal{Org: "o1", Region: "@lab", Kind: "crawl"}
	r.True(private.ForAgent("o1", "@lab"))
	r.False(private.ForAgent("o2", "@lab"))
	r.False(private.ForAgent("o1", "@other"))
	r.False(private.ForCloud("eu-west"))
	r.Equal([]string{"crawl"}, private.Kinds())

	cloudSig := workertasks.Signal{Region: "eu", Kind: "crawl"}
	r.True(cloudSig.ForCloud("eu-west-1"))
	r.False(cloudSig.ForCloud("us-east"))
	r.False(cloudSig.ForAgent("o1", "@lab"))

	// The Postgres notifier maps "." to "_" and back: an underscore would not
	// survive the round trip.
	r.NotContains(workertasks.EventTaskAvailable, "_")

	anySig := workertasks.Signal{}
	r.True(anySig.ForAgent("o1", "@lab"))
	r.True(anySig.ForCloud("us-east"))
	r.Nil(anySig.Kinds())
}

func TestAnnounceJobs(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	events := notifier.NewLocalEventNotifier()
	t.Cleanup(func() { _ = events.Close() })

	listened := events.Listen(workertasks.EventTaskAvailable)

	region := "@lab"
	later := time.Now().Add(time.Hour)
	fast := &models.CheckJob{OrganizationUID: "o1", Region: &region, Type: "http"}
	due := &models.CheckJob{OrganizationUID: "o1", Region: &region, Type: "crawl", Lane: models.LaneBulk}
	scheduled := &models.CheckJob{OrganizationUID: "o1", Type: "crawl", Lane: models.LaneBulk, ScheduledAt: &later}

	workertasks.AnnounceJobs(t.Context(), events, []*models.CheckJob{fast, due, scheduled})
	workertasks.AnnounceJobs(t.Context(), nil, []*models.CheckJob{due})

	var first, second workertasks.Signal
	r.NoError(json.Unmarshal([]byte(<-listened), &first))
	r.NoError(json.Unmarshal([]byte(<-listened), &second))

	r.Equal(workertasks.Signal{Org: "o1", Region: "@lab", Kind: "crawl"}, first)
	r.Empty(second.Org)
	r.Empty(second.Region)
	r.NotNil(second.At)

	select {
	case payload := <-listened:
		t.Fatalf("unexpected event %s", payload)
	default:
	}
}
