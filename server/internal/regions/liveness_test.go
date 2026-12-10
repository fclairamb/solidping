package regions_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/regions"
)

func intPtr(v int) *int { return &v }

func TestLivenessWindow(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	r.Equal(regions.WorkerLivenessWindow, regions.LivenessWindow(nil))
	r.Equal(regions.WorkerLivenessWindow, regions.LivenessWindow(intPtr(0)))
	r.Equal(regions.WorkerLivenessWindow, regions.LivenessWindow(intPtr(30)), "5 x 30 s is under the floor")
	r.Equal(15*time.Minute, regions.LivenessWindow(intPtr(180)))
	r.Equal(regions.MaxLivenessWindow, regions.LivenessWindow(intPtr(int(agents.MaxMaxIdle/time.Second))))
}

func TestIsAgentLiveFollowsTheIdleWindow(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	now := time.Now()
	seen := now.Add(-10 * time.Minute)

	r.False(regions.IsAgentLive(models.AgentStatusActive, &seen, nil, now), "10 min of silence without a window")
	r.True(regions.IsAgentLive(models.AgentStatusActive, &seen, intPtr(180), now), "under 5 x 3 min")
	r.False(regions.IsAgentLive(models.AgentStatusRevoked, &seen, intPtr(180), now), "revoked")
	r.False(regions.IsAgentLive(models.AgentStatusActive, nil, intPtr(180), now), "never seen")
}

type fakeLister struct {
	since   time.Time
	workers []*models.Worker
}

func (f *fakeLister) ListLiveWorkers(_ context.Context, since time.Time) ([]*models.Worker, error) {
	f.since = since

	return f.workers, nil
}

func TestLiveWorkersJudgesEachByItsWindow(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	now := time.Now()
	tenMinAgo := now.Add(-10 * time.Minute)
	oneMinAgo := now.Add(-time.Minute)

	lister := &fakeLister{workers: []*models.Worker{
		{Slug: "fresh", LastActiveAt: &oneMinAgo},
		{Slug: "silent", LastActiveAt: &tenMinAgo},
		{Slug: "idle-agent", LastActiveAt: &tenMinAgo, Parameters: &models.AgentParameters{MaxIdleSeconds: intPtr(180)}},
	}}

	live, err := regions.LiveWorkers(t.Context(), lister, now)
	r.NoError(err)
	r.Equal(now.Add(-regions.MaxLivenessWindow), lister.since, "reads back to the longest window")

	slugs := make([]string, 0, len(live))
	for _, worker := range live {
		slugs = append(slugs, worker.Slug)
	}

	r.Equal([]string{"fresh", "idle-agent"}, slugs)
}
