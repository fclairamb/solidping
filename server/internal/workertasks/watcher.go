package workertasks

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/notifier"
)

// Watcher timings.
const (
	// DefaultWatcherMaxSleep caps the watcher's sleep: a net against a missed
	// event or a clock skew, one query per replica per period whatever the
	// number of agents.
	DefaultWatcherMaxSleep = time.Minute
	// DefaultWatcherResignal is how long the watcher waits before signaling
	// again a group whose claimable work nobody took (an org with no
	// connected agent).
	DefaultWatcherResignal = 5 * time.Minute
	// watcherMinSleep keeps a deadline in the past from spinning the loop.
	watcherMinSleep = 10 * time.Millisecond
)

// Claimable returns the work claimable now, grouped by org, region and kind,
// and the earliest later moment more becomes claimable (zero: none known):
// pending tasks whose not_before is reached, claimed tasks whose lease
// expired (a dead worker), and each kind's Due work (crawl jobs due with no
// run). identity, when set, scopes it to what that worker may claim.
func (s *Service) Claimable(ctx context.Context, identity *WorkerIdentity) ([]Group, time.Time, error) {
	current := now()

	groups, err := s.claimableTasks(ctx, identity, current)
	if err != nil {
		return nil, time.Time{}, err
	}

	next, err := s.nextTaskDeadline(ctx, identity, current)
	if err != nil {
		return nil, time.Time{}, err
	}

	s.mu.RLock()
	kinds := make([]TaskKind, 0, len(s.kinds))

	for name := range s.kinds {
		if s.kinds[name].Due != nil {
			kinds = append(kinds, s.kinds[name])
		}
	}
	s.mu.RUnlock()

	for i := range kinds {
		due, kindNext, err := kinds[i].Due(ctx, s.db, identity, current)
		if err != nil {
			return nil, time.Time{}, fmt.Errorf("due %s work: %w", kinds[i].Name, err)
		}

		groups = append(groups, due...)
		next = earliest(next, kindNext)
	}

	return mergeGroups(groups), next, nil
}

// scopeTasks restricts a worker_tasks query to what identity may claim.
func scopeTasks(query *bun.SelectQuery, identity *WorkerIdentity) *bun.SelectQuery {
	if identity == nil {
		return query
	}

	query = query.Where("wt.region = ?", identity.Region)
	if identity.IsAgent {
		query = query.Where("wt.organization_uid = ?", identity.OrgUID)
	}

	return query
}

type claimableRow struct {
	Org    string    `bun:"org"`
	Region string    `bun:"region"`
	Kind   string    `bun:"kind"`
	Since  time.Time `bun:"since"`
}

func (s *Service) claimableTasks(ctx context.Context, identity *WorkerIdentity, current time.Time) ([]Group, error) {
	var rows []claimableRow

	query := s.db.NewSelect().
		TableExpr("worker_tasks AS wt").
		ColumnExpr("wt.organization_uid AS org, wt.region AS region, wt.kind AS kind").
		ColumnExpr("min(CASE WHEN wt.status = ? THEN wt.not_before ELSE wt.lease_until END) AS since",
			models.WorkerTaskStatusPending).
		Where("wt.not_before <= ?", current).
		Where("wt.updated_at >= ?", current.Add(-models.WorkerTaskStaleAfter)).
		WhereGroup(" AND ", func(q *bun.SelectQuery) *bun.SelectQuery {
			return q.
				Where("wt.status = ?", models.WorkerTaskStatusPending).
				WhereOr("(wt.status = ? AND wt.lease_until < ?)", models.WorkerTaskStatusClaimed, current)
		}).
		GroupExpr("wt.organization_uid, wt.region, wt.kind")

	if err := scopeTasks(query, identity).Scan(ctx, &rows); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("list claimable worker tasks: %w", err)
	}

	groups := make([]Group, 0, len(rows))
	for i := range rows {
		groups = append(groups, NewGroup(rows[i].Org, rows[i].Region, rows[i].Kind, rows[i].Since))
	}

	return groups, nil
}

// nextTaskDeadline is the earliest future not_before of a pending task or
// lease end of a claimed one.
func (s *Service) nextTaskDeadline(
	ctx context.Context, identity *WorkerIdentity, current time.Time,
) (time.Time, error) {
	var next []time.Time

	pending := s.db.NewSelect().
		TableExpr("worker_tasks AS wt").
		ColumnExpr("wt.not_before").
		Where("wt.status = ?", models.WorkerTaskStatusPending).
		Where("wt.not_before > ?", current).
		Where("wt.updated_at >= ?", current.Add(-models.WorkerTaskStaleAfter)).
		OrderExpr("wt.not_before ASC").
		Limit(1)

	leased := s.db.NewSelect().
		TableExpr("worker_tasks AS wt").
		ColumnExpr("wt.lease_until").
		Where("wt.status = ?", models.WorkerTaskStatusClaimed).
		Where("wt.lease_until >= ?", current).
		Where("wt.updated_at >= ?", current.Add(-models.WorkerTaskStaleAfter)).
		OrderExpr("wt.lease_until ASC").
		Limit(1)

	out := time.Time{}

	for _, query := range []*bun.SelectQuery{pending, leased} {
		next = next[:0]
		if err := scopeTasks(query, identity).Scan(ctx, &next); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return time.Time{}, fmt.Errorf("next worker task deadline: %w", err)
		}

		if len(next) > 0 {
			out = earliest(out, next[0])
		}
	}

	return out, nil
}

