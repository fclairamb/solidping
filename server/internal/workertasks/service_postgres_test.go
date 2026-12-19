package workertasks_test

import (
	"fmt"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/postgres"
	"github.com/fclairamb/solidping/server/internal/notifier"
	"github.com/fclairamb/solidping/server/internal/testsupport"
	"github.com/fclairamb/solidping/server/internal/workertasks"
)

// portWorkerTasksPG is distinct from every other embedded-Postgres test port
// (see db/postgres/postgres_headroom_postgres_test.go).
const portWorkerTasksPG = 15807

// TestService_Postgres runs the service suite on a real Postgres: the claim
// statement there takes FOR UPDATE SKIP LOCKED. Then the Watcher suite on
// LISTEN/NOTIFY, and two replicas. Self-skips under -short.
func TestService_Postgres(t *testing.T) {
	t.Parallel()

	if testing.Short() {
		t.Skip("skipping embedded-postgres test in -short mode")
	}

	dbSvc, err := postgres.New(t.Context(), &postgres.Config{Embedded: true, Port: portWorkerTasksPG, RunMode: "test"})
	if err != nil {
		testsupport.PostgresUnavailable(t, err)
	}

	t.Cleanup(func() { _ = dbSvc.Close() })

	if initErr := dbSvc.Initialize(t.Context()); initErr != nil {
		testsupport.PostgresInitFailed(t, initErr)
	}

	runServiceSuite(t, dbSvc)

	connString := fmt.Sprintf("postgres://postgres:postgres@localhost:%d/solidping_test?sslmode=disable",
		portWorkerTasksPG)

	//nolint:paralleltest // after the parallel suite: the notifiers share the instance's 10 connections
	t.Run("Watcher", func(t *testing.T) {
		runWatcherSuite(t, dbSvc, pgNotifier(t, dbSvc, connString))
	})

	//nolint:paralleltest // its own notifier: any event wakes a Watcher
	t.Run("WakesOnEvent", func(t *testing.T) {
		testWatcherWakesOnEvent(t, dbSvc, pgNotifier(t, dbSvc, connString))
	})

	//nolint:paralleltest // two more notifiers on the instance's 10 connections
	t.Run("MultiReplica", func(t *testing.T) {
		testMultiReplica(t, dbSvc, connString)
	})
}

func pgNotifier(t *testing.T, dbSvc db.Service, connString string) notifier.EventNotifier {
	t.Helper()

	events, err := notifier.NewPgEventNotifier(dbSvc.DB(), connString, slog.Default())
	require.NoError(t, err)
	t.Cleanup(func() { _ = events.Close() })

	return events
}

// A task created through replica B (its own notifier) is signaled to, then
// claimed by, an agent connected to replica A.
func testMultiReplica(t *testing.T, dbSvc db.Service, connString string) {
	t.Helper()

	r := require.New(t)

	replicaA := newWatchEnv(t, dbSvc, pgNotifier(t, dbSvc, connString), workertasks.TaskKind{})

	replicaB := workertasks.NewService(dbSvc.DB())
	replicaB.RegisterKind(workertasks.TaskKind{Name: replicaA.kind})
	replicaB.SetNotifier(pgNotifier(t, dbSvc, connString))

	sub := replicaA.subscribe(t)
	replicaA.watch(t, func(w *workertasks.Watcher) { w.MaxSleep = time.Hour })

	// LISTEN is established asynchronously.
	time.Sleep(500 * time.Millisecond)

	task := replicaA.newTask(t, time.Time{})
	r.NoError(replicaB.Create(t.Context(), task))

	r.Equal([]string{replicaA.kind}, expectSignal(t, sub, 10*time.Second))

	claim, err := replicaA.svc.Claim(t.Context(), replicaA.agent())
	r.NoError(err)
	r.Equal(task.UID, claim.UID)
}
