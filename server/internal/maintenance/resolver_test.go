package maintenance

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/notifier"
	"github.com/fclairamb/solidping/server/internal/utils/clock"
)

// fakeLister answers IsActiveAt from a mutable window set, so a test can move
// the world behind the resolver's back the way a window create/edit does.
type fakeLister struct {
	mu      sync.RWMutex
	windows []*models.MaintenanceWindow
}

func (f *fakeLister) set(windows []*models.MaintenanceWindow) {
	f.mu.Lock()
	f.windows = windows
	f.mu.Unlock()
}

func (f *fakeLister) ListMaintenanceWindowsForCheck(
	_ context.Context, _ string,
) ([]*models.MaintenanceWindow, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()

	return f.windows, nil
}

func TestResolver_InvalidateAll(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	ctx := context.Background()
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	clk := clock.NewFake(now)
	lister := &fakeLister{}
	resolver := NewResolver(lister, clk)

	// A window opening in one minute does not exist yet: not in maintenance.
	in := now.Add(time.Minute)
	active, err := resolver.IsActiveAt(ctx, "check-1", in)
	r.NoError(err)
	r.False(active)

	// The operator creates the window — behind the resolver's back, exactly
	// what a create does. The CACHED definitions still say "none", so the
	// answer stays false: this is the ≤CacheTTL staleness the invalidation
	// closes (issue #1615).
	lister.set([]*models.MaintenanceWindow{
		{UID: "w1", StartAt: now, EndAt: now.Add(time.Hour), Recurrence: models.RecurrenceNone},
	})
	active, err = resolver.IsActiveAt(ctx, "check-1", in)
	r.NoError(err)
	r.False(active, "cached definitions must not see the new window")

	// InvalidateAll drops the cache: the next call refetches and the window is
	// seen immediately, not up to CacheTTL later.
	resolver.InvalidateAll()
	active, err = resolver.IsActiveAt(ctx, "check-1", in)
	r.NoError(err)
	r.True(active, "after invalidation the new window must resolve")

	// Deleting the window behind the resolver's back is the mirror case.
	lister.set(nil)
	resolver.InvalidateAll()
	active, err = resolver.IsActiveAt(ctx, "check-1", in)
	r.NoError(err)
	r.False(active, "after invalidation a deleted window must stop resolving")
}

func TestResolver_InvalidateAll_ClearsEveryCheck(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	ctx := context.Background()
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	clk := clock.NewFake(now)
	lister := &fakeLister{
		windows: []*models.MaintenanceWindow{
			{UID: "w1", StartAt: now, EndAt: now.Add(time.Hour), Recurrence: models.RecurrenceNone},
		},
	}
	resolver := NewResolver(lister, clk)

	in := now.Add(time.Minute)
	for _, uid := range []string{"check-1", "check-2", "check-3"} {
		active, err := resolver.IsActiveAt(ctx, uid, in)
		r.NoError(err)
		r.True(active)
	}

	// One invalidation must clear the whole cache, not one check's entry —
	// the write paths do not know which checks a window touched (group
	// linkage), so they drop everything.
	lister.set(nil)
	resolver.InvalidateAll()
	for _, uid := range []string{"check-1", "check-2", "check-3"} {
		active, err := resolver.IsActiveAt(ctx, uid, in)
		r.NoError(err)
		r.False(active)
	}
}

// reconnectingLocalNotifier is a local notifier whose transport can
// "reconnect", like PgEventNotifier's.
type reconnectingLocalNotifier struct {
	*notifier.LocalEventNotifier

	reconnects chan struct{}
}

func (n *reconnectingLocalNotifier) ReconnectEvents() <-chan struct{} { return n.reconnects }

// TestResolver_BroadcastsInvalidationToOtherReplica pins the cross-replica gap
// from issue #1627: one replica's InvalidateAll reaches the other replica's
// resolver through the event bus.
func TestResolver_BroadcastsInvalidationToOtherReplica(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	ctx := t.Context()
	bus := notifier.NewLocalEventNotifier()
	t.Cleanup(func() { _ = bus.Close() })

	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	clk := clock.NewFake(now)
	in := now.Add(time.Minute)
	lister := &fakeLister{}

	replicaA := NewResolver(lister, clk)
	replicaB := NewResolver(lister, clk)
	replicaA.SetEventNotifier(ctx, bus)
	replicaB.SetEventNotifier(ctx, bus)

	// Both replicas warm their cache on the empty window set.
	for _, replica := range []*Resolver{replicaA, replicaB} {
		active, err := replica.IsActiveAt(ctx, "check-1", in)
		r.NoError(err)
		r.False(active)
	}

	// Replica A writes a window and invalidates. Replica B never touches the
	// DB write path itself; only the broadcast can clear its cache.
	lister.set([]*models.MaintenanceWindow{
		{UID: "w1", StartAt: now, EndAt: now.Add(time.Hour), Recurrence: models.RecurrenceNone},
	})
	replicaA.InvalidateAll()

	r.Eventually(func() bool {
		active, err := replicaB.IsActiveAt(ctx, "check-1", in)

		return err == nil && active
	}, 2*time.Second, 10*time.Millisecond, "replica B must drop its cache on the broadcast")
}

