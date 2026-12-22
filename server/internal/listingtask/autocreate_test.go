package listingtask

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkers/checksleep"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/workertasks"
)

// fakePromoter records the rows it is asked to turn into checks.
type fakePromoter struct {
	rows   []string
	err    error
	cancel context.CancelFunc
}

func (p *fakePromoter) PromoteAutomatically(_ context.Context, _ *models.Check, row *models.DiscoveredCheck) error {
	p.rows = append(p.rows, row.GroupKey)

	if p.cancel != nil {
		p.cancel()
	}

	return p.err
}

// The synthetic source with autoCreate on: from the second listing, over
// several pages, and never in two regions.
//
//nolint:paralleltest // AfterResult reaches the last server registered
func TestAutoCreateFromASleepSource(t *testing.T) {
	r := require.New(t)
	h := newHarness(t, newSQLite(t), "acme-autocreate", nil, nil)
	promoter := &fakePromoter{}
	h.srv.deps.Promoter = promoter
	worker := cloudWorker("worker-auto")
	count := checkerdef.MaxFindingsPerPage + 5

	check := h.sleepCheck("things", count)
	h.setConfig(check, models.JSONMap{"discoverCount": count, "discovery": map[string]any{"autoCreate": "all"}})

	r.Equal(2, h.listUp(check, worker))
	r.Empty(promoter.rows, "listed once")

	h.listUp(check, worker)
	r.Len(promoter.rows, count)
	r.Equal(models.ListingErrorAgentOutdated, *h.state(check, "").Error, "sleep never says it lists what is stopped")

	promoter.rows = nil

	check.Regions = []string{"eu", "us"}
	task := models.NewWorkerTask(h.org.UID, Kind, "")
	task.Payload = models.JSONMap{payloadJobRegion: ""}
	settings := checkerdef.DiscoverySettings{Enabled: true, AutoCreate: checkerdef.AutoCreateAll}
	r.NoError(h.srv.autoCreate(t.Context(), task, check, &settings))
	r.Empty(promoter.rows, "each thing would get its checks twice")

	check.Regions = nil
	ctx, cancel := context.WithCancel(t.Context())
	promoter.err, promoter.cancel = errListing, cancel
	task.CreatedAt = h.rows(check, "")[0].LastSeenAt.Add(-1)
	r.ErrorIs(h.srv.autoCreate(ctx, task, check, &settings), context.Canceled)
	r.Len(promoter.rows, 1)

	r.NoError(h.db.Close())
	r.Error(h.srv.autoCreate(t.Context(), task, check, &settings))
}

// stoppedChecker lists the stopped things too.
type stoppedChecker struct{ checksleep.SleepChecker }

func (c *stoppedChecker) Discover(
	ctx context.Context, config checkerdef.Config, cursor string,
) (*checkerdef.Findings, error) {
	page, err := c.SleepChecker.Discover(ctx, config, cursor)
	if page != nil {
		page.IncludesStopped = true
	}

	return page, err
}

// The last page says it only when every page did: an older agent may have
// listed the first ones.
func TestIncludesStoppedAcrossPages(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	config := map[string]any{"discoverCount": checkerdef.MaxFindingsPerPage + 1}

	run := func(state string) (Page, *workertasks.StepRequest) {
		rec := &recorder{}
		exec := withChecker(testExecutor(parseJobConfig), &stoppedChecker{})
		r.NoError(exec.Run(t.Context(), sleepClaim(t, config, state), rec))

		var page Page

		raw := rec.finish
		if rec.step != nil {
			raw = rec.step.Output
		}

		r.NoError(json.Unmarshal(raw, &page))

		return page, rec.step
	}

	first, step := run("")
	r.True(first.IncludesStopped)
	r.NotNil(step)

	last, _ := run(string(step.State))
	r.True(last.IncludesStopped)

	last, _ = run(`{"cursor":"200"}`)
	r.False(last.IncludesStopped)
}
