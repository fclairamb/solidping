package uptimebar_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/uptimebar"
)

type paramReader struct {
	param *models.Parameter
	err   error
}

func (p paramReader) GetOrgParameter(_ context.Context, _, _ string) (*models.Parameter, error) {
	return p.param, p.err
}

var errBoom = errors.New("boom")

func paramWith(value any) paramReader {
	return paramReader{param: &models.Parameter{Value: models.ParameterValue(value)}}
}

func TestOrgPolicy(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		reader paramReader
		want   bool
	}{
		{name: "absent means on", reader: paramReader{}, want: true},
		{name: "explicit on", reader: paramWith(true), want: true},
		{name: "explicit off", reader: paramWith(false), want: false},
		{name: "not a boolean means on", reader: paramWith("x"), want: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			policy, err := uptimebar.OrgPolicy(t.Context(), tc.reader, "org")
			require.NoError(t, err)
			require.Equal(t, tc.want, policy.ExcludeMaintenance)
		})
	}

	_, err := uptimebar.OrgPolicy(t.Context(), paramReader{err: errBoom}, "org")
	require.Error(t, err)
}

func TestPolicyApplyAndClassify(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	upThreshold, degradedThreshold := uptimebar.DefaultThresholds()

	// 100 probes, 10 of them during maintenance and all 10 failed.
	stats := uptimebar.BucketStats{Up: 90, Total: 100, MaintUp: 0, MaintTotal: 10}

	raw := uptimebar.Policy{}
	pct, ok := raw.Pct(stats)
	r.True(ok)
	r.InDelta(90.0, pct, 1e-9)

	_, status := raw.Classify(stats, upThreshold, degradedThreshold)
	r.Equal(uptimebar.StatusDown, status)

	excl := uptimebar.ExcludingMaintenancePolicy()
	pct, ok = excl.Pct(stats)
	r.True(ok)
	r.InDelta(100.0, pct, 1e-9)

	effective, status := excl.Classify(stats, upThreshold, degradedThreshold)
	r.Equal(uptimebar.StatusMaintenance, status, "failed only during maintenance")
	r.Equal(90, effective.Total)

	// Apply is idempotent.
	r.Equal(excl.Apply(stats), excl.Apply(excl.Apply(stats)))

	checks, failures := stats.MaintenanceCounts()
	r.Equal(10, checks)
	r.Equal(10, failures)

	byCheck := map[string]uptimebar.BucketStats{"a": stats}
	r.Equal(90, excl.ApplyAll(byCheck)["a"].Total)

	lifted := uptimebar.FromCounts(models.AvailabilityCounts{Success: 9, Total: 10, MaintSuccess: 1, MaintTotal: 2})
	r.Equal(uptimebar.BucketStats{Up: 9, Total: 10, MaintUp: 1, MaintTotal: 2}, lifted)
}