// TestResolver_ReconnectClearsCache pins the reconnect resync (issue #1627):
// an invalidation missed while the transport was down is recovered when it
// reconnects.
func TestResolver_ReconnectClearsCache(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	ctx := t.Context()
	bus := &reconnectingLocalNotifier{
		LocalEventNotifier: notifier.NewLocalEventNotifier(),
		reconnects:         make(chan struct{}, 1),
	}
	t.Cleanup(func() { _ = bus.Close() })

	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	clk := clock.NewFake(now)
	in := now.Add(time.Minute)
	lister := &fakeLister{}
	resolver := NewResolver(lister, clk)
	resolver.SetEventNotifier(ctx, bus)

	active, err := resolver.IsActiveAt(ctx, "check-1", in)
	r.NoError(err)
	r.False(active)

	// The window is written and the notification is lost (no Notify call).
	lister.set([]*models.MaintenanceWindow{
		{UID: "w1", StartAt: now, EndAt: now.Add(time.Hour), Recurrence: models.RecurrenceNone},
	})

	bus.reconnects <- struct{}{}

	r.Eventually(func() bool {
		active, err := resolver.IsActiveAt(ctx, "check-1", in)

		return err == nil && active
	}, 2*time.Second, 10*time.Millisecond, "a reconnect must clear the cache")
}

// sequenceLister returns a different window set per call and runs onCall
// after the fetch's snapshot is taken, so a test can simulate a write landing
// while the fetch is in flight.
type sequenceLister struct {
	mu      sync.Mutex
	calls   int
	windows [][]*models.MaintenanceWindow
	onCall  func(call int)
}

func (l *sequenceLister) ListMaintenanceWindowsForCheck(
	_ context.Context, _ string,
) ([]*models.MaintenanceWindow, error) {
	l.mu.Lock()
	call := l.calls
	l.calls++

	var out []*models.MaintenanceWindow
	if call < len(l.windows) {
		out = l.windows[call]
	}

	cb := l.onCall
	l.mu.Unlock()

	if cb != nil {
		cb(call)
	}

	return out, nil
}

func (l *sequenceLister) callCount() int {
	l.mu.Lock()
	defer l.mu.Unlock()

	return l.calls
}

// TestResolver_RefetchesWhenInvalidatedDuringFetch closes the race where a
// fetch reads the rows before a write commits and would otherwise store them
// after the invalidation (issue #1627): the generation change forces one
// refetch, so the probe that overlapped the write still sees the window.
func TestResolver_RefetchesWhenInvalidatedDuringFetch(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	ctx := context.Background()
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	clk := clock.NewFake(now)
	in := now.Add(time.Minute)
	window := &models.MaintenanceWindow{
		UID: "w1", StartAt: now, EndAt: now.Add(time.Hour), Recurrence: models.RecurrenceNone,
	}
	lister := &sequenceLister{
		windows: [][]*models.MaintenanceWindow{nil, {window}},
	}
	resolver := NewResolver(lister, clk)
	lister.onCall = func(call int) {
		if call == 0 {
			// The window write lands while the first fetch is in flight.
			resolver.InvalidateAll()
		}
	}

	active, err := resolver.IsActiveAt(ctx, "check-1", in)
	r.NoError(err)
	r.True(active, "the overlapped fetch must retry against the post-write rows")
	r.Equal(2, lister.callCount())

	// The retried result is cached: a second call does not hit the DB again.
	active, err = resolver.IsActiveAt(ctx, "check-1", in)
	r.NoError(err)
	r.True(active)
	r.Equal(2, lister.callCount())
}

// TestResolver_ReturnsUncachedWhenInvalidationKeepsRacing pins the bound: a
// second invalidation during the retry is not chased forever — the caller gets
// the last fetched rows and nothing is cached, so the next call refetches.
func TestResolver_ReturnsUncachedWhenInvalidationKeepsRacing(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	ctx := t.Context()
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	clk := clock.NewFake(now)
	in := now.Add(time.Minute)
	window := &models.MaintenanceWindow{
		UID: "w1", StartAt: now, EndAt: now.Add(time.Hour), Recurrence: models.RecurrenceNone,
	}
	lister := &sequenceLister{
		windows: [][]*models.MaintenanceWindow{nil, nil, {window}},
	}
	resolver := NewResolver(lister, clk)
	lister.onCall = func(call int) {
		if call < 2 {
			resolver.InvalidateAll()
		}
	}

	active, err := resolver.IsActiveAt(ctx, "check-1", in)
	r.NoError(err)
	r.False(active, "the second racing fetch is returned as-is")
	r.Equal(2, lister.callCount(), "at most two fetches per call")

	active, err = resolver.IsActiveAt(ctx, "check-1", in)
	r.NoError(err)
	r.True(active, "nothing was cached, so the next call refetches the fresh rows")
	r.Equal(3, lister.callCount())
}
