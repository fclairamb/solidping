package checkmqtt

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"sync"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
	"github.com/ohler55/ojg/jp"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	checkconfig "github.com/fclairamb/solidping/server/internal/checkers/checkmqtt/config"
)

// A broker check keeps its connection between runs (spec 2026-12-13-07).
//
// An `mqtt` check with `shareConnection` does not open a connection per run.
// Its first run opens one and leaves it in the registry of kept connections
// (checkerdef.PinConn); every later run on the same worker finds it there,
// probes the broker on it, and collects what the `mqtt-listen` checks attached
// to it heard since the previous run.
//
// The connection does not reconnect by itself. When it is lost, the next run
// opens a new one, and `connectedSince` restarts: the evaluator of the
// listening checks counts silence from there, so the time the connection was
// down is never held against a device.

const (
	// disconnectQuiesce is how long a closed kept connection waits for its
	// pending work, in milliseconds.
	disconnectQuiesce = 250

	outputKeyConnectionReused = "connectionReused"
	outputKeyListenErrors     = "listenErrors"

	maxClientIDWorker = 16
	clientIDCheckLen  = 8

	// probePayloadPrefix starts the payload of every roundtrip probe.
	probePayloadPrefix = "solidping-check-"

	errKeptConnectionLost = "the kept connection was lost; the next run reconnects"
)

// listenerState is one listening check on a kept connection.
type listenerState struct {
	raw     map[string]any
	cfg     *ListenConfig
	rules   *MQTTConfig
	waitFor jp.Expr

	// last is the latest accepted message since the previous drain, nil when
	// there was none. messages counts the accepted ones.
	last     *checkerdef.BrokerSignal
	messages int
}

// sharedConn is the kept connection of one broker check. It implements
// checkerdef.PinnedConn.
type sharedConn struct {
	client      mqtt.Client
	lost        chan error
	tunnelClose func()

	mu             sync.Mutex
	connectedSince time.Time
	// listeningSince is the last time a listening check was attached or
	// changed, connectedSince at first.
	listeningSince time.Time
	lostErr        error
	dead           bool
	closed         bool
	listeners      map[string]*listenerState // by listening check UID
	filters        map[string]int            // subscribed topic filters, with their listener count
}

// Alive reports whether the connection is still up.
func (s *sharedConn) Alive() bool {
	s.mu.Lock()
	dead := s.dead || s.closed
	s.mu.Unlock()

	return !dead && s.client.IsConnectionOpen()
}

// Close disconnects from the broker and closes the tunnel the connection
// owns. It returns at once: the registry calls it from its sweep.
func (s *sharedConn) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()

		return
	}

	s.closed = true
	tunnelClose := s.tunnelClose
	s.mu.Unlock()

	go func() {
		s.client.Disconnect(disconnectQuiesce)

		if tunnelClose != nil {
			tunnelClose()
		}
	}()
}

func (s *sharedConn) markLost(err error) {
	s.mu.Lock()
	s.dead = true
	s.lostErr = err
	s.mu.Unlock()

	select {
	case s.lost <- err:
	default:
	}
}

