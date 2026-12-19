package backend_test

import (
	"context"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/checkworker/backend"
	"github.com/fclairamb/solidping/server/internal/checkworker/tasks"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/workertasks"
)

// The identity hello's signalsTasks reaches the task client, and each
// tasks-available frame reaches its signal channel (spec 2026-12-19-01).
func TestHTTPTaskClientSignals(t *testing.T) {
	t.Parallel()

	for _, signals := range []bool{true, false} {
		t.Run(map[bool]string{true: "signaling server", false: "older server"}[signals], func(t *testing.T) {
			t.Parallel()

			r := require.New(t)

			fake := newFakeAgentServer(t, "@dc1")
			fake.signalsTasks = signals
			fake.handle(func(_ int, conn *websocket.Conn) {
				if signals {
					_ = wsjson.Write(context.Background(), conn, agents.ServerFrame{
						Type: agents.MsgTypeTasksAvailable, Kinds: []string{"crawl"},
					})
				}

				fake.serveReads(conn)
			})

			keys, err := agents.GenerateAgentKeys()
			r.NoError(err)

			wsBackend := backend.NewWSBackend(fake.server.URL, "", "agent",
				&backend.Identity{AgentKeys: *keys, AgentUID: "agent-1"}, nil)

			_, err = wsBackend.Register(t.Context(), nil)
			r.NoError(err)

			var client tasks.Signaler = wsBackend.TaskClient()
			r.Equal(signals, client.SignalsTasks())

			if !signals {
				return
			}

			select {
			case kinds := <-client.TaskSignals():
				r.Equal([]string{"crawl"}, kinds)
			case <-time.After(5 * time.Second):
				t.Fatal("the tasks-available frame never reached the task loop")
			}
		})
	}
}

// The in-process client always signals: once at start, then on each signal
// of a cloud region its worker serves.
func TestDirectTaskClientSignals(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	dbSvc, err := sqlite.New(t.Context(), sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(t.Context()))
	t.Cleanup(func() { _ = dbSvc.Close() })

	svc := workertasks.NewService(dbSvc.DB())
	region := "eu-west-1"
	client := backend.NewDirectTaskClient(svc, func() workertasks.WorkerIdentity {
		return workertasks.WorkerIdentity{UID: "w1", Region: region}
	})

	r.True(client.SignalsTasks())

	signals := client.TaskSignals()
	r.Equal(signals, client.TaskSignals(), "one subscription")

	next := func() []string {
		t.Helper()

		select {
		case kinds := <-signals:
			return kinds
		case <-time.After(2 * time.Second):
			t.Fatal("no signal")

			return nil
		}
	}

	none := func() {
		t.Helper()

		select {
		case kinds := <-signals:
			t.Fatalf("unexpected signal %v", kinds)
		case <-time.After(50 * time.Millisecond):
		}
	}

	r.Nil(next(), "the first drain covers what was claimable before")

	svc.Signals().Publish(workertasks.Signal{Region: "eu", Kind: "crawl"})
	r.Equal([]string{"crawl"}, next())

	svc.Signals().Publish(workertasks.Signal{Org: "o1", Region: "@dc1", Kind: "crawl"})
	svc.Signals().Publish(workertasks.Signal{Region: "us-east", Kind: "crawl"})
	none()

	svc.Signals().Publish(workertasks.Signal{})
	r.Nil(next(), "a reconnect signal concerns every worker")
}
