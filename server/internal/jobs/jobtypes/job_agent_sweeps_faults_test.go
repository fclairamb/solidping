package jobtypes_test

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"

	agentcrypto "github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/app/services"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
	"github.com/fclairamb/solidping/server/internal/jobs/jobsvc"
	"github.com/fclairamb/solidping/server/internal/jobs/jobtypes"
)

var errInjected = errors.New("injected failure")

// faultyDBService is a db.Service whose org-level reads and writes fail on
// demand, and whose raw DB() can be swapped for a schemaless database so the
// sweep's direct UPDATEs fail.
type faultyDBService struct {
	db.Service

	rawDB        *bun.DB
	failGetParam bool
	failGetOrg   bool
	failMembers  bool
	failSetParam bool
	failAgents   bool
	failWorkers  bool
}

func (f *faultyDBService) DB() *bun.DB {
	if f.rawDB != nil {
		return f.rawDB
	}

	return f.Service.DB()
}

func (f *faultyDBService) ListAllAgents(ctx context.Context) ([]*models.Agent, error) {
	if f.failAgents {
		return nil, errInjected
	}

	return f.Service.ListAllAgents(ctx)
}

func (f *faultyDBService) ListWorkers(ctx context.Context) ([]*models.Worker, error) {
	if f.failWorkers {
		return nil, errInjected
	}

	return f.Service.ListWorkers(ctx)
}

func (f *faultyDBService) GetOrgParameter(ctx context.Context, orgUID, key string) (*models.Parameter, error) {
	if f.failGetParam {
		return nil, errInjected
	}

	return f.Service.GetOrgParameter(ctx, orgUID, key)
}

func (f *faultyDBService) GetOrganization(ctx context.Context, uid string) (*models.Organization, error) {
	if f.failGetOrg {
		return nil, errInjected
	}

	return f.Service.GetOrganization(ctx, uid)
}

func (f *faultyDBService) ListMembersByOrg(ctx context.Context, orgUID string) ([]*models.OrganizationMember, error) {
	if f.failMembers {
		return nil, errInjected
	}

	return f.Service.ListMembersByOrg(ctx, orgUID)
}

func (f *faultyDBService) SetOrgParameter(ctx context.Context, orgUID, key string, value any, secret bool) error {
	if f.failSetParam {
		return errInjected
	}

	return f.Service.SetOrgParameter(ctx, orgUID, key, value, secret)
}

// failingJobs is a jobsvc.Service whose CreateJob always fails.
type failingJobs struct {
	jobsvc.Service
}

func (failingJobs) CreateJob(
	context.Context, string, string, json.RawMessage, *jobsvc.JobOptions,
) (*models.Job, error) {
	return nil, errInjected
}

// failingSweeper is a services.SealingSwitchSweeper that fails.
type failingSweeper struct {
	calls int
}

func (f *failingSweeper) Sweep(context.Context) error {
	f.calls++

	return errInjected
}

// schemalessDB is an in-memory SQLite database without any table.
func schemalessDB(t *testing.T) *bun.DB {
	t.Helper()

	raw, err := sqlite.New(t.Context(), sqlite.Config{InMemory: true})
	require.NoError(t, err)
	t.Cleanup(func() { _ = raw.Close() })

	return raw.DB()
}

// seedDueOutdatedAgent seeds an agent outdated for two days, seen now, whose
// event was already written: one sweep goes straight to the digest.
func seedDueOutdatedAgent(t *testing.T, dbSvc db.Service, orgUID string, now time.Time) {
	t.Helper()

	workerUID := seedOutdatedAgent(t, dbSvc, orgUID, "old", "0.40.0", now)
	since := now.Add(-48 * time.Hour)

	_, err := dbSvc.DB().NewUpdate().Model((*models.Worker)(nil)).
		Set("outdated_since = ?", since).
		Set("outdated_event_min_version = ?", agentcrypto.MinAgentVersion).
		Where("uid = ?", workerUID).Exec(t.Context())
	require.NoError(t, err)
}

func addMember(t *testing.T, dbSvc db.Service, orgUID, address string, role models.MemberRole) {
	t.Helper()

	user := models.NewUser(address)
	require.NoError(t, dbSvc.CreateUser(t.Context(), user))
	require.NoError(t, dbSvc.CreateOrganizationMember(t.Context(),
		models.NewOrganizationMember(orgUID, user.UID, role)))
}

