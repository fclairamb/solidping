package listingtask

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkers/registry"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/discovery"
	"github.com/fclairamb/solidping/server/internal/handlers/attachments"
	"github.com/fclairamb/solidping/server/internal/handlers/files"
	"github.com/fclairamb/solidping/server/internal/handlers/filestorage/localfs"
	"github.com/fclairamb/solidping/server/internal/workertasks"
)

// errNoConfig is the error of a builder that cannot parse a type.
var errNoConfig = errors.New("no config for this type")

// harness is one database with the kind registered and an organization.
type harness struct {
	t     *testing.T
	db    db.Service
	tasks *workertasks.Service
	srv   *Server
	org   *models.Organization
	exec  *Executor
}

func newSQLite(t *testing.T) db.Service {
	t.Helper()

	dbSvc, err := sqlite.New(t.Context(), sqlite.Config{InMemory: true})
	require.NoError(t, err)
	require.NoError(t, dbSvc.Initialize(t.Context()))
	t.Cleanup(func() { _ = dbSvc.Close() })

	return dbSvc
}

func newHarness(t *testing.T, dbSvc db.Service, slug string, agents LiveAgents, sink *discovery.Sink) *harness {
	t.Helper()

	org := models.NewOrganization(slug, slug)
	require.NoError(t, dbSvc.CreateOrganization(t.Context(), org))

	localfs.Register()

	cfg := &config.Config{}
	cfg.FileStorage.Type = "local"
	cfg.FileStorage.LocalRoot = t.TempDir()

	tasks := workertasks.NewService(dbSvc.DB())
	tasks.SetStateStore(attachments.NewService(files.NewService(dbSvc, cfg), dbSvc, cfg))

	return &harness{
		t: t, db: dbSvc, tasks: tasks, org: org,
		srv:  Register(Deps{DB: dbSvc, Tasks: tasks, Agents: agents, Sink: sink}),
		exec: NewExecutor(registry.GetChecker, parseJobConfig),
	}
}

// parseJobConfig is the config builder of the tests: the typed config of the
// job, no secret.
func parseJobConfig(_ context.Context, job *models.CheckJob) (checkerdef.Config, []string, error) {
	config, ok := registry.ParseConfig(checkerdef.CheckType(job.Type))
	if !ok {
		return nil, nil, fmt.Errorf("%w: %s", errNoConfig, job.Type)
	}

	if err := config.FromMap(job.Config); err != nil {
		return nil, nil, err
	}

	return config, nil, nil
}

// sleepCheck creates a sleep check listing count things, with its jobs and
// listing states.
func (h *harness) sleepCheck(slug string, count int, regions ...string) *models.Check {
	h.t.Helper()

	check := models.NewCheck(h.org.UID, slug, string(checkerdef.CheckTypeSleep))
	check.Config = models.JSONMap{"discoverCount": count, "discovery": map[string]any{}}
	check.Regions = regions

	require.NoError(h.t, h.db.CreateCheck(h.t.Context(), check))
	require.NoError(h.t, SyncStates(h.t.Context(), h.db.DB(), check))

	return check
}

// setConfig changes the config of a check and of its jobs.
func (h *harness) setConfig(check *models.Check, config models.JSONMap) {
	h.t.Helper()

	ctx := h.t.Context()
	check.Config = config

	_, err := h.db.DB().NewUpdate().Model((*models.Check)(nil)).Set("config = ?", config).
		Where("uid = ?", check.UID).Exec(ctx)
	require.NoError(h.t, err)

	_, err = h.db.DB().NewUpdate().Model((*models.CheckJob)(nil)).Set("config = ?", config).
		Where("check_uid = ?", check.UID).Exec(ctx)
	require.NoError(h.t, err)
}

// job returns the job of a check in a region ("" for none).
func (h *harness) job(check *models.Check, region string) *models.CheckJob {
	h.t.Helper()

	job := new(models.CheckJob)
	query := h.db.DB().NewSelect().Model(job).Where("check_uid = ?", check.UID)

	if region == "" {
		query = query.Where("region IS NULL")
	} else {
		query = query.Where("region = ?", region)
	}

	require.NoError(h.t, query.Scan(h.t.Context()))

	return job
}

// makeDue clears the start stamp of every listing state of a check.
func (h *harness) makeDue(check *models.Check) {
	h.t.Helper()

	_, err := h.db.DB().NewUpdate().Model((*models.CheckDiscoveryState)(nil)).
		Set("last_started_at = NULL").Where("check_uid = ?", check.UID).Exec(h.t.Context())
	require.NoError(h.t, err)
}

