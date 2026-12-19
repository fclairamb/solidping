package workertasks_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/notifier"
	"github.com/fclairamb/solidping/server/internal/workertasks"
)

// expectSignal waits for one signal on sub and returns its kinds.
func expectSignal(t *testing.T, sub *workertasks.Subscription, within time.Duration) []string {
	t.Helper()

	select {
	case kinds := <-sub.C():
		return kinds
	case <-time.After(within):
		t.Fatal("no worker-task signal")

		return nil
	}
}

// expectNoSignal fails when sub receives a signal within d.
func expectNoSignal(t *testing.T, sub *workertasks.Subscription, d time.Duration) {
	t.Helper()

	select {
	case kinds := <-sub.C():
		t.Fatalf("unexpected worker-task signal %v", kinds)
	case <-time.After(d):
	}
}

func agentSub(svc *workertasks.Service, orgUID, region string) *workertasks.Subscription {
	return svc.Subscribe(func(sig workertasks.Signal) bool { return sig.MatchesAgent(orgUID, region) })
}

var errDue = errors.New("due failed")

func TestSignalMatching(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	task := workertasks.Signal{Org: "o1", Region: "@lab", Kind: "discovery"}
	r.True(task.MatchesAgent("o1", "@lab"))
	r.False(task.MatchesAgent("o2", "@lab"), "another org")
	r.False(task.MatchesAgent("o1", "@other"), "another region")
	r.False(task.MatchesCloud("@lab"), "a cloud worker never serves a private region")
	r.Equal([]string{"discovery"}, task.Kinds())

	anyRegion := workertasks.Signal{Org: "o1", Kind: "crawl"}
	r.True(anyRegion.MatchesAgent("o1", "@lab"))
	r.True(anyRegion.MatchesCloud("eu-west-1"))

	cloud := workertasks.Signal{Org: "o1", Region: "eu", Kind: "crawl"}
	r.True(cloud.MatchesCloud("eu-west-1"), "a crawl job's region is a prefix of the worker's")
	r.False(cloud.MatchesCloud("us-east-1"))

	all := workertasks.Signal{All: true}
	r.True(all.MatchesAgent("o9", "@x"))
	r.True(all.MatchesCloud("@x"))
	r.Nil(all.Kinds())

	r.True(workertasks.ParseSignal("not json").All, "an unreadable event reaches everyone")
	r.Equal(task, workertasks.ParseSignal(`{"org":"o1","region":"@lab","kind":"discovery"}`))
}

func TestCoalesce(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ch := make(chan []string, 1)

	workertasks.Coalesce(ch, []string{"a"})
	workertasks.Coalesce(ch, []string{"b"})
	workertasks.Coalesce(ch, []string{"a"})
	r.Equal([]string{"a", "b"}, <-ch, "queued kinds merge, never block")

	workertasks.Coalesce(ch, []string{"a"})
	workertasks.Coalesce(ch, []string{})
	r.Nil(<-ch, "any kind absorbs the others")

	workertasks.Coalesce(ch, nil)
	workertasks.Coalesce(ch, []string{"a"})
	r.Nil(<-ch)
}

func TestSubscriptions(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	svc := workertasks.NewService(newSQLiteDB(t).DB())

	mine := agentSub(svc, "o1", "@lab")
	every := svc.Subscribe(nil)

	svc.Publish(workertasks.Signal{Org: "o2", Region: "@lab", Kind: "k"})
	r.Equal([]string{"k"}, expectSignal(t, every, time.Second))
	expectNoSignal(t, mine, 20*time.Millisecond)

	mine.Nudge(nil)
	r.Nil(expectSignal(t, mine, time.Second))
	expectNoSignal(t, every, 20*time.Millisecond)

	mine.Close()
	mine.Close()
	svc.Publish(workertasks.Signal{All: true})
	expectNoSignal(t, mine, 20*time.Millisecond)
	r.Nil(expectSignal(t, every, time.Second))

	// Nothing to do without a notifier.
	workertasks.Notify(t.Context(), nil, workertasks.Signal{All: true})
}

