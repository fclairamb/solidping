package agentmode

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/version"
)

// upgradeServer is a fake master: it accepts the agent's signed reconnect,
// hands out one slow HTTP job, and sends `upgrade` once that job is running.
type upgradeServer struct {
	mu            sync.Mutex
	upgradeSentAt time.Time
	claimsAfter   int
	results       []agents.ClientFrame
	claims        []agents.ClientFrame
	jobGiven      bool
}

func (s *upgradeServer) serve(t *testing.T, targetURL string, jobStarted <-chan struct{}) http.Handler {
	t.Helper()

	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		conn, err := websocket.Accept(w, req, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.CloseNow() }()

		ctx := req.Context()

		if wsjson.Write(ctx, conn, agents.ServerFrame{
			Type:         agents.MsgTypeHello,
			SealingKinds: []string{"x25519", agents.SealingKindHybrid},
			AgentUID:     "agent-uid-1", WorkerUID: "worker-1", Region: "test-1",
			ServerVersion: "1.2.3",
		}) != nil {
			return
		}

		var writeMu sync.Mutex

		write := func(frame agents.ServerFrame) {
			writeMu.Lock()
			defer writeMu.Unlock()

			_ = wsjson.Write(ctx, conn, frame)
		}

		go func() {
			<-jobStarted

			s.mu.Lock()
			s.upgradeSentAt = time.Now()
			s.mu.Unlock()

			write(agents.ServerFrame{Type: agents.MsgTypeUpgrade, TargetVersion: "1.2.3"})
		}()

		for {
			var frame agents.ClientFrame
			if wsjson.Read(ctx, conn, &frame) != nil {
				return
			}

			switch frame.Type {
			case agents.MsgTypeClaim:
				s.mu.Lock()
				s.claims = append(s.claims, frame)
				s.mu.Unlock()
				write(s.claim(frame.ID, targetURL))
			case agents.MsgTypeResult:
				s.mu.Lock()
				s.results = append(s.results, frame)
				s.mu.Unlock()
				write(agents.ServerFrame{Type: agents.MsgTypeAck, ID: frame.ID})
			default:
			}
		}
	})
}

// claim answers a claim: the one job the first time, nothing afterwards, with
// a short retry hint so a still-claiming agent would show up quickly.
func (s *upgradeServer) claim(id, targetURL string) agents.ServerFrame {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.upgradeSentAt.IsZero() && time.Since(s.upgradeSentAt) > 200*time.Millisecond {
		s.claimsAfter++
	}

	if s.jobGiven || targetURL == "" {
		return agents.ServerFrame{Type: agents.MsgTypeJobs, ID: id, RetryInMs: 50}
	}

	s.jobGiven = true
	now := time.Now()

	return agents.ServerFrame{Type: agents.MsgTypeJobs, ID: id, RetryInMs: 50, Jobs: []agents.AgentJob{{
		UID: "job-1", CheckUID: "check-1", Type: "http",
		Config: map[string]any{"url": targetURL},
		Period: "1m", ScheduledAt: &now,
	}}}
}

// TestAgentDrainsAndExitsOnUpgrade: on `upgrade` the agent stops claiming,
// submits the result of the job it was running, and Run returns nil (exit 0).
func TestAgentDrainsAndExitsOnUpgrade(t *testing.T) {
	t.Chdir(t.TempDir())
	r := require.New(t)

	// The agent only follows a server newer than itself (issue #1110): a dev
	// build would ignore the frame.
	saved := version.Version
	version.Version = "1.2.0"

	t.Cleanup(func() { version.Version = saved })

	jobStarted := make(chan struct{})

	var startOnce sync.Once

	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		startOnce.Do(func() { close(jobStarted) })
		time.Sleep(700 * time.Millisecond) // the job is in flight when `upgrade` lands
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(target.Close)

	fake := &upgradeServer{}
	master := httptest.NewServer(fake.serve(t, target.URL, jobStarted))
	t.Cleanup(master.Close)

	_, encoded := newTestIdentity(t)

	cfg := &config.Config{}
	cfg.Agent.Keys = encoded
	cfg.Agent.Name = "acme-agent"
	cfg.Agent.ServerURL = master.URL
	cfg.Agent.RewrapDisabled = true

	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()

	done := make(chan error, 1)

	go func() { done <- Run(ctx, cfg) }()

	select {
	case err := <-done:
		r.NoError(err, "an upgrade request ends Run cleanly: exit 0")
	case <-ctx.Done():
		r.FailNow("Run did not return after the upgrade request")
	}

	r.NoError(ctx.Err(), "Run returned because of the upgrade, not the test deadline")

	fake.mu.Lock()
	defer fake.mu.Unlock()

	r.False(fake.upgradeSentAt.IsZero(), "the upgrade was sent")
	r.Len(fake.results, 1, "the in-flight job's result is submitted before exiting")
	r.Equal("job-1", fake.results[0].JobUID)
	r.Zero(fake.claimsAfter, "no claim after the upgrade request")
}

// fakeUpgradeSource and fakeLoop drive runUntilUpgrade alone.
type fakeUpgradeSource struct {
	ch     chan struct{}
	target string
	closed bool
}

func (f *fakeUpgradeSource) UpgradeRequested() <-chan struct{} { return f.ch }
func (f *fakeUpgradeSource) UpgradeTarget() string             { return f.target }
func (f *fakeUpgradeSource) Close()                            { f.closed = true }

type fakeLoop struct{}

func (fakeLoop) Run(ctx context.Context) error {
	<-ctx.Done()

	return ctx.Err()
}

