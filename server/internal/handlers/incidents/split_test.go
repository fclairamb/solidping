package incidents_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/utils/timeutils"
)

// A split: a check that needs every region to fail, whose regions disagree.
// Read one by one, its results used to flip the status on every report and to
// keep an open incident from ever resolving.

// splitChecks are the settings that need every region to fail.
func splitChecks(t *testing.T, w *quorumWorld) map[string]*quorumCheck {
	t.Helper()

	return map[string]*quorumCheck{
		"two regions, default": w.newCheck(t, "split-two", []string{"a", "b"}, nil),
		"three regions, all":   w.newCheck(t, "split-three", []string{"a", "b", "c"}, strPtr("all")),
	}
}

// scenarioSplitStatusIsStable: `validating` for the confirmation period, one
// steady `warning` after it, never an incident, then `up` once they agree.
func scenarioSplitStatusIsStable(t *testing.T, w *quorumWorld) {
	t.Helper()

	// Real clocks have nanoseconds, the databases store microseconds.
	w.clk.Advance(123456789 * time.Nanosecond)

	for name, c := range splitChecks(t, w) {
		r := require.New(t)
		c.round(t, up("a"), up("b"), up("c"))

		since := w.clk.Now()

		for w.clk.Now().Before(since.Add(10 * time.Minute)) {
			for _, rd := range []reading{down("a"), up("b"), up("c")} {
				want := models.CheckStatusValidating
				if w.clk.Now().Sub(since) >= quorumConfirmation {
					want = models.CheckStatusWarning
				}

				c.submit(t, rd.region, rd.status)
				r.Equal(want, c.status(t), "%s: %s after %s", name, rd.region, w.clk.Now().Sub(since))
				w.clk.Advance(quorumStep)
			}
		}

		check := c.reload(t)
		r.Equal(since.Add(quorumConfirmation).Unix(), check.StatusChangedAt.Unix(),
			"%s: the change time does not move with each result", name)
		r.Greater(check.StatusStreak, 40, name)
		r.Zero(c.incidentCount(t), "%s: one failing region opens nothing", name)

		c.submit(t, "a", models.ResultStatusUp)
		r.Equal(models.CheckStatusUp, c.status(t), name)
	}
}

// scenarioSplitResolvesIncident: after a full outage, the incident resolves
// once one region has passed for the recovery period, and does not reopen
// while the other keeps failing. Both failing again opens after confirmation.
func scenarioSplitResolvesIncident(t *testing.T, w *quorumWorld) {
	t.Helper()

	for name, c := range splitChecks(t, w) {
		r := require.New(t)

		for range 6 {
			c.round(t, down("a"), down("b"), down("c"))
		}

		r.NotNil(c.incident(t), "%s: a full outage opens", name)
		failures := c.incident(t).FailureCount

		recovering := w.clk.Now()

		for w.clk.Now().Before(recovering.Add(quorumRecovery)) {
			c.round(t, up("b"))
			r.NotNil(c.incident(t), "%s: inside the recovery period", name)
			r.Equal(models.CheckStatusWarning, c.status(t), name)
			c.round(t, down("a"), up("c"))
		}

		r.Equal(failures, c.incident(t).FailureCount, "%s: a split adds no failure", name)
		c.submit(t, "b", models.ResultStatusUp)
		r.Nil(c.incident(t), "%s: resolved after the recovery period", name)

		for range 20 {
			c.round(t, down("a"), up("b"), up("c"))
		}

		r.Nil(c.incident(t), name)
		r.Equal(models.CheckStatusWarning, c.status(t), name)
		r.Equal(1, c.incidentCount(t), name)

		// The rest fails too: the confirmation period applies again.
		outage := w.clk.Now()

		for c.incident(t) == nil {
			r.Less(w.clk.Now().Sub(outage), 10*time.Minute, "%s: never reopened", name)
			c.round(t, down("b"), down("c"), down("a"))
		}

		r.GreaterOrEqual(w.clk.Now().Sub(outage), quorumConfirmation, name)
	}
}

// scenarioSplitWithoutConfirmation: with both periods at 0, one failing region
// used to open and resolve an incident on every round.
func scenarioSplitWithoutConfirmation(t *testing.T, w *quorumWorld) {
	t.Helper()

	r := require.New(t)
	c := w.newCheck(t, "split-zero", []string{"a", "b"}, nil)
	c.snapshot.ConfirmationPeriodSeconds = 0
	c.snapshot.RecoveryPeriodSeconds = 0
	c.round(t, up("a"), up("b"))

	for range 20 {
		c.round(t, down("a"))
		r.Equal(models.CheckStatusWarning, c.status(t))
		c.round(t, up("b"))
		r.Equal(models.CheckStatusWarning, c.status(t))
	}

	r.Zero(c.incidentCount(t))

	c.submit(t, "b", models.ResultStatusDown)
	r.Equal(models.CheckStatusDown, c.status(t))
	r.NotNil(c.incident(t), "the second region confirms the outage at once")
}

