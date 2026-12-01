// Package tunnel resolves a check's `tunnelCheckUid` into a live dialer,
// whatever the referenced check is: an `ssh` bastion (internal/integrations/
// sshtunnel) or a `socks5` proxy (internal/integrations/socks5tunnel), and
// whether that tunnel check is itself tunneled (a chain of hops).
//
// A chain is walked from the check's own `tunnelCheckUid` through each hop's
// `tunnelCheckUid` (cycle refused, at most MaxHops hops), then dialed from the
// outermost hop inward: hop 1 dials from the worker, through its egress
// policy; every next hop dials through the previous hop's dialer, so it is on
// the previous hop's network and the worker's egress policy does not apply to
// it. The checker gets the innermost hop's dialer.
package tunnel

import (
	"errors"
	"fmt"
	"strings"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/integrations/socks5tunnel"
	"github.com/fclairamb/solidping/server/internal/integrations/sshtunnel"
)

// MaxHops is the longest chain a check may dial through.
const MaxHops = 4

// opLoad is the Error.Op of a failure to load or validate a hop.
const opLoad = "load"

var (
	// ErrNotTunnelCheck means the referenced check exists but is neither an
	// ssh nor a socks5 check.
	ErrNotTunnelCheck = errors.New("tunnel: referenced check is not a tunnel (ssh or socks5)")
	// ErrTunnelCycle means following the `tunnelCheckUid` references comes
	// back to a check already on the route.
	ErrTunnelCycle = errors.New("tunnel: the tunnel chain loops back on itself")
	// ErrTunnelTooDeep means the chain has more than MaxHops hops.
	ErrTunnelTooDeep = fmt.Errorf("tunnel: the tunnel chain is longer than %d hops", MaxHops)
	// ErrNotConfigured means no resolver was wired — a startup/test wiring bug.
	ErrNotConfigured = errors.New("tunnel: resolver is not configured")
)

// Error wraps a failure that is not attributable to one hop (no resolver,
// cycle, depth) so the worker still classifies it as a tunnel failure.
type Error struct {
	Op  string
	Err error
}

func (e *Error) Error() string {
	return fmt.Sprintf("%s: %v", e.Op, e.Err)
}

func (e *Error) Unwrap() error { return e.Err }

// HopError names the hop of a chain that failed: its position (1 is the
// outermost hop, dialed from the worker), the chain length, the tunnel
// check's uid and type. On a single-hop chain it renders exactly as the
// underlying error, so a plain SSH tunnel's messages are unchanged.
type HopError struct {
	Position int
	Total    int
	UID      string
	Type     string
	Err      error
}

func (e *HopError) Error() string {
	if e.Total <= 1 {
		return e.Err.Error()
	}

	return fmt.Sprintf("hop %d of %d (%s check %s): %v", e.Position, e.Total, e.Type, e.UID, e.Err)
}

func (e *HopError) Unwrap() error { return e.Err }

// IsTunnelError reports whether err came from tunnel establishment or from the
// tunnel transport, whichever hop type produced it.
func IsTunnelError(err error) bool {
	var (
		hopErr    *HopError
		chainErr  *Error
		sshErr    *sshtunnel.Error
		socks5Err *socks5tunnel.Error
	)

	return errors.As(err, &hopErr) || errors.As(err, &chainErr) ||
		errors.As(err, &sshErr) || errors.As(err, &socks5Err)
}

// IsTunnelType reports whether checks of this type can be referenced as a
// tunnel.
func IsTunnelType(checkType string) bool {
	return checkType == string(checkerdef.CheckTypeSSH) || checkType == string(checkerdef.CheckTypeSOCKS5)
}

// ParentFunc returns the `tunnelCheckUid` of the tunnel check uid ("" when it
// is not tunneled), or an error when uid cannot be loaded or is not a tunnel.
type ParentFunc func(uid string) (string, error)

// WalkChain follows the chain starting at firstUID and returns its uids in
// DIAL order: the outermost hop (dialed from the worker) first, firstUID last.
// seen lists uids that must not appear on the route (the check being saved,
// whose own reference starts the walk). A loop yields ErrTunnelCycle naming the
// route, a route longer than MaxHops ErrTunnelTooDeep.
func WalkChain(firstUID string, seen []string, parentOf ParentFunc) ([]string, error) {
	visited := make(map[string]bool, MaxHops+len(seen))
	route := append([]string{}, seen...)

	for _, uid := range seen {
		visited[uid] = true
	}

	var walk []string

	for uid := firstUID; uid != ""; {
		if visited[uid] {
			return nil, fmt.Errorf("%w: %s", ErrTunnelCycle, strings.Join(append(route, uid), " → "))
		}

		if len(walk) == MaxHops {
			return nil, fmt.Errorf("%w: %s → %s", ErrTunnelTooDeep, strings.Join(route, " → "), uid)
		}

		visited[uid] = true
		route = append(route, uid)
		walk = append(walk, uid)

		parent, err := parentOf(uid)
		if err != nil {
			return nil, err
		}

		uid = parent
	}

	// Reverse into dial order.
	for i, j := 0, len(walk)-1; i < j; i, j = i+1, j-1 {
		walk[i], walk[j] = walk[j], walk[i]
	}

	return walk, nil
}