// mergeGroups folds the groups of one key (cloud tasks of several orgs) into
// one, claimable since the earliest.
func mergeGroups(groups []Group) []Group {
	out := make([]Group, 0, len(groups))
	index := make(map[Signal]int, len(groups))

	for i := range groups {
		key := groups[i].Signal()
		if at, ok := index[key]; ok {
			if groups[i].Since.Before(out[at].Since) {
				out[at].Since = groups[i].Since
			}

			continue
		}

		index[key] = len(out)
		out = append(out, groups[i])
	}

	return out
}

// earliest is the earlier of two moments, zero meaning none.
func earliest(first, second time.Time) time.Time {
	switch {
	case first.IsZero():
		return second
	case second.IsZero() || first.Before(second):
		return first
	default:
		return second
	}
}

// Watcher turns claimable work into signals on this process's hub (spec
// 2026-12-19-01). Every replica runs one, for its own agent connections and
// in-process workers. It relays EventTaskAvailable from any replica, and it
// finds the work that becomes claimable with time alone (a failed slice's
// retry delay, a dead worker's lease, a crawl job's schedule): it sleeps until
// the earliest such deadline, an event, or MaxSleep, then scans.
type Watcher struct {
	svc    *Service
	events notifier.EventNotifier
	logger *slog.Logger

	// MaxSleep and Resignal default to DefaultWatcherMaxSleep and
	// DefaultWatcherResignal.
	MaxSleep time.Duration
	Resignal time.Duration

	// sent remembers, per group, the claimable moment last signaled and when.
	sent map[Signal]sentGroup
}

type sentGroup struct {
	since time.Time
	at    time.Time
}

// NewWatcher builds the watcher of svc. events may be nil (signals then only
// come from svc itself and the scans).
func NewWatcher(svc *Service, events notifier.EventNotifier) *Watcher {
	return &Watcher{
		svc:      svc,
		events:   events,
		logger:   slog.Default().With("component", "worker_tasks_watcher"),
		MaxSleep: DefaultWatcherMaxSleep,
		Resignal: DefaultWatcherResignal,
		sent:     make(map[Signal]sentGroup),
	}
}

// Run watches until ctx is done.
func (w *Watcher) Run(ctx context.Context) {
	var (
		incoming   <-chan string
		reconnects <-chan struct{}
	)

	if w.events != nil {
		listened := w.events.Listen(EventTaskAvailable)
		defer w.events.Unlisten(EventTaskAvailable, listened)

		incoming = listened

		if rn, ok := w.events.(notifier.ReconnectNotifier); ok {
			reconnects = rn.ReconnectEvents()
		}
	}

	next := w.scan(ctx)

	for {
		timer := time.NewTimer(w.sleepFor(next))

		select {
		case <-ctx.Done():
			timer.Stop()

			return
		case <-timer.C:
			next = w.scan(ctx)
		case payload, ok := <-incoming:
			timer.Stop()

			if !ok {
				incoming = nil

				continue
			}

			next = w.relay(ctx, payload, next)
		case _, ok := <-reconnects:
			timer.Stop()

			if !ok {
				reconnects = nil

				continue
			}

			// Events may have been lost while the bus was down: every worker
			// claims once, and the scan resets the deadlines.
			w.svc.hub.Publish(Signal{})

			next = w.scan(ctx)
		}
	}
}

// relay hands an event's signal to the hub, or, for work claimable later,
// moves the next wake-up to that moment.
func (w *Watcher) relay(ctx context.Context, payload string, next time.Time) time.Time {
	var sig Signal
	if err := json.Unmarshal([]byte(payload), &sig); err != nil {
		w.logger.WarnContext(ctx, "Malformed worker task event", "error", err)

		return next
	}

	if sig.deferred(now()) {
		return earliest(next, *sig.At)
	}

	sig.At = nil
	w.svc.hub.Publish(sig)

	return next
}

func (w *Watcher) sleepFor(next time.Time) time.Duration {
	sleep := w.MaxSleep
	if !next.IsZero() {
		sleep = min(sleep, time.Until(next))
	}

	return max(sleep, watcherMinSleep)
}

// scan signals the claimable groups not signaled yet (or whose claimable
// moment changed, or signaled more than Resignal ago) and returns the next
// deadline.
func (w *Watcher) scan(ctx context.Context) time.Time {
	groups, next, err := w.svc.Claimable(ctx, nil)
	if err != nil {
		if ctx.Err() == nil {
			w.logger.WarnContext(ctx, "Worker task watcher scan failed", "error", err)
		}

		return time.Time{}
	}

	current := time.Now()
	seen := make(map[Signal]bool, len(groups))

	for i := range groups {
		key := groups[i].Signal()
		seen[key] = true

		if prev, ok := w.sent[key]; ok && prev.since.Equal(groups[i].Since) && current.Sub(prev.at) < w.Resignal {
			continue
		}

		w.sent[key] = sentGroup{since: groups[i].Since, at: current}
		w.svc.hub.Publish(key)
	}

	for key := range w.sent {
		if !seen[key] {
			delete(w.sent, key)
		}
	}

	return next
}
