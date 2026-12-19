package workertasks

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/notifier"
)

// EventTaskAvailable is the notifier event raised when worker tasks may have
// become claimable (spec 2026-12-19-01): a task created, released or stepped
// back to pending, a crawl job made due. Its payload is a Signal. On Postgres
// it reaches every replica; each replica's Watcher fans it out to its own
// agent connections and in-process workers.
//
// No underscore in the name: the Postgres notifier turns "." into "_" for the
// channel and back, so "worker_task.available" would come back as
// "worker.task.available" and reach no listener.
const EventTaskAvailable = "workertask.available"

// Signal says which workers may have tasks to claim. The zero Signal concerns
// every worker (sent after the event bus reconnected: events may be lost).
type Signal struct {
	// Org is the organization of a private region's task, empty for a cloud
	// task (a cloud worker serves every org of its region).
	Org string `json:"org,omitempty"`
	// Region is the task's region, empty for a cloud job with no region.
	Region string `json:"region,omitempty"`
	// Kind is the task kind, empty for any.
	Kind string `json:"kind,omitempty"`
	// At, when set and in the future, is when the work becomes claimable: the
	// watchers wake up then, nobody is signaled before.
	At *time.Time `json:"at,omitempty"`
}

// signalFor builds the signal of a task or job of org in region.
func signalFor(org, region, kind string) Signal {
	if !strings.HasPrefix(region, "@") {
		org = ""
	}

	return Signal{Org: org, Region: region, Kind: kind}
}

// IsAny reports whether the signal concerns every worker.
func (s Signal) IsAny() bool {
	return s.Org == "" && s.Region == "" && s.Kind == ""
}

// Kinds is the signal's kind list (nil: any kind).
func (s Signal) Kinds() []string {
	if s.Kind == "" {
		return nil
	}

	return []string{s.Kind}
}

// ForAgent reports whether an agent of org serving region may claim the work.
func (s Signal) ForAgent(org, region string) bool {
	return s.IsAny() || (s.Org == org && s.Region == region)
}

// ForCloud reports whether a cloud worker of region may claim the work: a
// cloud region it serves (the crawl jobs' scope rule, workers whose region
// starts with the job's), never a private one.
func (s Signal) ForCloud(region string) bool {
	if s.IsAny() {
		return true
	}

	return !strings.HasPrefix(s.Region, "@") && strings.HasPrefix(region, s.Region)
}

// deferred reports whether the signal is for a moment still to come.
func (s Signal) deferred(current time.Time) bool {
	return s.At != nil && s.At.After(current)
}

// Announce raises EventTaskAvailable, best-effort: a failure is logged, the
// watchers' safety scan catches up.
func Announce(ctx context.Context, events notifier.EventNotifier, sig Signal) {
	if events == nil {
		return
	}

	payload, err := json.Marshal(sig)
	if err != nil {
		return
	}

	if err := events.Notify(ctx, EventTaskAvailable, string(payload)); err != nil {
		slog.WarnContext(ctx, "Failed to announce worker tasks", "error", err)
	}
}

// AnnounceJobs announces the bulk-lane jobs among jobs (crawls run as worker
// tasks): due now, or at their scheduled time.
func AnnounceJobs(ctx context.Context, events notifier.EventNotifier, jobs []*models.CheckJob) {
	for _, job := range jobs {
		if job.Lane != models.LaneBulk {
			continue
		}

		region := ""
		if job.Region != nil {
			region = *job.Region
		}

		sig := signalFor(job.OrganizationUID, region, job.Type)
		if job.RunRequestedAt == nil && job.ScheduledAt != nil {
			at := job.ScheduledAt.UTC()
			sig.At = &at
		}

		Announce(ctx, events, sig)
	}
}

// Hub fans signals out to this process's subscribers: the agent connections
// and the in-process workers. A subscriber's callback must not block.
type Hub struct {
	mu   sync.RWMutex
	next int
	subs map[int]func(Signal)
}

// NewHub builds an empty hub.
func NewHub() *Hub {
	return &Hub{subs: make(map[int]func(Signal))}
}

// Subscribe registers fn and returns its unsubscribe.
func (h *Hub) Subscribe(deliver func(Signal)) func() {
	h.mu.Lock()
	defer h.mu.Unlock()

	id := h.next
	h.next++
	h.subs[id] = deliver

	return func() {
		h.mu.Lock()
		defer h.mu.Unlock()

		delete(h.subs, id)
	}
}

// Publish hands sig to every subscriber.
func (h *Hub) Publish(sig Signal) {
	h.mu.RLock()
	defer h.mu.RUnlock()

	for _, deliver := range h.subs {
		deliver(sig)
	}
}
