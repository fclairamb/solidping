package jobtypes_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	agentcrypto "github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/defaults"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
	"github.com/fclairamb/solidping/server/internal/jobs/jobtypes"
	"github.com/fclairamb/solidping/server/internal/utils/clock"
)

// outdatedSweepRun builds the sweep runner for a given server version.
func outdatedSweepRun(t *testing.T, serverVersion string) jobdef.JobRunner {
	t.Helper()

	run, err := (&jobtypes.AgentOutdatedSweepJobDefinition{}).CreateJobRun(nil)
	require.NoError(t, err)

	jobtypes.SetSweepServerVersion(run, serverVersion)

	return run
}

// seedOutdatedAgent inserts an org agent and its workers row with a version.
func seedOutdatedAgent(
	t *testing.T, dbSvc db.Service, orgUID, name, reported string, lastSeen time.Time,
) string {
	t.Helper()

	agent := models.NewAgent(orgUID, "paris", name, "ed-"+name, "x-"+name, "fp-"+name)
	seedAgent(t, dbSvc, agent, &lastSeen, time.Hour)

	worker := models.NewWorker(agentcrypto.WorkerSlug(agent.UID), name)
	if reported != "" {
		worker.Version = &reported
	}

	_, err := dbSvc.DB().NewInsert().Model(worker).Exec(t.Context())
	require.NoError(t, err)

	return worker.UID
}

func readWorker(t *testing.T, dbSvc db.Service, uid string) *models.Worker {
	t.Helper()

	worker := new(models.Worker)
	require.NoError(t, dbSvc.DB().NewSelect().Model(worker).Where("uid = ?", uid).Scan(t.Context()))

	return worker
}

func countOutdatedEvents(t *testing.T, dbSvc db.Service, orgUID string) int {
	t.Helper()

	n, err := dbSvc.DB().NewSelect().Model((*models.Event)(nil)).
		Where("organization_uid = ?", orgUID).Where("event_type = ?", models.EventTypeAgentOutdated).
		Count(t.Context())
	require.NoError(t, err)

	return n
}

func countDigestEmails(t *testing.T, dbSvc db.Service) []*models.Job {
	t.Helper()

	var jobs []*models.Job

	require.NoError(t, dbSvc.DB().NewSelect().Model(&jobs).Where("type = ?", "email").Scan(t.Context()))

	out := jobs[:0]

	for _, job := range jobs {
		if job.Config["template"] == "agents-below-minimum.html" {
			out = append(out, job)
		}
	}

	return out
}

func runSweepAt(t *testing.T, run jobdef.JobRunner, jctx *jobdef.JobContext, at time.Time) {
	t.Helper()

	jctx.Services.Clock = clock.NewFake(at)

	require.NoError(t, run.Run(context.Background(), jctx))
}

func TestAgentOutdatedSweep(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	jctx, dbSvc, orgUID := newAgentGCTestContext(t)

	// The admin on the default address gets no job (issue #1726).
	for _, address := range []string{"admin@acme.test", defaults.Email} {
		user := models.NewUser(address)
		r.NoError(dbSvc.CreateUser(t.Context(), user))
		r.NoError(dbSvc.CreateOrganizationMember(t.Context(),
			models.NewOrganizationMember(orgUID, user.UID, models.MemberRoleAdmin)))
	}

	now := time.Now()
	oldUID := seedOutdatedAgent(t, dbSvc, orgUID, "old-1", "0.40.0", now)
	emptyUID := seedOutdatedAgent(t, dbSvc, orgUID, "never-reported", "", now)
	okUID := seedOutdatedAgent(t, dbSvc, orgUID, "current", agentcrypto.MinAgentVersion, now)
	deadUID := seedOutdatedAgent(t, dbSvc, orgUID, "dead", "0.40.0", now.Add(-8*24*time.Hour))

	system := models.NewSystemAgent("eu-west-1", "fly-1", "ed-s", "x-s", "fp-s")
	seedAgent(t, dbSvc, system, &now, time.Hour)

	sysVersion := "0.40.0"
	sysWorker := models.NewWorker(agentcrypto.WorkerSlug(system.UID), "fly-1")
	sysWorker.Version = &sysVersion
	_, err := dbSvc.DB().NewInsert().Model(sysWorker).Exec(t.Context())
	r.NoError(err)

	// A board with its own versions.
	board := models.NewAgent(orgUID, "paris", "board", "ed-b", "", "fp-b")
	board.Description = &models.AgentDescription{Software: "esp32-agent"}
	seedAgent(t, dbSvc, board, &now, time.Hour)

	boardVersion := "0.1.0"
	boardWorker := models.NewWorker(agentcrypto.WorkerSlug(board.UID), "board")
	boardWorker.Version = &boardVersion
	_, err = dbSvc.DB().NewInsert().Model(boardWorker).Exec(t.Context())
	r.NoError(err)

	run := outdatedSweepRun(t, "0.63.0")

	// First run: clocks start, events written, no email yet (not 24 h).
	runSweepAt(t, run, jctx, now)

	r.NotNil(readWorker(t, dbSvc, oldUID).OutdatedSince)
	r.NotNil(readWorker(t, dbSvc, emptyUID).OutdatedSince, "a missing version is outdated")
	r.Nil(readWorker(t, dbSvc, okUID).OutdatedSince)
	r.Nil(readWorker(t, dbSvc, sysWorker.UID).OutdatedSince, "system agents are badge only")
	r.Nil(readWorker(t, dbSvc, boardWorker.UID).OutdatedSince, "its version is not a SolidPing version")
	r.Equal(3, countOutdatedEvents(t, dbSvc, orgUID), "old, never-reported and dead; not the system agent")
	r.Empty(countDigestEmails(t, dbSvc), "not before 24 h")

	// A second run writes nothing more.
	runSweepAt(t, run, jctx, now.Add(time.Hour))
	r.Equal(3, countOutdatedEvents(t, dbSvc, orgUID))

	// 25 h later: one digest for the org, grouping the two agents seen recently.
	runSweepAt(t, run, jctx, now.Add(25*time.Hour))

	emails := countDigestEmails(t, dbSvc)
	r.Len(emails, 1)

	data, ok := emails[0].Config["templateData"].(map[string]any)
	r.True(ok)
	r.EqualValues(2, data["Count"], "the agent last seen 8 days ago is left out")

	// Once per org and minimum version.
	runSweepAt(t, run, jctx, now.Add(26*time.Hour))
	r.Len(countDigestEmails(t, dbSvc), 1)

	_ = deadUID

	// The old agent upgrades: its clock is cleared.
	upgraded := "0.63.0"
	_, err = dbSvc.DB().NewUpdate().Model((*models.Worker)(nil)).
		Set("version = ?", upgraded).Where("uid = ?", oldUID).Exec(t.Context())
	r.NoError(err)

	runSweepAt(t, run, jctx, now.Add(27*time.Hour))
	r.Nil(readWorker(t, dbSvc, oldUID).OutdatedSince)
}

func TestAgentOutdatedSweepDevServerFlagsNothing(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	jctx, dbSvc, orgUID := newAgentGCTestContext(t)

	uid := seedOutdatedAgent(t, dbSvc, orgUID, "old-1", "0.40.0", time.Now())

	runSweepAt(t, outdatedSweepRun(t, "dev"), jctx, time.Now())

	r.Nil(readWorker(t, dbSvc, uid).OutdatedSince)
	r.Zero(countOutdatedEvents(t, dbSvc, orgUID))
}
