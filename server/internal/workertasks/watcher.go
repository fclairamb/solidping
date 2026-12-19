package workertasks

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/notifier"
)

// Timings of the Watcher.
const (
	// WatcherMaxSleep caps the Watcher's sleep: a net against a missed event
	// or a clock skew, never the way work is found.
	WatcherMaxSleep = time.Minute
	// WatcherResignalAfter is how long the Watcher waits before it signals
	// again a group whose claimable work did not change (work no worker
	// takes, an org with no connected agent).
	WatcherResignalAfter = 5 * time.Minute
	// watcherScanLimit bounds the claimable rows one pass reads.
	watcherScanLimit = 5000
)

// Watcher finds the work that becomes claimable with time, which no write
// signals: a not_before reached (a deferral, a failed slice's retry), a dead
// worker's lease expired, a kind's due work (a crawl job's scheduled_at). One
// runs per replica and signals the workers connected to it (Service.Publish);
// it also hands them the EventAvailable events of every replica.
type Watcher struct {
	svc    *Service
	events notifier.EventNotifier
	logger *slog.Logger

	// MaxSleep and ResignalAfter default to WatcherMaxSleep and
	// WatcherResignalAfter.
	MaxSleep      time.Duration
	ResignalAfter time.Duration

	last map[signalGroup]sentSignal
}

type signalGroup struct {
	org, region, kind string
}

type sentSignal struct {
	fingerprint string
	at          time.Time
}

// NewWatcher builds the replica's watcher. events may be nil (no event is
// then received, the Watcher relies on its deadlines).
func NewWatcher(svc *Service, events notifier.EventNotifier) *Watcher {
	return &Watcher{
		svc:    svc,
		events: events,
		logger: slog.Default().With("component", "worker_task_watcher"),
		last:   make(map[signalGroup]sentSignal),
	}
}

// Run signals claimable work until ctx is done: one pass, then a sleep until
// the earliest deadline the pass found (capped at MaxSleep) or an event.
func (w *Watcher) Run(ctx context.Context) {
	if w.MaxSleep <= 0 {
		w.MaxSleep = WatcherMaxSleep
	}

	if w.ResignalAfter <= 0 {
		w.ResignalAfter = WatcherResignalAfter
	}

	var (
		events     <-chan string
		reconnects <-chan struct{}
	)

	if w.events != nil {
		events = w.events.Listen(EventAvailable)
		defer w.events.Unlisten(EventAvailable, events)

		if rn, ok := w.events.(notifier.ReconnectNotifier); ok {
			reconnects = rn.ReconnectEvents()
		}
	}

	for {
		timer := time.NewTimer(w.sleepFor(w.pass(ctx)))

		select {
		case <-ctx.Done():
			timer.Stop()

			return
		case <-timer.C:
		case payload := <-events:
			timer.Stop()
			w.forward(payload)
			w.drain(events)
		case _, ok := <-reconnects:
			timer.Stop()

			if !ok {
				reconnects = nil

				continue
			}

			// Events may have been lost while the LISTEN session was down:
			// every worker claims once, and every group is signaled again.
			w.svc.Publish(Signal{All: true})
			clear(w.last)
		}
	}
}

// sleepFor is how long to sleep until next, capped at MaxSleep.
func (w *Watcher) sleepFor(next *time.Time) time.Duration {
	if next == nil {
		return w.MaxSleep
	}

	return max(min(time.Until(*next), w.MaxSleep), 0)
}

// forward hands an event to this replica's workers. A "later" event only
// wakes the Watcher, whose pass recomputes the sleep.
func (w *Watcher) forward(payload string) {
	if sig := ParseSignal(payload); !sig.Later {
		w.svc.Publish(sig)
	}
}

// drain forwards the events already queued, so a burst costs one pass.
func (w *Watcher) drain(events <-chan string) {
	for {
		select {
		case payload := <-events:
			w.forward(payload)
		default:
			return
		}
	}
}