// listUp starts a due listing after an up result and runs it to its end.
func (h *harness) listUp(check *models.Check, identity *workertasks.WorkerIdentity) int {
	h.t.Helper()

	h.makeDue(check)
	AfterResult(h.t.Context(), h.job(check, ""), identity.UID, int(models.ResultStatusUp))

	return h.drive(identity)
}

// drive claims and runs slices as identity until none is left, retrying a
// failed slice at once. It returns how many slices ran.
func (h *harness) drive(identity *workertasks.WorkerIdentity) int {
	h.t.Helper()

	ctx := h.t.Context()
	slices := 0

	for range 200 {
		claim, err := h.tasks.Claim(ctx, identity)
		require.NoError(h.t, err)

		if claim == nil {
			// A failed slice waits for its retry delay: lift it.
			res, liftErr := h.db.DB().NewUpdate().Model((*models.WorkerTask)(nil)).
				Set("not_before = ?", past()).
				Where("organization_uid = ?", h.org.UID).
				Where("kind = ?", Kind).
				Where("status = ?", models.WorkerTaskStatusPending).
				Where("not_before > ?", time.Now()).
				Exec(ctx)
			require.NoError(h.t, liftErr)

			if n, _ := res.RowsAffected(); n == 0 {
				return slices
			}

			continue
		}

		slices++

		require.NoError(h.t, h.exec.Run(ctx, claim, &serviceReporter{svc: h.tasks, uid: claim.UID, worker: identity.UID}))
	}

	h.t.Fatal("listing did not end")

	return slices
}

// rows returns the live rows of a check in a region.
func (h *harness) rows(check *models.Check, region string) []*models.DiscoveredCheck {
	h.t.Helper()

	var rows []*models.DiscoveredCheck

	require.NoError(h.t, h.db.DB().NewSelect().Model(&rows).
		Where("source_check_uid = ?", check.UID).
		Where("region = ?", region).
		Where("deleted_at IS NULL").
		Order("group_key ASC").
		Scan(h.t.Context()))

	return rows
}

// row returns the row of one thing, deleted or not.
func (h *harness) row(check *models.Check, groupKey string) *models.DiscoveredCheck {
	h.t.Helper()

	row := new(models.DiscoveredCheck)
	require.NoError(h.t, h.db.DB().NewSelect().Model(row).
		Where("source_check_uid = ?", check.UID).
		Where("group_key = ?", groupKey).
		WhereAllWithDeleted().
		Order("created_at DESC").
		Limit(1).
		Scan(h.t.Context()))

	return row
}

func (h *harness) state(check *models.Check, region string) *models.CheckDiscoveryState {
	h.t.Helper()

	state := new(models.CheckDiscoveryState)
	require.NoError(h.t, h.db.DB().NewSelect().Model(state).
		Where("check_uid = ?", check.UID).Where("region = ?", region).Scan(h.t.Context()))

	return state
}

// taskCount counts the listing tasks of a check still stored.
func (h *harness) taskCount(check *models.Check) int {
	h.t.Helper()

	n, err := h.db.DB().NewSelect().Model((*models.WorkerTask)(nil)).
		Where("check_uid = ?", check.UID).Where("kind = ?", Kind).Count(h.t.Context())
	require.NoError(h.t, err)

	return n
}

// cloudWorker is an in-process worker; name only documents the test.
func cloudWorker(_ string) *workertasks.WorkerIdentity {
	return &workertasks.WorkerIdentity{UID: uuid.NewString(), Kinds: []string{Kind}}
}

// serviceReporter is the in-process task client: it reports to the service.
type serviceReporter struct {
	svc         *workertasks.Service
	uid, worker string
	steps       int
}

func (*serviceReporter) Heartbeat(context.Context) error { return nil }

func (r *serviceReporter) Step(ctx context.Context, req workertasks.StepRequest) error {
	r.steps++

	return r.svc.Step(ctx, r.uid, r.worker, req)
}

func (r *serviceReporter) Finish(ctx context.Context, body json.RawMessage) error {
	return r.svc.Finish(ctx, r.uid, r.worker, body)
}

func (r *serviceReporter) Fail(ctx context.Context, code string) error {
	return r.svc.FailSlice(ctx, r.uid, r.worker, code)
}

// liveAgents is a LiveAgents answering live.
type liveAgents struct {
	live bool
	err  error
}

func (l liveAgents) HasLiveAgentWith(context.Context, string, string, string) (bool, error) {
	return l.live, l.err
}

// past is a time before any listing of a test.
func past() time.Time { return time.Now().Add(-time.Hour) }
