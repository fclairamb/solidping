package workertasks

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/notifier"
)

// EventAvailable is the notifier event raised when worker tasks may have
// become claimable (spec 2026-12-19-01): a task inserted or put back to
// pending, a crawl job made due. Its payload is a Signal. On Postgres it is a
// NOTIFY every replica's Watcher receives; each Watcher hands it to the
// workers connected to its own replica.
const EventAvailable = "worker_task.available"

// Signal says a worker of an organization and region may find work of a
// kind. It is a nudge, never a count: the claim stays the authority.
type Signal struct {
	// Org is the task's organization. A cloud worker serves every
	// organization of its region and ignores it.
	Org string `json:"org"`
	// Region is the task's region. Empty: any region of Org.
	Region string `json:"region"`
	// Kind is the task's kind. Empty: any kind.
	Kind string `json:"kind"`
	// All reaches every worker, whatever its organization and region (a
	// resync after the notifier's transport reconnected).
	All bool `json:"all,omitempty"`
	// Later says the work becomes claimable only at a future time: no worker
	// is nudged, the Watchers recompute their sleep and signal it when due.
	Later bool `json:"later,omitempty"`
}

// Kinds is the signal's kinds as a frame carries them: nil means any kind.
func (s Signal) Kinds() []string {
	if s.Kind == "" {
		return nil
	}

	return []string{s.Kind}
}

// MatchesAgent reports whether an agent of org serving region may find the
// signaled work. Its claim is scoped to its organization and exact region.
func (s Signal) MatchesAgent(org, region string) bool {
	if s.All {
		return true
	}

	return s.Org == org && (s.Region == "" || s.Region == region)
}

// MatchesCloud reports whether a cloud worker of region may find the signaled
// work: never a private region's, and a crawl job's region (NULL or a prefix
// of the worker's, see crawltask.scopeJobs) is as good as an exact match. A
// wider match than the claim's only costs an empty claim.
func (s Signal) MatchesCloud(region string) bool {
	if s.All {
		return true
	}

	if strings.HasPrefix(s.Region, "@") {
		return false
	}

	return s.Region == "" || strings.HasPrefix(region, s.Region)
}

// Notify raises EventAvailable for sig. Best-effort: an error is ignored, the
// Watcher's next pass covers a lost event. A nil notifier does nothing.
func Notify(ctx context.Context, events notifier.EventNotifier, sig Signal) {
	if events == nil {
		return
	}

	payload, _ := json.Marshal(sig) //nolint:errchkjson // a struct of strings and bools always encodes

	_ = events.Notify(ctx, EventAvailable, string(payload))
}

// ParseSignal decodes an EventAvailable payload. A payload that does not
// decode reaches everyone: a lost nudge is worse than a spurious one.
func ParseSignal(payload string) Signal {
	var sig Signal
	if err := json.Unmarshal([]byte(payload), &sig); err != nil {
		return Signal{All: true}
	}

	return sig
}

// Coalesce queues kinds on queue (capacity 1) without ever blocking: when a
// signal is already queued, the two merge (nil, any kind, absorbs the other),
// so a burst never blocks the sender and the last signal is never lost.
// Calls on one channel must not run concurrently.
func Coalesce(queue chan []string, kinds []string) {
	if len(kinds) == 0 {
		kinds = nil
	}

	for {
		select {
		case queue <- kinds:
			return
		default:
		}

		select {
		case queued := <-queue:
			kinds = mergeKinds(queued, kinds)
		default:
		}
	}
}

func mergeKinds(queued, kinds []string) []string {
	if queued == nil || kinds == nil {
		return nil
	}

	out := slices.Clone(queued)

	for _, kind := range kinds {
		if !slices.Contains(out, kind) {
			out = append(out, kind)
		}
	}

	return out
}

// Subscription receives the signals of one worker (an agent connection, an
// in-process worker) published on its replica.
type Subscription struct {
	hub   *Service
	match func(Signal) bool
	ch    chan []string
}

// C receives the kinds with work, nil meaning any kind. It coalesces: see
// Coalesce.
func (s *Subscription) C() <-chan []string {
	return s.ch
}

// Nudge queues a signal for this subscriber only (nil kinds: any kind).
func (s *Subscription) Nudge(kinds []string) {
	s.hub.subsMu.Lock()
	defer s.hub.subsMu.Unlock()

	Coalesce(s.ch, kinds)
}

// Close stops the subscription. Safe to call twice, and on nil.
func (s *Subscription) Close() {
	if s == nil {
		return
	}

	s.hub.subsMu.Lock()
	defer s.hub.subsMu.Unlock()

	delete(s.hub.subs, s)
}

// Subscribe registers a worker for the signals that match (nil: every
// signal). Close it when the worker goes away.
func (s *Service) Subscribe(match func(Signal) bool) *Subscription {
	sub := &Subscription{hub: s, match: match, ch: make(chan []string, 1)}

	s.subsMu.Lock()
	defer s.subsMu.Unlock()

	if s.subs == nil {
		s.subs = make(map[*Subscription]struct{})
	}

	s.subs[sub] = struct{}{}

	return sub
}

// Publish hands sig to the matching subscribers of this replica. It never
// blocks.
func (s *Service) Publish(sig Signal) {
	s.subsMu.Lock()
	defer s.subsMu.Unlock()

	for sub := range s.subs {
		if sub.match == nil || sub.match(sig) {
			Coalesce(sub.ch, sig.Kinds())
		}
	}
}

// SetNotifier installs the event notifier the service raises EventAvailable
// on. Without one (tests), signals go straight to this replica's subscribers.
// Set once at startup.
func (s *Service) SetNotifier(events notifier.EventNotifier) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.events = events
}

// Signal raises EventAvailable for sig: through the notifier when one is set
// (every replica's Watcher fans it out), else to this replica's subscribers.
func (s *Service) Signal(ctx context.Context, sig Signal) {
	s.mu.RLock()
	events := s.events
	s.mu.RUnlock()

	if events == nil {
		if !sig.Later {
			s.Publish(sig)
		}

		return
	}

	Notify(ctx, events, sig)
}

// signalTask signals the task's work. Inside a claim's transaction the
// signal waits for the commit: a worker woken before it would find nothing.
func (s *Service) signalTask(ctx context.Context, task *models.WorkerTask, notBefore time.Time) {
	sig := Signal{
		Org: task.OrganizationUID, Region: task.Region, Kind: task.Kind,
		Later: notBefore.After(time.Now()),
	}

	if deferred, ok := ctx.Value(deferredSignalsKey{}).(*[]Signal); ok {
		*deferred = append(*deferred, sig)

		return
	}

	s.Signal(ctx, sig)
}

// deferredSignalsKey carries, in a claim's context, the signals raised inside
// its transaction.
type deferredSignalsKey struct{}

// subscriptions is the hub's state, embedded in Service.
type subscriptions struct {
	subsMu sync.Mutex
	subs   map[*Subscription]struct{}
}
