// Package maintenance resolves whether a check is inside an active maintenance
// window, with a small in-process TTL cache.
//
// This used to live as an unexported method on the incidents service, where it
// answered exactly one question: "should this result be allowed to open an
// incident?". Since spec 2026-08-20-01 the same answer is also needed one step
// EARLIER — at ingest, to tag `results.maintenance`, because rollup buckets
// cannot be sliced after the fact and an SLO that cannot subtract planned work
// is not trustworthy for any team that does planned work.
//
// Two copies of that logic drifting apart would be a silent correctness bug:
// an incident suppressed as maintenance but its results tagged as production
// (or the reverse) would make the SLO page contradict the incident list. So it
// lives here once, and both callers share one instance and therefore one cache.
package maintenance

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/notifier"
	"github.com/fclairamb/solidping/server/internal/utils/clock"
)

// CacheTTL bounds how long a check's maintenance-window definitions are cached
// in-process before re-fetching. Windows are mutated infrequently and
// invalidations are broadcast to the other replicas since issue #1627, so the
// TTL is only the fallback that bounds staleness for whatever the invalidation
// cannot reach (a process without the event bus, a dropped notification): a
// window write or membership move is reflected there within 60 s instead of
// never. Active/inactive transitions stay exact because models.IsActiveAt is
// re-evaluated on every call against the cached definitions.
const CacheTTL = 60 * time.Second

// EventMaintenanceInvalidated is broadcast when maintenance-window definitions
// or check/group membership change, so every replica drops its cached window
// definitions (issue #1627). It must not contain '_': the Postgres notifier
// maps '.' to '_' in channel names and back.
const EventMaintenanceInvalidated = "maintenance.invalidated"

// maxWindowsFetchAttempts bounds the refetch when an invalidation lands while
// a window fetch is in flight. The second attempt sees the post-write rows; a
// fetch that keeps racing is returned uncached rather than looping forever.
const maxWindowsFetchAttempts = 2

// broadcastTimeout bounds the best-effort invalidation broadcast.
const broadcastTimeout = 5 * time.Second

// WindowLister is the slice of db.Service this resolver needs.
type WindowLister interface {
	ListMaintenanceWindowsForCheck(ctx context.Context, checkUID string) ([]*models.MaintenanceWindow, error)
}

// cacheEntry is one check's cached window definitions plus the clock time they
// were fetched at.
type cacheEntry struct {
	windows   []*models.MaintenanceWindow
	fetchedAt time.Time
}

// Resolver answers "is this check in maintenance?" with a per-check TTL cache.
// The zero value is not usable; build one with NewResolver.
type Resolver struct {
	db    WindowLister
	clock clock.Clock

	mu    sync.RWMutex
	cache map[string]cacheEntry
	// generation counts invalidations, so a fetch that read the database
	// before a write landed cannot store its stale rows afterwards.
	generation uint64
	// notifier is the cross-replica broadcast bus wired by SetEventNotifier.
	// Guarded by mu (set once at boot, read by InvalidateAll).
	notifier notifier.EventNotifier
}

// NewResolver builds a resolver. clk must not be nil.
func NewResolver(lister WindowLister, clk clock.Clock) *Resolver {
	return &Resolver{
		db:    lister,
		clock: clk,
		cache: make(map[string]cacheEntry),
	}
}

// IsActive reports whether the check is inside an active maintenance window
// right now (as told by the injected clock).
func (r *Resolver) IsActive(ctx context.Context, checkUID string) (bool, error) {
	return r.IsActiveAt(ctx, checkUID, r.clock.Now())
}

// IsActiveAt reports whether the check is inside an active maintenance window
// at the given instant. The cache is keyed only by check UID — window
// definitions do not depend on the instant, only the IsActiveAt evaluation
// does, so a
// backdated query (result backfill, test-data generation) reuses the same
// cached definitions without polluting them.
func (r *Resolver) IsActiveAt(ctx context.Context, checkUID string, instant time.Time) (bool, error) {
	windows, err := r.windowsFor(ctx, checkUID)
	if err != nil {
		return false, err
	}

	for _, window := range windows {
		if models.IsActiveAt(window, instant) {
			return true, nil
		}
	}

	return false, nil
}

