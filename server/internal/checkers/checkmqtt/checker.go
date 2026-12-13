// Package checkmqtt provides MQTT broker connectivity checks.
package checkmqtt

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/url"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
	"github.com/eclipse/paho.mqtt.golang/packets"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	checkconfig "github.com/fclairamb/solidping/server/internal/checkers/checkmqtt/config"
)

const (
	microsecondsPerMilli = 1000.0

	// maxIncomingPacket caps the MQTT remaining length of any packet the broker
	// sends. paho refuses a larger packet before allocating its buffer and drops
	// the connection, so a hostile broker cannot exhaust a shared worker's memory.
	// Device status messages, 3D printers included, are a few KiB.
	maxIncomingPacket = 1024 * 1024

	errPacketTooLarge = "the broker sent a message larger than the 1 MiB limit"
)

var errSubscribeTimeout = errors.New("subscribe timeout")

// MQTTChecker implements the Checker interface for MQTT broker health checks.
type MQTTChecker struct{}

// Type returns the check type identifier.
func (c *MQTTChecker) Type() checkerdef.CheckType {
	return checkerdef.CheckTypeMQTT
}

// Validate checks if the configuration is valid. Every rule lives in the light
// `config` sub-package so an offline validator (`sp checks validate`) can run it
// without linking this checker's execution client.
func (c *MQTTChecker) Validate(spec *checkerdef.CheckSpec) error {
	return checkconfig.ValidateSpec(spec)
}

// Execute performs the MQTT broker health check and returns the result.
func (c *MQTTChecker) Execute(
	ctx context.Context,
	config checkerdef.Config,
) (*checkerdef.Result, error) {
	cfg, err := checkerdef.AssertConfig[*MQTTConfig](config)
	if err != nil {
		return nil, err
	}

	// The server replaces connectionUid with the integration's broker before
	// a run. Reaching here with it means nothing resolved it: never dial an
	// empty host.
	if cfg.ConnectionUID != "" {
		return &checkerdef.Result{
			Status: checkerdef.StatusError,
			Output: map[string]any{checkerdef.OutputKeyError: "MQTT integration not resolved"},
		}, nil
	}

	timeout := cfg.Timeout
	if timeout == 0 {
		timeout = defaultTimeout
	}

	// A broker check keeps its connection between runs (share.go). Without a
	// share on the context (an agent, a test run) it runs like any other.
	if share := checkerdef.BrokerShareFrom(ctx); share != nil && cfg.ShareConnection {
		return c.executeShared(ctx, cfg, share, timeout), nil
	}

	start := time.Now()

	metrics := map[string]any{}
	output := map[string]any{
		"host":  cfg.Host,
		"topic": cfg.EffectiveTopic(),
	}

	if checkerdef.TunnelDialerFrom(ctx) != nil {
		output["tunneled"] = true
	}

	// Connect to broker
	connectResult, conn := c.connect(ctx, cfg, timeout)
	if connectResult.Status != checkerdef.StatusUp {
		connectResult.Duration = time.Since(start)

		return &connectResult, nil
	}

	// Merge connect metrics
	for k, v := range connectResult.Metrics {
		metrics[k] = v
	}

	defer conn.client.Disconnect(0)

	// Publish/subscribe roundtrip, or read the device's own messages
	var rtResult checkerdef.Result
	if cfg.IsSubscribe() {
		rtResult = c.subscribe(conn, cfg, timeout)
	} else {
		rtResult = c.roundtrip(conn, cfg, timeout)
	}
	for k, v := range rtResult.Metrics {
		metrics[k] = v
	}

	for k, v := range rtResult.Output {
		output[k] = v
	}

	metrics["total_time_ms"] = durationMs(time.Since(start))

	return &checkerdef.Result{
		Status:   rtResult.Status,
		Duration: time.Since(start),
		Metrics:  metrics,
		Output:   output,
	}, nil
}

// connection is an established broker connection. lost receives the error
// that ended it (paho only reports it through the connection-lost handler,
// auto-reconnect being off).
type connection struct {
	client mqtt.Client
	lost   <-chan error
}

// lostResult maps the error that ended the connection to a down result. A
// packet over maxIncomingPacket gets an explicit message.
func lostResult(err error) checkerdef.Result {
	msg := "connection lost"
	if err != nil {
		msg += ": " + err.Error()
	}

	if errors.Is(err, packets.ErrPacketTooLarge) {
		msg = errPacketTooLarge
	}

	return checkerdef.Result{
		Status: checkerdef.StatusDown,
		Output: map[string]any{checkerdef.OutputKeyError: msg},
	}
}

// clientOptions builds the paho options for one check run; the connection-lost
// handler forwards the error to lost.
func clientOptions(
	ctx context.Context,
	cfg *MQTTConfig,
	timeout time.Duration,
	lost chan<- error,
) *mqtt.ClientOptions {
	clientID := fmt.Sprintf("solidping-check-%d", time.Now().UnixNano())

	opts := mqtt.NewClientOptions().
		AddBroker(cfg.BrokerURL()).
		SetClientID(clientID).
		SetCleanSession(true).
		SetAutoReconnect(false).
		SetConnectTimeout(timeout).
		SetMaxIncomingPacketSize(maxIncomingPacket).
		SetConnectionLostHandler(func(_ mqtt.Client, err error) {
			if lost == nil {
				return
			}

			select {
			case lost <- err:
			default:
			}
		})

	// Tunneled: open the broker connection through the bastion. paho hands the
	// broker URI's raw host:port to this func (no local resolution), so the
	// bastion resolves the hostname. A `ssl` broker is TLS-wrapped here (paho
	// wraps internally only on its default path). Untunneled, no custom func is
	// set and paho dials directly, byte-for-byte as before — unless the egress
	// policy (spec 2026-09-25-19) is enforcing: then the same func dials
	// through the guard (the broker URI is only ever tcp:// or ssl://).
	if dialer := checkerdef.OutboundDialer(ctx); dialer != nil {
		host := cfg.Host
		skipVerify := cfg.SkipTLSVerify()
		opts.SetCustomOpenConnectionFn(func(uri *url.URL, _ mqtt.ClientOptions) (net.Conn, error) {
			return dialTunnelledBroker(ctx, dialer, uri, host, skipVerify)
		})
	} else if cfg.SkipTLSVerify() {
		// verifySsl: false, for devices with a self-signed or private-CA
		// certificate (a Bambu Lab printer's CN is its serial number).
		opts.SetTLSConfig(&tls.Config{
			InsecureSkipVerify: true, // Opt-in by the check's verifySsl: false
			MinVersion:         tls.VersionTLS12,
		})
	}

	if cfg.Username != "" {
		opts.SetUsername(cfg.Username)
	}

	if cfg.Password != "" {
		opts.SetPassword(cfg.Password)
	}

	return opts
}

