package tasks

import (
	"slices"
	"sync"
)

// Signaler is a Client whose server signals claimable tasks (spec
// 2026-12-19-01). TaskSignals returns a channel that receives the kinds with
// work (nil or empty: any kind); SignalsTasks reports whether the server
// announced the signal. With it, the loop claims only after a signal, never
// on a timer.
type Signaler interface {
	TaskSignals() <-chan []string
	SignalsTasks() bool
}

// SignalQueue is the coalescing channel behind a Signaler: one queued signal
// at most, a push never blocks, and a push onto a queued signal merges both
// (any kind wins over a list of kinds). A burst never blocks its sender and
// never loses the last signal.
type SignalQueue struct {
	mu sync.Mutex
	ch chan []string
}

// NewSignalQueue builds an empty queue.
func NewSignalQueue() *SignalQueue {
	return &SignalQueue{ch: make(chan []string, 1)}
}

// C is the channel the loop reads.
func (q *SignalQueue) C() <-chan []string {
	return q.ch
}

// Push queues a signal for kinds (nil or empty: any kind).
func (q *SignalQueue) Push(kinds []string) {
	q.mu.Lock()
	defer q.mu.Unlock()

	kinds = slices.Clone(kinds)

	for {
		select {
		case q.ch <- kinds:
			return
		default:
		}

		// A signal is already queued: take it back and queue the merge. Only
		// senders hold mu, so once taken the slot stays free for the merge;
		// when the reader took it first, the next round sends kinds as is.
		select {
		case queued := <-q.ch:
			kinds = mergeKinds(queued, kinds)
		default:
		}
	}
}

// mergeKinds is the union of two kind lists, nil (any) when either is.
func mergeKinds(queued, pushed []string) []string {
	if len(queued) == 0 || len(pushed) == 0 {
		return nil
	}

	out := slices.Clone(queued)

	for _, kind := range pushed {
		if !slices.Contains(out, kind) {
			out = append(out, kind)
		}
	}

	return out
}

// matchesKind reports whether a signal for kinds concerns kind.
func matchesKind(kinds []string, kind string) bool {
	return len(kinds) == 0 || slices.Contains(kinds, kind)
}
