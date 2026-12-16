package jobtypes

import (
	"bytes"
	"context"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkicmp"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
	"github.com/fclairamb/solidping/server/internal/regions"
)

const icmpSeedSlug = "icmp-solidping"

// seedWorld is a fresh install in the default run mode whose process has the
// given node role, with its log captured.
func seedWorld(t *testing.T, role string) (*sqlite.Service, *jobdef.JobContext, *bytes.Buffer) {
	t.Helper()
	t.Setenv("SP_RUN_MODE", "")

	dbSvc, jctx := startupWorld(t)

	logs := &bytes.Buffer{}
	jctx.Logger = slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelInfo}))
	jctx.AppConfig = &config.Config{Node: config.NodeConfig{Role: role}}

	return dbSvc, jctx, logs
}

func reportOf(capabilities []string) func(context.Context) []string {
	return func(context.Context) []string { return capabilities }
}

// seededSlugs runs the first boot and returns the slugs of the default org's
// checks, after asserting samples.loaded is set.
func seededSlugs(t *testing.T, dbSvc *sqlite.Service, jctx *jobdef.JobContext, run *StartupJobRun) map[string]bool {
	t.Helper()
	r := require.New(t)
	ctx := t.Context()

	r.NoError(run.Run(ctx, jctx))

	org, err := dbSvc.GetOrganizationBySlug(ctx, "default")
	r.NoError(err)

	param, err := dbSvc.GetOrgParameter(ctx, org.UID, "samples.loaded")
	r.NoError(err)
	r.NotNil(param, "a skipped seed must not make the next boot retry")
	r.Equal(true, param.Value["value"])

	checks, _, err := dbSvc.ListChecks(ctx, org.UID, nil)
	r.NoError(err)

	slugs := make(map[string]bool, len(checks))
	for _, check := range checks {
		slugs[*check.Slug] = true
	}

	return slugs
}

//nolint:paralleltest // sets SP_RUN_MODE
func TestStartup_SeedSkipsICMPWithoutTheCapability(t *testing.T) {
	r := require.New(t)
	dbSvc, jctx, logs := seedWorld(t, config.NodeRoleAll)

	slugs := seededSlugs(t, dbSvc, jctx, &StartupJobRun{
		capabilityReport: reportOf([]string{regions.CapabilityIPv4}),
	})

	r.False(slugs[icmpSeedSlug], "the ping seed needs an ICMP socket this server lacks")
	r.Len(slugs, 9, "every other seed is created")
	r.True(slugs["http-solidping"])

	out := logs.String()
	r.Contains(out, "slug="+icmpSeedSlug)
	r.Contains(out, "missing_capability=icmp")
	r.Contains(out, checkicmp.DocsURL)
	r.Contains(out, "net.ipv4.ping_group_range")
}

//nolint:paralleltest // sets SP_RUN_MODE
func TestStartup_SeedCreatesICMPWhenRunnable(t *testing.T) {
	for name, tc := range map[string]struct {
		role   string
		report []string
	}{
		"report with icmp":    {role: config.NodeRoleAll, report: []string{regions.CapabilityIPv4, regions.CapabilityICMP}},
		"unknown report":      {role: config.NodeRoleAll, report: nil},
		"node runs no checks": {role: config.NodeRoleAPI, report: []string{regions.CapabilityIPv4}},
	} {
		t.Run(name, func(t *testing.T) {
			dbSvc, jctx, logs := seedWorld(t, tc.role)

			slugs := seededSlugs(t, dbSvc, jctx, &StartupJobRun{capabilityReport: reportOf(tc.report)})

			require.True(t, slugs[icmpSeedSlug])
			require.Len(t, slugs, 10)
			require.NotContains(t, logs.String(), "missing_capability")
		})
	}
}

// The real report is read when none is injected; whatever this host can do,
// the boot succeeds and marks the samples loaded.
//
//nolint:paralleltest // sets SP_RUN_MODE
func TestStartup_SeedReadsTheLiveReport(t *testing.T) {
	dbSvc, jctx, _ := seedWorld(t, config.NodeRoleAll)

	slugs := seededSlugs(t, dbSvc, jctx, &StartupJobRun{})
	require.GreaterOrEqual(t, len(slugs), 9)
}

// Test and Demo seed everything they are given, whatever the report says.
//
//nolint:paralleltest // sets SP_RUN_MODE
func TestStartup_TestModeSeedIgnoresTheReport(t *testing.T) {
	dbSvc, jctx, _ := seedWorld(t, config.NodeRoleAll)
	t.Setenv("SP_RUN_MODE", "test")

	run := &StartupJobRun{capabilityReport: func(context.Context) []string {
		t.Fatal("the test seed must not read the capability report")

		return nil
	}}

	require.NoError(t, run.Run(t.Context(), jctx))

	org, err := dbSvc.GetOrganizationBySlug(t.Context(), "default")
	require.NoError(t, err)

	checks, _, err := dbSvc.ListChecks(t.Context(), org.UID, nil)
	require.NoError(t, err)
	require.NotEmpty(t, checks)
}