// deliver hands a message received on filter to the listening checks that
// subscribed to exactly that filter. paho calls it from its router, once per
// matching subscription.
func (s *sharedConn) deliver(filter string, msg mqtt.Message) {
	received := time.Now()
	payload := msg.Payload()
	topic := msg.Topic()
	retained := msg.Retained()

	// The roundtrip probe of an mqtt check publishes on the broker too. A
	// check listening on `#` would hear it at every run and never go silent.
	if bytes.HasPrefix(payload, []byte(probePayloadPrefix)) {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	for uid, listener := range s.listeners {
		if listener.cfg.Topic != filter {
			continue
		}

		// A broker replays a retained message to every new subscription,
		// however old it is: it says nothing about the device being alive.
		if retained && !listener.cfg.CountRetained {
			continue
		}

		verdict, accepted := judgeMessage(listener.rules, listener.waitFor, receivedMessage{topic: topic, payload: payload})
		if !accepted {
			continue
		}

		listener.messages++
		listener.last = &checkerdef.BrokerSignal{
			CheckUID:   uid,
			ReceivedAt: received,
			Status:     verdict.Status,
			Output:     verdict.Output,
		}
	}
}

// syncListeners makes the connection listen for exactly the given checks:
// it subscribes to the filters that appeared and unsubscribes from the ones
// nobody uses any more. It returns one message per filter the broker refused.
func (s *sharedConn) syncListeners(listeners []checkerdef.BrokerListener, timeout time.Duration) []string {
	wanted := make(map[string]*listenerState, len(listeners))

	var problems []string

	s.mu.Lock()

	for i := range listeners {
		spec := &listeners[i]

		// An unchanged listening check keeps what it heard so far.
		if current, exists := s.listeners[spec.CheckUID]; exists && reflect.DeepEqual(current.raw, spec.Config) {
			wanted[spec.CheckUID] = current

			continue
		}

		state, err := newListenerState(spec.Config)
		if err != nil {
			problems = append(problems, spec.CheckUID+": "+err.Error())

			continue
		}

		wanted[spec.CheckUID] = state
		// A check attached now heard nothing before now: the silence of every
		// check of this connection is counted from here at the earliest. One
		// time for all of them keeps the result small.
		s.listeningSince = time.Now()
	}

	counts := make(map[string]int, len(wanted))
	for _, state := range wanted {
		counts[state.cfg.Topic]++
	}

	var subscribe, unsubscribe []string

	for filter := range counts {
		if _, subscribed := s.filters[filter]; !subscribed {
			subscribe = append(subscribe, filter)
		}
	}

	for filter := range s.filters {
		if _, still := counts[filter]; !still {
			unsubscribe = append(unsubscribe, filter)
		}
	}

	s.listeners = wanted
	s.filters = counts
	s.mu.Unlock()

	for _, filter := range subscribe {
		if err := s.subscribeFilter(filter, timeout); err != nil {
			problems = append(problems, filter+": "+err.Error())

			s.mu.Lock()
			delete(s.filters, filter) // retried at the next run
			s.mu.Unlock()
		}
	}

	if len(unsubscribe) > 0 {
		// Best effort: a filter left subscribed only costs messages nobody reads.
		s.client.Unsubscribe(unsubscribe...).WaitTimeout(timeout)
	}

	return problems
}

func (s *sharedConn) subscribeFilter(filter string, timeout time.Duration) error {
	token := s.client.Subscribe(filter, 0, func(_ mqtt.Client, msg mqtt.Message) {
		s.deliver(filter, msg)
	})

	if !token.WaitTimeout(timeout) {
		return errSubscribeTimeout
	}

	return token.Error()
}

// restoreFilter gives a topic back to the listening checks after the probe
// used it, or unsubscribes from it when none of them listens there.
func (s *sharedConn) restoreFilter(topic string, timeout time.Duration) {
	s.mu.Lock()
	_, listened := s.filters[topic]
	s.mu.Unlock()

	if listened {
		_ = s.subscribeFilter(topic, timeout)

		return
	}

	s.client.Unsubscribe(topic).WaitTimeout(timeout)
}

// drain returns what each listening check heard since the previous drain, and
// forgets it. Payloads are dropped, largest signals last, once together they
// pass checkerdef.MaxBrokerSignalsBytes; times and verdicts are always kept.
func (s *sharedConn) drain() []checkerdef.BrokerSignal {
	s.mu.Lock()
	defer s.mu.Unlock()

	signals := make([]checkerdef.BrokerSignal, 0, len(s.listeners))

	for _, listener := range s.listeners {
		if listener.last == nil {
			continue
		}

		signal := *listener.last
		signal.Messages = listener.messages
		signals = append(signals, signal)

		listener.last = nil
		listener.messages = 0
	}

	budget := checkerdef.MaxBrokerSignalsBytes

	for i := range signals {
		size := outputSize(signals[i].Output)
		if size <= budget {
			budget -= size

			continue
		}

		signals[i].Output = slimOutput(signals[i].Output)
	}

	return signals
}

func (s *sharedConn) since() (time.Time, time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.connectedSince, s.listeningSince
}

func (s *sharedConn) listenerCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()

	return len(s.listeners)
}

