package checkmqtt_test

import (
	"context"
	"net"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkers/checkmqtt"
	"github.com/fclairamb/solidping/server/internal/checkers/checkmqtt/mqtttest"
)

// brokerRun is one broker check of a test: its config, and the share its
// worker would hand to each run.
type brokerRun struct {
	t         *testing.T
	checkUID  string
	config    map[string]any
	listeners []checkerdef.BrokerListener
	settings  string
	tunneled  bool
	tunnel    func()
	dialer    checkerdef.ContextDialer
	adopted   bool
}

func newBrokerRun(t *testing.T, host string, port int) *brokerRun {
	t.Helper()

	run := &brokerRun{
		t:        t,
		checkUID: "broker-" + uuid.NewString(),
		config: map[string]any{
			"host": host, "port": float64(port), "timeout": "2s",
			"topic": "solidping/probe", "shareConnection": true,
		},
		settings: "v1",
	}

	t.Cleanup(func() { checkerdef.UnpinConn(run.key()) })

	return run
}

func (r *brokerRun) key() string {
	return checkerdef.PinnedKey("test-worker", r.checkUID)
}

func (r *brokerRun) listen(checkUID string, config map[string]any) {
	for i := range r.listeners {
		if r.listeners[i].CheckUID == checkUID {
			r.listeners[i].Config = config

			return
		}
	}

	r.listeners = append(r.listeners, checkerdef.BrokerListener{CheckUID: checkUID, Config: config})
}

// execute is one run of the broker check. It returns its result and the
// signals of its listening checks, by check UID.
func (r *brokerRun) execute() (*checkerdef.Result, map[string]checkerdef.BrokerSignal) {
	r.t.Helper()

	config := &checkmqtt.MQTTConfig{}
	require.NoError(r.t, config.FromMap(r.config))

	share := &checkerdef.BrokerShare{
		Key:            r.key(),
		Listeners:      append([]checkerdef.BrokerListener(nil), r.listeners...),
		IdleLimit:      time.Minute,
		ClientIDPrefix: "test-worker",
		Fingerprint:    r.settings,
		Tunneled:       r.tunneled,
	}

	ctx := checkerdef.WithCheckUID(r.t.Context(), r.checkUID)
	ctx = checkerdef.WithBrokerShare(ctx, share)

	if r.dialer != nil {
		ctx = checkerdef.WithTunnelDialer(ctx, r.dialer)
		share.OfferTunnel(r.tunnel)
	}

	result, err := (&checkmqtt.MQTTChecker{}).Execute(ctx, config)
	require.NoError(r.t, err)

	r.adopted = share.TunnelAdopted()

	signals := make(map[string]checkerdef.BrokerSignal)
	for _, signal := range share.Signals() {
		signals[signal.CheckUID] = signal
	}

	return result, signals
}

func listenOn(topic string, extra map[string]any) map[string]any {
	config := map[string]any{"brokerCheckUid": "broker", "topic": topic}
	for key, value := range extra {
		config[key] = value
	}

	return config
}

func connectedSince(t *testing.T, result *checkerdef.Result) time.Time {
	t.Helper()

	raw, ok := result.Output[checkerdef.OutputKeyConnectedSince].(string)
	require.True(t, ok, "the result reports connectedSince: %v", result.Output)

	since, err := time.Parse(time.RFC3339Nano, raw)
	require.NoError(t, err)

	return since
}

func TestSharedConnectionSignals(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	broker := mqtttest.New()
	host, port := broker.Start(t, "127.0.0.1:0")

	run := newBrokerRun(t, host, port)
	run.listen("sensor", listenOn("sensors/a/state", nil))

	first, signals := run.execute()
	r.Equal(checkerdef.StatusUp, first.Status, "output: %v", first.Output)
	r.Equal(false, first.Output["connectionReused"])
	r.Equal(1, first.Output[checkerdef.OutputKeyAttachedChecks])
	r.Empty(signals, "nothing was published yet")

	before := time.Now()

	broker.Publish("sensors/a/state", "on")
	broker.Publish("sensors/b/state", "another device")

	second, signals := run.execute()
	r.Equal(checkerdef.StatusUp, second.Status, "output: %v", second.Output)
	r.Equal(true, second.Output["connectionReused"])
	r.Equal(connectedSince(t, first), connectedSince(t, second), "the same connection")
	r.Len(signals, 1)

	signal := signals["sensor"]
	r.Equal(checkerdef.StatusUp, signal.Status)
	r.Equal(1, signal.Messages)
	r.Equal("sensors/a/state", signal.Output["messageTopic"])
	r.Equal("on", signal.Output["message"])
	r.False(signal.ReceivedAt.Before(before), "received when it arrived, not when it was collected")

	// A signal is collected once: the next run has none, on the same
	// connection that just proved it delivers.
	third, signals := run.execute()
	r.Equal(true, third.Output["connectionReused"])
	r.Empty(signals)
	r.Equal(1, broker.Connects(), "one connection for three runs")
}

