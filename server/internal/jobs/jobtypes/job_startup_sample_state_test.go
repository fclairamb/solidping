package jobtypes

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/regions"
)

// A normal-mode first boot marks its seeds as pending samples; the test and
// demo seeds stay ordinary checks (spec 2026-12-16-21).
//
//nolint:paralleltest // sets SP_RUN_MODE
func TestStartup_SeedSampleState(t *testing.T) {
	for _, tc := range []struct {
		runMode string
		want    *string
	}{
		{runMode: "", want: new(models.SampleStatePending)},
		{runMode: "test", want: nil},
		{runMode: "demo", want: nil},
	} {
		t.Run("mode="+tc.runMode, func(t *testing.T) {
			r := require.New(t)
			ctx := t.Context()

			dbSvc, jctx, _ := seedWorld(t, config.NodeRoleAll)
			t.Setenv("SP_RUN_MODE", tc.runMode)

			run := &StartupJobRun{capabilityReport: reportOf([]string{regions.CapabilityIPv4, regions.CapabilityICMP})}
			r.NoError(run.Run(ctx, jctx))

			org, err := dbSvc.GetOrganizationBySlug(ctx, "default")
			r.NoError(err)

			checks, _, err := dbSvc.ListChecks(ctx, org.UID, &models.ListChecksFilter{Internal: new("all")})
			r.NoError(err)
			r.NotEmpty(checks)

			for _, check := range checks {
				r.Equal(tc.want, check.SampleState, "check %s", *check.Slug)
			}
		})
	}
}
