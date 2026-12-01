package tunnel

import (
	"context"
	"errors"
	"io"
	"net"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
)

type fakeHop struct {
	name   string
	closed *[]string
}

func (h *fakeHop) DialContext(context.Context, string, string) (net.Conn, error) { return nil, io.EOF }

func (h *fakeHop) TunnelFailure() error { return nil }

func (h *fakeHop) Close() error {
	*h.closed = append(*h.closed, h.name)

	return nil
}

// Hops are closed innermost first: each runs over its parent, so the parent
// must outlive it.
func TestChainClosesHopsInReverseOrder(t *testing.T) {
	t.Parallel()

	var closed []string

	var parents []checkerdef.ContextDialer

	dial := func(_ context.Context, hop HopConfig, parent checkerdef.ContextDialer) (hopDialer, io.Closer, error) {
		parents = append(parents, parent)
		h := &fakeHop{name: hop.UID, closed: &closed}

		return h, h, nil
	}

	chain, err := dialChain(t.Context(), []HopConfig{{UID: "outer"}, {UID: "middle"}, {UID: "inner"}}, dial)
	require.NoError(t, err)

	require.Nil(t, parents[0], "hop 1 dials from the worker")
	require.NotNil(t, parents[1], "hop 2 dials through hop 1")

	require.NoError(t, chain.Close())
	require.Equal(t, []string{"inner", "middle", "outer"}, closed)
}

var errBroken = errors.New("broken")

// A failing hop closes the hops already established, in reverse order, and
// is named in the error.
func TestChainFailureClosesEstablishedHops(t *testing.T) {
	t.Parallel()

	var closed []string

	dial := func(_ context.Context, hop HopConfig, _ checkerdef.ContextDialer) (hopDialer, io.Closer, error) {
		if hop.UID == "inner" {
			return nil, nil, errBroken
		}

		h := &fakeHop{name: hop.UID, closed: &closed}

		return h, h, nil
	}

	_, err := dialChain(t.Context(),
		[]HopConfig{{UID: "outer", Type: "ssh"}, {UID: "middle", Type: "socks5"}, {UID: "inner", Type: "ssh"}}, dial)
	require.ErrorIs(t, err, errBroken)

	var hopErr *HopError
	require.ErrorAs(t, err, &hopErr)
	require.Equal(t, 3, hopErr.Position)
	require.Equal(t, []string{"middle", "outer"}, closed)
}

func TestWalkChain(t *testing.T) {
	t.Parallel()

	parents := map[string]string{"c": "b", "b": "a", "a": ""}
	route, err := WalkChain("c", nil, func(uid string) (string, error) { return parents[uid], nil })
	require.NoError(t, err)
	require.Equal(t, []string{"a", "b", "c"}, route, "dial order: outermost first")

	_, err = WalkChain("c", []string{"a"}, func(uid string) (string, error) { return parents[uid], nil })
	require.ErrorIs(t, err, ErrTunnelCycle, "a route back to the check being saved is a cycle")
}
