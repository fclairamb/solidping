package listingtask

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkworker/tasks"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/secretref/mask"
	"github.com/fclairamb/solidping/server/internal/workertasks"
)

// Slice timings of the executor.
const (
	// stepMargin is the context margin over the slice budget.
	stepMargin = time.Second
	// abandonGrace is how long a checker that ignores its context is waited
	// for before the slice is given up.
	abandonGrace = 5 * time.Second
)

var errAbandoned = errors.New("listing did not honor its context")

// ConfigBuilder turns a claimed job into the checker config a check run of
// that job would use: sealed secrets opened, references resolved, the typed
// config parsed. It also returns the resolved secret values, so what the
// listing reports is masked the way a run's output is. The check worker
// provides it, so the executor never copies the run's code.
type ConfigBuilder func(ctx context.Context, job *models.CheckJob) (checkerdef.Config, []string, error)

// Executor is the worker side of the check_discovery kind: it lists one page
// per claim.
type Executor struct {
	getChecker func(checkerdef.CheckType) (checkerdef.Checker, bool)
	build      ConfigBuilder
	logger     *slog.Logger
	// grace is how long a checker ignoring its context is waited for.
	grace time.Duration
}

var _ tasks.Executor = (*Executor)(nil)

// NewExecutor builds the executor over a checker lookup, the checker registry
// in a worker. It is passed in so that the packages which only manage
// listings (the checks handler, so the CLI) never link every checker.
func NewExecutor(
	getChecker func(checkerdef.CheckType) (checkerdef.Checker, bool), build ConfigBuilder,
) *Executor {
	return &Executor{
		getChecker: getChecker,
		build:      build,
		logger:     slog.Default().With("component", "listing_task"),
		grace:      abandonGrace,
	}
}

// Kind implements tasks.Executor.
func (*Executor) Kind() string { return Kind }

// Capability implements tasks.Executor.
func (*Executor) Capability() string { return Capability }

// decodeClaim reads the input and the state of a listing task, false when
// either is not valid JSON.
func decodeClaim(claim *workertasks.Claim) (Input, State, bool) {
	var (
		input Input
		state State
	)

	if err := json.Unmarshal(claim.Input, &input); err != nil {
		return input, state, false
	}

	if len(claim.State) > 0 {
		if err := json.Unmarshal(claim.State, &state); err != nil {
			return input, state, false
		}
	}

	return input, state, true
}

// Run implements tasks.Executor: build the checker config as a run does, list
// the page after the cursor, then report the next state with the page, or the
// last page.
func (e *Executor) Run(ctx context.Context, claim *workertasks.Claim, rep tasks.Reporter) error {
	input, state, ok := decodeClaim(claim)
	if !ok {
		return rep.Fail(ctx, codeInvalidInput)
	}

	if input.Stop {
		// The server ends the listing here: what was listed stays, as partial.
		return finishPage(ctx, rep, &Page{Items: []checkerdef.Finding{}, Partial: true})
	}

	checker, known := e.getChecker(checkerdef.CheckType(input.Job.Type))
	discoverer, isDiscoverer := checker.(checkerdef.Discoverer)

	if !known || !isDiscoverer {
		return rep.Fail(ctx, codeNotSupported)
	}

	job := input.Job.ToCheckJob()
	job.OrganizationUID = claim.OrganizationUID
	job.ParamOverlay = input.ParamOverlay

	config, secrets, err := e.build(ctx, job)
	if err != nil {
		e.logger.WarnContext(ctx, "Listing config rejected", "task", claim.UID, "error", mask.ErrorText(secrets, err.Error()))

		return rep.Fail(ctx, codeInvalidConfig)
	}

	budget := time.Duration(claim.SliceBudgetMs) * time.Millisecond
	if budget <= 0 {
		budget = SliceBudget
	}

	findings, err := runDiscover(ctx, discoverer, config, state.Cursor, budget, e.grace)
	if err != nil {
		e.logger.WarnContext(ctx, "Listing failed", "task", claim.UID,
			"error", mask.ErrorText(secrets, err.Error()))

		if code := checkerdef.ListingErrorCode(err); code != "" {
			// A listing that cannot run here says why (spec 2026-12-19-05).
			return rep.Fail(ctx, code)
		}

		return rep.Fail(ctx, codeListFailed)
	}

	page := Page{
		Items:   maskFindings(findings.Items, secrets, job.CheckUID),
		Partial: state.Partial || findings.Partial,
		// A page listed by an older agent before this one says nothing.
		IncludesStopped: findings.IncludesStopped && (state.Cursor == "" || state.IncludesStopped),
	}

	if findings.Next == "" {
		return finishPage(ctx, rep, &page)
	}

	return stepPage(ctx, rep, &page, findings.Next)
}

// stepPage reports a page that another one follows, with the state the next
// slice starts from.
func stepPage(ctx context.Context, rep tasks.Reporter, page *Page, cursor string) error {
	output, err := json.Marshal(page)
	if err != nil {
		return fmt.Errorf("encode listing page: %w", err)
	}

	next, err := json.Marshal(State{Cursor: cursor, Partial: page.Partial, IncludesStopped: page.IncludesStopped})
	if err != nil {
		return fmt.Errorf("encode listing state: %w", err)
	}

	err = rep.Step(ctx, workertasks.StepRequest{
		State:    next,
		Output:   output,
		Progress: models.JSONMap{"items": len(page.Items)},
	})
	if errors.Is(err, workertasks.ErrStepRejected) {
		// The server failed the slice with its own code.
		return nil
	}

	return err
}

// finishPage reports the last page of a listing.
func finishPage(ctx context.Context, rep tasks.Reporter, page *Page) error {
	raw, err := json.Marshal(page)
	if err != nil {
		return fmt.Errorf("encode listing page: %w", err)
	}

	return rep.Finish(ctx, raw)
}

// maskFindings masks the resolved secret values a target echoed into the
// labels and facts of its findings, as the runner masks a result's output.
func maskFindings(items []checkerdef.Finding, secrets []string, checkUID string) []checkerdef.Finding {
	if len(secrets) == 0 {
		return items
	}

	out := make([]checkerdef.Finding, 0, len(items))

	for i := range items {
		item := items[i]
		item.Label = mask.ErrorText(secrets, item.Label)
		item.Facts = mask.Output(secrets, item.Facts, checkUID)
		out = append(out, item)
	}

	return out
}

// runDiscover calls Discover under the slice budget plus margin, and gives
// up on a checker that ignores its context.
func runDiscover(
	ctx context.Context, discoverer checkerdef.Discoverer, config checkerdef.Config, cursor string,
	budget, grace time.Duration,
) (*checkerdef.Findings, error) {
	listCtx, cancel := context.WithTimeout(ctx, budget+stepMargin)
	defer cancel()

	type outcome struct {
		findings *checkerdef.Findings
		err      error
		pan      any
	}

	done := make(chan outcome, 1)

	go func() {
		defer func() {
			if recovered := recover(); recovered != nil {
				done <- outcome{pan: recovered}
			}
		}()

		findings, err := discoverer.Discover(listCtx, config, cursor)
		done <- outcome{findings: findings, err: err}
	}()

	timer := time.NewTimer(budget + stepMargin + grace)
	defer timer.Stop()

	select {
	case res := <-done:
		if res.pan != nil {
			panic(res.pan)
		}

		if res.err == nil && res.findings == nil {
			return &checkerdef.Findings{}, nil
		}

		return res.findings, res.err
	case <-timer.C:
		return nil, errAbandoned
	}
}
