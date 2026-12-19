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
	"github.com/fclairamb/solidping/server/internal/egress"
	"github.com/fclairamb/solidping/server/internal/workertasks"
)

// fakeClient hands out one claim, then nothing (or claimErr), and records
// every report.
type fakeClient struct {
	mu           sync.Mutex
	claim        *workertasks.Claim
	claimErr     error
	claims       atomic.Int32
	heartbeatErr error
	fails        []string
	finished     atomic.Int32
}

func (c *fakeClient) Claim(_ context.Context, _ []string) (*workertasks.Claim, error) {
	c.claims.Add(1)

	c.mu.Lock()
	defer c.mu.Unlock()

	claim := c.claim
	c.claim = nil

	if claim == nil {
		return nil, c.claimErr
	}

	return claim, nil
}

func (c *fakeClient) Heartbeat(_ context.Context, _ string) error { return c.heartbeatErr }

func (c *fakeClient) Step(_ context.Context, _ string, _ workertasks.StepRequest) error { return nil }

func (c *fakeClient) Finish(_ context.Context, _ string, _ json.RawMessage) error {
	c.finished.Add(1)

	return nil
}

func (c *fakeClient) Fail(_ context.Context, _ string, code string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.fails = append(c.fails, code)

	return nil
}

func (c *fakeClient) failCodes() []string {
	c.mu.Lock()
	defer c.mu.Unlock()

	return append([]string(nil), c.fails...)
}

type fakeExecutor struct {
	run func(ctx context.Context, claim *workertasks.Claim, rep tasks.Reporter) error
}

func (fakeExecutor) Kind() string       { return "fake" }
func (fakeExecutor) Capability() string { return "fake-cap" }

func (e fakeExecutor) Run(ctx context.Context, claim *workertasks.Claim, rep tasks.Reporter) error {
	return e.run(ctx, claim, rep)
}

func newLoop(client tasks.Client, executor tasks.Executor) *tasks.Loop {
	return &tasks.Loop{
		Client:         client,
		Executors:      []tasks.Executor{executor},
		Slots:          1,
		IdleDelay:      10 * time.Millisecond,
		HeartbeatEvery: 5 * time.Millisecond,
	}
}

// runFor runs the loop until done is closed or the timeout, then stops it.
func runFor(t *testing.T, loop *tasks.Loop, done <-chan struct{}) {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	stopped := make(chan struct{})

	go func() {
		loop.Run(ctx)
		close(stopped)
	}()

	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("loop did not reach the expected state")
	}

	cancel()
	<-stopped
}

func TestLoopHeartbeat410CancelsRun(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	client := &fakeClient{claim: &workertasks.Claim{UID: "t1", Kind: "fake"}, heartbeatErr: workertasks.ErrTaskGone}
	done := make(chan struct{})

	executor := fakeExecutor{run: func(ctx context.Context, _ *workertasks.Claim, _ tasks.Reporter) error {
		<-ctx.Done() // only the 410 can end this
		close(done)

		return ctx.Err()
	}}

	runFor(t, newLoop(client, executor), done)

	r.Empty(client.failCodes(), "a gone task is not reported as failed")
}

func TestLoopPanicBecomesFailSlice(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	client := &fakeClient{claim: &workertasks.Claim{UID: "t1", Kind: "fake"}}
	done := make(chan struct{})

	var once sync.Once

	executor := fakeExecutor{run: func(_ context.Context, _ *workertasks.Claim, _ tasks.Reporter) error {
		once.Do(func() { close(done) })

		panic("boom")
	}}

	runFor(t, newLoop(client, executor), done)

	r.Eventually(func() bool { return len(client.failCodes()) == 1 }, time.Second, 5*time.Millisecond)
	r.Equal([]string{"panic"}, client.failCodes())
}

func TestLoopRunSeesEgressGuardAndReports(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	client := &fakeClient{claim: &workertasks.Claim{UID: "t1", Kind: "fake"}}
	guard := egress.New(false)

	done := make(chan struct{})

	var seen atomic.Pointer[egress.Guard]

	executor := fakeExecutor{run: func(ctx context.Context, _ *workertasks.Claim, rep tasks.Reporter) error {
		seen.Store(egress.FromContext(ctx))
		defer close(done)

		return rep.Finish(ctx, json.RawMessage(`{}`))
	}}

	loop := newLoop(client, executor)
	loop.Guard = guard

	runFor(t, loop, done)

	r.Same(guard, seen.Load())
	r.EqualValues(1, client.finished.Load())
	r.Empty(client.failCodes())
}

