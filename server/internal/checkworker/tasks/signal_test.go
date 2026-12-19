package tasks_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkworker/tasks"
	"github.com/fclairamb/solidping/server/internal/workertasks"
)

var errTransient = errors.New("transient")

// claimStep is one scripted claim answer.
type claimStep func() (*workertasks.Claim, error)

func task(uid string) claimStep {
	return func() (*workertasks.Claim, error) { return &workertasks.Claim{UID: uid, Kind: "fake"}, nil }
}

func nothing() claimStep {
	return func() (*workertasks.Claim, error) { return nil, nil }
}

func failing() claimStep {
	return func() (*workertasks.Claim, error) { return nil, errTransient }
}

// signalClient is a tasks.Signaler: its claims follow a script (then answer
// nothing) and the test sends the signals.
type signalClient struct {
	mu      sync.Mutex
	script  []claimStep
	onClaim func(n int32)

	signals  chan []string
	signaled bool
	claims   atomic.Int32
	finished atomic.Int32
}

func newSignalClient(signaled bool, script ...claimStep) *signalClient {
	return &signalClient{script: script, signals: make(chan []string, 1), signaled: signaled}
}

func (c *signalClient) TaskSignals() <-chan []string { return c.signals }
func (c *signalClient) SignalsTasks() bool           { return c.signaled }

func (c *signalClient) signal(kinds ...string) {
	if len(kinds) == 0 {
		kinds = nil
	}

	c.signals <- kinds
}

