package checkworker

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// orgRecordingChecker records the organization the worker put on the
// execution context.
type orgRecordingChecker struct {
	mu     *sync.Mutex
	orgUID *string
}

func (orgRecordingChecker) Type() checkerdef.CheckType           { return secretCheckType }
func (orgRecordingChecker) Validate(*checkerdef.CheckSpec) error { return nil }
func (c orgRecordingChecker) Execute(ctx context.Context, _ checkerdef.Config) (*checkerdef.Result, error) {
	c.mu.Lock()
	*c.orgUID = checkerdef.OrganizationUIDFrom(ctx)
	c.mu.Unlock()

	return &checkerdef.Result{Status: checkerdef.StatusUp}, nil
}

// TestExecuteJobPutsOrganizationOnContext pins that a checker runs with its
// check's organization on the context: the freebox and kubernetes resolvers
// rely on it to refuse another organization's connection.
//
//nolint:paralleltest // Test uses shared database state
func TestExecuteJobPutsOrganizationOnContext(t *testing.T) {
	r := require.New(t)
	runner, dbSvc, ctx := setupSecretRunner(t, nil, &configRecorder{})

	var (
		mu     sync.Mutex
		gotOrg string
	)

	runner.getChecker = func(ct checkerdef.CheckType) (checkerdef.Checker, bool) {
		if ct == secretCheckType {
			return orgRecordingChecker{mu: &mu, orgUID: &gotOrg}, true
		}

		return nil, false
	}

	org := models.NewOrganization("org-ctx", "")
	r.NoError(dbSvc.CreateOrganization(ctx, org))
	seedRefCheck(t, ctx, dbSvc, org.UID, "org-ctx", string(secretCheckType), models.JSONMap{})

	jobs, _, err := runner.backend.ClaimJobs(ctx, runner.getWorker().UID, nil, 10, 10, time.Minute)
	r.NoError(err)
	r.Len(jobs, 1)
	r.NoError(runner.executeJob(ctx, runner.logger, jobs[0]))

	mu.Lock()
	defer mu.Unlock()
	r.Equal(org.UID, gotOrg)
}
