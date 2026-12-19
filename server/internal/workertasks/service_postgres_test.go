package workertasks_test

import (
	"fmt"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/postgres"
	"github.com/fclairamb/solidping/server/internal/notifier"
	"github.com/fclairamb/solidping/server/internal/testsupport"
)

// portWorkerTasksPG is distinct from every other embedded-Postgres test port
// (see db/postgres/postgres_headroom_postgres_test.go).
const portWorkerTasksPG = 15807

// TestService_Postgres runs the service suite on a real Postgres: the claim
// statement there takes FOR UPDATE SKIP LOCKED. Self-skips under -short.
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
}

// portWorkerTasksReplicasPG is distinct from every other embedded-Postgres
// test port.
const portWorkerTasksReplicasPG = 15809

// TestWatcherAcrossReplicas_Postgres: a task created through replica B's
// event bus is signaled to, and claimed by, an agent connected to replica A
// (spec 2026-12-19-01). Self-skips under -short.
func TestWatcherAcrossReplicas_Postgres(t *testing.T) {
	t.Parallel()

	if testing.Short() {
		t.Skip("skipping embedded-postgres test in -short mode")
	}

	r := require.New(t)
	ctx := t.Context()

	dbSvc, err := postgres.NewEmbedded(ctx, "workertasks-replicas", portWorkerTasksReplicasPG, false, "", false, 0)
	if err != nil {
		testsupport.PostgresUnavailable(t, err)
	}

	t.Cleanup(func() { _ = dbSvc.Close() })

	if initErr := dbSvc.Initialize(ctx); initErr != nil {
		testsupport.PostgresInitFailed(t, initErr)
	}

	connString := fmt.Sprintf("postgres://postgres:postgres@localhost:%d/solidping_test?sslmode=disable",
		portWorkerTasksReplicasPG)

	busA, err := notifier.NewPgEventNotifier(dbSvc.DB(), connString, slog.Default())
	r.NoError(err)
	t.Cleanup(func() { _ = busA.Close() })

	busB, err := notifier.NewPgEventNotifier(dbSvc.DB(), connString, slog.Default())
	r.NoError(err)
	t.Cleanup(func() { _ = busB.Close() })

	replicaA, replicaB := newEnv(t, dbSvc), newEnv(t, dbSvc)
	replicaA.svc.SetNotifier(busA)
	replicaB.svc.SetNotifier(busB)

	org := replicaA.org(t)
	region := privateRegion()
	rec := recordSignals(t, replicaA.svc.Signals(), org.UID, region)

	startWatcher(t, replicaA, busA, time.Hour, time.Hour)
	time.Sleep(200 * time.Millisecond) // the LISTEN session is up

	task := replicaB.checkTask(t, org.UID, region)

	rec.next(t, 5*time.Second)

	claim, err := replicaA.svc.Claim(ctx, agent(org.UID, region))
	r.NoError(err)
	r.Equal(task.UID, claim.UID)
}