func outputSize(output map[string]any) int {
	encoded, err := json.Marshal(output)
	if err != nil {
		return 0
	}

	return len(encoded)
}

// slimOutput keeps what says where a message came from and why it failed,
// without its content.
func slimOutput(output map[string]any) map[string]any {
	slim := make(map[string]any, 3)

	for _, key := range []string{outputKeyMessageTopic, checkerdef.OutputKeyError} {
		if value, ok := output[key]; ok {
			slim[key] = value
		}
	}

	slim[outputKeyValuesCut] = true

	return slim
}

func newListenerState(raw map[string]any) (*listenerState, error) {
	cfg := &ListenConfig{}
	if err := cfg.FromMap(raw); err != nil {
		return nil, err
	}

	if err := checkconfig.ValidateTopicFilter(cfg.Topic); err != nil {
		return nil, err
	}

	state := &listenerState{raw: raw, cfg: cfg, rules: cfg.AsMessageRules()}

	if cfg.WaitForPath != "" {
		// Validated at save time; a parse error here leaves waitFor nil.
		state.waitFor, _ = jp.ParseString(cfg.WaitForPath)
	}

	return state, nil
}

// executeShared is a run of a broker check: Execute when the worker attached
// a share to the context.
func (c *MQTTChecker) executeShared(
	ctx context.Context, cfg *MQTTConfig, share *checkerdef.BrokerShare, timeout time.Duration,
) *checkerdef.Result {
	start := time.Now()
	key := share.Key

	metrics := map[string]any{}
	output := map[string]any{
		"host":  cfg.Host,
		"topic": cfg.EffectiveTopic(),
	}

	conn, reused := usableSharedConn(key, share)
	if !reused {
		// A tunneled check whose kept connection died after the worker saw it
		// alive has no tunnel on this run: say so, the next run opens one.
		if share.Tunneled && checkerdef.TunnelDialerFrom(ctx) == nil {
			checkerdef.UnpinConn(key)

			return &checkerdef.Result{
				Status:   checkerdef.StatusDown,
				Duration: time.Since(start),
				Metrics:  metrics,
				Output:   withError(output, errKeptConnectionLost),
			}
		}

		connectResult, fresh := c.connectShared(ctx, cfg, share, timeout)
		if fresh == nil {
			checkerdef.UnpinConn(key)

			connectResult.Duration = time.Since(start)

			return &connectResult
		}

		for k, v := range connectResult.Metrics {
			metrics[k] = v
		}

		conn = fresh
		checkerdef.PinConn(key, conn, share.Fingerprint, share.IdleLimit)
	}

	if conn.tunnelClose != nil {
		output["tunneled"] = true
	}

	problems := conn.syncListeners(share.Listeners, timeout)

	probe := c.probeShared(conn, cfg, timeout)
	for k, v := range probe.Metrics {
		metrics[k] = v
	}

	for k, v := range probe.Output {
		output[k] = v
	}

	// Collected even after a failed probe: what the connection heard before it
	// broke was heard.
	share.SetSignals(conn.drain())

	if probe.Status != checkerdef.StatusUp && !conn.Alive() {
		checkerdef.UnpinConn(key)
	}

	output[outputKeyConnectionReused] = reused
	connectedSince, listeningSince := conn.since()
	output[checkerdef.OutputKeyConnectedSince] = connectedSince.UTC().Format(time.RFC3339Nano)
	output[checkerdef.OutputKeyListeningSince] = listeningSince.UTC().Format(time.RFC3339Nano)
	output[checkerdef.OutputKeyAttachedChecks] = conn.listenerCount()

	if len(problems) > 0 {
		output[outputKeyListenErrors] = problems
	}

	metrics["total_time_ms"] = durationMs(time.Since(start))

	return &checkerdef.Result{
		Status:   probe.Status,
		Duration: time.Since(start),
		Metrics:  metrics,
		Output:   output,
	}
}

