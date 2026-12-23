package watchdog_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/entitlements"
	"github.com/fclairamb/solidping/server/internal/watchdog"
)

// markStale moves a check to the stale status the way the freshness sweep's
// guarded update does.
func (e *testEnv) markStale(t *testing.T, checkUID string) {
	t.Helper()

	check, err := e.db.GetCheck(t.Context(), e.org.UID, checkUID)
	require.NoError(t, err)

	changed, err := e.db.MarkCheckStale(t.Context(), checkUID, check.Status,
		time.Now().Add(time.Hour), time.Now())
	require.NoError(t, err)
	require.True(t, changed)
}

// The stale-checks detector reports stale checks whose region is ALIVE — a
// platform bug only the operator can fix — and stays silent about the ones a
// dark region already explains, so one outage is never reported twice (spec
// 2026-09-25-02 §6).
func TestStaleChecksDetector_ReportsOnlyChecksOutsideDarkRegions(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	env := newTestEnv(t)

	realNow := time.Now()

	env.registerLiveWorker(t, "w-healthy", "healthy")

	// Stale in a live region: the scheduler/lease/rate-limit bug class.
	stuck := env.createCheck(t, []string{"healthy"})
	env.setJobScheduledAt(t, stuck.UID, realNow.Add(time.Hour))
	env.markStale(t, stuck.UID)

	// Stale in a dark region: explained by the dark-region detector.
	for range 6 {
		dead := env.createCheck(t, []string{"eu2"})
		env.setJobScheduledAt(t, dead.UID, realNow.Add(-3*time.Hour))
		env.markStale(t, dead.UID)
	}

	// Multi-region, one of them alive: still a platform bug.
	mixed := env.createCheck(t, []string{"eu2", "healthy"})
	env.markStale(t, mixed.UID)

	// A healthy, fresh check is never mentioned.
	env.createCheck(t, []string{"healthy"})

	report := env.watchdog.Evaluate(t.Context(), enabledConfig())
	r.Empty(report.Failed)

	r.NotNil(findAnomaly(report.Anomalies, watchdog.DetectorDarkRegion), "positive control: eu2 is dark")

	stale := findAnomaly(report.Anomalies, watchdog.DetectorStaleChecks)
	r.NotNil(stale)
	r.Equal(watchdog.SubjectStaleChecks, stale.Subject)
	r.Equal(2, stale.Count, "the six checks in the dark region are the dark-region detector's to report")
	r.Equal(2, report.StaleChecks)
	r.Equal(watchdog.SeverityWarning, stale.Severity)
	r.Contains(stale.Detail, "acme/")
}

// With no stale check, or only stale checks a dark region explains, the
// detector reports nothing.
func TestStaleChecksDetector_SilentWhenEverythingIsExplained(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	env := newTestEnv(t)

	realNow := time.Now()

	for range 6 {
		dead := env.createCheck(t, []string{"eu2"})
		env.setJobScheduledAt(t, dead.UID, realNow.Add(-3*time.Hour))
		env.markStale(t, dead.UID)
	}

	report := env.watchdog.Evaluate(t.Context(), enabledConfig())
	r.Empty(report.Failed)
	r.Nil(findAnomaly(report.Anomalies, watchdog.DetectorStaleChecks))
	r.Zero(report.StaleChecks)

	check, err := env.db.GetCheck(t.Context(), env.org.UID, env.mustFirstCheck(t))
	r.NoError(err)
	r.Equal(models.CheckStatusStale, check.Status, "positive control: the checks really are stale")
}

func (e *testEnv) mustFirstCheck(t *testing.T) string {
	t.Helper()

	list, _, err := e.db.ListChecks(t.Context(), e.org.UID, &models.ListChecksFilter{})
	require.NoError(t, err)
	require.NotEmpty(t, list)

	return list[0].UID
}

// insertOrgAgentSeen writes an active org agent bound to region, last seen at
// seenAt, with the idle window it declared (nil: none).
func (e *testEnv) insertOrgAgentSeen(t *testing.T, region string, seenAt time.Time, maxIdleSeconds *int) {
	t.Helper()

	agent := models.NewAgent(e.org.UID, region, "phone", "", "age1test", "fp")
	agent.Ed25519PublicKey = "ed-" + agent.UID
	agent.LastSeenAt = &seenAt
	agent.Parameters = &models.AgentParameters{MaxIdleSeconds: maxIdleSeconds}

	_, err := e.db.DB().NewInsert().Model(agent).Exec(t.Context())
	require.NoError(t, err)
}