// pass signals the groups with claimable work and returns the earliest moment
// more becomes claimable (nil: none known).
func (w *Watcher) pass(ctx context.Context) *time.Time {
	current := now()
	kinds := w.svc.Kinds()

	if len(kinds) == 0 {
		return nil
	}

	groups, err := w.claimableGroups(ctx, kinds, current)
	if err != nil {
		w.warn(ctx, "Worker task watcher pass failed", "error", err)

		return nil
	}

	next, err := w.nextDeadline(ctx, kinds, current)
	if err != nil {
		w.warn(ctx, "Worker task watcher deadline failed", "error", err)
	}

	for _, name := range kinds {
		kind, ok := w.svc.kind(name)
		if !ok || kind.Due == nil || kind.Due.List == nil {
			continue
		}

		due, dueNext, err := kind.Due.List(ctx, w.svc.db, current)
		if err != nil {
			w.warn(ctx, "Worker task watcher due work failed", "kind", name, "error", err)

			continue
		}

		for i := range due {
			group := signalGroup{org: due[i].Org, region: due[i].Region, kind: name}
			groups[group] = append(groups[group], "due:"+due[i].Key)
		}

		next = earliest(next, dueNext)
	}

	w.signal(groups, current)

	return next
}

// warn logs a failed query, unless the Watcher is stopping.
func (w *Watcher) warn(ctx context.Context, msg string, args ...any) {
	if ctx.Err() == nil {
		w.logger.WarnContext(ctx, msg, args...)
	}
}

// signal publishes the groups whose work changed since their last signal, or
// was signaled more than ResignalAfter ago, and forgets the groups that have
// no claimable work any more.
func (w *Watcher) signal(groups map[signalGroup][]string, current time.Time) {
	for group, parts := range groups {
		slices.Sort(parts)
		fingerprint := strings.Join(parts, ",")

		if last, ok := w.last[group]; ok && last.fingerprint == fingerprint &&
			current.Sub(last.at) < w.ResignalAfter {
			continue
		}

		w.svc.Publish(Signal{Org: group.org, Region: group.region, Kind: group.kind})
		w.last[group] = sentSignal{fingerprint: fingerprint, at: current}
	}

	for group := range w.last {
		if _, ok := groups[group]; !ok {
			delete(w.last, group)
		}
	}
}

// claimableGroups reads the claimable tasks, grouped by (org, region, kind),
// each with the parts of its fingerprint: a row and its last write.
func (w *Watcher) claimableGroups(
	ctx context.Context, kinds []string, current time.Time,
) (map[signalGroup][]string, error) {
	var rows []*models.WorkerTask

	err := claimable(w.svc.db.NewSelect().Model(&rows).ModelTableExpr("worker_tasks AS cand"), current).
		ColumnExpr("cand.uid, cand.organization_uid, cand.region, cand.kind, cand.updated_at").
		Where("cand.kind IN (?)", bun.List(kinds)).
		OrderExpr("cand.updated_at DESC").
		Limit(watcherScanLimit).
		Scan(ctx)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}

	groups := make(map[signalGroup][]string)

	for _, row := range rows {
		group := signalGroup{org: row.OrganizationUID, region: row.Region, kind: row.Kind}
		groups[group] = append(groups[group], row.UID+"@"+strconv.FormatInt(row.UpdatedAt.UnixNano(), 10))
	}

	return groups, nil
}

// nextDeadline is the earliest future not_before of a pending task and the
// earliest end of a live lease (a dead worker's task is claimable then).
func (w *Watcher) nextDeadline(ctx context.Context, kinds []string, current time.Time) (*time.Time, error) {
	var next *time.Time

	pending := new(models.WorkerTask)

	err := w.svc.db.NewSelect().Model(pending).
		Column("not_before").
		Where("kind IN (?)", bun.List(kinds)).
		Where("status = ?", models.WorkerTaskStatusPending).
		Where("not_before > ?", current).
		Where("updated_at >= ?", current.Add(-models.WorkerTaskStaleAfter)).
		Order("not_before ASC").
		Limit(1).
		Scan(ctx)

	switch {
	case err == nil:
		next = earliest(next, &pending.NotBefore)
	case !errors.Is(err, sql.ErrNoRows):
		return nil, err
	}

	held := new(models.WorkerTask)

	err = w.svc.db.NewSelect().Model(held).
		Column("lease_until").
		Where("kind IN (?)", bun.List(kinds)).
		Where("status = ?", models.WorkerTaskStatusClaimed).
		Where("lease_until >= ?", current).
		Order("lease_until ASC").
		Limit(1).
		Scan(ctx)

	switch {
	case err == nil && held.LeaseUntil != nil:
		// Claimable once lease_until < now: wake just past it.
		expiry := held.LeaseUntil.Add(time.Millisecond)
		next = earliest(next, &expiry)
	case err != nil && !errors.Is(err, sql.ErrNoRows):
		return next, err
	}

	return next, nil
}

func earliest(current, candidate *time.Time) *time.Time {
	if candidate == nil {
		return current
	}

	if current == nil || candidate.Before(*current) {
		return candidate
	}

	return current
}
