package uptimereport

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/i18n"
)

// addMaintenanceDay writes a day rollup of 1440 probes in which a two-hour
// maintenance window (120 probes) failed entirely, the rest being up.
func (e *builderEnv) addMaintenanceDay(t *testing.T, check *models.Check, day time.Time) {
	t.Helper()

	start := day.UTC().Truncate(24 * time.Hour)
	end := start.Add(24 * time.Hour)
	total, up := 1440, 1320
	maintTotal, maintUp := 120, 0
	durAvg := float32(150)

	require.NoError(t, e.db.CreateResult(e.ctx, &models.Result{
		UID:                         check.UID[:8] + "-maint",
		OrganizationUID:             e.org.UID,
		CheckUID:                    check.UID,
		PeriodType:                  models.PeriodTypeDay,
		PeriodStart:                 start,
		PeriodEnd:                   &end,
		TotalChecks:                 &total,
		SuccessfulChecks:            &up,
		MaintenanceChecks:           &maintTotal,
		MaintenanceSuccessfulChecks: &maintUp,
		DurationAvg:                 &durAvg,
		CreatedAt:                   time.Now(),
	}))
}

// TestBuilderFollowsTheOrgMaintenancePolicy: the uptime report applies the
// org's availability.exclude_maintenance (spec 2026-12-10-01). By default a day
// that failed only during planned maintenance is blue and leaves the headline at
// 100%; with the switch off it is counted as downtime again.
func TestBuilderFollowsTheOrgMaintenancePolicy(t *testing.T) {
	t.Parallel()

	for _, exclude := range []bool{true, false} {
		name := "excluded"
		if !exclude {
			name = "counted"
		}

		t.Run(name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			env := newBuilderEnv(t)
			now := testNow()
			window := currentMonth(now)

			if !exclude {
				r.NoError(env.db.SetOrgParameter(
					env.ctx, env.org.UID, models.ParamKeyAvailabilityExcludeMaintenance, false, false))
			}

			api := env.createCheck(t, "api")
			website := env.createCheck(t, "website")

			for day := window.Start; day.Before(now.Truncate(24 * time.Hour)); day = day.Add(24 * time.Hour) {
				if day.Equal(window.Start.Add(24 * time.Hour)) {
					env.addMaintenanceDay(t, api, day)
				} else {
					env.addDayRollup(t, api, day, 1440, 1440, 150, 80, 400)
				}

				env.addDayRollup(t, website, day, 1440, 1440, 120, 60, 300)
			}

			data, err := env.builder.Build(env.ctx, env.org, monthlySchedule(env.org.UID), window, now)
			r.NoError(err)

			out := data.In(i18n.English)

			var apiRow *CheckRow

			for i := range out.Checks {
				if out.Checks[i].Name == "api" {
					apiRow = &out.Checks[i]
				}
			}

			r.NotNil(apiRow)

			hasBlue := false

			for _, cell := range apiRow.Days {
				hasBlue = hasBlue || cell.Color == dayMaintenanceColor
			}

			if exclude {
				r.Equal("100.000%", apiRow.AvailabilityPct)
				r.True(hasBlue, "the maintenance day is blue")
				r.True(out.ShowMaintenanceNote)
			} else {
				r.NotEqual("100.000%", apiRow.AvailabilityPct)
				r.False(hasBlue)
				r.False(out.ShowMaintenanceNote)
			}

			if dir := os.Getenv("SP_REPORT_PREVIEW_DIR"); dir != "" {
				html, _ := renderReport(t, out)
				r.NoError(os.WriteFile(filepath.Join(dir, "report-"+name+".html"), []byte(html), 0o600))
			}
		})
	}
}
