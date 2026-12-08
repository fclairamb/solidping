package statuspages

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/uptimebar"
)

// maintenanceFixture is three days: one that failed only during maintenance,
// one measured only during maintenance, and a healthy one.
func maintenanceFixture(todayUTC time.Time) map[time.Time]uptimebar.BucketStats {
	return map[time.Time]uptimebar.BucketStats{
		// 100 probes, the 20 failures all inside the window.
		todayUTC.AddDate(0, 0, -2): {Up: 80, Total: 100, MaintUp: 0, MaintTotal: 20},
		// Every probe of the day ran during maintenance.
		todayUTC.AddDate(0, 0, -1): {Up: 10, Total: 50, MaintUp: 10, MaintTotal: 50},
		todayUTC:                   {Up: 100, Total: 100},
	}
}

// TestBuildAvailabilityData_ExcludesMaintenance pins spec 2026-12-08-06 on a
// page that leaves maintenance out of its availability (the default): planned
// failures render "maintenance", never amber or red, and leave the overall
// percentage untouched.
func TestBuildAvailabilityData_ExcludesMaintenance(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	now := time.Now().UTC()
	todayUTC := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)

	out := buildAvailabilityData(maintenanceFixture(todayUTC), nil, todayUTC, 3, true, false,
		models.DefaultAvailabilityThresholdUp, models.DefaultAvailabilityThresholdDegraded, true)
	r.Len(out.DailyAvailability, 3)

	failedInWindow := out.DailyAvailability[0]
	r.Equal(statusMaintenance, failedInWindow.Status)
	r.InDelta(100.0, failedInWindow.AvailabilityPct, 0.001, "the remaining 80 probes were all up")

	onlyWindow := out.DailyAvailability[1]
	r.Equal(statusMaintenance, onlyWindow.Status, "measured only in maintenance is not no data")

	r.Equal(statusUp, out.DailyAvailability[2].Status)

	r.NotNil(out.OverallAvailabilityPct)
	r.InDelta(100.0, *out.OverallAvailabilityPct, 0.001)
}

// TestBuildAvailabilityData_CountsMaintenanceWhenAsked is the positive
// control: the same buckets on a page that opted out keep the raw numbers.
func TestBuildAvailabilityData_CountsMaintenanceWhenAsked(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	now := time.Now().UTC()
	todayUTC := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)

	out := buildAvailabilityData(maintenanceFixture(todayUTC), nil, todayUTC, 3, true, false,
		models.DefaultAvailabilityThresholdUp, models.DefaultAvailabilityThresholdDegraded, false)

	r.Equal(statusDownValue, out.DailyAvailability[0].Status)
	r.InDelta(80.0, out.DailyAvailability[0].AvailabilityPct, 0.001)
	r.Equal(statusDownValue, out.DailyAvailability[1].Status)

	r.NotNil(out.OverallAvailabilityPct)
	r.InDelta(190.0/250.0*100, *out.OverallAvailabilityPct, 0.001)
}

// TestBuildResponseTimeData_ExcludesMaintenance covers the strip under the
// response-time chart: a probe that failed during maintenance is a
// maintenance slot, and the counts it carries leave that probe out.
func TestBuildResponseTimeData_ExcludesMaintenance(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	down := int(models.ResultStatusDown)
	duration := float32(120)
	failed := &models.Result{
		PeriodType:  models.PeriodTypeRaw,
		PeriodStart: time.Now().UTC().Truncate(time.Minute),
		Status:      &down,
		Duration:    &duration,
		Maintenance: true,
	}

	excluded := buildResponseTimeData([]*models.Result{failed}, 99.9, 99.0, true)
	r.Len(excluded, 1)
	r.Equal(statusMaintenance, excluded[0].AvailabilityStatus)
	r.Zero(excluded[0].TotalChecks)
	r.Equal(1, excluded[0].MaintenanceChecks)
	r.Equal(1, excluded[0].MaintenanceFailures)
	r.Nil(excluded[0].AvailabilityPct)

	counted := buildResponseTimeData([]*models.Result{failed}, 99.9, 99.0, false)
	r.Equal(statusDegraded, counted[0].AvailabilityStatus, "one failed sample never renders down")
	r.Equal(1, counted[0].TotalChecks)
	r.Zero(counted[0].MaintenanceChecks)
}

// TestAvailabilitySettings_ExcludeMaintenanceDefaultsOn pins the default.
func TestAvailabilitySettings_ExcludeMaintenanceDefaultsOn(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	off := false

	r.True(models.StatusPageSettings{}.EffectiveExcludeMaintenance())
	r.True(models.StatusPageSettings{Availability: &models.AvailabilitySettings{}}.EffectiveExcludeMaintenance())
	r.False(models.StatusPageSettings{
		Availability: &models.AvailabilitySettings{ExcludeMaintenance: &off},
	}.EffectiveExcludeMaintenance())
}
