// Package checkssh provides SSH server availability checks.
package checkssh

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	checkconfig "github.com/fclairamb/solidping/server/internal/checkers/checkssh/config"
	"github.com/fclairamb/solidping/server/internal/sshauth"
)

var errFingerprintMismatch = errors.New("fingerprint mismatch")

const (
	defaultTimeout = 10 * time.Second
	maxOutputSize  = 4 * 1024
	msPerMicro     = 1000.0
)

// Fingerprint renders an SSH host key in the `SHA256:<base64>` form used by
// `ssh-keygen -l` (and therefore by the `expected_fingerprint` config field
// users copy into a check). It is exported so every host-key comparison in the
// codebase — the SSH check itself and the tunnel resolver that reuses an SSH
// check as a bastion — derives the string identically; a second, subtly
// different implementation would silently reject valid fingerprints.
func Fingerprint(key ssh.PublicKey) string {
	hash := sha256.Sum256(key.Marshal())

	return "SHA256:" + base64.StdEncoding.EncodeToString(hash[:])
}

// SSHChecker implements the Checker interface for SSH checks.
type SSHChecker struct{}

// Type returns the check type identifier.
func (c *SSHChecker) Type() checkerdef.CheckType {
	return checkerdef.CheckTypeSSH
}

// Validate checks if the configuration is valid. Every rule lives in the light
// `config` sub-package so an offline validator (`sp checks validate`) can run it
// without linking this checker's execution client.
func (c *SSHChecker) Validate(spec *checkerdef.CheckSpec) error {
	return checkconfig.ValidateSpec(spec)
}

// Execute performs the SSH check.
func (c *SSHChecker) Execute(ctx context.Context, config checkerdef.Config) (*checkerdef.Result, error) {
	cfg, err := checkerdef.AssertConfig[*SSHConfig](config)
	if err != nil {
		return nil, err
	}

	timeout := cfg.Timeout
	if timeout == 0 {
		timeout = defaultTimeout
	}

	port := cfg.Port
	if port == 0 {
		port = defaultPort
	}

	start := time.Now()

	// Tunneled ssh check (a hop of a chained tunnel, or an ssh server only
	// reachable behind another tunnel): the connection goes through the tunnel
	// dialer with the configured hostname, resolved on the far side — no local
	// lookup, no address-family pick.
	if checkerdef.TunnelDialerFrom(ctx) != nil {
		target := net.JoinHostPort(cfg.Host, strconv.Itoa(port))
		output := map[string]any{"host": cfg.Host, "port": port, "tunneled": true}

		return c.finish(ctx, target, cfg, timeout, output, start), nil
	}

	// Resolve host
	addrs, err := checkerdef.LookupIPAddr(ctx, cfg.Host)
	if err != nil {
		return &checkerdef.Result{
			Status:   checkerdef.StatusError,
			Duration: time.Since(start),
			Output:   map[string]any{checkerdef.OutputKeyError: fmt.Sprintf("DNS resolution failed: %v", err)},
		}, nil
	}

	if len(addrs) == 0 {
		return &checkerdef.Result{
			Status:   checkerdef.StatusError,
			Duration: time.Since(start),
			Output:   map[string]any{checkerdef.OutputKeyError: "no IP addresses found"},
		}, nil
	}

	// Pick the address to dial — IPv4-first by default, or the family this
	// check pins via `ipVersion`. One shared implementation for every checker.
	targetIP, selectErr := checkerdef.SelectIPAddr(cfg.Host, addrs, checkerdef.IPVersionFrom(ctx))
	if selectErr != nil {
		return &checkerdef.Result{
			Status:   checkerdef.IPVersionFailureStatus(selectErr),
			Duration: time.Since(start),
			Output:   map[string]any{checkerdef.OutputKeyError: selectErr.Error()},
		}, nil
	}

	target := net.JoinHostPort(targetIP.String(), strconv.Itoa(port))
	output := map[string]any{"host": targetIP.String(), "port": port}

	return c.finish(ctx, target, cfg, timeout, output, start), nil
}