func TestSharedConnectionOneSignalPerRun(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	broker := mqtttest.New()
	host, port := broker.Start(t, "127.0.0.1:0")

	run := newBrokerRun(t, host, port)
	run.listen("all", listenOn("sensors/#", nil))
	run.listen("one", listenOn("sensors/+/state", nil))

	_, signals := run.execute()
	r.Empty(signals)

	for i := range 50 {
		broker.Publish("sensors/a/state", "beat "+strconv.Itoa(i))
	}

	_, signals = run.execute()
	r.Len(signals, 2, "one signal per listening check, whatever the traffic")
	r.Equal(50, signals["all"].Messages)
	r.Equal(50, signals["one"].Messages)
	r.Equal("beat 49", signals["all"].Output["message"], "the latest message stands for the others")
}

func TestSharedConnectionIgnoresProbeMessages(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	broker := mqtttest.New()
	host, port := broker.Start(t, "127.0.0.1:0")

	run := newBrokerRun(t, host, port)
	run.listen("everything", listenOn("#", nil))

	// Each run publishes its roundtrip message on the broker, and `#` matches
	// its topic: it must not count as a beat.
	for range 3 {
		result, signals := run.execute()
		r.Equal(checkerdef.StatusUp, result.Status, "output: %v", result.Output)
		r.Empty(signals)
	}

	// Positive control: the same check hears a device.
	broker.Publish("sensors/a/state", "on")

	_, signals := run.execute()
	r.Len(signals, 1)
}

func TestSharedConnectionRetained(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	broker := mqtttest.New()
	host, port := broker.Start(t, "127.0.0.1:0")
	broker.Retain("sensors/a/state", "last known")

	run := newBrokerRun(t, host, port)
	run.listen("default", listenOn("sensors/a/state", nil))
	run.listen("counting", listenOn("sensors/+/state", map[string]any{"countRetained": true}))

	// The broker replays the retained message to both subscriptions as soon
	// as they are made, so the run that attaches the checks already has it.
	_, signals := run.execute()
	r.NotContains(signals, "default", "a retained message says nothing about the device being alive")
	r.Contains(signals, "counting")

	// A live message counts for both.
	broker.Publish("sensors/a/state", "on")

	_, signals = run.execute()
	r.Contains(signals, "default")
	r.Contains(signals, "counting")
}

func TestSharedConnectionAssertionsAndWaitFor(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	broker := mqtttest.New()
	host, port := broker.Start(t, "127.0.0.1:0")

	run := newBrokerRun(t, host, port)
	run.listen("printer", listenOn("device/+/report", map[string]any{
		"waitForPath": "$.print",
		"jsonPathAssertions": map[string]any{
			"type": "assertion", "path": "$.print.state", "operator": "eq", "value": "RUNNING",
		},
	}))

	attached, _ := run.execute()
	r.NotContains(attached.Output, "listenErrors")

	broker.Publish("device/p1/report", "not json")
	broker.Publish("device/p1/report", `{"info":{"sn":"x"}}`)

	_, signals := run.execute()
	r.Empty(signals, "messages without the awaited path are neither a beat nor a failure")

	broker.Publish("device/p1/report", `{"print":{"state":"FAILED"}}`)

	_, signals = run.execute()
	r.Len(signals, 1)
	r.Equal(checkerdef.StatusDown, signals["printer"].Status)
	r.NotEmpty(signals["printer"].Output[checkerdef.OutputKeyError])

	broker.Publish("device/p1/report", `{"print":{"state":"RUNNING"}}`)

	_, signals = run.execute()
	r.Equal(checkerdef.StatusUp, signals["printer"].Status)
}

func TestSharedConnectionFollowsItsListeners(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	broker := mqtttest.New()
	host, port := broker.Start(t, "127.0.0.1:0")

	run := newBrokerRun(t, host, port)
	run.listen("sensor", listenOn("sensors/a/state", nil))

	first, _ := run.execute()
	r.Contains(broker.Filters(), "sensors/a/state")

	firstListening, ok := first.Output[checkerdef.OutputKeyListeningSince].(string)
	r.True(ok)

	// The check now listens elsewhere.
	run.listen("sensor", listenOn("sensors/b/state", nil))

	second, _ := run.execute()
	r.Equal(true, second.Output["connectionReused"])
	r.Contains(broker.Filters(), "sensors/b/state")
	r.NotContains(broker.Filters(), "sensors/a/state", "a filter nobody uses is unsubscribed")
	r.NotEqual(firstListening, second.Output[checkerdef.OutputKeyListeningSince],
		"a check attached now heard nothing before now")

	broker.Publish("sensors/a/state", "old topic")

	_, signals := run.execute()
	r.Empty(signals)

	broker.Publish("sensors/b/state", "new topic")

	_, signals = run.execute()
	r.Len(signals, 1)

	// No listening check left: the connection is kept, with nothing subscribed.
	run.listeners = nil

	last, _ := run.execute()
	r.Equal(true, last.Output["connectionReused"])
	r.Equal(0, last.Output[checkerdef.OutputKeyAttachedChecks])
	r.NotContains(broker.Filters(), "sensors/b/state")
}