// connect establishes a connection to the MQTT broker.
func (c *MQTTChecker) connect(
	ctx context.Context,
	cfg *MQTTConfig,
	timeout time.Duration,
) (checkerdef.Result, connection) {
	lost := make(chan error, 1)

	connectStart := time.Now()
	client := mqtt.NewClient(clientOptions(ctx, cfg, timeout, lost))

	token := client.Connect()
	if !token.WaitTimeout(timeout) {
		return checkerdef.Result{
			Status: checkerdef.StatusTimeout,
			Output: map[string]any{checkerdef.OutputKeyError: "connection timeout"},
		}, connection{}
	}

	if token.Error() != nil {
		return checkerdef.Result{
			Status: checkerdef.StatusDown,
			Output: map[string]any{checkerdef.OutputKeyError: "connection failed: " + token.Error().Error()},
		}, connection{}
	}

	return checkerdef.Result{
		Status: checkerdef.StatusUp,
		Metrics: map[string]any{
			"connection_time_ms": durationMs(time.Since(connectStart)),
		},
	}, connection{client: client, lost: lost}
}

// roundtrip performs a publish/subscribe roundtrip test on the MQTT broker.
func (c *MQTTChecker) roundtrip(
	conn connection,
	cfg *MQTTConfig,
	timeout time.Duration,
) checkerdef.Result {
	client := conn.client
	Topic := cfg.EffectiveTopic()
	testMessage := fmt.Sprintf("%s%d", probePayloadPrefix, time.Now().UnixNano())
	received := make(chan struct{}, 1)

	// Subscribe
	subToken := client.Subscribe(Topic, 1, func(_ mqtt.Client, msg mqtt.Message) {
		if string(msg.Payload()) == testMessage {
			select {
			case received <- struct{}{}:
			default:
			}
		}
	})

	if !subToken.WaitTimeout(timeout) {
		return checkerdef.Result{
			Status: checkerdef.StatusTimeout,
			Output: map[string]any{checkerdef.OutputKeyError: "subscribe timeout"},
		}
	}

	if subToken.Error() != nil {
		return checkerdef.Result{
			Status: checkerdef.StatusDown,
			Output: map[string]any{checkerdef.OutputKeyError: "subscribe failed: " + subToken.Error().Error()},
		}
	}

	// Publish
	rtStart := time.Now()

	pubToken := client.Publish(Topic, 1, false, testMessage)
	if !pubToken.WaitTimeout(timeout) {
		return checkerdef.Result{
			Status: checkerdef.StatusTimeout,
			Output: map[string]any{checkerdef.OutputKeyError: "publish timeout"},
		}
	}

	if pubToken.Error() != nil {
		return checkerdef.Result{
			Status: checkerdef.StatusDown,
			Output: map[string]any{checkerdef.OutputKeyError: "publish failed: " + pubToken.Error().Error()},
		}
	}

	// Wait for message
	select {
	case <-received:
		return checkerdef.Result{
			Status: checkerdef.StatusUp,
			Metrics: map[string]any{
				"roundtrip_time_ms": durationMs(time.Since(rtStart)),
			},
		}
	case err := <-conn.lost:
		return lostResult(err)
	case <-time.After(timeout):
		return checkerdef.Result{
			Status:  checkerdef.StatusTimeout,
			Metrics: map[string]any{},
			Output:  map[string]any{checkerdef.OutputKeyError: "message roundtrip timeout"},
		}
	}
}

// dialTunnelledBroker dials the broker through the tunnel dialer, wrapping the
// conn in TLS for `ssl`/`tls`/`mqtts` broker schemes (paho only wraps on its own
// default dial path, which the custom func replaces). serverName verifies the
// certificate against the configured host, matching the untunneled default.
func dialTunnelledBroker(
	ctx context.Context, dialer checkerdef.ContextDialer, uri *url.URL, serverName string, skipVerify bool,
) (net.Conn, error) {
	conn, err := dialer.DialContext(ctx, "tcp", uri.Host)
	if err != nil {
		return nil, err
	}

	switch uri.Scheme {
	case "ssl", "tls", "mqtts", "wss":
		tlsConn := tls.Client(conn, &tls.Config{
			ServerName:         serverName,
			MinVersion:         tls.VersionTLS12,
			InsecureSkipVerify: skipVerify, // Opt-in by the check's verifySsl: false
		})
		if err := tlsConn.HandshakeContext(ctx); err != nil {
			_ = conn.Close()

			return nil, err
		}

		return tlsConn, nil
	default:
		return conn, nil
	}
}

func durationMs(duration time.Duration) float64 {
	return float64(duration.Microseconds()) / microsecondsPerMilli
}
