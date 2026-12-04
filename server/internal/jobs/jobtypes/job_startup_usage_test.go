package jobtypes

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
	"github.com/fclairamb/solidping/server/internal/usage"
)

func countUsageJobs(t *testing.T, jctx *jobdef.JobContext) int {
	t.Helper()

	n, err := jctx.DB.NewSelect().TableExpr("jobs").
		Where("type = ?", string(jobdef.JobTypeUsage)).
		Where("deleted_at IS NULL").
		Count(t.Context())
	require.NoError(t, err)

	return n
}

//nolint:paralleltest // sets the process-wide version
func TestStartup_UsagePing(t *testing.T) {
	dbSvc, jctx := usageWorld(t, "http://127.0.0.1:1/unused")

	require.NoError(t, (&StartupJobRun{}).Run(t.Context(), jctx))

	require.Equal(t, 1, countUsageJobs(t, jctx))

	identity, err := usage.ReadIdentity(t.Context(), dbSvc)
	require.NoError(t, err)
	require.NotNil(t, identity)

	next := pendingUsageJobAt(t, dbSvc)
	require.NotNil(t, next)
	require.WithinDuration(t, identity.EnrolledAt.Add(12*time.Hour), *next, time.Second)

	// A restart adds no second job and does not move the first one.
	require.NoError(t, (&StartupJobRun{}).Run(t.Context(), jctx))
	require.Equal(t, 1, countUsageJobs(t, jctx))
	require.True(t, next.Equal(*pendingUsageJobAt(t, dbSvc)))
}

//nolint:paralleltest // sets the process-wide version
func TestStartup_UsagePingLateEnrolmentRunsNow(t *testing.T) {
	dbSvc, jctx := usageWorld(t, "http://127.0.0.1:1/unused")

	old := time.Now().Add(-48 * time.Hour).UTC().Format(time.RFC3339)
	require.NoError(t, dbSvc.SetAppSettings(t.Context(), map[string]string{
		usage.KeyInstallUID: "uid", usage.KeyEnrolledAt: old,
	}))

	require.NoError(t, (&StartupJobRun{}).Run(t.Context(), jctx))

	next := pendingUsageJobAt(t, dbSvc)
	require.NotNil(t, next)
	require.WithinDuration(t, time.Now(), *next, time.Minute)
}

//nolint:paralleltest // sets the process-wide version
func TestStartup_UsagePingDisabled(t *testing.T) {
	dbSvc, jctx := usageWorld(t, "http://127.0.0.1:1/unused")
	jctx.AppConfig.Usage.Disabled = true

	require.NoError(t, (&StartupJobRun{}).Run(t.Context(), jctx))

	require.Zero(t, countUsageJobs(t, jctx))

	identity, err := usage.ReadIdentity(t.Context(), dbSvc)
	require.NoError(t, err)
	require.Nil(t, identity, "a disabled install is never enrolled")
}

//nolint:paralleltest // sets the process-wide version
func TestStartup_UsagePingFailuresAreNonFatal(t *testing.T) {
	dbSvc, jctx := usageWorld(t, "http://127.0.0.1:1/unused")

	require.NoError(t, (&StartupJobRun{}).Run(t.Context(), jctx))

	_, err := dbSvc.DB().ExecContext(t.Context(), "DROP TABLE app_settings")
	require.NoError(t, err)

	// Enrolment fails: logged, never returned.
	(&StartupJobRun{}).ensureUsageJob(t.Context(), jctx)

	// Incomplete wiring is a no-op.
	(&StartupJobRun{}).ensureUsageJob(t.Context(), &jobdef.JobContext{})
}
