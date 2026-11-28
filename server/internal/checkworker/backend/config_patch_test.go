package backend_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// submitWithPatch creates a vendor-status check and submits one result carrying
// patch, then returns the stored check and its job.
func submitWithPatch(
	t *testing.T, stored models.JSONMap, patch map[string]any,
) (*models.Check, *models.CheckJob) {
	t.Helper()

	r := require.New(t)
	be, _, dbSvc, ctx := newDirectBackend(t)

	org := models.NewOrganization("patch-"+t.Name()[len(t.Name())-4:], "")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	check := models.NewCheck(org.UID, "vendor", string(checkerdef.CheckTypeVendorStatus))
	check.Config = stored
	r.NoError(dbSvc.CreateCheck(ctx, check))

	jobs, err := dbSvc.ListCheckJobsByCheckUID(ctx, check.UID)
	r.NoError(err)
	r.NotEmpty(jobs)

	job := jobs[0]
	job.Check = check

	req := submitReq()
	req.ConfigPatch = patch

	_ = be.SubmitResult(ctx, job, registerWorker(ctx, t, dbSvc, "wk-patch"), req)

	after, err := dbSvc.GetCheck(ctx, org.UID, check.UID)
	r.NoError(err)

	jobsAfter, err := dbSvc.ListCheckJobsByCheckUID(ctx, check.UID)
	r.NoError(err)

	return after, jobsAfter[0]
}

func TestConfigPatchSetsAbsentKeys(t *testing.T) {
	t.Parallel()

	check, job := submitWithPatch(t,
		models.JSONMap{"url": "https://status.acme.com"},
		map[string]any{"url": "https://status.acme.com", "format": "uptime-com", "pageSlug": "acme"})

	require.Equal(t, "uptime-com", check.Config["format"])
	require.Equal(t, "acme", check.Config["pageSlug"])
	require.Equal(t, "https://status.acme.com", check.Config["url"])
	require.Equal(t, "uptime-com", job.Config["format"], "the job's copy follows, so the next run sees it")
}

func TestConfigPatchDoesNotOverwrite(t *testing.T) {
	t.Parallel()

	check, _ := submitWithPatch(t,
		models.JSONMap{"url": "https://status.acme.com", "format": "statuspage"},
		map[string]any{"url": "https://status.acme.com", "format": "uptime-com", "pageSlug": "acme"})

	require.Equal(t, "statuspage", check.Config["format"])
	require.Equal(t, "acme", check.Config["pageSlug"], "the absent key is still added")
}

func TestConfigPatchSkippedWhenURLChanged(t *testing.T) {
	t.Parallel()

	check, _ := submitWithPatch(t,
		models.JSONMap{"url": "https://other.acme.com"},
		map[string]any{"url": "https://status.acme.com", "format": "uptime-com"})

	require.NotContains(t, check.Config, "format")
}

func TestNoPatchTouchesNothing(t *testing.T) {
	t.Parallel()

	check, _ := submitWithPatch(t, models.JSONMap{"url": "https://status.acme.com"}, nil)
	require.Equal(t, models.JSONMap{"url": "https://status.acme.com"}, check.Config)
}

func TestConfigPatchIgnoredForOtherTypes(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	be, _, dbSvc, ctx := newDirectBackend(t)

	org := models.NewOrganization("patch-other", "")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	check := models.NewCheck(org.UID, "web", "http")
	check.Config = models.JSONMap{"url": "https://acme.com"}
	r.NoError(dbSvc.CreateCheck(ctx, check))

	jobs, err := dbSvc.ListCheckJobsByCheckUID(ctx, check.UID)
	r.NoError(err)

	req := submitReq()
	req.ConfigPatch = map[string]any{"url": "https://acme.com", "format": "x"}

	_ = be.SubmitResult(ctx, jobs[0], registerWorker(ctx, t, dbSvc, "wk-other"), req)

	after, err := dbSvc.GetCheck(ctx, org.UID, check.UID)
	r.NoError(err)
	r.NotContains(after.Config, "format")
}
