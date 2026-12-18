package backend

import (
	"context"
	"encoding/json"
	"sync"

	"github.com/fclairamb/solidping/server/internal/workertasks"
)

// DirectTaskClient is the in-process worker-task client of a cloud worker. It
// calls the same service, with the same claim path and fencing, as the
// agents' HTTP routes.
type DirectTaskClient struct {
	svc      *workertasks.Service
	identity func() workertasks.WorkerIdentity

	subscribe sync.Once
	sub       *workertasks.Subscription
}

// NewDirectTaskClient builds the client. identity is read on every claim: the
// worker's uid is only known once it registered.
func NewDirectTaskClient(svc *workertasks.Service, identity func() workertasks.WorkerIdentity) *DirectTaskClient {
	return &DirectTaskClient{svc: svc, identity: identity}
}

// TaskSignals implements tasks.Signaler: the signals the replica's Watcher
// publishes (the worker_task.available events of every replica, and the
// work that became claimable with time) for the worker's region. The first
// call subscribes, with one signal queued: the in-process counterpart of the
// post-hello check of an agent connection, for work that was waiting before
// the worker started. Called once the worker registered (its region known).
func (c *DirectTaskClient) TaskSignals() <-chan []string {
	c.subscribe.Do(func() {
		region := c.identity().Region
		c.sub = c.svc.Subscribe(func(sig workertasks.Signal) bool { return sig.MatchesCloud(region) })
		c.sub.Nudge(nil)
	})

	return c.sub.C()
}

// SignalsTasks implements tasks.Signaler: always, in-process.
func (*DirectTaskClient) SignalsTasks() bool {
	return true
}

// Close ends the signal subscription.
func (c *DirectTaskClient) Close() {
	if c.sub != nil {
		c.sub.Close()
	}
}

// Claim implements tasks.Client.
func (c *DirectTaskClient) Claim(ctx context.Context, kinds []string) (*workertasks.Claim, error) {
	identity := c.identity()
	identity.Kinds = kinds

	return c.svc.Claim(ctx, &identity)
}

// Heartbeat implements tasks.Client.
func (c *DirectTaskClient) Heartbeat(ctx context.Context, uid string) error {
	_, err := c.svc.Heartbeat(ctx, uid, c.identity().UID)

	return err
}

// Step implements tasks.Client.
func (c *DirectTaskClient) Step(ctx context.Context, uid string, req workertasks.StepRequest) error {
	return c.svc.Step(ctx, uid, c.identity().UID, req)
}

// Finish implements tasks.Client.
func (c *DirectTaskClient) Finish(ctx context.Context, uid string, body json.RawMessage) error {
	return c.svc.Finish(ctx, uid, c.identity().UID, body)
}

// Fail implements tasks.Client.
func (c *DirectTaskClient) Fail(ctx context.Context, uid, errorCode string) error {
	return c.svc.FailSlice(ctx, uid, c.identity().UID, errorCode)
}
