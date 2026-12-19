package workertasks_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/workertasks"
)

const acceptingKind = "accepting"

var errAcceptBroken = errors.New("accept broken")

// acceptLog records what AcceptStep saw and decides its answer.
type acceptLog struct {
	mu      sync.Mutex
	outputs []string
	refuse  bool
	fail    bool
}

func (a *acceptLog) kind() workertasks.TaskKind {
	return workertasks.TaskKind{
		Name: acceptingKind,
		AcceptStep: func(_ context.Context, _ *models.WorkerTask, req workertasks.StepRequest) (string, error) {
			a.mu.Lock()
			defer a.mu.Unlock()

			if a.fail {
				return "", errAcceptBroken
			}

			if a.refuse {
				return "payload_rejected", nil
			}

			a.outputs = append(a.outputs, string(req.Output))

			return "", nil
		},
	}
}

// testAcceptStep covers the AcceptStep hook (spec 2026-12-19-02): an accepted
// output is handed to the kind before the state is stored, a refused one
// fails the slice and leaves the state and the slice count untouched, an
// error records nothing, and a kind without the hook behaves as before.
func testAcceptStep(t *testing.T, e *env) {
	t.Helper()

	r := require.New(t)
	ctx := t.Context()

	log := &acceptLog{}
	e.svc.RegisterKind(log.kind())

	org := e.org(t)
	region := "@accept-" + uuid.NewString()[:6]
	identity := agent(org.UID, region)
	identity.Kinds = []string{acceptingKind}

	check := models.NewCheck(org.UID, "a-"+uuid.NewString()[:8], "http")
	r.NoError(e.db.CreateCheck(ctx, check))

	task := models.NewWorkerTask(org.UID, acceptingKind, region)
	task.CheckUID = &check.UID
	r.NoError(e.svc.Create(ctx, task))

	claim, err := e.svc.Claim(ctx, identity)
	r.NoError(err)
	r.NotNil(claim)

	// Accepted: the kind sees the output, the slice is recorded.
	r.NoError(e.svc.Step(ctx, task.UID, identity.UID, workertasks.StepRequest{
		State: json.RawMessage(`{"cursor":"a"}`), Output: json.RawMessage(`{"items":[1]}`),
	}))
	r.Equal([]string{`{"items":[1]}`}, log.outputs)

	row := e.row(t, task.UID)
	r.Equal(1, row.SliceCount)
	stateBefore := row.StateFileUID

	// Refused: ErrStepRejected, the slice failed, state and slice count kept.
	claim, err = e.svc.Claim(ctx, identity)
	r.NoError(err)
	r.NotNil(claim)

	log.mu.Lock()
	log.refuse = true
	log.mu.Unlock()

	err = e.svc.Step(ctx, task.UID, identity.UID, workertasks.StepRequest{
		State: json.RawMessage(`{"cursor":"b"}`), Output: json.RawMessage(`{"items":[2]}`),
	})
	r.ErrorIs(err, workertasks.ErrStepRejected)

	row = e.row(t, task.UID)
	r.Equal(1, row.SliceCount, "a refused step records no slice")
	r.Equal(stateBefore, row.StateFileUID, "a refused step keeps the state")
	r.Equal(1, row.SliceFailures)
	r.Equal(models.WorkerTaskStatusPending, row.Status)

	// An error of the hook records nothing and fails nothing.
	e.makeDue(t, task.UID)

	claim, err = e.svc.Claim(ctx, identity)
	r.NoError(err)
	r.NotNil(claim)

	log.mu.Lock()
	log.refuse, log.fail = false, true
	log.mu.Unlock()

	err = e.svc.Step(ctx, task.UID, identity.UID, workertasks.StepRequest{State: json.RawMessage(`{}`)})
	r.ErrorIs(err, errAcceptBroken)

	row = e.row(t, task.UID)
	r.Equal(1, row.SliceCount)
	r.Equal(1, row.SliceFailures)
	r.Equal(models.WorkerTaskStatusClaimed, row.Status)
}

// testListingIndex pins the indexes of migration 063: a check has one active
// check_discovery task per region, independent of its other tasks, which keep
// one active task per check.
func testListingIndex(t *testing.T, e *env) {
	t.Helper()

	r := require.New(t)
	ctx := t.Context()

	org := e.org(t)
	check := models.NewCheck(org.UID, "l-"+uuid.NewString()[:8], "docker")
	r.NoError(e.db.CreateCheck(ctx, check))

	create := func(kind, region string) bool {
		t.Helper()

		task := models.NewWorkerTask(org.UID, kind, region)
		task.CheckUID = &check.UID

		ok, err := e.svc.CreateIfNone(ctx, e.db.DB(), task)
		r.NoError(err)

		return ok
	}

	r.True(create("check_discovery", "@one"), "a listing in a first region")
	r.True(create("check_discovery", "@two"), "a listing in a second region at the same time")
	r.False(create("check_discovery", "@one"), "one active listing per check and region")
	r.True(create(fakeKind, "@one"), "a listing does not block another task of the check")
	r.False(create("crawl", "@one"), "the other tasks keep one active task per check")
}