func TestLoopNoReportFailsSlice(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	client := &fakeClient{claim: &workertasks.Claim{UID: "t1", Kind: "fake"}}
	done := make(chan struct{})

	executor := fakeExecutor{run: func(_ context.Context, _ *workertasks.Claim, _ tasks.Reporter) error {
		close(done)

		return nil
	}}

	runFor(t, newLoop(client, executor), done)

	r.Eventually(func() bool { return len(client.failCodes()) == 1 }, time.Second, 5*time.Millisecond)
	r.Equal([]string{"no_report"}, client.failCodes())
}

// An old server answers 404: the loop sleeps and claims again, it never stops.
func TestLoopOldServerSleeps(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	client := &fakeClient{claimErr: tasks.ErrNotSupported}
	done := make(chan struct{})

	go func() {
		for client.claims.Load() < 3 {
			time.Sleep(5 * time.Millisecond)
		}

		close(done)
	}()

	executor := fakeExecutor{run: func(context.Context, *workertasks.Claim, tasks.Reporter) error {
		r.Fail("never claimed")

		return nil
	}}

	started := time.Now()
	runFor(t, newLoop(client, executor), done)

	r.GreaterOrEqual(time.Since(started), 20*time.Millisecond, "it slept between claims")
}

// TestLoopIdleDelayFunc: an agent's idle window replaces the idle delay once
// known; 0 keeps IdleDelay.
func TestLoopIdleDelayFunc(t *testing.T) {
	t.Parallel()

	executor := fakeExecutor{run: func(context.Context, *workertasks.Claim, tasks.Reporter) error { return nil }}

	for _, tc := range []struct {
		name    string
		window  time.Duration
		claimed func(r *require.Assertions, claims int32)
	}{
		{name: "no window", window: 0, claimed: func(r *require.Assertions, claims int32) {
			r.Greater(claims, int32(5), "the 10ms idle delay polls often")
		}},
		{name: "window", window: time.Hour, claimed: func(r *require.Assertions, claims int32) {
			r.Equal(int32(1), claims, "one claim, then a sleep of the window")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)

			client := &fakeClient{}
			loop := newLoop(client, executor)
			loop.IdleDelayFunc = func() time.Duration { return tc.window }

			ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
			defer cancel()

			loop.Run(ctx)
			tc.claimed(r, client.claims.Load())
		})
	}
}

func TestRegistryCapabilities(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	tasks.Register(fakeExecutor{})
	r.Contains(tasks.Capabilities(), "fake-cap")
}

var errClaimRefused = errors.New("connection refused")

// claimStep is one scripted answer of signalClient.Claim.
type claimStep struct {
	claim *workertasks.Claim
	err   error
	// during runs inside Claim, before it answers.
	during func()
}

// signalClient is a Signaler whose claims follow a script (nil, nil once it
// is exhausted).
type signalClient struct {
	fakeClient

	queue   *tasks.SignalQueue
	signals bool

	scriptMu sync.Mutex
	script   []claimStep
}

func newSignalClient(signals bool, script ...claimStep) *signalClient {
	return &signalClient{queue: tasks.NewSignalQueue(), signals: signals, script: script}
}

func (c *signalClient) TaskSignals() <-chan []string { return c.queue.C() }
func (c *signalClient) SignalsTasks() bool           { return c.signals }

func (c *signalClient) add(steps ...claimStep) {
	c.scriptMu.Lock()
	defer c.scriptMu.Unlock()

	c.script = append(c.script, steps...)
}

func (c *signalClient) Claim(_ context.Context, _ []string) (*workertasks.Claim, error) {
	c.claims.Add(1)

	c.scriptMu.Lock()

	if len(c.script) == 0 {
		c.scriptMu.Unlock()

		return nil, nil //nolint:nilnil // no task
	}

	step := c.script[0]
	c.script = c.script[1:]
	c.scriptMu.Unlock()

	if step.during != nil {
		step.during()
	}

	return step.claim, step.err
}

