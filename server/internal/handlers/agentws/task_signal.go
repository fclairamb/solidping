package agentws

import (
	"context"

	"github.com/fclairamb/solidping/server/internal/checkworker/tasks"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/workertasks"
)

// SetWorkerTasks installs the worker-task service whose signals the agent
// connections forward as tasks-available frames (spec 2026-12-19-01). With
// it, the identity hello carries signalsTasks and the agents claim worker
// tasks only on those frames. Nil (tests) keeps the agents polling.
func (h *Handler) SetWorkerTasks(svc *workertasks.Service) {
	h.workerTasks = svc
}

// signalsTasks reports whether this handler signals worker tasks to agent.
// A system agent gets no worker tasks at all (NoWorkerTasks).
func (h *Handler) signalsTasks(agent *models.Agent) bool {
	return h.workerTasks != nil && !agent.IsSystem()
}

// subscribeTaskSignals subscribes the connection to the signals of its
// agent's org and region. Called before the hello, like the check.created
// listener: a task created the instant after the hello must reach the agent.
// It returns the queue the connection loop drains (nil when the agent gets no
// signal) and the unsubscribe.
func (h *Handler) subscribeTaskSignals(agent *models.Agent) (*tasks.SignalQueue, func()) {
	if !h.signalsTasks(agent) {
		return nil, func() {}
	}

	queue := tasks.NewSignalQueue()
	org, region := agent.OrgUID(), agent.Region

	unsubscribe := h.workerTasks.Signals().Subscribe(func(sig workertasks.Signal) {
		if sig.ForAgent(org, region) {
			queue.Push(sig.Kinds())
		}
	})

	return queue, unsubscribe
}

// signalClaimableAfterHello queues one tasks-available for the kinds already
// claimable by the agent: tasks created while it was away, a lease its
// previous process left behind, a crawl that became due. Nothing is sent when
// nothing is claimable.
func (h *Handler) signalClaimableAfterHello(ctx context.Context, agent *models.Agent, queue *tasks.SignalQueue) {
	if queue == nil {
		return
	}

	groups, _, err := h.workerTasks.Claimable(ctx, &workertasks.WorkerIdentity{
		IsAgent: true, OrgUID: agent.OrgUID(), Region: agent.Region,
	})
	if err != nil {
		h.logger.WarnContext(ctx, "Failed to look up the agent's claimable worker tasks",
			"agent", agent.UID, "error", err)

		// Better one empty claim than a task stranded until the next signal.
		queue.Push(nil)

		return
	}

	if len(groups) == 0 {
		return
	}

	kinds := make([]string, 0, len(groups))
	for _, group := range groups {
		kinds = append(kinds, group.Kind)
	}

	queue.Push(kinds)
}

// signalChan is the queue's channel, nil (never ready) without a queue.
func signalChan(queue *tasks.SignalQueue) <-chan []string {
	if queue == nil {
		return nil
	}

	return queue.C()
}
