package checkjobsvc_test

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkworker/checkjobsvc"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/prommetrics"
	"github.com/fclairamb/solidping/server/internal/utils/timeutils"
)

// TestObserveAgentRelease checks the lost-lease line of the agent path: one
// agent-specific line naming the agent and how late the result was, never
// the worker-path advice to raise SP_CHECKERS_LEASE_MARGIN.
func TestObserveAgentRelease(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	region := "@acme-agent-lease-test"
	job := &models.CheckJob{
		UID: "job-1", CheckUID: "check-1",
		Period: timeutils.Duration(30 * time.Second),
		Config: models.JSONMap{"timeout": "10s"},
	}
	t.Run("lost lease", func(t *testing.T) {
		t.Parallel()

		execStart := time.Now().Add(-2 * time.Minute)
		before := testutil.ToFloat64(prommetrics.CheckLeaseLost.WithLabelValues(region))
		logs := &bytes.Buffer{}
		err := fmt.Errorf("failed to release lease: %w", checkjobsvc.ErrJobClaimedByAnother)

		checkjobsvc.ObserveAgentRelease(ctx, slog.New(slog.NewTextHandler(logs, nil)), job, region,
			checkjobsvc.AgentRelease{AgentUID: "agent-1", ExecStart: &execStart, Duration: 3 * time.Second}, err)

		out := logs.String()
		require.Contains(t, out, "level=WARN")
		require.Contains(t, out, "Agent result arrived after its lease expired")
		require.NotContains(t, out, "SP_CHECKERS_LEASE_MARGIN")
		require.Contains(t, out, "agent_uid=agent-1")
		require.Contains(t, out, "check_uid=check-1")
		require.Contains(t, out, "region="+region)
		// The subtests run in parallel, so only bounds and the difference of
		// the two timings (the reported duration) are stable.
		since := logDuration(t, out, "since_exec_start")
		delay := logDuration(t, out, "result_delay")
		require.GreaterOrEqual(t, since, 2*time.Minute)
		require.Equal(t, 3*time.Second, since-delay)
		require.Contains(t, out, "timeout=10s")
		require.InDelta(t, 1.0, testutil.ToFloat64(prommetrics.CheckLeaseLost.WithLabelValues(region))-before, 0)
	})

	t.Run("no exec start", func(t *testing.T) {
		t.Parallel()

		logs := &bytes.Buffer{}
		checkjobsvc.ObserveAgentRelease(ctx, slog.New(slog.NewTextHandler(logs, nil)), job, region+"-old",
			checkjobsvc.AgentRelease{AgentUID: "agent-2"}, checkjobsvc.ErrJobClaimedByAnother)

		require.Contains(t, logs.String(), "agent_uid=agent-2")
		require.NotContains(t, logs.String(), "result_delay=")
	})

	t.Run("released", func(t *testing.T) {
		t.Parallel()

		logs := &bytes.Buffer{}
		checkjobsvc.ObserveAgentRelease(ctx, slog.New(slog.NewTextHandler(logs, nil)), job, region+"-ok",
			checkjobsvc.AgentRelease{AgentUID: "agent-3"}, nil)

		require.Empty(t, logs.String())
	})
}

// logDuration returns the duration attribute key of a text log line.
func logDuration(t *testing.T, line, key string) time.Duration {
	t.Helper()

	match := regexp.MustCompile(`\b` + key + `=(\S+)`).FindStringSubmatch(line)
	require.Len(t, match, 2, "no %s in %q", key, line)

	value, err := time.ParseDuration(match[1])
	require.NoError(t, err)

	return value
}
