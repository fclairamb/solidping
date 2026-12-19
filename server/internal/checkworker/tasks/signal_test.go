package tasks_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkworker/tasks"
)

func TestSignalQueueCoalesces(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	queue := tasks.NewSignalQueue()

	// A burst never blocks and merges into one signal.
	queue.Push([]string{"crawl"})
	queue.Push([]string{"discovery", "crawl"})
	r.ElementsMatch([]string{"crawl", "discovery"}, <-queue.C())

	// Any kind wins over a list.
	queue.Push([]string{"crawl"})
	queue.Push(nil)
	queue.Push([]string{"rewrap"})
	r.Empty(<-queue.C())

	select {
	case kinds := <-queue.C():
		t.Fatalf("unexpected second signal %v", kinds)
	default:
	}
}