// testSignals: the writes that make a task claimable now signal it, scoped to
// its org and region; those that make it claimable later do not nudge.
func testSignals(t *testing.T, e *env) {
	t.Helper()

	r := require.New(t)
	ctx := t.Context()

	org := e.org(t)
	region := "@sig-" + uuid.NewString()[:6]
	sub := agentSub(e.svc, org.UID, region)
	t.Cleanup(sub.Close)

	other := e.org(t)
	e.checkTask(t, other.UID, region)
	expectNoSignal(t, sub, 20*time.Millisecond)

	task := e.checkTask(t, org.UID, region)
	r.Equal([]string{fakeKind}, expectSignal(t, sub, time.Second), "a created task")

	worker := agent(org.UID, region)
	_, err := e.svc.Claim(ctx, worker)
	r.NoError(err)
	expectNoSignal(t, sub, 20*time.Millisecond)

	r.NoError(e.svc.Step(ctx, task.UID, worker.UID, workertasks.StepRequest{State: json.RawMessage(`{}`)}))
	r.Equal([]string{fakeKind}, expectSignal(t, sub, time.Second), "the next slice")

	_, err = e.svc.Claim(ctx, worker)
	r.NoError(err)
	r.NoError(e.svc.FailSlice(ctx, task.UID, worker.UID, "boom"))
	expectNoSignal(t, sub, 20*time.Millisecond) // claimable only after SliceRetryDelay

	// A deferred claim is claimable later: no nudge.
	deferred := e.checkTask(t, org.UID, region)
	expectSignal(t, sub, time.Second)
	e.hooks.deferNext.Store(true)

	claim, err := e.svc.Claim(ctx, agent(org.UID, region))
	r.NoError(err)
	r.Nil(claim)
	r.Equal(models.WorkerTaskStatusPending, e.row(t, deferred.UID).Status)
	expectNoSignal(t, sub, 20*time.Millisecond)

	// With a notifier, the signal is an event every replica's Watcher reads.
	events := notifier.NewLocalEventNotifier()
	t.Cleanup(func() { _ = events.Close() })

	payloads := events.Listen(workertasks.EventAvailable)
	e.svc.SetNotifier(events)

	job := e.jobTask(t, org.UID, region)
	expectNoSignal(t, sub, 20*time.Millisecond)

	select {
	case payload := <-payloads:
		r.Equal(workertasks.Signal{Org: org.UID, Region: region, Kind: fakeKind}, workertasks.ParseSignal(payload))
	case <-time.After(time.Second):
		t.Fatalf("no %s event for task %s", workertasks.EventAvailable, job.UID)
	}
}

// testMaterializeSignals: the tasks a claim's Materialize creates are
// signaled once its transaction committed, for the worker's other slots.
func testMaterializeSignals(t *testing.T, e *env) {
	t.Helper()

	r := require.New(t)
	ctx := t.Context()

	org := e.org(t)
	region := "@mat-" + uuid.NewString()[:6]
	kind := "mat-" + uuid.NewString()[:8]

	e.svc.RegisterKind(workertasks.TaskKind{
		Name: kind,
		Materialize: func(ctx context.Context, tx bun.IDB, identity *workertasks.WorkerIdentity) error {
			for range 2 {
				job := models.NewJob(&identity.OrgUID, "discovery")
				if _, err := tx.NewInsert().Model(job).Exec(ctx); err != nil {
					return err
				}

				task := models.NewWorkerTask(identity.OrgUID, kind, identity.Region)
				task.JobUID = &job.UID

				if _, err := e.svc.CreateIfNone(ctx, tx, task); err != nil {
					return err
				}
			}

			return nil
		},
	})

	sub := agentSub(e.svc, org.UID, region)
	t.Cleanup(sub.Close)

	worker := agent(org.UID, region)
	worker.Kinds = []string{kind}
	worker.Slots = 2

	claim, err := e.svc.Claim(ctx, worker)
	r.NoError(err)
	r.NotNil(claim)
	r.Equal([]string{kind}, expectSignal(t, sub, time.Second))
}

// testHasClaimable: the post-hello check finds claimable tasks and a kind's
// due work, scoped like the claim.
func testHasClaimable(t *testing.T, e *env) {
	t.Helper()

	r := require.New(t)
	ctx := t.Context()

	org := e.org(t)
	region := "@has-" + uuid.NewString()[:6]
	identity := &workertasks.WorkerIdentity{UID: uuid.NewString(), Region: region, OrgUID: org.UID, IsAgent: true}

	has := func(identity *workertasks.WorkerIdentity) bool {
		found, err := e.svc.HasClaimable(ctx, identity)
		r.NoError(err)

		return found
	}

	r.False(has(identity), "nothing yet")

	task := e.checkTask(t, org.UID, region)
	r.True(has(identity))
	r.False(has(&workertasks.WorkerIdentity{
		UID: uuid.NewString(), Region: region, OrgUID: e.org(t).UID, IsAgent: true,
	}), "another org")
	r.False(has(&workertasks.WorkerIdentity{UID: uuid.NewString(), Region: region}), "a cloud worker, private region")
	r.False(has(&workertasks.WorkerIdentity{
		UID: identity.UID, Region: region, OrgUID: org.UID, IsAgent: true, Kinds: []string{"unknown"},
	}), "no known kind")

	holder := agent(org.UID, region)
	claim, err := e.svc.Claim(ctx, holder)
	r.NoError(err)
	r.Equal(task.UID, claim.UID)
	r.False(has(identity), "held under a live lease")

	e.expireLease(t, task.UID)
	r.True(has(identity), "a dead worker's lease expired")

	// A kind's due work counts too, and its error is reported.
	holder = agent(org.UID, region)
	_, err = e.svc.Claim(ctx, holder)
	r.NoError(err)
	r.NoError(e.svc.FailSlice(ctx, task.UID, holder.UID, "boom"))
	r.False(has(identity))

	dueErr := errDue
	due := false

	e.svc.RegisterKind(workertasks.TaskKind{
		Name: "due-" + uuid.NewString()[:8],
		Due: &workertasks.DueHooks{Has: func(context.Context, bun.IDB, *workertasks.WorkerIdentity) (bool, error) {
			if dueErr != nil {
				return false, dueErr
			}

			return due, nil
		}},
	})

	_, err = e.svc.HasClaimable(ctx, identity)
	r.ErrorIs(err, dueErr)

	dueErr = nil
	r.False(has(identity))

	due = true
	r.True(has(identity))
}
