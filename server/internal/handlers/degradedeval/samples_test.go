package degradedeval_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// writeFailures stores failing probes without the per-probe incident path, so
// only the degraded evaluation decides.
func (s *evalSetup) writeFailures(t *testing.T, count int) {
	t.Helper()

	for range count {
		result := models.NewResult(s.org.UID, s.check.UID, models.ResultStatusDown, 0)
		result.PeriodStart = s.clk.Now()
		require.NoError(t, s.dbSvc.CreateResult(t.Context(), result))
		s.clk.Advance(testPeriod)
	}
}

// A pending first-boot sample gets no degraded incident (spec 2026-12-16-21);
// the same probes on an ordinary check do.
func TestPendingSampleGetsNoDegradedIncident(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name  string
		state *string
		want  int
	}{
		{name: "pending sample", state: new(models.SampleStatePending), want: 0},
		{name: "ordinary check", state: nil, want: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			s := newEvalSetup(t, func(c *models.Check) { c.SampleState = tc.state })
			s.writeFailures(t, 10)
			s.evaluate(t)

			require.Len(t, s.incidentsOfKind(t, models.IncidentKindDegraded), tc.want)
		})
	}
}