// finish runs the banner-only or the authenticated probe against target.
func (c *SSHChecker) finish(
	ctx context.Context, target string, cfg *SSHConfig, timeout time.Duration, output map[string]any,
	start time.Time,
) *checkerdef.Result {
	if cfg.Username == "" {
		result := c.executeBannerOnly(ctx, target, cfg, timeout, output)
		result.Duration = time.Since(start)

		return &result
	}

	result := c.executeWithAuth(ctx, target, cfg, timeout, output)
	result.Duration = time.Since(start)

	return &result
}

// executeBannerOnly connects via TCP and reads the SSH banner.
func (c *SSHChecker) executeBannerOnly(
	ctx context.Context, target string, cfg *SSHConfig, timeout time.Duration, output map[string]any,
) checkerdef.Result {
	ctxTimeout, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	connectStart := time.Now()
	// The tunnel dialer when the check is tunneled; otherwise the egress guard
	// (spec 2026-09-25-19), which refuses a non-public address under an
	// enforcing policy, or a plain *net.Dialer.
	dialer := checkerdef.OutboundDialerOr(ctx, &net.Dialer{})

	conn, err := dialer.DialContext(ctxTimeout, "tcp", target)
	if err != nil {
		if ctxTimeout.Err() != nil {
			return checkerdef.Result{
				Status: checkerdef.StatusTimeout,
				Output: map[string]any{checkerdef.OutputKeyError: "connection timeout"},
			}
		}

		return checkerdef.Result{
			Status: checkerdef.StatusDown,
			Output: map[string]any{checkerdef.OutputKeyError: fmt.Sprintf("connection failed: %v", err)},
		}
	}

	defer func() { _ = conn.Close() }()

	connectTime := time.Since(connectStart)
	metrics := map[string]any{"connection_time_ms": float64(connectTime.Microseconds()) / msPerMicro}

	// Read banner
	if err := conn.SetReadDeadline(time.Now().Add(timeout)); err != nil {
		return checkerdef.Result{Status: checkerdef.StatusError, Metrics: metrics, Output: output}
	}

	scanner := bufio.NewScanner(conn)
	if !scanner.Scan() {
		return checkerdef.Result{
			Status:  checkerdef.StatusDown,
			Metrics: metrics,
			Output:  mergeOutput(output, map[string]any{checkerdef.OutputKeyError: "no banner received"}),
		}
	}

	banner := scanner.Text()
	output["banner"] = banner

	if !strings.HasPrefix(banner, "SSH-") {
		return checkerdef.Result{
			Status:  checkerdef.StatusDown,
			Metrics: metrics,
			Output:  mergeOutput(output, map[string]any{checkerdef.OutputKeyError: "invalid SSH banner"}),
		}
	}

	// If fingerprint verification requested, do a full SSH handshake
	if cfg.ExpectedFingerprint != "" {
		return c.verifyFingerprint(ctx, target, cfg, timeout, metrics, output)
	}

	return checkerdef.Result{Status: checkerdef.StatusUp, Metrics: metrics, Output: output}
}

// verifyFingerprint performs an SSH handshake to compare the host key
// fingerprint against the expected one.
//
// The comparison happens INSIDE the HostKeyCallback, so an unexpected key is
// refused by the handshake itself rather than accepted and judged afterwards.
// (The callback used to record the fingerprint and return nil unconditionally,
// which is a host-key callback that cannot reject anything.) The captured
// value is kept either way so the result can quote both fingerprints; the
// operator-visible outcome — StatusDown, same message — is unchanged.
func (c *SSHChecker) verifyFingerprint(
	ctx context.Context, target string, cfg *SSHConfig, timeout time.Duration,
	metrics map[string]any, output map[string]any,
) checkerdef.Result {
	var capturedFingerprint string

	clientConfig := &ssh.ClientConfig{
		User: "probe",
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			capturedFingerprint = Fingerprint(key)

			if capturedFingerprint != cfg.ExpectedFingerprint {
				return fmt.Errorf("%w: got %s, expected %s",
					errFingerprintMismatch, capturedFingerprint, cfg.ExpectedFingerprint)
			}

			return nil
		},
		Auth:    []ssh.AuthMethod{ssh.Password("")},
		Timeout: timeout,
	}

	// We expect auth to fail, but the handshake runs the host key callback
	// before authentication, so a mismatch surfaces as a dial error.
	conn, err := sshDial(ctx, target, clientConfig)
	if conn != nil {
		_ = conn.Close()
	}

	// Nothing was captured: the connection never reached the key exchange.
	if capturedFingerprint == "" && err != nil {
		return checkerdef.Result{
			Status:  checkerdef.StatusDown,
			Metrics: metrics,
			Output: mergeOutput(output, map[string]any{
				checkerdef.OutputKeyError: fmt.Sprintf("SSH handshake failed: %v", err),
			}),
		}
	}

	output["fingerprint"] = capturedFingerprint
	_ = ctx

	if capturedFingerprint != cfg.ExpectedFingerprint {
		return checkerdef.Result{
			Status:  checkerdef.StatusDown,
			Metrics: metrics,
			Output: mergeOutput(output, map[string]any{
				checkerdef.OutputKeyError: fmt.Sprintf("fingerprint mismatch: got %s, expected %s",
					capturedFingerprint, cfg.ExpectedFingerprint),
			}),
		}
	}

	return checkerdef.Result{Status: checkerdef.StatusUp, Metrics: metrics, Output: output}
}

