package badges

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// TestGenerateBadge_FollowsTheOrgMaintenancePolicy: badges apply the org's
// availability.exclude_maintenance (spec 2026-12-10-01). By default a day that
// failed only during planned maintenance renders blue and the availability text
// leaves those probes out; with the switch off both count as downtime again.
func TestGenerateBadge_FollowsTheOrgMaintenancePolicy(t *testing.T) {
	t.Parallel()

	for _, exclude := range []bool{true, false} {
		name := "excluded"
		if !exclude {
			name = "counted"
		}

		t.Run(name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			ctx, svc, org, check := setupBadgeResultsTest(t)

			if !exclude {
				r.NoError(svc.dbSvc.SetOrgParameter(
					ctx, org.UID, models.ParamKeyAvailabilityExcludeMaintenance, false, false))
			}

			today := time.Now().UTC().Truncate(24 * time.Hour)

			// Six healthy days, and three days ago a two-hour maintenance window
			// whose 120 probes all failed.
			for ago := 1; ago <= 6; ago++ {
				day := today.Add(-time.Duration(ago) * 24 * time.Hour)
				total, up := 1440, 1440
				maintTotal, maintUp := 0, 0

				if ago == 3 {
					up, maintTotal = 1320, 120
				}

				row := models.NewResult(org.UID, check.UID, models.ResultStatusUp, 0)
				row.PeriodType = models.PeriodTypeDay
				row.PeriodStart = day
				row.Status = nil
				row.Duration = nil
				row.TotalChecks = &total
				row.SuccessfulChecks = &up
				row.MaintenanceChecks = &maintTotal
				row.MaintenanceSuccessfulChecks = &maintUp
				r.NoError(svc.dbSvc.CreateResult(ctx, row))
			}

			// Today, raw probes: 15 up, then 5 failures during maintenance.
			for i := range 20 {
				status := models.ResultStatusUp
				if i >= 15 {
					status = models.ResultStatusDown
				}

				result := models.NewResult(org.UID, check.UID, status, 120)
				result.PeriodStart = time.Now().UTC().Add(-time.Duration(20-i) * time.Minute)
				result.Maintenance = i >= 15
				r.NoError(svc.dbSvc.CreateResult(ctx, result))
			}

			svg, err := svc.GenerateBadge(ctx, org.Slug, check.UID, "availability,uptime-bar",
				BadgeOptions{Period: "7d", Label: "api"})
			r.NoError(err)

			if exclude {
				r.Contains(svg, ColorBlue, "the maintenance day is blue")
				r.Contains(svg, ": maintenance")
				r.Contains(svg, ">100.00%<", "the text leaves the maintenance probes out")
			} else {
				r.NotContains(svg, ": maintenance")
				r.NotContains(svg, ">100.00%<", "maintenance failures count")
			}

			if dir := os.Getenv("SP_BADGE_PREVIEW_DIR"); dir != "" {
				r.NoError(os.WriteFile(filepath.Join(dir, "badge-"+name+".svg"), []byte(svg), 0o600))
			}
		})
	}
}