func digestNoticeRecorded(t *testing.T, dbSvc db.Service, orgUID string) bool {
	t.Helper()

	param, err := dbSvc.GetOrgParameter(t.Context(), orgUID, jobtypes.ParamKeyOutdatedEmailMinVersion)
	require.NoError(t, err)

	return param != nil
}

// TestAgentOutdatedSweepDigestFaults: each failure on the digest path is
// logged and leaves the org un-mailed (or, for the final write, mailed but
// not recorded, so the next sweep retries).
func TestAgentOutdatedSweepDigestFaults(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		fault      func(*faultyDBService)
		wantEmails int
		wantNotice bool
	}{
		{name: "org parameter unreadable", fault: func(f *faultyDBService) { f.failGetParam = true }},
		{name: "organization unreadable", fault: func(f *faultyDBService) { f.failGetOrg = true }},
		{name: "members unreadable", fault: func(f *faultyDBService) { f.failMembers = true }},
		{
			name:       "notice not recorded",
			fault:      func(f *faultyDBService) { f.failSetParam = true },
			wantEmails: 1,
		},
		{name: "no fault", fault: func(*faultyDBService) {}, wantEmails: 1, wantNotice: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			jctx, dbSvc, orgUID := newAgentGCTestContext(t)
			now := time.Now()

			addMember(t, dbSvc, orgUID, "alice@acme.test", models.MemberRoleAdmin)
			seedDueOutdatedAgent(t, dbSvc, orgUID, now)

			faulty := &faultyDBService{Service: dbSvc}
			tc.fault(faulty)
			jctx.DBService = faulty

			runSweepAt(t, outdatedSweepRun(t, "0.63.0"), jctx, now)

			r.Len(countDigestEmails(t, dbSvc), tc.wantEmails)
			r.Equal(tc.wantNotice, digestNoticeRecorded(t, dbSvc, orgUID))
		})
	}
}

// TestAgentOutdatedSweepDigestRecipients: the digest links the private
// locations page from the base URL, and skips a member below admin and an
// admin with an unusable address.
func TestAgentOutdatedSweepDigestRecipients(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	jctx, dbSvc, orgUID := newAgentGCTestContext(t)
	now := time.Now()

	addMember(t, dbSvc, orgUID, "alice@acme.test", models.MemberRoleAdmin)
	addMember(t, dbSvc, orgUID, "not an address", models.MemberRoleAdmin)
	addMember(t, dbSvc, orgUID, "bob@acme.test", models.MemberRoleUser)
	seedDueOutdatedAgent(t, dbSvc, orgUID, now)

	jctx.AppConfig = &config.Config{Server: config.ServerConfig{BaseURL: "https://solidping.acme.test/"}}

	runSweepAt(t, outdatedSweepRun(t, "0.63.0"), jctx, now)

	emails := countDigestEmails(t, dbSvc)
	r.Len(emails, 1, "only the admin with a valid address")
	r.Equal([]any{"alice@acme.test"}, emails[0].Config["to"])

	data, ok := emails[0].Config["templateData"].(map[string]any)
	r.True(ok)
	r.Equal("https://solidping.acme.test"+config.DashboardBasePath+"/orgs/acme/organization/private-locations",
		data["LocationsURL"])
	r.True(digestNoticeRecorded(t, dbSvc, orgUID))
}

// TestAgentOutdatedSweepEnqueueFailure: a job queue refusing the digest and
// the reschedule is logged, never fails the sweep.
func TestAgentOutdatedSweepEnqueueFailure(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	jctx, dbSvc, orgUID := newAgentGCTestContext(t)
	now := time.Now()

	addMember(t, dbSvc, orgUID, "alice@acme.test", models.MemberRoleAdmin)
	seedDueOutdatedAgent(t, dbSvc, orgUID, now)

	jctx.Services.Jobs = failingJobs{Service: jctx.Services.Jobs}

	runSweepAt(t, outdatedSweepRun(t, "0.63.0"), jctx, now)

	r.Empty(countDigestEmails(t, dbSvc))
	r.True(digestNoticeRecorded(t, dbSvc, orgUID), "the notice is recorded once the digest was attempted")
}

