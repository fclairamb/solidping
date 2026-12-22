package backend_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// lastRowOf fetches the newest persisted raw result of a check.
func lastRowOf(t *testing.T, dbSvc interface {
	GetLastResultForChecks(ctx context.Context, orgUID string, checkUIDs []string) (map[string]*models.Result, error)
}, orgUID, checkUID string,
) *models.Result {
	t.Helper()

	results, err := dbSvc.GetLastResultForChecks(t.Context(), orgUID, []string{checkUID})
	require.NoError(t, err)
	require.Contains(t, results, checkUID)

	return results[checkUID]
}

// TestSubmitResultInvertsVerdict: an inverted check's raw `up` verdict lands
// as a stored `down`, stamped with the provenance markers and the expected-
// failure wording; the original detail moved to original_error/original_message.
func TestSubmitResultInvertsVerdict(t *testing.T) {
	t.Parallel()
	be, _, dbSvc, ctx := newDirectBackend(t)

	org := models.NewOrganization("acme", "Acme")
	require.NoError(t, dbSvc.CreateOrganization(ctx, org))

	check := models.NewCheck(org.UID, "guarded", "http")
	check.Inverted = true
	require.NoError(t, dbSvc.CreateCheck(ctx, check))

	job := &models.CheckJob{
		UID:             "job-invert",
		OrganizationUID: org.UID,
		CheckUID:        check.UID,
		Check:           check,
	}

	workerUID := registerWorker(ctx, t, dbSvc, "wk-invert")

	req := submitReq()
	req.Output = map[string]any{"error": "probe ok", "message": "all good"}
	require.NoError(t, be.SubmitResult(ctx, job, workerUID, req))

	row := lastRowOf(t, dbSvc, org.UID, check.UID)
	require.Equal(t, int(models.ResultStatusDown), *row.Status)
	require.Equal(t, true, row.Output["inverted"])
	require.Equal(t, "up", row.Output["original_status"])
	require.Equal(t, "probe ok", row.Output["original_error"])
	require.Equal(t, "all good", row.Output["original_message"])
	require.Equal(t, "Expected the check to fail, but it succeeded", row.Output["error"])
	require.Equal(t, "Expected the check to fail, but it succeeded", row.Output["message"])
}

// TestSubmitResultInvertsTimeoutToUp: a timed-out probe of an inverted check
// is the healthy case (firewalled/refused target).
func TestSubmitResultInvertsTimeoutToUp(t *testing.T) {
	t.Parallel()
	be, _, dbSvc, ctx := newDirectBackend(t)

	org := models.NewOrganization("acme-timeout", "Acme")
	require.NoError(t, dbSvc.CreateOrganization(ctx, org))

	check := models.NewCheck(org.UID, "closed-port", "tcp")
	check.Inverted = true
	require.NoError(t, dbSvc.CreateCheck(ctx, check))

	job := &models.CheckJob{
		UID:             "job-timeout",
		OrganizationUID: org.UID,
		CheckUID:        check.UID,
		Check:           check,
	}

	workerUID := registerWorker(ctx, t, dbSvc, "wk-timeout")

	req := submitReq()
	req.Status = int(models.ResultStatusTimeout)
	req.Output = map[string]any{"message": "timed out"}
	require.NoError(t, be.SubmitResult(ctx, job, workerUID, req))

	row := lastRowOf(t, dbSvc, org.UID, check.UID)
	require.Equal(t, int(models.ResultStatusUp), *row.Status)
	require.Equal(t, true, row.Output["inverted"])
	require.Equal(t, "timeout", row.Output["original_status"])
	// Inverted pass: the original detail stays where it is.
	require.Equal(t, "timed out", row.Output["message"])
	require.NotContains(t, row.Output, "original_message")
}

// TestSubmitResultErrorNeverInverted: a broken probe must never look healthy.
func TestSubmitResultErrorNeverInverted(t *testing.T) {
	t.Parallel()
	be, _, dbSvc, ctx := newDirectBackend(t)

	org := models.NewOrganization("acme-error", "Acme")
	require.NoError(t, dbSvc.CreateOrganization(ctx, org))

	check := models.NewCheck(org.UID, "broken", "http")
	check.Inverted = true
	require.NoError(t, dbSvc.CreateCheck(ctx, check))

	job := &models.CheckJob{
		UID:             "job-error",
		OrganizationUID: org.UID,
		CheckUID:        check.UID,
		Check:           check,
	}

	workerUID := registerWorker(ctx, t, dbSvc, "wk-error")

	req := submitReq()
	req.Status = int(models.ResultStatusError)
	req.Output = map[string]any{"error": "boom"}
	require.NoError(t, be.SubmitResult(ctx, job, workerUID, req))

	row := lastRowOf(t, dbSvc, org.UID, check.UID)
	require.Equal(t, int(models.ResultStatusError), *row.Status)
	require.Equal(t, models.JSONMap{"error": "boom"}, row.Output)
}

// TestSubmitResultNonInvertedByteIdentical: positive control — a normal check's
// result keeps its status and its output untouched.
func TestSubmitResultNonInvertedByteIdentical(t *testing.T) {
	t.Parallel()
	be, _, dbSvc, ctx := newDirectBackend(t)

	org := models.NewOrganization("acme-plain", "Acme")
	require.NoError(t, dbSvc.CreateOrganization(ctx, org))

	check := models.NewCheck(org.UID, "plain", "http")
	require.NoError(t, dbSvc.CreateCheck(ctx, check))

	job := &models.CheckJob{
		UID:             "job-plain",
		OrganizationUID: org.UID,
		CheckUID:        check.UID,
		Check:           check,
	}

	workerUID := registerWorker(ctx, t, dbSvc, "wk-plain")

	req := submitReq()
	req.Output = map[string]any{"message": "all good"}
	require.NoError(t, be.SubmitResult(ctx, job, workerUID, req))

	row := lastRowOf(t, dbSvc, org.UID, check.UID)
	require.Equal(t, int(models.ResultStatusUp), *row.Status)
	require.Equal(t, models.JSONMap{"message": "all good"}, row.Output)
}

// TestSubmitResultWithoutAttachedCheckNotInverted: when the check is gone by
// save time the raw verdict is stored (fail direction stays `down`), and
// nothing panics.
func TestSubmitResultWithoutAttachedCheckNotInverted(t *testing.T) {
	t.Parallel()
	be, _, dbSvc, ctx := newDirectBackend(t)

	org := models.NewOrganization("acme-nillcheck", "Acme")
	require.NoError(t, dbSvc.CreateOrganization(ctx, org))

	check := models.NewCheck(org.UID, "ghost", "http")
	check.Inverted = true
	require.NoError(t, dbSvc.CreateCheck(ctx, check))

	job := &models.CheckJob{
		UID:             "job-nillcheck",
		OrganizationUID: org.UID,
		CheckUID:        check.UID,
		Check:           nil,
	}

	workerUID := registerWorker(ctx, t, dbSvc, "wk-nillcheck")

	require.NoError(t, be.SubmitResult(ctx, job, workerUID, submitReq()))

	row := lastRowOf(t, dbSvc, org.UID, check.UID)
	require.Equal(t, int(models.ResultStatusUp), *row.Status)
	require.NotContains(t, row.Output, "inverted")
}
