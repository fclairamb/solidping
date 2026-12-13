package checkerdef

import (
	"context"
	"sync"
	"time"
)

// Listening through a broker check (spec 2026-12-13-07).
//
// A broker check is an `mqtt` check with `shareConnection`: it keeps its
// connection between runs, and the `mqtt-listen` checks that reference it
// (`brokerCheckUid`) listen on that connection. Each run of the broker check
// receives the list of those checks and returns, next to its own result, one
// signal per listening check that heard a message since the previous run.
const (
	// ShareConnectionConfigKey is the `mqtt` config key that makes a check a
	// broker check ("Usable by other checks").
	ShareConnectionConfigKey = "shareConnection"
	// BrokerCheckUIDConfigKey is the `mqtt-listen` config key naming the
	// broker check it listens through.
	BrokerCheckUIDConfigKey = "brokerCheckUid"

	// OutputKeyConnectedSince is, in the result of a broker check, since when
	// its kept connection is up without interruption (RFC 3339).
	OutputKeyConnectedSince = "connectedSince"
	// OutputKeyListeningSince is, in the result of a broker check, since when
	// its connection listens for every check attached to it: the later of
	// connectedSince and the last time a listening check was attached or
	// changed. Silence is never counted from before it.
	OutputKeyListeningSince = "listeningSince"
	// OutputKeyAttachedChecks is how many listening checks the run served.
	OutputKeyAttachedChecks = "attachedChecks"
	// OutputKeyBrokerCheckFailed marks the evaluation of a listening check
	// that could not be judged because its broker check was not listening.
	OutputKeyBrokerCheckFailed = "broker_check_failed"
	// OutputKeyReceivedAt is, in a signal row, when the message was received.
	OutputKeyReceivedAt = "receivedAt"
	// OutputKeyMessagesSinceLastSignal is how many accepted messages the
	// signal stands for.
	OutputKeyMessagesSinceLastSignal = "messagesSinceLastSignal"

	// MaxBrokerListeners caps the listening checks of one broker check.
	MaxBrokerListeners = 200
	// MaxBrokerSignalsBytes caps the payloads one run submits with its
	// signals; past it the payloads are dropped, times and verdicts are kept.
	MaxBrokerSignalsBytes = 256 * 1024
)

// SharesConnection reports whether a raw `mqtt` config is a broker check's.
func SharesConnection(config map[string]any) bool {
	share, _ := config[ShareConnectionConfigKey].(bool)

	return share
}

// BrokerCheckUIDFromConfig returns the broker check a raw config references,
// or "".
func BrokerCheckUIDFromConfig(config map[string]any) string {
	uid, _ := config[BrokerCheckUIDConfigKey].(string)

	return uid
}

// BrokerListener is one listening check attached to a run of its broker check.
type BrokerListener struct {
	CheckUID string
	// Config is the listening check's stored config (topic, waitForPath…).
	Config map[string]any
}

// BrokerSignal is what a listening check heard since the previous run of its
// broker check: its latest accepted message.
type BrokerSignal struct {
	CheckUID   string    `json:"checkUid"`
	ReceivedAt time.Time `json:"receivedAt"`
	// Status is StatusUp, or StatusDown when the message failed its assertions.
	Status Status `json:"status"`
	// Output is the verdict's output: the topic, the message or the values
	// kept from it, and the failed assertions.
	Output map[string]any `json:"output,omitempty"`
	// Messages is how many accepted messages arrived since the previous run.
	Messages int `json:"messages"`
}

// BrokerShare is what the worker hands to a broker check's run, and where the
// run leaves its signals.
type BrokerShare struct {
	// Key is the registry key the run keeps its connection under (PinnedKey).
	Key string
	// Listeners are the enabled listening checks attached to the check.
	Listeners []BrokerListener
	// IdleLimit is how long the kept connection survives without a run.
	IdleLimit time.Duration
	// ClientIDPrefix names the worker in the MQTT client ID of the kept
	// connection.
	ClientIDPrefix string
	// Fingerprint stands for the settings of this run. A kept connection is
	// reused only when it was opened with the same one.
	Fingerprint string
	// Tunneled is true when the check goes through a tunnel. The worker opens
	// one only for a run that has no usable kept connection.
	Tunneled bool

	mu          sync.Mutex
	signals     []BrokerSignal
	tunnelClose func()
	adopted     bool
}

// SetSignals records the signals of the run.
func (s *BrokerShare) SetSignals(signals []BrokerSignal) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.signals = signals
}

// Signals returns the signals of the run.
func (s *BrokerShare) Signals() []BrokerSignal {
	if s == nil {
		return nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	return s.signals
}

// OfferTunnel hands the run the closer of the tunnel the worker opened for
// it. A run that keeps its connection takes it with AdoptTunnel, because the
// connection needs the tunnel for as long as it lives.
func (s *BrokerShare) OfferTunnel(closeTunnel func()) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.tunnelClose = closeTunnel
	s.adopted = false
}

// AdoptTunnel returns the closer of the tunnel opened for this run, nil when
// there is none, and makes the caller its owner.
func (s *BrokerShare) AdoptTunnel() func() {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.tunnelClose == nil {
		return nil
	}

	s.adopted = true

	return s.tunnelClose
}

// TunnelAdopted reports whether the run took ownership of its tunnel. When it
// did not, the worker closes the tunnel as after any other run.
func (s *BrokerShare) TunnelAdopted() bool {
	if s == nil {
		return false
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	return s.adopted
}

type brokerShareKey struct{}

// WithBrokerShare returns a context carrying the share of a broker check's run.
func WithBrokerShare(ctx context.Context, share *BrokerShare) context.Context {
	return context.WithValue(ctx, brokerShareKey{}, share)
}

// BrokerShareFrom returns the share WithBrokerShare put on ctx, or nil: the
// check then runs like any other, on a connection of its own.
func BrokerShareFrom(ctx context.Context) *BrokerShare {
	share, _ := ctx.Value(brokerShareKey{}).(*BrokerShare)

	return share
}
