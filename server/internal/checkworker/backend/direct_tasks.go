package backend

import (
	"context"
	"encoding/json"
	"strings"
	"sync"

	"github.com/fclairamb/solidping/server/internal/checkworker/tasks"
	"github.com/fclairamb/solidping/server/internal/workertasks"
)

// DirectTaskClient is the in-process worker-task client of a cloud worker. It
// calls the same service, with the same claim path and fencing, as the
// agents' HTTP routes.
type DirectTaskClient struct {
	svc      *workertasks.Service
	identity func() workertasks.WorkerIdentity

	signalsOnce sync.Once
	signals     *tasks.SignalQueue
}

// NewDirectTaskClient builds the client. identity is read on every claim: the
// worker's uid is only known once it registered.
func NewDirectTaskClient(svc *workertasks.Service, identity func() workertasks.WorkerIdentity) *DirectTaskClient {
	return &DirectTaskClient{svc: svc, identity: identity}
}

// SignalsTasks implements tasks.Signaler: the service of this process always
// signals claimable tasks.
func (c *DirectTaskClient) SignalsTasks() bool {
	return true
}

// TaskSignals implements tasks.Signaler: the signals of this process's hub
// (the watcher relays every replica's events and finds the work time makes
// claimable) that concern the worker's region. The first call queues one
// signal, so the loop drains what was claimable before it subscribed.
func (c *DirectTaskClient) TaskSignals() <-chan []string {
	c.signalsOnce.Do(func() {
		c.signals = tasks.NewSignalQueue()
		c.svc.Signals().Subscribe(func(sig workertasks.Signal) {
			region := c.identity().Region
			if strings.HasPrefix(region, "@") || !sig.ForCloud(region) {
				return
			}

			c.signals.Push(sig.Kinds())
		})
		c.signals.Push(nil)
	})

	return c.signals.C()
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
