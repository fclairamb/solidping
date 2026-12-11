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

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	checkconfig "github.com/fclairamb/solidping/server/internal/checkers/checkmqtt/config"
)

const microsecondsPerMilli = 1000.0

var errUnexpectedClientType = errors.New("unexpected client type in connect result")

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

	timeout := cfg.Timeout
	if timeout == 0 {
		timeout = defaultTimeout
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
	connectResult := c.connect(ctx, cfg, timeout)
	if connectResult.Status != checkerdef.StatusUp {
		connectResult.Duration = time.Since(start)

		return &connectResult, nil
	}

	// Merge connect metrics
	for k, v := range connectResult.Metrics {
		metrics[k] = v
	}

	client, ok := connectResult.Output["_client"].(mqtt.Client)
	if !ok {
		return nil, errUnexpectedClientType
	}

	defer client.Disconnect(0)

	delete(connectResult.Output, "_client")

	// Publish/subscribe roundtrip, or read the device's own messages
	var rtResult checkerdef.Result
	if cfg.IsSubscribe() {
		rtResult = c.subscribe(client, cfg, timeout)
	} else {
		rtResult = c.roundtrip(ctx, client, cfg, timeout)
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

// connect establishes a connection to the MQTT broker.
func (c *MQTTChecker) connect(
	ctx context.Context,
	cfg *MQTTConfig,
	timeout time.Duration,
) checkerdef.Result {
	clientID := fmt.Sprintf("solidping-check-%d", time.Now().UnixNano())

	opts := mqtt.NewClientOptions().
		AddBroker(cfg.BrokerURL()).
		SetClientID(clientID).
		SetCleanSession(true).
		SetAutoReconnect(false).
		SetConnectTimeout(timeout)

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

	connectStart := time.Now()
	client := mqtt.NewClient(opts)

	token := client.Connect()
	if !token.WaitTimeout(timeout) {
		return checkerdef.Result{
			Status: checkerdef.StatusTimeout,
			Output: map[string]any{checkerdef.OutputKeyError: "connection timeout"},
		}
	}

	if token.Error() != nil {
		return checkerdef.Result{
			Status: checkerdef.StatusDown,
			Output: map[string]any{checkerdef.OutputKeyError: "connection failed: " + token.Error().Error()},
		}
	}

	return checkerdef.Result{
		Status: checkerdef.StatusUp,
		Metrics: map[string]any{
			"connection_time_ms": durationMs(time.Since(connectStart)),
		},
		Output: map[string]any{
			"_client": client,
		},
	}
}

// roundtrip performs a publish/subscribe roundtrip test on the MQTT broker.
func (c *MQTTChecker) roundtrip(
	_ context.Context,
	client mqtt.Client,
	cfg *MQTTConfig,
	timeout time.Duration,
) checkerdef.Result {
	Topic := cfg.EffectiveTopic()
	testMessage := fmt.Sprintf("solidping-check-%d", time.Now().UnixNano())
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