// TestAgentOutdatedSweepWorkerUpdateFailures: the sweep's direct UPDATEs on
// the workers table failing are logged; the agent still counts as outdated
// (or not) by its reported version.
func TestAgentOutdatedSweepWorkerUpdateFailures(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	jctx, dbSvc, orgUID := newAgentGCTestContext(t)
	now := time.Now()

	// Outdated with no clock: setting outdated_since then claiming the event fail.
	outdatedUID := seedOutdatedAgent(t, dbSvc, orgUID, "old", "0.40.0", now)

	// Up to date with a stale clock: clearing outdated_since fails.
	currentUID := seedOutdatedAgent(t, dbSvc, orgUID, "current", agentcrypto.MinAgentVersion, now)
	_, err := dbSvc.DB().NewUpdate().Model((*models.Worker)(nil)).
		Set("outdated_since = ?", now.Add(-time.Hour)).Where("uid = ?", currentUID).Exec(t.Context())
	r.NoError(err)

	jctx.DBService = &faultyDBService{Service: dbSvc, rawDB: schemalessDB(t)}

	runSweepAt(t, outdatedSweepRun(t, "0.63.0"), jctx, now)

	r.Nil(readWorker(t, dbSvc, outdatedUID).OutdatedSince, "the update failed")
	r.NotNil(readWorker(t, dbSvc, currentUID).OutdatedSince, "the clear failed")
	r.Zero(countOutdatedEvents(t, dbSvc, orgUID), "no event without the claim")
}

// TestAgentSweepsListFailures: a listing failure is retryable.
func TestAgentSweepsListFailures(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		fault func(*faultyDBService)
	}{
		{name: "agents", fault: func(f *faultyDBService) { f.failAgents = true }},
		{name: "workers", fault: func(f *faultyDBService) { f.failWorkers = true }},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			jctx, dbSvc, _ := newAgentGCTestContext(t)

			faulty := &faultyDBService{Service: dbSvc}
			tc.fault(faulty)
			jctx.DBService = faulty

			err := outdatedSweepRun(t, "0.63.0").Run(t.Context(), jctx)
			r.ErrorIs(err, errInjected)

			var retryable *jobdef.RetryableError
			r.ErrorAs(err, &retryable)
		})
	}
}

// TestAgentSweepsWithoutServices: with no database the sweeps are no-ops;
// with no services they run without mailing or rescheduling.
func TestAgentSweepsWithoutServices(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := context.Background()
	bare := &jobdef.JobContext{Logger: slog.Default()}

	sealingRun, err := (&jobtypes.AgentSealingKeySweepJobDefinition{}).CreateJobRun(nil)
	r.NoError(err)
	r.NoError(sealingRun.Run(ctx, bare))
	r.NoError(outdatedSweepRun(t, "0.63.0").Run(ctx, bare))

	jctx, dbSvc, orgUID := newAgentGCTestContext(t)
	addMember(t, dbSvc, orgUID, "alice@acme.test", models.MemberRoleAdmin)
	seedDueOutdatedAgent(t, dbSvc, orgUID, time.Now())

	jctx.Services = nil
	r.NoError(outdatedSweepRun(t, "0.63.0").Run(ctx, jctx))

	var jobs []*models.Job
	r.NoError(dbSvc.DB().NewSelect().Model(&jobs).Scan(t.Context()))
	r.Empty(jobs, "no digest and no reschedule without a job service")
}

// TestAgentSealingKeySweepSwitchFailure: a failing switch sweep is logged and
// the sweep still reschedules itself.
func TestAgentSealingKeySweepSwitchFailure(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	jctx, dbSvc, _ := newAgentGCTestContext(t)

	sweeper := &failingSweeper{}
	jctx.Services = &services.Registry{Jobs: jctx.Services.Jobs, SealingSwitch: sweeper}

	run, err := (&jobtypes.AgentSealingKeySweepJobDefinition{}).CreateJobRun(nil)
	r.NoError(err)
	r.NoError(run.Run(context.Background(), jctx))
	r.Equal(1, sweeper.calls)

	n, err := dbSvc.DB().NewSelect().Model((*models.Job)(nil)).
		Where("type = ?", string(jobdef.JobTypeAgentSealingKeySweep)).Count(t.Context())
	r.NoError(err)
	r.Equal(1, n)
}
