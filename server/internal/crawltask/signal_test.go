package crawltask

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/workertasks"
)

// runDueSignal: a crawl job that becomes due is signaled to its agent by the
// watcher, with no claim before the signal, then runs (spec 2026-12-19-01).
func runDueSignal(t *testing.T, dbSvc db.Service) {
	t.Helper()

	r := require.New(t)
	ctx := t.Context()
	h := newHarness(t, dbSvc, nil)
	web := site(t, 3)
	region := "@sig-" + h.org.UID[:6]
	agent := agentWorker(h.org.UID, region)

	check := h.crawl(h.org.UID, region, siteConfig(web.URL))
	dueAt := time.Now().Add(400 * time.Millisecond).UTC()
	_, err := dbSvc.DB().NewUpdate().Model((*models.CheckJob)(nil)).
		Set("scheduled_at = ?", dueAt).Set("effective_scheduled_at = ?", dueAt).
		Where("check_uid = ?", check.UID).Exec(ctx)
	r.NoError(err)

	// Not due yet: nothing claimable, the schedule is the next deadline.
	groups, next, err := h.tasks.Claimable(ctx, agent)
	r.NoError(err)
	r.Empty(groups)
	r.WithinDuration(dueAt, next, time.Millisecond)

	signals := make(chan workertasks.Signal, 8)
	t.Cleanup(h.tasks.Signals().Subscribe(func(sig workertasks.Signal) {
		if sig.ForAgent(h.org.UID, region) {
			signals <- sig
		}
	}))

	watcher := workertasks.NewWatcher(h.tasks, nil)
	watcher.MaxSleep = time.Hour

	watchCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})

	go func() {
		watcher.Run(watchCtx)
		close(done)
	}()

	t.Cleanup(func() {
		cancel()
		<-done
	})

	var sig workertasks.Signal

	select {
	case sig = <-signals:
	case <-time.After(5 * time.Second):
		t.Fatal("the due crawl was never signaled")
	}

	r.False(time.Now().Before(dueAt), "signaled before the job was due")
	r.Equal(workertasks.Signal{Org: h.org.UID, Region: region, Kind: Kind}, sig)
	r.Empty(h.tasksOf(check), "no claim before the signal: the job is not a task yet")

	groups, _, err = h.tasks.Claimable(ctx, agent)
	r.NoError(err)
	r.Len(groups, 1)

	since := time.Now()
	h.runToEnd(agent, check)
	r.Len(h.results(check, since), 1)

	// The run leased the job and rescheduled it: nothing due any more.
	groups, _, err = h.tasks.Claimable(ctx, agent)
	r.NoError(err)
	r.Empty(groups)
}

func TestDueCrawlIsSignaled_SQLite(t *testing.T) {
	t.Parallel()

	runDueSignal(t, newSQLite(t))
}