// executeWithAuth performs SSH authentication and optionally runs a command.
//
//nolint:funlen,cyclop // SSH auth + command execution requires comprehensive logic
func (c *SSHChecker) executeWithAuth(
	ctx context.Context, target string, cfg *SSHConfig, timeout time.Duration, output map[string]any,
) checkerdef.Result {
	metrics := map[string]any{}

	// Build auth methods
	var authMethods []ssh.AuthMethod

	if cfg.Password != "" {
		authMethods = append(authMethods, sshauth.PasswordMethods(cfg.Password)...)
	} else if cfg.PrivateKey != "" {
		signer, err := ssh.ParsePrivateKey([]byte(cfg.PrivateKey))
		if err != nil {
			return checkerdef.Result{
				Status: checkerdef.StatusError,
				Output: mergeOutput(output, map[string]any{checkerdef.OutputKeyError: fmt.Sprintf("invalid private key: %v", err)}),
			}
		}

		authMethods = append(authMethods, ssh.PublicKeys(signer))
	}

	// Build host key callback
	hostKeyCallback := ssh.InsecureIgnoreHostKey()

	if cfg.ExpectedFingerprint != "" {
		hostKeyCallback = func(_ string, _ net.Addr, key ssh.PublicKey) error {
			fingerprint := Fingerprint(key)
			output["fingerprint"] = fingerprint

			if fingerprint != cfg.ExpectedFingerprint {
				return fmt.Errorf("%w: got %s, expected %s",
					errFingerprintMismatch, fingerprint, cfg.ExpectedFingerprint)
			}

			return nil
		}
	}

	clientConfig := &ssh.ClientConfig{
		User:            cfg.Username,
		Auth:            authMethods,
		HostKeyCallback: hostKeyCallback,
		Timeout:         timeout,
		BannerCallback: func(message string) error {
			output["banner"] = strings.TrimSpace(message)

			return nil
		},
	}

	// Connect
	authStart := time.Now()

	conn, err := sshDial(ctx, target, clientConfig)
	if err != nil {
		if ctx.Err() != nil {
			return checkerdef.Result{
				Status: checkerdef.StatusTimeout, Metrics: metrics,
				Output: mergeOutput(output, map[string]any{checkerdef.OutputKeyError: "SSH connection timeout"}),
			}
		}

		return checkerdef.Result{
			Status: checkerdef.StatusDown, Metrics: metrics,
			Output: mergeOutput(output, map[string]any{
				checkerdef.OutputKeyError: fmt.Sprintf("SSH connection failed: %v", err),
			}),
		}
	}

	defer func() { _ = conn.Close() }()

	authTime := time.Since(authStart)
	metrics["auth_time_ms"] = float64(authTime.Microseconds()) / msPerMicro

	// If no command, just verify connectivity
	if cfg.Command == "" {
		return checkerdef.Result{Status: checkerdef.StatusUp, Metrics: metrics, Output: output}
	}

	// Execute command
	session, err := conn.NewSession()
	if err != nil {
		return checkerdef.Result{
			Status: checkerdef.StatusDown, Metrics: metrics,
			Output: mergeOutput(output, map[string]any{
				checkerdef.OutputKeyError: fmt.Sprintf("failed to create session: %v", err),
			}),
		}
	}

	defer func() { _ = session.Close() }()

	cmdStart := time.Now()

	rawOutput, err := session.CombinedOutput(cfg.Command)
	cmdTime := time.Since(cmdStart)
	metrics["command_time_ms"] = float64(cmdTime.Microseconds()) / msPerMicro

	// Capture output (truncate to maxOutputSize)
	stdoutStr := string(rawOutput)
	if len(stdoutStr) > maxOutputSize {
		stdoutStr = stdoutStr[:maxOutputSize]
	}

	output["stdout"] = stdoutStr

	// Check exit code
	exitCode := 0

	if err != nil {
		var exitErr *ssh.ExitError
		if ok := isExitError(err, &exitErr); ok {
			exitCode = exitErr.ExitStatus()
		} else {
			return checkerdef.Result{
				Status: checkerdef.StatusDown, Metrics: metrics,
				Output: mergeOutput(output, map[string]any{
					checkerdef.OutputKeyError: fmt.Sprintf("command execution failed: %v", err),
				}),
			}
		}
	}

	output["exit_code"] = exitCode

	if exitCode != cfg.ExpectedExitCode {
		return checkerdef.Result{
			Status: checkerdef.StatusDown, Metrics: metrics,
			Output: mergeOutput(output, map[string]any{
				checkerdef.OutputKeyError: fmt.Sprintf("exit code %d, expected %d", exitCode, cfg.ExpectedExitCode),
			}),
		}
	}

	// Check expected output
	if cfg.ExpectedOutput != "" && !strings.Contains(stdoutStr, cfg.ExpectedOutput) {
		return checkerdef.Result{
			Status: checkerdef.StatusDown, Metrics: metrics,
			Output: mergeOutput(output, map[string]any{
				checkerdef.OutputKeyError: fmt.Sprintf("expected output %q not found", cfg.ExpectedOutput),
			}),
		}
	}

	// Check expected output pattern
	if cfg.ExpectedOutputPattern != "" {
		outputRegex := cfg.OutputPatternRegex
		if outputRegex == nil {
			var compileErr error
			outputRegex, compileErr = regexp.Compile(cfg.ExpectedOutputPattern)

			if compileErr != nil {
				return checkerdef.Result{
					Status: checkerdef.StatusError, Metrics: metrics,
					Output: mergeOutput(output, map[string]any{
						checkerdef.OutputKeyError: fmt.Sprintf("invalid regex: %v", compileErr),
					}),
				}
			}
		}

		if !outputRegex.MatchString(stdoutStr) {
			return checkerdef.Result{
				Status: checkerdef.StatusDown, Metrics: metrics,
				Output: mergeOutput(output, map[string]any{
					checkerdef.OutputKeyError: fmt.Sprintf("output does not match pattern %q", cfg.ExpectedOutputPattern),
				}),
			}
		}
	}

	return checkerdef.Result{Status: checkerdef.StatusUp, Metrics: metrics, Output: output}
}

func mergeOutput(base, extra map[string]any) map[string]any {
	result := make(map[string]any, len(base)+len(extra))
	for k, v := range base {
		result[k] = v
	}

	for k, v := range extra {
		result[k] = v
	}

	return result
}

func isExitError(err error, target **ssh.ExitError) bool {
	return errors.As(err, target)
}

// sshDial is ssh.Dial with the TCP connect going through the egress guard
// (spec 2026-09-25-19): ssh.Dial resolves and connects by itself, so it would
// bypass the policy. Same shape otherwise — the connect honors
// config.Timeout, the handshake runs on the connected socket.
func sshDial(ctx context.Context, target string, config *ssh.ClientConfig) (*ssh.Client, error) {
	conn, err := checkerdef.OutboundDialerOr(ctx, &net.Dialer{Timeout: config.Timeout}).DialContext(ctx, "tcp", target)
	if err != nil {
		return nil, err
	}

	clientConn, chans, reqs, err := ssh.NewClientConn(conn, target, config)
	if err != nil {
		_ = conn.Close()

		return nil, err
	}

	return ssh.NewClient(clientConn, chans, reqs), nil
}