// A private region served only by an agent that declared a sleep window, and
// silent for less than that window, explains its stale checks: the agent is
// asleep as announced, not stuck (issue #1395). An agent that just came back
// from such a sleep explains them too: it is awake, but was not while the check
// went silent. The reported rows are the positive controls: an agent that
// checked in a minute ago and declared no window, or whose check has been silent
// for longer than its window allows (5 x 600 s), is still a platform bug.
func TestStaleChecksDetector_AgentAsleepWithinItsIdleWindow(t *testing.T) {
	t.Parallel()

	tenMinutes := 600

	tests := []struct {
		name           string
		silentFor      time.Duration
		checkSilentFor time.Duration
		maxIdleSeconds *int
		wantReported   bool
		wantDark       bool
	}{
		{name: "asleep within its 600s window", silentFor: 7 * time.Minute, maxIdleSeconds: &tenMinutes},
		{
			name: "just back within its 600s window", silentFor: time.Minute, checkSilentFor: 26 * time.Minute,
			maxIdleSeconds: &tenMinutes,
		},
		{
			name: "awake, check silent past the 600s window", silentFor: time.Minute, checkSilentFor: time.Hour,
			maxIdleSeconds: &tenMinutes, wantReported: true,
		},
		{
			name: "awake without a window", silentFor: time.Minute, checkSilentFor: 26 * time.Minute,
			wantReported: true,
		},
		{name: "silent past its liveness window", silentFor: time.Hour, maxIdleSeconds: &tenMinutes, wantDark: true},
		{name: "silent without a window", silentFor: 7 * time.Minute, wantDark: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			env := newTestEnv(t)

			env.insertOrgAgentSeen(t, privateX, time.Now().Add(-tt.silentFor), tt.maxIdleSeconds)

			checkUID := env.createOrgCheck(t, env.org.Slug, []string{privateX})
			env.setJobScheduledAt(t, checkUID, time.Now().Add(-5*time.Minute))

			_, err := env.db.TouchCheckLastResult(t.Context(), checkUID, time.Now().Add(-tt.checkSilentFor))
			r.NoError(err)

			env.markStale(t, checkUID)

			report := env.watchdog.Evaluate(t.Context(), enabledConfig())
			r.Empty(report.Failed)

			stale := findAnomaly(report.Anomalies, watchdog.DetectorStaleChecks)
			if tt.wantReported {
				r.NotNil(stale)
				r.Equal(1, stale.Count)
				r.Contains(stale.Detail, "acme/")
			} else {
				r.Nil(stale, "the check's silence is explained")
				r.Zero(report.StaleChecks)
			}

			if !tt.wantDark {
				r.Nil(findAnomaly(report.Anomalies, watchdog.DetectorDarkRegion),
					"a region with a live agent is not dark")
			}
		})
	}
}

// fakeCheckRates answers the same check rate for every org.
type fakeCheckRates struct {
	rate entitlements.ChecksPerMinute
	err  error
}

func (f fakeCheckRates) ChecksPerMinuteStatus(context.Context, string) (entitlements.ChecksPerMinute, error) {
	return f.rate, f.err
}

// The anomaly names the per-org rate cap when it skipped runs of a stale
// check's org today, and only then. A failed read never costs the anomaly.
func TestStaleChecksDetector_NamesTheRateLimit(t *testing.T) {
	t.Parallel()

	const line = "- org acme is rate limited: 42 runs skipped today (UTC), 7.1 checks/min scheduled for a cap of 10"

	tests := []struct {
		name  string
		rates watchdog.CheckRateReporter
		want  bool
	}{
		{"skips today", fakeCheckRates{rate: entitlements.ChecksPerMinute{
			Demand: 7.1, Limit: entitlements.Int(10), SkippedToday: 42,
		}}, true},
		{"no skip", fakeCheckRates{rate: entitlements.ChecksPerMinute{
			Demand: 7.1, Limit: entitlements.Int(10),
		}}, false},
		{"read failure", fakeCheckRates{err: context.DeadlineExceeded}, false},
		{"not wired", nil, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			env := newTestEnv(t)
			env.watchdog.SetCheckRates(tt.rates)
			env.registerLiveWorker(t, "w-healthy", "healthy")

			// Two stale checks of one org: one line for the org.
			for range 2 {
				stuck := env.createCheck(t, []string{"healthy"})
				env.setJobScheduledAt(t, stuck.UID, time.Now().Add(time.Hour))
				env.markStale(t, stuck.UID)
			}

			report := env.watchdog.Evaluate(t.Context(), enabledConfig())
			r.Empty(report.Failed)

			stale := findAnomaly(report.Anomalies, watchdog.DetectorStaleChecks)
			r.NotNil(stale)
			r.Equal(2, stale.Count)

			if tt.want {
				r.Equal(1, strings.Count(stale.Detail, line), stale.Detail)
			} else {
				r.NotContains(stale.Detail, "rate limited")
			}
		})
	}
}
