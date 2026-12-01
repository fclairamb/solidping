package tunnel

import (
	"context"
	"fmt"
	"io"
	"net"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkers/checksocks5"
	"github.com/fclairamb/solidping/server/internal/checkers/checkssh"
	"github.com/fclairamb/solidping/server/internal/integrations/socks5tunnel"
	"github.com/fclairamb/solidping/server/internal/integrations/sshtunnel"
)

// HopConfig is one ready-to-dial hop: the tunnel check's uid and type, and
// its decrypted config (SSH or SOCKS5, the other is nil).
type HopConfig struct {
	UID    string
	Type   checkerdef.CheckType
	SSH    *checkssh.SSHConfig
	SOCKS5 *checksocks5.SOCKS5Config
}

// hopDialer is what every hop type provides once established.
type hopDialer interface {
	checkerdef.ContextDialer
	// TunnelFailure is the first failure the hop itself caused while
	// forwarding (as opposed to the target refusing), or nil.
	TunnelFailure() error
}

type openHop struct {
	cfg    HopConfig
	dialer hopDialer
	closer io.Closer
}

// Chain is an established route of one or more hops. It satisfies
// checkerdef.ContextDialer through its innermost hop. Close it when the
// execution ends: hops are torn down innermost first.
type Chain struct {
	hops []openHop
}

// Len is the number of hops.
func (c *Chain) Len() int {
	if c == nil {
		return 0
	}

	return len(c.hops)
}

// DialContext opens a connection to addr through the innermost hop.
func (c *Chain) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	return c.hops[len(c.hops)-1].dialer.DialContext(ctx, network, addr)
}

// TunnelFailure returns the first tunnel-attributable failure observed on the
// route after setup, wrapped in a *HopError naming the hop, or nil. Only the
// innermost hop carries the checker's connections: a broken outer hop shows up
// as the innermost one failing to open its connection.
func (c *Chain) TunnelFailure() error {
	if c == nil || len(c.hops) == 0 {
		return nil
	}

	last := len(c.hops) - 1

	if err := c.hops[last].dialer.TunnelFailure(); err != nil {
		return c.hopError(last, err)
	}

	return nil
}

// Close tears the hops down in reverse order: the innermost one, which runs
// over its parent, first.
func (c *Chain) Close() error {
	if c == nil {
		return nil
	}

	for i := len(c.hops) - 1; i >= 0; i-- {
		if c.hops[i].closer != nil {
			_ = c.hops[i].closer.Close()
		}
	}

	c.hops = nil

	return nil
}

func (c *Chain) hopError(index int, err error) *HopError {
	hop := c.hops[index].cfg

	return &HopError{Position: index + 1, Total: len(c.hops), UID: hop.UID, Type: string(hop.Type), Err: err}
}

// hopDialFunc establishes one hop, through parent when it is not the first.
type hopDialFunc func(ctx context.Context, hop HopConfig, parent checkerdef.ContextDialer) (hopDialer, io.Closer, error)

// DialChain establishes hops (in dial order, outermost first). On failure the
// hops already up are closed and the error is a *HopError naming the hop that
// broke.
func DialChain(ctx context.Context, hops []HopConfig) (*Chain, error) {
	return dialChain(ctx, hops, dialHop)
}

func dialChain(ctx context.Context, hops []HopConfig, dial hopDialFunc) (*Chain, error) {
	chain := &Chain{hops: make([]openHop, 0, len(hops))}

	for i := range hops {
		hop := &hops[i]

		var parent checkerdef.ContextDialer
		if i > 0 {
			parent = chain.hops[i-1].dialer
		}

		dialer, closer, err := dial(ctx, *hop, parent)
		if err != nil {
			_ = chain.Close()

			return nil, &HopError{Position: i + 1, Total: len(hops), UID: hop.UID, Type: string(hop.Type), Err: err}
		}

		chain.hops = append(chain.hops, openHop{cfg: *hop, dialer: dialer, closer: closer})
	}

	return chain, nil
}

func dialHop(ctx context.Context, hop HopConfig, parent checkerdef.ContextDialer) (hopDialer, io.Closer, error) {
	switch {
	case hop.Type == checkerdef.CheckTypeSSH && hop.SSH != nil:
		dialer, closer, err := sshtunnel.DialThrough(ctx, hop.SSH, parent)
		if err != nil {
			return nil, nil, err
		}

		return dialer, closer, nil
	case hop.Type == checkerdef.CheckTypeSOCKS5 && hop.SOCKS5 != nil:
		dialer, err := socks5tunnel.Dial(ctx, hop.SOCKS5, parent)
		if err != nil {
			return nil, nil, err
		}

		return dialer, nil, nil
	default:
		return nil, nil, &Error{Op: opLoad, Err: fmt.Errorf("%w: %s is %q", ErrNotTunnelCheck, hop.UID, hop.Type)}
	}
}
