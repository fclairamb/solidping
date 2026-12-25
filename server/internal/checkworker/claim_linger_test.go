package checkworker

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

func TestClaimLinger(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	job := func(lead time.Duration) *models.CheckJob {
		at := now.Add(lead)

		return &models.CheckJob{ScheduledAt: &at}
	}

	tests := []struct {
		name string
		jobs []*models.CheckJob
		want time.Duration
	}{
		{name: "nothing claimed", want: 0},
		{name: "far ahead: the maximum", jobs: []*models.CheckJob{job(28 * time.Second)}, want: maxClaimLinger},
		{
			name: "half the lead of the most urgent job",
			jobs: []*models.CheckJob{job(20 * time.Second), job(600 * time.Millisecond)},
			want: 300 * time.Millisecond,
		},
		{name: "one job due now", jobs: []*models.CheckJob{job(20 * time.Second), job(0)}, want: 0},
		{name: "one job late", jobs: []*models.CheckJob{job(-3 * time.Second), job(20 * time.Second)}, want: 0},
		{name: "no schedule", jobs: []*models.CheckJob{{}}, want: 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tt.want, claimLinger(tt.jobs, now))
		})
	}
}

// claimCall is one claim seen by leadBackend.
type claimCall struct {
	at    time.Duration
	limit int
}

// leadBackend always has jobs to give, all scheduled `lead` after the claim.
type leadBackend struct {
	*claimFailBackend
	lead   time.Duration
	nextIn time.Duration
	most   int // jobs given per claim at most, 0 for no limit
	start  time.Time
	calls  chan claimCall
}

func (b *leadBackend) ClaimJobs(
	_ context.Context, _ string, _ *string, fast, _ int, _ time.Duration,
) ([]*models.CheckJob, time.Duration, error) {
	b.calls <- claimCall{at: time.Since(b.start), limit: fast}

	if b.most > 0 {
		fast = min(fast, b.most)
	}

	at := time.Now().Add(b.lead)
	jobs := make([]*models.CheckJob, fast)

	for i := range jobs {
		jobs[i] = &models.CheckJob{ScheduledAt: &at}
	}

	return jobs, b.nextIn, nil
}

// lingerScenario runs the fetcher alone in a bubble. The test plays the runners.
type lingerScenario struct {
	worker *CheckWorker
	fake   *leadBackend
}

func runLingerScenario(t *testing.T, free int32, fake *leadBackend, script func(*lingerScenario)) {
	t.Helper()

	synctest.Test(t, func(t *testing.T) {
		fake.claimFailBackend = newClaimFailBackend(nil)
		fake.calls = make(chan claimCall, 100)
		fake.start = time.Now()

		worker := newCheckWorker(&config.Config{}, fake)
		worker.setWorker(models.NewWorker("test-worker", "Test Worker"))
		worker.availableRunners.Store(free)

		ctx, cancel := context.WithCancel(t.Context())

		worker.wg.Add(1)

		go worker.fetcherLoop(ctx)
		go func() {
			for range worker.jobsChan {
				worker.availableRunners.Add(-1)
			}
		}()

		script(&lingerScenario{worker: worker, fake: fake})
		cancel()
		worker.wg.Wait()
	})
}

// finishDelay is the time between two runners that finish.
const finishDelay = 200 * time.Millisecond

// finish frees one runner after finishDelay.
func (s *lingerScenario) finish() {
	time.Sleep(finishDelay)
	s.worker.availableRunners.Add(1)

	select {
	case s.worker.completionChan <- struct{}{}:
	default:
	}
}

// Runners that finish close to each other share one claim.
func TestFetcherClaimsInBatches(t *testing.T) {
	t.Parallel()

	fake := &leadBackend{lead: 20 * time.Second, nextIn: minPollDelay}
	runLingerScenario(t, 1, fake, func(s *lingerScenario) {
		for range 3 {
			s.finish()
		}

		time.Sleep(time.Second)
		require.Equal(t, claimCall{at: 0, limit: 1}, <-fake.calls)
		require.Equal(t, claimCall{at: maxClaimLinger, limit: 3}, <-fake.calls)
		require.Empty(t, fake.calls)
	})
}

// A worker that is late claims as soon as a runner is free.
func TestFetcherDoesNotLingerWhenLate(t *testing.T) {
	t.Parallel()

	fake := &leadBackend{lead: -time.Second}
	runLingerScenario(t, 1, fake, func(s *lingerScenario) {
		s.finish()
		s.finish()
		synctest.Wait()
		require.Equal(t, claimCall{at: 0, limit: 1}, <-fake.calls)
		require.Equal(t, claimCall{at: finishDelay, limit: 1}, <-fake.calls)
		require.Equal(t, claimCall{at: 2 * finishDelay, limit: 1}, <-fake.calls)
	})
}

// A check just created does not wait for the batch.
func TestFetcherLingerIsCutByANewCheck(t *testing.T) {
	t.Parallel()

	fake := &leadBackend{lead: 20 * time.Second}
	runLingerScenario(t, 1, fake, func(s *lingerScenario) {
		s.finish()
		s.fake.hints <- "{}"
		synctest.Wait()
		require.Equal(t, claimCall{at: 0, limit: 1}, <-fake.calls)
		require.Equal(t, claimCall{at: finishDelay, limit: 1}, <-fake.calls)
	})
}

// With runners still free, the next-eligible hint is not delayed: a check with
// a short period is claimable only shortly before its time.
func TestFetcherLingerKeepsTheNextEligibleHint(t *testing.T) {
	t.Parallel()

	fake := &leadBackend{lead: 20 * time.Second, nextIn: 400 * time.Millisecond, most: 1}
	runLingerScenario(t, 5, fake, func(_ *lingerScenario) {
		time.Sleep(500 * time.Millisecond)
		require.Equal(t, claimCall{at: 0, limit: 5}, <-fake.calls)
		require.Equal(t, claimCall{at: 400 * time.Millisecond, limit: 4}, <-fake.calls)
	})
}
