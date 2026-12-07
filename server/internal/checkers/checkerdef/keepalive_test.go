package checkerdef

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func newTestKeepAlivePool(now *time.Time) *keepAlivePool {
	return &keepAlivePool{
		entries: make(map[string]*keepAliveEntry),
		now:     func() time.Time { return *now },
	}
}

func TestKeepAlivePoolReusesUntilMaxAge(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	now := time.Unix(1_000_000, 0)
	pool := newTestKeepAlivePool(&now)
	ctx := WithCheckUID(context.Background(), "check-a")

	first, ok := pool.get(ctx, false, HTTPVersion11)
	r.True(ok)
	r.False(first.Existing)

	now = now.Add(time.Minute)
	second, ok := pool.get(ctx, false, HTTPVersion11)
	r.True(ok)
	r.True(second.Existing)
	r.Same(first.entry, second.entry)

	// Kept in use, but past the age cap: rebuilt, so the handshake runs again.
	now = now.Add(keepAliveMaxAge)
	third, ok := pool.get(ctx, false, HTTPVersion11)
	r.True(ok)
	r.False(third.Existing)
	r.NotSame(first.entry, third.entry)
}

func TestKeepAlivePoolKeysOnCheckAndTransport(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	now := time.Unix(1_000_000, 0)
	pool := newTestKeepAlivePool(&now)
	ctxA := WithCheckUID(context.Background(), "check-a")
	ctxB := WithCheckUID(context.Background(), "check-b")

	a, _ := pool.get(ctxA, false, HTTPVersion11)
	b, _ := pool.get(ctxB, false, HTTPVersion11)
	r.NotSame(a.entry, b.entry, "two checks never share a pool")

	insecure, _ := pool.get(ctxA, true, HTTPVersion11)
	r.NotSame(a.entry, insecure.entry, "verifySsl: false never shares with a verifying probe")

	h2, _ := pool.get(ctxA, false, HTTPVersion2)
	r.NotSame(a.entry, h2.entry)
}

func TestKeepAlivePoolSweepsIdleEntries(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	now := time.Unix(1_000_000, 0)
	pool := newTestKeepAlivePool(&now)

	_, _ = pool.get(WithCheckUID(context.Background(), "gone"), false, HTTPVersion11)
	r.Len(pool.entries, 1)

	now = now.Add(keepAliveIdleEviction)
	_, _ = pool.get(WithCheckUID(context.Background(), "other"), false, HTTPVersion11)
	r.Len(pool.entries, 1, "the idle entry is swept")
}

type nopDialer struct{}

func (nopDialer) DialContext(context.Context, string, string) (net.Conn, error) {
	return nil, net.ErrClosed
}

func TestKeepAlivePoolRefusesWithoutCheckOrWithTunnel(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	now := time.Unix(1_000_000, 0)
	pool := newTestKeepAlivePool(&now)

	_, ok := pool.get(context.Background(), false, HTTPVersion11)
	r.False(ok)

	tunneled := WithTunnelDialer(WithCheckUID(context.Background(), "check-a"), nopDialer{})
	_, ok = pool.get(tunneled, false, HTTPVersion11)
	r.False(ok)
}

func TestIPOfAddr(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	r.Equal("127.0.0.1", IPOfAddr("127.0.0.1:443"))
	r.Equal("::1", IPOfAddr("[::1]:80"))
	r.Empty(IPOfAddr("example.com:80"))
	r.Empty(IPOfAddr("garbage"))
}
