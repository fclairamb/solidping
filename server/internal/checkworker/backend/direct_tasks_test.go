package backend_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkworker/backend"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/workertasks"
)

// The in-process client gets the signals of its region, never a private
// region's, starts with one signal (work that waited for it), and stops
// receiving once closed.
func TestDirectTaskClientSignals(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	dbSvc, err := sqlite.New(t.Context(), sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(t.Context()))
	t.Cleanup(func() { _ = dbSvc.Close() })

	svc := workertasks.NewService(dbSvc.DB())
	client := backend.NewDirectTaskClient(svc, func() workertasks.WorkerIdentity {
		return workertasks.WorkerIdentity{UID: "w1", Region: "eu-west-1"}
	})

	r.True(client.SignalsTasks())

	receive := func() ([]string, bool) {
		select {
		case kinds := <-client.TaskSignals():
			return kinds, true
		case <-time.After(50 * time.Millisecond):
			return nil, false
		}
	}

	kinds, ok := receive()
	r.True(ok, "one signal at start")
	r.Nil(kinds)

	svc.Publish(workertasks.Signal{Org: "o1", Region: "@lab", Kind: "discovery"})
	_, ok = receive()
	r.False(ok, "a private region's work")

	svc.Publish(workertasks.Signal{Org: "o1", Region: "eu-west-1", Kind: "crawl"})
	kinds, ok = receive()
	r.True(ok)
	r.Equal([]string{"crawl"}, kinds)

	client.Close()
	svc.Publish(workertasks.Signal{All: true})
	_, ok = receive()
	r.False(ok, "closed")
}
