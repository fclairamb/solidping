package listingtask

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkers/checksleep"
	"github.com/fclairamb/solidping/server/internal/checkers/registry"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/workertasks"
)

var errListing = errors.New("listing failed")

// duplicatingChecker lists a valid first page, then a page with a duplicate
// key.
type duplicatingChecker struct{ checksleep.SleepChecker }

func (*duplicatingChecker) Discover(
	_ context.Context, _ checkerdef.Config, cursor string,
) (*checkerdef.Findings, error) {
	if cursor == "" {
		return &checkerdef.Findings{Items: []checkerdef.Finding{{Key: "thing-0001"}}, Next: "1"}, nil
	}

	return &checkerdef.Findings{Items: []checkerdef.Finding{{Key: "dup"}, {Key: "dup"}}}, nil
}

// failingChecker fails every listing.
type failingChecker struct{ checksleep.SleepChecker }

func (*failingChecker) Discover(context.Context, checkerdef.Config, string) (*checkerdef.Findings, error) {
	return nil, errListing
}

// stuckChecker ignores its context.
type stuckChecker struct {
	checksleep.SleepChecker
	release chan struct{}
}

func (c *stuckChecker) Discover(context.Context, checkerdef.Config, string) (*checkerdef.Findings, error) {
	<-c.release

	return nil, nil //nolint:nilnil // a checker that misbehaves
}

// panickingChecker panics.
type panickingChecker struct{ checksleep.SleepChecker }

func (*panickingChecker) Discover(context.Context, checkerdef.Config, string) (*checkerdef.Findings, error) {
	panic("boom")
}

// nilChecker returns no page and no error.
type nilChecker struct{ checksleep.SleepChecker }

func (*nilChecker) Discover(context.Context, checkerdef.Config, string) (*checkerdef.Findings, error) {
	return nil, nil //nolint:nilnil // a checker that misbehaves
}

// echoChecker lists one finding that echoes a secret.
type echoChecker struct{ checksleep.SleepChecker }

func (*echoChecker) Discover(context.Context, checkerdef.Config, string) (*checkerdef.Findings, error) {
	return &checkerdef.Findings{Items: []checkerdef.Finding{{
		Key: "thing", Label: "thing s3cr3t-value", Facts: map[string]any{"env": "TOKEN=s3cr3t-value"},
	}}}, nil
}

// recorder is a Reporter keeping what a slice reported.
type recorder struct {
	step     *workertasks.StepRequest
	finish   json.RawMessage
	fail     string
	stepErr  error
	finished bool
}

func (*recorder) Heartbeat(context.Context) error { return nil }

func (r *recorder) Step(_ context.Context, req workertasks.StepRequest) error {
	r.step = &req

	return r.stepErr
}

func (r *recorder) Finish(_ context.Context, body json.RawMessage) error {
	r.finish, r.finished = body, true

	return nil
}

func (r *recorder) Fail(_ context.Context, code string) error {
	r.fail = code

	return nil
}

func sleepClaim(t *testing.T, config map[string]any, state string) *workertasks.Claim {
	t.Helper()

	job := models.NewCheckJob("org", "check", 0)
	job.Type = string(checkerdef.CheckTypeSleep)
	job.Config = config

	raw, err := json.Marshal(Input{Job: agents.ToAgentJob(job)})
	require.NoError(t, err)

	claim := &workertasks.Claim{UID: "task", Kind: Kind, OrganizationUID: "org", Input: raw}
	if state != "" {
		claim.State = json.RawMessage(state)
	}

	return claim
}

func withChecker(exec *Executor, checker checkerdef.Checker) *Executor {
	exec.getChecker = func(checkerdef.CheckType) (checkerdef.Checker, bool) { return checker, true }

	return exec
}

