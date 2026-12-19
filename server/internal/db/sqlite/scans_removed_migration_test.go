package sqlite

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// removedScanTypes are the job types of the discovery scans (spec
// 2026-12-19-05).
//
//nolint:gochecknoglobals // test table
var removedScanTypes = []string{
	"network_discovery", "network_discovery_plan", "network_discovery_agent_plan",
	"freebox_lan_discovery", "container_discovery", "kubernetes_discovery",
}

// TestScansRemovedMigration replays the scans-removed section: a
// pending or running job of each removed type and a discovery task are
// ended, a check_discovery task, a finished scan and jobs of other types are
// untouched.
func TestScansRemovedMigration(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := require.New(t)

	svc, err := New(ctx, Config{InMemory: true})
	r.NoError(err)
	t.Cleanup(func() { _ = svc.Close() })
	r.NoError(svc.Initialize(ctx))

	org := models.NewOrganization("acme-scans-removed", "acme")
	r.NoError(svc.CreateOrganization(ctx, org))

	job := func(jobType string, status models.JobStatus) string {
		created := models.NewJob(&org.UID, jobType)
		created.Status = status
		r.NoError(svc.CreateJob(ctx, created))

		_, err := svc.DB().ExecContext(ctx, "update jobs set status = ? where uid = ?", string(status), created.UID)
		r.NoError(err)

		return created.UID
	}

	ended := make([]string, 0, len(removedScanTypes)+1)
	for _, jobType := range removedScanTypes {
		ended = append(ended, job(jobType, models.JobStatusPending))
	}

	ended = append(ended, job("network_discovery_plan", models.JobStatusRunning))
	finished := job("network_discovery", models.JobStatusSuccess)
	other := job("email", models.JobStatusPending)

	check := models.NewCheck(org.UID, "lan", "lan-scan")
	r.NoError(svc.CreateCheck(ctx, check))

	task := func(kind string) string {
		created := models.NewWorkerTask(org.UID, kind, "@dc1")
		if kind == "discovery" {
			created.JobUID = &ended[0]
		} else {
			created.CheckUID = &check.UID
		}

		_, err := svc.DB().NewInsert().Model(created).Exec(ctx)
		r.NoError(err)

		return created.UID
	}

	chunk := task("discovery")
	listing := task("check_discovery")

	execMigrationStatements(ctx, t, svc, migrationSection(t, "scans-removed"))

	status := func(table, uid string) (string, string) {
		var state, detail string

		column := "coalesce(error_code, '')"
		if table == "jobs" {
			column = "coalesce(cast(output as text), '')"
		}

		r.NoError(svc.DB().QueryRowContext(ctx,
			"select status, "+column+" from "+table+" where uid = ?", uid).Scan(&state, &detail))

		return state, detail
	}

	for _, uid := range ended {
		state, detail := status("jobs", uid)
		r.Equal("failed", state)
		r.Contains(detail, "removed in v0.73.0")
	}

	state, _ := status("jobs", finished)
	r.Equal("success", state, "a finished scan stays as it was")

	state, _ = status("jobs", other)
	r.Equal("pending", state)

	state, detail := status("worker_tasks", chunk)
	r.Equal(string(models.WorkerTaskStatusCancelled), state)
	r.Equal("scans_removed_v0_73_0", detail)

	state, _ = status("worker_tasks", listing)
	r.Equal("pending", state, "a listing task is untouched")

	r.NotEmpty(downMigrationSection(t, "scans-removed"))
}