func TestSplitStatusIsStable(t *testing.T) {
	t.Parallel()
	scenarioSplitStatusIsStable(t, newSQLiteQuorumWorld(t))
}

func TestSplitResolvesIncident(t *testing.T) {
	t.Parallel()
	scenarioSplitResolvesIncident(t, newSQLiteQuorumWorld(t))
}

func TestSplitWithoutConfirmation(t *testing.T) {
	t.Parallel()
	scenarioSplitWithoutConfirmation(t, newSQLiteQuorumWorld(t))
}

// TestSplitOpeningTimes pins how long a full outage takes to open an incident
// on a two-region check, including when the second region goes silent instead
// of reporting the failure.
func TestSplitOpeningTimes(t *testing.T) {
	t.Parallel()

	const minute = time.Minute

	tests := []struct {
		name         string
		confirmation time.Duration
		period       time.Duration
		silent       bool
		want         time.Duration
	}{
		{name: "no confirmation", period: minute, want: 30 * time.Second},
		{name: "no confirmation, silent", period: minute, silent: true, want: minute},
		{name: "no confirmation, 5m period", period: 5 * minute, want: 150 * time.Second},
		{name: "60s", confirmation: minute, period: minute, want: minute},
		{name: "60s, silent", confirmation: minute, period: minute, silent: true, want: minute},
		{name: "120s", confirmation: 2 * minute, period: minute, want: 2 * minute},
		{name: "120s, silent", confirmation: 2 * minute, period: minute, silent: true, want: 2 * minute},
		{name: "120s, 5m period", confirmation: 2 * minute, period: 5 * minute, want: 150 * time.Second},
		{name: "120s, 5m, silent", confirmation: 2 * minute, period: 5 * minute, silent: true, want: 5 * minute},
		{name: "300s, silent", confirmation: 5 * minute, period: minute, silent: true, want: 5 * minute},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			w := newSQLiteQuorumWorld(t)
			c := w.newCheck(t, "opening", []string{"a", "b"}, nil)
			c.snapshot.Period = timeutils.Duration(tt.period)
			c.snapshot.ConfirmationPeriodSeconds = int(tt.confirmation / time.Second)

			for range 2 {
				for _, region := range []string{"a", "b"} {
					c.submit(t, region, models.ResultStatusUp)
					w.clk.Advance(tt.period / 2)
				}
			}

			start := w.clk.Now()

			for i := 0; ; i++ {
				require.Less(t, i, 50, "the incident never opened")

				region := []string{"a", "b"}[i%2]
				if region == "a" || !tt.silent {
					c.submit(t, region, models.ResultStatusDown)
				}

				if c.incident(t) != nil {
					break
				}

				w.clk.Advance(tt.period / 2)
			}

			require.Equal(t, tt.want, w.clk.Now().Sub(start))
		})
	}
}

// TestSplitWarningDoesNotConfirm: a checker warning is a passing region, so
// the failing one alone never confirms an outage.
func TestSplitWarningDoesNotConfirm(t *testing.T) {
	t.Parallel()

	w := newSQLiteQuorumWorld(t)
	c := w.newCheck(t, "split-warning", []string{"a", "b"}, nil)

	for range 20 {
		c.round(t, down("a"), reading{region: "b", status: models.ResultStatusWarning})
	}

	require.Zero(t, c.incidentCount(t))
	require.Equal(t, models.CheckStatusWarning, c.status(t))
}

// TestSplitParentHoldsChild: when an outage reaches the regions of a parent
// one after the other, the first failing region already makes it `validating`,
// so a dependent check that confirms faster still waits for it.
func TestSplitParentHoldsChild(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	w := newSQLiteQuorumWorld(t)
	parent := w.newCheck(t, "parent", []string{"a", "b"}, nil)
	child := w.newCheck(t, "child", nil, nil)
	child.snapshot.ConfirmationPeriodSeconds = 0

	r.NoError(w.dbSvc.CreateCheckDependency(t.Context(), models.NewCheckDependency(
		w.org.UID, parent.snapshot.UID, child.snapshot.UID, models.CheckDependencyKindHard, nil)))

	parent.round(t, up("a"), up("b"), down("a"))
	r.Equal(models.CheckStatusValidating, parent.status(t))

	child.submit(t, "", models.ResultStatusDown)
	r.Nil(child.incident(t), "the child waits for its validating parent")
}
