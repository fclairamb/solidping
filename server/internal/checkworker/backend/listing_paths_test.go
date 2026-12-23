package backend_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkers/registry"
	"github.com/fclairamb/solidping/server/internal/checkworker/backend"
	"github.com/fclairamb/solidping/server/internal/checkworker/tasks"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/handlers/agenttasks"
	"github.com/fclairamb/solidping/server/internal/handlers/attachments"
	"github.com/fclairamb/solidping/server/internal/handlers/files"
	"github.com/fclairamb/solidping/server/internal/handlers/filestorage/localfs"
	"github.com/fclairamb/solidping/server/internal/httpx"
	"github.com/fclairamb/solidping/server/internal/listingtask"
	"github.com/fclairamb/solidping/server/internal/signingkeys"
	"github.com/fclairamb/solidping/server/internal/workertasks"
)

// clientReporter reports a slice through a task client, as the task loop does.
type clientReporter struct {
	client tasks.Client
	uid    string
}

func (c clientReporter) Heartbeat(ctx context.Context) error { return c.client.Heartbeat(ctx, c.uid) }

func (c clientReporter) Step(ctx context.Context, req workertasks.StepRequest) error {
	return c.client.Step(ctx, c.uid, req)
}

func (c clientReporter) Finish(ctx context.Context, body json.RawMessage) error {
	return c.client.Finish(ctx, c.uid, body)
}

func (c clientReporter) Fail(ctx context.Context, code string) error {
	return c.client.Fail(ctx, c.uid, code)
}

func parseListingConfig(_ context.Context, job *models.CheckJob) (checkerdef.Config, []string, error) {
	config, _ := registry.ParseConfig(checkerdef.CheckType(job.Type))

	return config, nil, config.FromMap(job.Config)
}

// Both paths (spec 2026-12-19-02, Tests): the same listing through the
// in-process task client and through the agent's signed task routes gives the
// same rows; a refused page answers 422 on the routes, ErrStepRejected on the
// client.
func TestListingThroughBothTaskClients(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	org := models.NewOrganization("acme", "Acme")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	localfs.Register()

	cfg := &config.Config{}
	cfg.Auth.Keys = signingkeys.Static([]byte("test-secret"))
	cfg.Auth.LinkKeys = signingkeys.Static([]byte("test-secret"))
	cfg.FileStorage.Type = "local"
	cfg.FileStorage.LocalRoot = t.TempDir()

	svc := workertasks.NewService(dbSvc.DB())
	svc.SetStateStore(attachments.NewService(files.NewService(dbSvc, cfg), dbSvc, cfg))

	listings := listingtask.Register(listingtask.Deps{DB: dbSvc, Tasks: svc})

	handler := agenttasks.NewHandler(svc, dbSvc, cfg)
	handler.SetNonceGuard(agents.NewNonceCache())

	router := httpx.New()
	handler.Register(router.NewGroup("/api/v1"))

	server := httptest.NewServer(router)
	t.Cleanup(server.Close)

	keys, err := agents.GenerateAgentKeys()
	r.NoError(err)

	_, tokenHash, err := agents.GenerateEnrollmentToken()
	r.NoError(err)
	r.NoError(dbSvc.CreateAgentEnrollmentToken(ctx,
		models.NewAgentEnrollmentToken(org.UID, "@dc1", tokenHash, time.Now().Add(time.Hour), nil)))

	agent, err := dbSvc.EnrollAgent(ctx, tokenHash, "agent", keys.Ed25519PublicKey, keys.X25519Recipient,
		agents.KeyFingerprint(keys.Ed25519PublicKey))
	r.NoError(err)

	agentClient := backend.NewWSBackend(server.URL, "", "agent",
		&backend.Identity{AgentKeys: *keys, AgentUID: agent.UID, Region: "@dc1"}, nil).TaskClient()

	cloudWorker := uuid.NewString()
	cloudClient := backend.NewDirectTaskClient(svc, func() workertasks.WorkerIdentity {
		return workertasks.WorkerIdentity{UID: cloudWorker, Kinds: []string{listingtask.Kind}}
	})

	exec := listingtask.NewExecutor(registry.GetChecker, parseListingConfig)

	listThings := func(slug string, client tasks.Client, regions ...string) *models.Check {
		check := models.NewCheck(org.UID, slug, string(checkerdef.CheckTypeSleep))
		check.Config = models.JSONMap{"discoverCount": 230, "discovery": map[string]any{}}
		check.Regions = regions
		r.NoError(dbSvc.CreateCheck(ctx, check))
		r.NoError(listingtask.SyncStates(ctx, dbSvc.DB(), check))

		out, runErr := listings.RunNow(ctx, check, "")
		r.NoError(runErr)
		r.True(out[0].Started)

		for {
			claim, claimErr := client.Claim(ctx, []string{listingtask.Kind})
			r.NoError(claimErr)

			if claim == nil {
				return check
			}

			r.NoError(exec.Run(ctx, claim, clientReporter{client: client, uid: claim.UID}))
		}
	}

	shape := func(check *models.Check) []string {
		var rows []*models.DiscoveredCheck
		r.NoError(dbSvc.DB().NewSelect().Model(&rows).Where("source_check_uid = ?", check.UID).
			Order("group_key ASC").Scan(ctx))

		out := make([]string, 0, len(rows))
		for _, row := range rows {
			out = append(out, fmt.Sprintf("%s|%s|%s|%s", row.GroupKey, row.ItemKey, row.Name, *row.Relation))
		}

		return out
	}

	inProcess := listThings("in-process", cloudClient)
	onAgent := listThings("on-agent", agentClient, "@dc1")

	r.Len(shape(inProcess), 230)
	r.Equal(shape(inProcess), shape(onAgent))

	// A refused page through the routes.
	_, err = listings.RunNow(ctx, onAgent, "")
	r.NoError(err)

	claim, err := agentClient.Claim(ctx, []string{listingtask.Kind})
	r.NoError(err)
	r.NotNil(claim)

	err = agentClient.Step(ctx, claim.UID, workertasks.StepRequest{
		State: json.RawMessage(`{"cursor":"1"}`), Output: json.RawMessage(`{"items":[{"key":"a"},{"key":"a"}]}`),
	})
	r.ErrorIs(err, workertasks.ErrStepRejected)
}