// TestRunUntilUpgradeKeepsShutdownError: a shutdown (ctx canceled) without an
// upgrade request still reports the loop's error, and leaves the socket alone.
func TestRunUntilUpgradeKeepsShutdownError(t *testing.T) {
	t.Parallel()

	source := &fakeUpgradeSource{ch: make(chan struct{})}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err := runUntilUpgrade(ctx, bufferLogger(&bytes.Buffer{}), fakeLoop{}, source, nil)
	require.ErrorIs(t, err, context.Canceled)
	require.False(t, source.closed)
}

// TestPinnedAgentIgnoresUpgrade: with SP_AGENT_IGNORE_VERSION_DRIFT=true the
// agent announces autoUpgrade: false on its claims and keeps running (and
// claiming) when an upgrade frame arrives anyway.
func TestPinnedAgentIgnoresUpgrade(t *testing.T) {
	t.Chdir(t.TempDir())
	r := require.New(t)

	// Run registers the worker's Prometheus collector on the default
	// registerer, once per process: this second Run in the package gets its own.
	previous := prometheus.DefaultRegisterer
	prometheus.DefaultRegisterer = prometheus.NewRegistry()

	t.Cleanup(func() { prometheus.DefaultRegisterer = previous })

	sendNow := make(chan struct{})
	close(sendNow)

	fake := &upgradeServer{}
	master := httptest.NewServer(fake.serve(t, "", sendNow))
	t.Cleanup(master.Close)

	_, encoded := newTestIdentity(t)

	cfg := &config.Config{}
	cfg.Agent.Keys = encoded
	cfg.Agent.Name = "acme-agent"
	cfg.Agent.ServerURL = master.URL
	cfg.Agent.RewrapDisabled = true
	cfg.Agent.IgnoreVersionDrift = true

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	done := make(chan error, 1)

	go func() { done <- Run(ctx, cfg) }()

	// Wait (bounded) until the agent claimed well after the upgrade frame;
	// it must not exit in the meantime.
	deadline := time.After(20 * time.Second)

	for claimedAfter := false; !claimedAfter; {
		select {
		case err := <-done:
			r.FailNow("a pinned agent must not exit on an upgrade frame", "Run returned %v", err)
		case <-deadline:
			r.FailNow("the pinned agent stopped claiming after the upgrade frame")
		case <-time.After(50 * time.Millisecond):
			fake.mu.Lock()
			claimedAfter = fake.claimsAfter >= 3
			fake.mu.Unlock()
		}
	}

	fake.mu.Lock()
	r.False(fake.upgradeSentAt.IsZero(), "the upgrade was sent")
	r.Positive(fake.claimsAfter, "the agent keeps claiming after the upgrade frame")
	r.NotEmpty(fake.claims)

	for _, claim := range fake.claims {
		r.NotNil(claim.AutoUpgrade, "a pinned agent announces autoUpgrade")
		r.False(*claim.AutoUpgrade)
		r.True(claim.VersionPinned())
	}
	fake.mu.Unlock()

	cancel()

	select {
	case err := <-done:
		r.ErrorIs(err, context.Canceled, "a shutdown, not an upgrade")
	case <-time.After(10 * time.Second):
		r.FailNow("Run did not stop on shutdown")
	}
}

// fakeUpdater records the self-update calls.
type fakeUpdater struct {
	mu          sync.Mutex
	downloadErr error
	execErr     error
	downloaded  []string
	execs       []string
	closedFirst bool
	source      *fakeUpgradeSource
}

func (f *fakeUpdater) Download(_ context.Context, target string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.downloaded = append(f.downloaded, target)
	if f.downloadErr != nil {
		return "", f.downloadErr
	}

	return "/tmp/solidping-" + target, nil
}

func (f *fakeUpdater) Exec(path, version string) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.execs = append(f.execs, path+"@"+version)
	f.closedFirst = f.source.closed

	return f.execErr
}

var errFakeUpdate = errors.New("fake update failure")

// TestRunUntilUpgradeSelfUpdates: with self-update the agent downloads the
// target, drains, closes its socket, then execs the new binary.
func TestRunUntilUpgradeSelfUpdates(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name        string
		downloadErr error
		execErr     error
		wantExecs   int
	}{
		{name: "download and exec", wantExecs: 1},
		{name: "download failure falls back to exit 0", downloadErr: errFakeUpdate},
		{name: "exec failure falls back to exit 0", execErr: errFakeUpdate, wantExecs: 1},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			source := &fakeUpgradeSource{ch: make(chan struct{}), target: "1.3.0"}
			updater := &fakeUpdater{downloadErr: tc.downloadErr, execErr: tc.execErr, source: source}

			close(source.ch)

			err := runUntilUpgrade(t.Context(), bufferLogger(&bytes.Buffer{}), fakeLoop{}, source, updater)
			require.NoError(t, err, "an upgrade always ends in exit 0 when the exec does not happen")
			require.True(t, source.closed)
			require.Equal(t, []string{"1.3.0"}, updater.downloaded)
			require.Len(t, updater.execs, tc.wantExecs)

			if tc.wantExecs > 0 {
				require.Equal(t, "/tmp/solidping-1.3.0@1.3.0", updater.execs[0])
				require.True(t, updater.closedFirst, "the socket is closed before the exec")
			}
		})
	}
}

// TestRunUntilUpgradeWithoutSelfUpdate: no updater (pinned, Kubernetes in
// auto, a dev build): the agent only exits 0.
func TestRunUntilUpgradeWithoutSelfUpdate(t *testing.T) {
	t.Parallel()

	source := &fakeUpgradeSource{ch: make(chan struct{}), target: "1.3.0"}
	close(source.ch)

	require.NoError(t, runUntilUpgrade(t.Context(), bufferLogger(&bytes.Buffer{}), fakeLoop{}, source, nil))
	require.True(t, source.closed)
}