func TestSharedConnectionReconnects(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	broker := mqtttest.New()
	host, port := broker.Start(t, "127.0.0.1:0")

	run := newBrokerRun(t, host, port)
	run.listen("sensor", listenOn("sensors/a/state", nil))

	first, _ := run.execute()
	r.Equal(checkerdef.StatusUp, first.Status, "output: %v", first.Output)
	r.True(checkerdef.PinnedConnAlive(run.key()))

	broker.Stop()

	r.Eventually(func() bool { return !checkerdef.PinnedConnAlive(run.key()) },
		5*time.Second, 10*time.Millisecond, "the client notices the lost connection")

	down, signals := run.execute()
	r.NotEqual(checkerdef.StatusUp, down.Status, "the broker is gone")
	r.Empty(signals)
	r.False(checkerdef.PinnedConnAlive(run.key()), "no connection is kept after a failed run")

	// The broker comes back on the same address.
	broker.Start(t, net.JoinHostPort(host, strconv.Itoa(port)))

	back, _ := run.execute()
	r.Equal(checkerdef.StatusUp, back.Status, "output: %v", back.Output)
	r.Equal(false, back.Output["connectionReused"])
	r.True(connectedSince(t, back).After(connectedSince(t, first)),
		"silence is counted from the new connection, not from the one that was lost")

	// And it listens again.
	broker.Publish("sensors/a/state", "on")

	_, signals = run.execute()
	r.Len(signals, 1)
}

func TestSharedConnectionReopensOnNewSettings(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	broker := mqtttest.New()
	host, port := broker.Start(t, "127.0.0.1:0")

	run := newBrokerRun(t, host, port)

	run.execute()

	same, _ := run.execute()
	r.Equal(true, same.Output["connectionReused"])

	run.settings = "v2"

	changed, _ := run.execute()
	r.Equal(checkerdef.StatusUp, changed.Status, "output: %v", changed.Output)
	r.Equal(false, changed.Output["connectionReused"], "new settings never ride the old connection")
	r.Equal(2, broker.Connects())
}

type countingDialer struct {
	dials atomic.Int32
}

func (d *countingDialer) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	d.dials.Add(1)

	return (&net.Dialer{}).DialContext(ctx, network, address)
}

func TestSharedConnectionOwnsItsTunnel(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	broker := mqtttest.New()
	host, port := broker.Start(t, "127.0.0.1:0")

	var closed atomic.Int32

	dialer := &countingDialer{}

	run := newBrokerRun(t, host, port)
	run.tunneled = true
	run.dialer = dialer
	run.tunnel = func() { closed.Add(1) }

	first, _ := run.execute()
	r.Equal(checkerdef.StatusUp, first.Status, "output: %v", first.Output)
	r.True(run.adopted, "the kept connection takes the tunnel it was opened through")
	r.EqualValues(1, dialer.dials.Load())
	r.Equal(true, first.Output["tunneled"])

	// The worker opens no tunnel for a run whose connection is kept.
	run.dialer, run.tunnel = nil, nil

	second, _ := run.execute()
	r.Equal(checkerdef.StatusUp, second.Status, "output: %v", second.Output)
	r.Equal(true, second.Output["connectionReused"])
	r.EqualValues(0, closed.Load(), "the tunnel lives as long as the connection")

	checkerdef.UnpinConn(run.key())

	r.Eventually(func() bool { return closed.Load() == 1 }, 5*time.Second, 10*time.Millisecond,
		"closing the connection closes its tunnel")

	// Tunneled, no kept connection and no tunnel on this run: the run says so
	// instead of dialing the broker directly.
	lost, _ := run.execute()
	r.Equal(checkerdef.StatusDown, lost.Status)
	r.EqualValues(1, dialer.dials.Load())
	r.Equal(1, broker.Connects(), "the broker was never dialed around the tunnel")
}

func TestExecuteWithoutShareOpensItsOwnConnection(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	broker := mqtttest.New()
	host, port := broker.Start(t, "127.0.0.1:0")

	// A deported agent hands no share to the run: shareConnection is then
	// ignored and the check behaves as before.
	for range 2 {
		result := executeMQTT(t, host, port, map[string]any{"shareConnection": true})
		r.Equal(checkerdef.StatusUp, result.Status, "output: %v", result.Output)
		r.NotContains(result.Output, checkerdef.OutputKeyConnectedSince)
	}

	r.Equal(2, broker.Connects())
}
