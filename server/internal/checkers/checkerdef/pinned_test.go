package checkerdef

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type fakePinnedConn struct {
	alive  atomic.Bool
	closed atomic.Int32
}

func newFakePinnedConn() *fakePinnedConn {
	conn := &fakePinnedConn{}
	conn.alive.Store(true)

	return conn
}

func (c *fakePinnedConn) Alive() bool { return c.alive.Load() }

func (c *fakePinnedConn) Close() {
	c.alive.Store(false)
	c.closed.Add(1)
}

// A pinned entry outlives the idle eviction and the max age that close an
// evictable one, and is closed once its check stopped running for its own
// idle limit.
func TestPinnedEntrySurvivesTheSweepOfEvictableEntries(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	now := time.Now()
	pool := newTestKeepAlivePool(&now)
	pool.sweepStop = make(chan struct{}) // no background sweep: the test drives the clock

	ctx := WithCheckUID(context.Background(), "http-check")
	_, ok := pool.get(ctx, false, HTTPVersion11)
	r.True(ok)

	conn := newFakePinnedConn()
	key := PinnedKey("worker", "broker-check")
	pool.pin(key, conn, "v1", 20*time.Minute)
	r.Len(pool.entries, 2)

	// Past the idle eviction and the max age of the HTTP entry.
	now = now.Add(keepAliveMaxAge + time.Minute)
	pool.sweepPinnedOnce()
	r.NotNil(pool.sweepStop, "the pinned entry is still there")
	r.Len(pool.entries, 1, "the evictable entry is swept (positive control)")
	r.True(conn.Alive(), "the pinned entry survives")

	got, ok := pool.pinnedGet(key, true)
	r.True(ok)
	r.Same(conn, got)

	// A use restarts the idle clock.
	now = now.Add(15 * time.Minute)
	pool.sweepPinnedOnce()
	r.True(conn.Alive(), "15 min after its last use, under its 20 min limit")

	// No run for its idle limit: closed, and the sweep stops.
	now = now.Add(6 * time.Minute)
	pool.sweepPinnedOnce()
	r.Equal(int32(1), conn.closed.Load())
	r.Empty(pool.entries)
	r.Nil(pool.sweepStop, "no pinned entry is left: the sweep stops")
}

func TestPinReplacesAndUnpinCloses(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	now := time.Now()
	pool := newTestKeepAlivePool(&now)
	pool.sweepStop = make(chan struct{})

	key := PinnedKey("worker", "broker-check")
	first := newFakePinnedConn()
	second := newFakePinnedConn()

	pool.pin(key, first, "v1", time.Minute)
	pool.pin(key, second, "v2", time.Minute)
	r.Equal(int32(1), first.closed.Load(), "the replaced connection is closed")
	r.True(second.Alive())

	r.True(pool.pinnedUsable(key, "v2"))
	r.False(pool.pinnedUsable(key, "v1"), "a connection opened with other settings is not usable")

	total, alive := pool.pinnedCount()
	r.Equal(1, total)
	r.Equal(1, alive)

	pool.unpin(key)
	r.Equal(int32(1), second.closed.Load())

	_, ok := pool.pinnedGet(key, false)
	r.False(ok)

	pool.unpin(key) // unknown key: nothing to close
	r.Equal(int32(1), second.closed.Load())
}

// The HTTP lookup never hands out a pinned entry, and the pinned lookup never
// hands out an HTTP one.
func TestPinnedAndEvictableEntriesDoNotMix(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	now := time.Now()
	pool := newTestKeepAlivePool(&now)
	pool.sweepStop = make(chan struct{})

	ctx := WithCheckUID(context.Background(), "check")
	kept, ok := pool.get(ctx, false, HTTPVersion11)
	r.True(ok)

	_, pinned := pool.pinnedGet(kept.key, false)
	r.False(pinned, "an HTTP entry is not a pinned connection")
}
