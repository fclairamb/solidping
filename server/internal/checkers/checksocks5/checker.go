// Package checksocks5 monitors a SOCKS5 proxy (RFC 1928): it connects, runs
// the greeting and the optional username/password authentication (RFC 1929)
// and, with a `testTarget`, asks the proxy to CONNECT to it. A socks5 check is
// also a tunnel: another check can reach its target through the proxy by
// referencing it with `tunnelCheckUid`.
package checksocks5

import (
	"context"
	"errors"
	"fmt"
	"net"
	"time"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	checkconfig "github.com/fclairamb/solidping/server/internal/checkers/checksocks5/config"
	"github.com/fclairamb/solidping/server/internal/socks5"
)

const microsecondsPerMilli = 1000.0

// Probe steps, reported in the output's `step` key on failure.
const (
	stepConnect   = "connect"
	stepHandshake = "handshake"
	stepRequest   = "connect_request"
)

// SOCKS5Checker implements the Checker interface for SOCKS5 proxy checks.
type SOCKS5Checker struct{}

// Type returns the check type identifier.
func (c *SOCKS5Checker) Type() checkerdef.CheckType {
	return checkerdef.CheckTypeSOCKS5
}

// Validate checks if the configuration is valid.
func (c *SOCKS5Checker) Validate(spec *checkerdef.CheckSpec) error {
	return checkconfig.ValidateSpec(spec)
}

// Execute connects to the proxy, authenticates and optionally CONNECTs to the
// test target.
func (c *SOCKS5Checker) Execute(ctx context.Context, config checkerdef.Config) (*checkerdef.Result, error) {
	cfg, err := checkerdef.AssertConfig[*SOCKS5Config](config)
	if err != nil {
		return nil, err
	}

	start := time.Now()
	result := c.probe(ctx, cfg)
	result.Duration = time.Since(start)

	return &result, nil
}

func (c *SOCKS5Checker) probe(ctx context.Context, cfg *SOCKS5Config) checkerdef.Result {
	ctx, cancel := context.WithTimeout(ctx, cfg.EffectiveTimeout())
	defer cancel()

	output := map[string]any{
		checkerdef.OutputKeyHost: cfg.Host,
		"port":                   cfg.EffectivePort(),
		"auth":                   authMode(cfg),
	}
	metrics := map[string]any{}

	// The proxy is dialed like any other TCP target: through the execution's
	// tunnel when the check is itself tunneled, through the egress guard
	// otherwise.
	dialer := checkerdef.OutboundDialerOr(ctx, &net.Dialer{})

	connectStart := time.Now()

	conn, err := dialer.DialContext(ctx, "tcp", cfg.Addr())
	if err != nil {
		return dialFailure(ctx, err, output)
	}

	defer func() { _ = conn.Close() }()

	metrics["connection_time_ms"] = millis(time.Since(connectStart))

	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}

	handshakeStart := time.Now()

	if err := socks5.Negotiate(conn, cfg.Username, cfg.Password); err != nil {
		return stepFailure(ctx, stepHandshake, err, output, metrics)
	}

	metrics["handshake_time_ms"] = millis(time.Since(handshakeStart))

	if cfg.TestTarget == "" {
		return checkerdef.Result{Status: checkerdef.StatusUp, Output: output, Metrics: metrics}
	}

	output["test_target"] = cfg.TestTarget
	requestStart := time.Now()

	if err := socks5.Connect(conn, cfg.TestTarget); err != nil {
		return stepFailure(ctx, stepRequest, err, output, metrics)
	}

	metrics["connect_request_time_ms"] = millis(time.Since(requestStart))

	return checkerdef.Result{Status: checkerdef.StatusUp, Output: output, Metrics: metrics}
}

func dialFailure(ctx context.Context, err error, output map[string]any) checkerdef.Result {
	output["step"] = stepConnect

	if ctx.Err() != nil {
		output[checkerdef.OutputKeyError] = "connection timeout"
		result := checkerdef.Result{Status: checkerdef.StatusTimeout, Output: output}
		result.SetNetworkFailure(checkerdef.NewNetworkFailure(checkerdef.ClassifyDialError(err, true), "", "", 0))

		return result
	}

	output[checkerdef.OutputKeyError] = fmt.Sprintf("cannot connect to the proxy: %v", err)
	result := checkerdef.Result{Status: checkerdef.StatusDown, Output: output}
	result.SetNetworkFailure(checkerdef.NewNetworkFailure(checkerdef.ClassifyDialError(err, false), "", "", 0))

	return result
}

// stepFailure reports a handshake / auth / CONNECT failure, naming the step and,
// for a CONNECT refused by the proxy, the SOCKS reply code.
func stepFailure(
	ctx context.Context, step string, err error, output, metrics map[string]any,
) checkerdef.Result {
	output["step"] = step

	var replyErr *socks5.ReplyError
	if errors.As(err, &replyErr) {
		output["reply_code"] = int(replyErr.Code)
	}

	status := checkerdef.StatusDown
	if ctx.Err() != nil {
		status = checkerdef.StatusTimeout
	}

	output[checkerdef.OutputKeyError] = fmt.Sprintf("%s failed: %v", step, err)

	return checkerdef.Result{Status: status, Output: output, Metrics: metrics}
}

func authMode(cfg *SOCKS5Config) string {
	if cfg.Username != "" {
		return "username"
	}

	return "none"
}

func millis(d time.Duration) float64 {
	return float64(d.Microseconds()) / microsecondsPerMilli
}
