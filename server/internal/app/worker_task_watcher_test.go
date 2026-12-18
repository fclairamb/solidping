package app

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/app/services"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/notifier"
	"github.com/fclairamb/solidping/server/internal/workertasks"
)

// The replica's worker-task Watcher runs until the runners stop, and hands
// the events of every replica to the workers connected here.
func TestStartWorkerTaskWatcher(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	dbSvc, err := sqlite.New(t.Context(), sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(t.Context()))
	t.Cleanup(func() { _ = dbSvc.Close() })

	events := notifier.NewLocalEventNotifier()
	t.Cleanup(func() { _ = events.Close() })

	tasks := workertasks.NewService(dbSvc.DB())
	tasks.RegisterKind(workertasks.TaskKind{Name: "crawl"})

	sub := tasks.Subscribe(nil)
	t.Cleanup(sub.Close)

	(&Server{}).startWorkerTaskWatcher(t.Context()) // no services: nothing to watch

	srv := &Server{services: &services.Registry{WorkerTasks: tasks, EventNotifier: events}}

	ctx, cancel := context.WithCancel(t.Context())
	srv.startWorkerTaskWatcher(ctx)

	r.Eventually(func() bool {
		workertasks.Notify(ctx, events, workertasks.Signal{Org: "o1", Region: "@lab", Kind: "crawl"})

		select {
		case kinds := <-sub.C():
			return len(kinds) == 1 && kinds[0] == "crawl"
		case <-time.After(50 * time.Millisecond):
			return false
		}
	}, 5*time.Second, time.Millisecond)

	cancel()
	srv.workersWg.Wait()
}
