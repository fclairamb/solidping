// Package socks5tunnel turns a socks5 check's config into a tunnel hop: a
// checkerdef.ContextDialer that opens every connection through the SOCKS5
// proxy (RFC 1928, RFC 1929 auth).
//
// Unlike an SSH bastion there is no long-lived session to establish: each
// connection is its own TCP connection to the proxy plus a CONNECT. Dial still
// connects and authenticates once up front, so a proxy that is down or rejects
// the credentials fails the tunnel setup (a `tunnel_failed` result) instead of
// surfacing later as the target being down.
//
// The loading of the socks5 check row (decryption, `${env:}` references) lives
// in the chained-tunnel resolver, internal/integrations/tunnel.
package socks5tunnel

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkers/checksocks5"
	"github.com/fclairamb/solidping/server/internal/egress"
	"github.com/fclairamb/solidping/server/internal/socks5"
)

// ErrForwardRejected means the proxy refused to open the connection for a
// reason that is the proxy's own (ruleset, general failure, unsupported
// command) — as opposed to the proxy trying and the TARGET being unreachable
// or refusing, which is a plain target failure.
var ErrForwardRejected = errors.New("socks5 tunnel: the proxy rejected the connection")

// ErrUnsupportedNetwork means a non-TCP dial was asked of the tunnel.
var ErrUnsupportedNetwork = errors.New("socks5 tunnel: only TCP can be tunneled")

// Error wraps every failure of the SOCKS5 hop so the worker classifies it as a
// tunnel failure. Op is the stage: "dial" (TCP to the proxy), "handshake"
// (greeting and authentication) or "forward" (CONNECT).
type Error struct {
	Op  string
	Err error
}

func (e *Error) Error() string {
	return fmt.Sprintf("%s: %v", e.Op, e.Err)
}

func (e *Error) Unwrap() error { return e.Err }

// Dialer opens connections through the SOCKS5 proxy. It satisfies
// checkerdef.ContextDialer and records the first tunnel-attributable failure.
type Dialer struct {
	cfg    *checksocks5.SOCKS5Config
	parent checkerdef.ContextDialer
	guard  *egress.Guard

	mu            sync.Mutex
	tunnelFailure error
}

// Dial validates the proxy (TCP connect, greeting, authentication) and
// returns a dialer through it. A nil parent dials the proxy from the worker,
// through the egress policy carried by ctx; otherwise the proxy is reached
// through parent (the previous hop of a chain), resolved on the parent's side
// and outside the worker's egress policy.
func Dial(ctx context.Context, cfg *checksocks5.SOCKS5Config, parent checkerdef.ContextDialer) (*Dialer, error) {
	dialer := &Dialer{cfg: cfg, parent: parent, guard: egress.FromContext(ctx)}

	dialCtx, cancel := context.WithTimeout(ctx, cfg.EffectiveTimeout())
	defer cancel()

	conn, err := dialer.negotiated(dialCtx)
	if err != nil {
		return nil, err
	}

	_ = conn.Close()

	return dialer, nil
}

// negotiated opens a TCP connection to the proxy and runs the greeting and
// authentication on it.
func (d *Dialer) negotiated(ctx context.Context) (net.Conn, error) {
	var (
		conn net.Conn
		err  error
	)

	if d.parent != nil {
		conn, err = d.parent.DialContext(ctx, "tcp", d.cfg.Addr())
	} else {
		conn, err = d.guard.DialContextWith(ctx, &net.Dialer{}, "tcp", d.cfg.Addr())
	}

	if err != nil {
		return nil, &Error{Op: "dial", Err: err}
	}

	deadline, ok := ctx.Deadline()
	if !ok {
		deadline = time.Now().Add(d.cfg.EffectiveTimeout())
	}

	_ = conn.SetDeadline(deadline)

	if err := socks5.Negotiate(conn, d.cfg.Username, d.cfg.Password); err != nil {
		_ = conn.Close()

		return nil, &Error{Op: "handshake", Err: err}
	}

	return conn, nil
}

// DialContext opens a connection to addr through the proxy. addr is passed to
// the proxy verbatim: a hostname is resolved by the proxy, not here.
func (d *Dialer) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	if network != "tcp" && network != "tcp4" && network != "tcp6" {
		return nil, fmt.Errorf("%w: %q", ErrUnsupportedNetwork, network)
	}

	conn, err := d.negotiated(ctx)
	if err != nil {
		d.record(err)

		return nil, err
	}

	if err := socks5.Connect(conn, addr); err != nil {
		_ = conn.Close()

		var replyErr *socks5.ReplyError
		if errors.As(err, &replyErr) && replyErr.Code.TargetFailure() {
			// The proxy tried and the target is unreachable or refused: that
			// is the target being down, exactly what the check is for.
			return nil, err
		}

		forwardErr := &Error{Op: "forward", Err: fmt.Errorf("%w: %s: %w", ErrForwardRejected, addr, err)}
		d.record(forwardErr)

		return nil, forwardErr
	}

	// The handshake deadline must not outlive the setup: the checker sets
	// its own deadlines on the connection it gets.
	_ = conn.SetDeadline(time.Time{})

	return conn, nil
}

func (d *Dialer) record(err error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	if d.tunnelFailure == nil {
		d.tunnelFailure = err
	}
}

// TunnelFailure returns the first tunnel-attributable failure observed while
// forwarding, or nil.
func (d *Dialer) TunnelFailure() error {
	d.mu.Lock()
	defer d.mu.Unlock()

	return d.tunnelFailure
}