func TestExecutorPages(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	exec := NewExecutor(registry.GetChecker, parseJobConfig)
	r.Equal(Kind, exec.Kind())
	r.Equal(Capability, exec.Capability())

	rec := &recorder{}
	r.NoError(exec.Run(t.Context(), sleepClaim(t, map[string]any{"discoverCount": 250}, ""), rec))
	r.NotNil(rec.step)

	var page Page
	r.NoError(json.Unmarshal(rec.step.Output, &page))
	r.Len(page.Items, checkerdef.MaxFindingsPerPage)
	r.JSONEq(`{"cursor":"200"}`, string(rec.step.State))

	// The next slice resumes at the cursor and finishes, partial when a
	// previous page was.
	rec = &recorder{}
	claim := sleepClaim(t, map[string]any{"discoverCount": 250}, `{"cursor":"200","partial":true}`)
	r.NoError(exec.Run(t.Context(), claim, rec))
	r.True(rec.finished)
	r.NoError(json.Unmarshal(rec.finish, &page))
	r.Len(page.Items, 50)
	r.True(page.Partial)

	// A step the server refused is not an error of the executor.
	rec = &recorder{stepErr: workertasks.ErrStepRejected}
	r.NoError(exec.Run(t.Context(), sleepClaim(t, map[string]any{"discoverCount": 250}, ""), rec))

	rec = &recorder{stepErr: errListing}
	r.ErrorIs(exec.Run(t.Context(), sleepClaim(t, map[string]any{"discoverCount": 250}, ""), rec), errListing)
}

func TestExecutorFailures(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()

	run := func(exec *Executor, claim *workertasks.Claim) string {
		rec := &recorder{}
		r.NoError(exec.Run(ctx, claim, rec))

		return rec.fail
	}

	good := sleepClaim(t, map[string]any{"discoverCount": 2}, "")

	r.Equal(codeInvalidInput, run(NewExecutor(registry.GetChecker, parseJobConfig), &workertasks.Claim{Input: json.RawMessage(`"x"`)}))
	r.Equal(codeInvalidInput, run(NewExecutor(registry.GetChecker, parseJobConfig), sleepClaim(t, map[string]any{}, `"x"`)))
	r.Equal(codeInvalidConfig, run(NewExecutor(registry.GetChecker, parseJobConfig), sleepClaim(t, map[string]any{"discoverCount": "x"}, "")))
	r.Equal(codeListFailed, run(NewExecutor(registry.GetChecker, parseJobConfig), sleepClaim(t, map[string]any{}, `{"cursor":"x"}`)))
	r.Equal(codeListFailed, run(withChecker(NewExecutor(registry.GetChecker, parseJobConfig), &failingChecker{}), good))

	notDiscoverer := NewExecutor(registry.GetChecker, parseJobConfig)
	notDiscoverer.getChecker = func(checkerdef.CheckType) (checkerdef.Checker, bool) { return nil, false }
	r.Equal(codeNotSupported, run(notDiscoverer, good))

	rec := &recorder{}
	r.NoError(withChecker(NewExecutor(registry.GetChecker, parseJobConfig), &nilChecker{}).Run(ctx, good, rec))
	r.True(rec.finished)
	r.JSONEq(`{"items":null}`, string(rec.finish))
}

func TestExecutorAbandonsAStuckChecker(t *testing.T) {
	t.Parallel()

	stuck := &stuckChecker{release: make(chan struct{})}
	defer close(stuck.release)

	exec := withChecker(NewExecutor(registry.GetChecker, parseJobConfig), stuck)
	exec.grace = time.Millisecond

	claim := sleepClaim(t, map[string]any{}, "")
	claim.SliceBudgetMs = 1

	rec := &recorder{}
	require.NoError(t, exec.Run(t.Context(), claim, rec))
	require.Equal(t, codeListFailed, rec.fail)
}

func TestExecutorRepanics(t *testing.T) {
	t.Parallel()

	exec := withChecker(NewExecutor(registry.GetChecker, parseJobConfig), &panickingChecker{})

	require.Panics(t, func() {
		_ = exec.Run(t.Context(), sleepClaim(t, map[string]any{}, ""), &recorder{})
	})
}

func TestExecutorMasksSecrets(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	exec := withChecker(NewExecutor(registry.GetChecker, func(ctx context.Context, job *models.CheckJob) (checkerdef.Config, []string, error) {
		config, _, err := parseJobConfig(ctx, job)

		return config, []string{"s3cr3t-value"}, err
	}), &echoChecker{})

	rec := &recorder{}
	r.NoError(exec.Run(t.Context(), sleepClaim(t, map[string]any{}, ""), rec))
	r.NotContains(string(rec.finish), "s3cr3t-value")
	r.Contains(string(rec.finish), `"key":"thing"`)

	r.Equal([]checkerdef.Finding{{Key: "a"}}, maskFindings([]checkerdef.Finding{{Key: "a"}}, nil, ""))
}