// InvalidateAll drops every cached window definition locally and broadcasts
// the invalidation to the other replicas. Maintenance-window write paths and
// check/group membership moves call it after a successful write (issues #1615,
// #1627): without it, a window created while a check is already failing leaves
// that check's next results tagged as production for up to CacheTTL — and a
// failing probe in that gap is exactly the phantom downtime the 24h bar then
// reports. Cheap by design: writes are rare and the next IsActive refetches.
func (r *Resolver) InvalidateAll() {
	r.invalidateLocal()
	r.broadcastInvalidation()
}

// invalidateLocal drops this process's cache and bumps the generation. The
// event listener calls it (never InvalidateAll, which would re-broadcast and
// loop across replicas).
func (r *Resolver) invalidateLocal() {
	r.mu.Lock()
	r.generation++
	clear(r.cache)
	r.mu.Unlock()
}

// broadcastInvalidation tells the other replicas to drop their caches. It is
// best-effort: a lost notification is bounded by CacheTTL.
func (r *Resolver) broadcastInvalidation() {
	r.mu.RLock()
	n := r.notifier
	r.mu.RUnlock()

	if n == nil {
		return
	}

	// Notify is best-effort; bound it so a stuck DB cannot hold a write path.
	ctx, cancel := context.WithTimeout(context.Background(), broadcastTimeout)
	defer cancel()

	if err := n.Notify(ctx, EventMaintenanceInvalidated, ""); err != nil {
		slog.WarnContext(ctx, "Failed to broadcast maintenance-window cache invalidation", "error", err)
	}
}

// SetEventNotifier wires the cross-replica bus, mirroring the PAT cache
// (handlers/auth/pat_cache.go): it drops the local cache when another replica
// broadcasts an invalidation, and again when the transport reconnects (events
// may have been missed while it was down, issue #1627). Call it once at boot,
// before the service serves requests. A nil notifier keeps invalidation local.
func (r *Resolver) SetEventNotifier(ctx context.Context, n notifier.EventNotifier) {
	if n == nil {
		return
	}

	r.mu.Lock()
	r.notifier = n
	r.mu.Unlock()

	events := n.Listen(EventMaintenanceInvalidated)

	var reconnects <-chan struct{}
	if rn, ok := n.(notifier.ReconnectNotifier); ok {
		reconnects = rn.ReconnectEvents()
	}

	go r.runInvalidationListener(ctx, n, events, reconnects)
}

func (r *Resolver) runInvalidationListener(
	ctx context.Context, n notifier.EventNotifier, events <-chan string, reconnects <-chan struct{},
) {
	defer n.Unlisten(EventMaintenanceInvalidated, events)

	for {
		select {
		case _, ok := <-events:
			if !ok {
				return
			}

			r.invalidateLocal()
		case _, ok := <-reconnects:
			if !ok {
				reconnects = nil

				continue
			}

			r.invalidateLocal()
		case <-ctx.Done():
			return
		}
	}
}

func (r *Resolver) windowsFor(ctx context.Context, checkUID string) ([]*models.MaintenanceWindow, error) {
	for attempt := 0; ; attempt++ {
		now := r.clock.Now()

		r.mu.RLock()
		entry, ok := r.cache[checkUID]
		gen := r.generation
		r.mu.RUnlock()

		if ok && now.Sub(entry.fetchedAt) < CacheTTL {
			return entry.windows, nil
		}

		windows, err := r.db.ListMaintenanceWindowsForCheck(ctx, checkUID)
		if err != nil {
			return nil, err
		}

		r.mu.Lock()
		if r.generation == gen {
			r.cache[checkUID] = cacheEntry{windows: windows, fetchedAt: now}
			r.mu.Unlock()

			return windows, nil
		}
		r.mu.Unlock()

		// A write landed while the fetch was in flight: the rows we read may
		// predate it. Retry once against the fresh definitions; if writes keep
		// racing, return what we read uncached.
		if attempt+1 >= maxWindowsFetchAttempts {
			return windows, nil
		}
	}
}