func withError(output map[string]any, message string) map[string]any {
	output[checkerdef.OutputKeyError] = message

	return output
}

// usableSharedConn returns the kept connection of key when it is alive and was
// opened with the settings of this run.
func usableSharedConn(key string, share *checkerdef.BrokerShare) (*sharedConn, bool) {
	if !checkerdef.PinnedConnUsable(key, share.Fingerprint) {
		return nil, false
	}

	pinned, ok := checkerdef.PinnedConnFor(key)
	if !ok {
		return nil, false
	}

	conn, ok := pinned.(*sharedConn)

	return conn, ok
}

// connectShared opens the connection a broker check keeps. On failure it
// returns the result to report and a nil connection.
func (c *MQTTChecker) connectShared(
	ctx context.Context, cfg *MQTTConfig, share *checkerdef.BrokerShare, timeout time.Duration,
) (checkerdef.Result, *sharedConn) {
	conn := &sharedConn{
		lost:      make(chan error, 1),
		listeners: map[string]*listenerState{},
		filters:   map[string]int{},
	}

	opts := clientOptions(ctx, cfg, timeout, nil).
		SetClientID(sharedClientID(ctx, share)).
		SetConnectionLostHandler(func(_ mqtt.Client, err error) { conn.markLost(err) })

	connectStart := time.Now()
	conn.client = mqtt.NewClient(opts)

	token := conn.client.Connect()
	if !token.WaitTimeout(timeout) {
		conn.client.Disconnect(0)

		return checkerdef.Result{
			Status: checkerdef.StatusTimeout,
			Output: map[string]any{checkerdef.OutputKeyError: "connection timeout"},
		}, nil
	}

	if token.Error() != nil {
		return checkerdef.Result{
			Status: checkerdef.StatusDown,
			Output: map[string]any{checkerdef.OutputKeyError: "connection failed: " + token.Error().Error()},
		}, nil
	}

	conn.connectedSince = time.Now()
	conn.listeningSince = conn.connectedSince
	// The connection outlives this run, and so must the tunnel it goes through.
	conn.tunnelClose = share.AdoptTunnel()

	return checkerdef.Result{
		Status: checkerdef.StatusUp,
		Metrics: map[string]any{
			"connection_time_ms": durationMs(time.Since(connectStart)),
		},
	}, conn
}

// probeShared is the check's own probe, on the kept connection.
func (c *MQTTChecker) probeShared(conn *sharedConn, cfg *MQTTConfig, timeout time.Duration) checkerdef.Result {
	// A loss reported while no probe was running is stale by now.
	select {
	case stale := <-conn.lost:
		_ = stale
	default:
	}

	if !conn.Alive() {
		return lostResult(conn.lostError())
	}

	probeConn := connection{client: conn.client, lost: conn.lost}

	if cfg.IsSubscribe() {
		result := c.subscribe(probeConn, cfg, timeout)
		conn.restoreFilter(cfg.Topic, timeout)

		return result
	}

	result := c.roundtrip(probeConn, cfg, timeout)
	conn.restoreFilter(cfg.EffectiveTopic(), timeout)

	return result
}

func (s *sharedConn) lostError() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.lostErr
}

// sharedClientID names the kept connection after the worker and the check, so
// a broker's client list tells them apart, and ends with the connection time
// so a reconnection never collides with a session the broker has not dropped
// yet.
func sharedClientID(ctx context.Context, share *checkerdef.BrokerShare) string {
	worker := share.ClientIDPrefix
	if len(worker) > maxClientIDWorker {
		worker = worker[:maxClientIDWorker]
	}

	checkUID := checkerdef.CheckUIDFrom(ctx)
	if len(checkUID) > clientIDCheckLen {
		checkUID = checkUID[:clientIDCheckLen]
	}

	return fmt.Sprintf("solidping-%s-%s-%d", worker, checkUID, time.Now().UnixMilli())
}