func (c *signalClient) Claim(_ context.Context, _ []string) (*workertasks.Claim, error) {
	n := c.claims.Add(1)

	if c.onClaim != nil {
		c.onClaim(n)
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if len(c.script) == 0 {
		return nil, nil //nolint:nilnil // no task
	}

	step := c.script[0]
	c.script = c.script[1:]

	return step()
}

func (c *signalClient) Heartbeat(context.Context, string) error { return nil }

func (c *signalClient) Step(context.Context, string, workertasks.StepRequest) error { return nil }

func (c *signalClient) Finish(context.Context, string, json.RawMessage) error {
	c.finished.Add(1)

	return nil
}

func (c *signalClient) Fail(context.Context, string, string) error { return nil }

func finishing() fakeExecutor {
	return fakeExecutor{run: func(ctx context.Context, _ *workertasks.Claim, rep tasks.Reporter) error {
		return rep.Finish(ctx, json.RawMessage(`{}`))
	}}
}

// startLoop runs the loop until the test ends.
func startLoop(t *testing.T, loop *tasks.Loop) {
	t.Helper()

	ctx, cancel := context.WithCancel(t.Context())
	stopped := make(chan struct{})

	go func() {
		loop.Run(ctx)
		close(stopped)
	}()

	t.Cleanup(func() {
		cancel()
		<-stopped
	})
}

// An idle loop in signal mode sends no claim, however many idle periods go
// by. Positive control: one signal gives exactly one drain, claims until the
// first empty answer, and then nothing again.
func TestSignaledLoopClaimsOnlyOnSignal(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	client := newSignalClient(true, task("a"), task("b"))
	startLoop(t, newLoop(client, finishing()))

	// 20 idle delays.
	time.Sleep(200 * time.Millisecond)
	r.Zero(client.claims.Load(), "no claim without a signal")

	client.signal()

	r.Eventually(func() bool { return client.claims.Load() == 3 }, 5*time.Second, 5*time.Millisecond)
	r.EqualValues(2, client.finished.Load())

	time.Sleep(100 * time.Millisecond)
	r.EqualValues(3, client.claims.Load(), "the drain ends on the first empty answer")
}

// A signal for another kind wakes no slot.
func TestSignaledLoopIgnoresOtherKinds(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	client := newSignalClient(true, task("a"))
	startLoop(t, newLoop(client, finishing()))

	client.signal("crawl")
	time.Sleep(100 * time.Millisecond)
	r.Zero(client.claims.Load())

	client.signal("crawl", "fake")
	r.Eventually(func() bool { return client.finished.Load() == 1 }, 5*time.Second, 5*time.Millisecond)
}

// A signal received while every slot is busy is not lost: the slot claims the
// new work once it frees.
func TestSignaledLoopSignalWhileBusy(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	release := make(chan struct{})
	started := make(chan string, 2)

	client := newSignalClient(true, task("a"), task("b"))
	blocking := fakeExecutor{run: func(ctx context.Context, claim *workertasks.Claim, rep tasks.Reporter) error {
		started <- claim.UID
		if claim.UID == "a" {
			<-release
		}

		return rep.Finish(ctx, json.RawMessage(`{}`))
	}}
	startLoop(t, newLoop(client, blocking))

	client.signal()
	r.Equal("a", <-started)

	// The only slot is busy: task b is announced meanwhile.
	client.signal()
	time.Sleep(50 * time.Millisecond)
	r.EqualValues(1, client.claims.Load())

	close(release)
	r.Equal("b", <-started)
	r.Eventually(func() bool { return client.claims.Load() == 3 }, 5*time.Second, 5*time.Millisecond)
}

// A signal that arrives while an empty claim is in flight is not lost: the
// slot claims again and finds the work.
func TestSignaledLoopSignalDuringEmptyClaim(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	client := newSignalClient(true, nothing(), task("b"))
	client.onClaim = func(n int32) {
		if n == 1 {
			// Task b is created while claim 1 runs.
			client.signal()
			time.Sleep(20 * time.Millisecond)
		}
	}

	startLoop(t, newLoop(client, finishing()))

	client.signal()

	r.Eventually(func() bool { return client.finished.Load() == 1 }, 5*time.Second, 5*time.Millisecond)
	r.Eventually(func() bool { return client.claims.Load() == 3 }, 5*time.Second, 5*time.Millisecond)
}

// A failed claim keeps the signal and retries after IdleDelay.
func TestSignaledLoopRetriesFailedClaim(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	client := newSignalClient(true, failing(), failing(), task("a"))
	startLoop(t, newLoop(client, finishing()))

	client.signal()

	r.Eventually(func() bool { return client.finished.Load() == 1 }, 5*time.Second, 5*time.Millisecond)
	r.Eventually(func() bool { return client.claims.Load() == 4 }, 5*time.Second, 5*time.Millisecond)

	time.Sleep(100 * time.Millisecond)
	r.EqualValues(4, client.claims.Load())
}

// A server that does not announce the signal (an older server) keeps the
// timer loop: the client is polled with no signal at all.
func TestUnsignaledLoopPolls(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	client := newSignalClient(false, task("a"))
	startLoop(t, newLoop(client, finishing()))

	r.Eventually(func() bool { return client.finished.Load() == 1 }, 5*time.Second, 5*time.Millisecond)
	r.Eventually(func() bool { return client.claims.Load() >= 3 }, 5*time.Second, 5*time.Millisecond)
}

// A loop stopped while a claim fails, or while it waits to retry one, ends.
func TestSignaledLoopStopsWhileRetrying(t *testing.T) {
	t.Parallel()

	for _, stopDuringClaim := range []bool{true, false} {
		ctx, cancel := context.WithCancel(t.Context())

		client := newSignalClient(true, failing())
		if stopDuringClaim {
			client.onClaim = func(int32) { cancel() }
		}

		loop := newLoop(client, finishing())
		loop.IdleDelay = time.Hour

		stopped := make(chan struct{})

		go func() {
			loop.Run(ctx)
			close(stopped)
		}()

		client.signal()

		if !stopDuringClaim {
			require.Eventually(t, func() bool { return client.claims.Load() == 1 }, 5*time.Second, 5*time.Millisecond)
			time.Sleep(20 * time.Millisecond)
			cancel()
		}

		select {
		case <-stopped:
		case <-time.After(5 * time.Second):
			t.Fatal("the loop did not stop")
		}

		cancel()
	}
}