func finishingExecutor() fakeExecutor {
	return fakeExecutor{run: func(ctx context.Context, _ *workertasks.Claim, rep tasks.Reporter) error {
		return rep.Finish(ctx, nil)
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

func TestLoopSignaledIdleSendsNoClaim(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	client := newSignalClient(true, claimStep{claim: &workertasks.Claim{UID: "t1"}})
	startLoop(t, newLoop(client, finishingExecutor()))

	// Ten idle periods, and a signal for another kind: no claim.
	client.queue.Push([]string{"other"})
	time.Sleep(100 * time.Millisecond)
	r.Zero(client.claims.Load())

	// Positive control: one signal is exactly one drain, the task then the
	// empty answer that ends it.
	client.queue.Push([]string{"fake"})
	r.Eventually(func() bool { return client.finished.Load() == 1 && client.claims.Load() == 2 },
		2*time.Second, 5*time.Millisecond)

	time.Sleep(100 * time.Millisecond)
	r.Equal(int32(2), client.claims.Load())
}

func TestLoopSignalWhileBusyClaimsWhenSlotFrees(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	release := make(chan struct{})
	started := make(chan struct{}, 2)
	client := newSignalClient(true, claimStep{claim: &workertasks.Claim{UID: "t1"}})

	blocking := fakeExecutor{run: func(ctx context.Context, _ *workertasks.Claim, rep tasks.Reporter) error {
		started <- struct{}{}
		<-release

		return rep.Finish(ctx, nil)
	}}
	startLoop(t, newLoop(client, blocking))

	client.queue.Push(nil)
	<-started

	// The only slot is busy: the signal waits for it.
	client.add(claimStep{claim: &workertasks.Claim{UID: "t2"}})
	client.queue.Push(nil)
	time.Sleep(50 * time.Millisecond)
	r.Equal(int32(1), client.claims.Load())

	close(release)
	r.Eventually(func() bool { return client.finished.Load() == 2 }, 2*time.Second, 5*time.Millisecond)
}

func TestLoopSignalDuringEmptyClaimIsKept(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	client := newSignalClient(true)
	client.add(
		claimStep{during: func() {
			// A task created while this claim is in flight: its signal
			// reaches the dispatcher before the claim answers nothing.
			client.queue.Push(nil)
			time.Sleep(50 * time.Millisecond)
		}},
		claimStep{claim: &workertasks.Claim{UID: "t1"}},
	)

	startLoop(t, newLoop(client, finishingExecutor()))
	client.queue.Push(nil)

	r.Eventually(func() bool { return client.finished.Load() == 1 }, 2*time.Second, 5*time.Millisecond)
}

func TestLoopSignaledClaimErrorRetries(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	client := newSignalClient(true,
		claimStep{err: errClaimRefused},
		claimStep{claim: &workertasks.Claim{UID: "t1"}},
	)

	startLoop(t, newLoop(client, finishingExecutor()))
	client.queue.Push(nil)

	r.Eventually(func() bool { return client.finished.Load() == 1 && client.claims.Load() == 3 },
		2*time.Second, 5*time.Millisecond)
}

func TestLoopSignaledNotSupportedEndsDrain(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	client := newSignalClient(true, claimStep{err: tasks.ErrNotSupported})

	startLoop(t, newLoop(client, finishingExecutor()))
	client.queue.Push(nil)

	r.Eventually(func() bool { return client.claims.Load() == 1 }, 2*time.Second, 5*time.Millisecond)
	time.Sleep(50 * time.Millisecond)
	r.Equal(int32(1), client.claims.Load())
}

func TestLoopPollsWithoutServerSignal(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	// A Signaler whose server did not announce the signal, and a plain client:
	// both poll on the timer.
	unsignaled := newSignalClient(false)
	startLoop(t, newLoop(unsignaled, finishingExecutor()))

	plain := &fakeClient{}
	startLoop(t, newLoop(plain, finishingExecutor()))

	r.Eventually(func() bool { return unsignaled.claims.Load() >= 3 && plain.claims.Load() >= 3 },
		2*time.Second, 5*time.Millisecond)
}
