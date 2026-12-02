package agents_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	agentcrypto "github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/agents"
	"github.com/fclairamb/solidping/server/internal/httpx"
	"github.com/fclairamb/solidping/server/internal/regions"
)

// Rotation of an agent's sealing key asked by an org admin (issue #1177 part B).

// fakeRequester stands for the agent socket: connected reports whether the
// agent has a live connection on this replica.
type fakeRequester struct {
	connected bool
	sent      []string
}

func (f *fakeRequester) RequestSealingKeyRotation(_ context.Context, workerUID string) bool {
	if !f.connected {
		return false
	}

	f.sent = append(f.sent, workerUID)

	return true
}

// seedRotationAgent creates an agent of the org, seen at lastSeen (nil:
// never), whose worker row reports caps.
func seedRotationAgent(t *testing.T, env *setup, lastSeen *time.Time, caps ...string) *models.Agent {
	t.Helper()

	r := require.New(t)
	ctx := t.Context()

	_, recipient, err := credentials.GenerateSealingKeypair()
	r.NoError(err)

	agent := models.NewAgent(env.org.UID, regions.PrivateRegionSlug("hq"), "hq-agent", "ed", recipient, "fp")
	agent.LastSeenAt = lastSeen
	_, err = env.dbSvc.DB().NewInsert().Model(agent).Exec(ctx)
	r.NoError(err)

	_, err = env.dbSvc.RegisterOrUpdateWorker(ctx, &models.Worker{
		UID: agent.UID, Slug: agentcrypto.WorkerSlug(agent.UID), Name: "agent:hq", Capabilities: caps,
	})
	r.NoError(err)

	return agent
}

// postRotate calls the endpoint and returns the status and the error code.
func postRotate(t *testing.T, env *setup, agentUID string) (int, string) {
	t.Helper()

	router := httpx.New()
	router.POST("/api/v1/orgs/:org/agents/:uid/rotate-sealing-key",
		agents.NewHandler(env.svc, &config.Config{}).RotateSealingKey)

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost,
		"/api/v1/orgs/"+env.org.Slug+"/agents/"+agentUID+"/rotate-sealing-key", http.NoBody)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	var body struct {
		Code string `json:"code"`
	}

	_ = json.Unmarshal(rec.Body.Bytes(), &body)

	return rec.Code, body.Code
}

func TestRotateSealingKeyEndpoint(t *testing.T) {
	t.Parallel()

	now := time.Now()

	t.Run("accepted for a connected agent that can rotate", func(t *testing.T) {
		t.Parallel()

		env := newSetup(t)
		requester := &fakeRequester{connected: true}
		env.svc.SetRotationRequester(requester)
		agent := seedRotationAgent(t, env, &now, agentcrypto.RotateKeyCapability)

		code, _ := postRotate(t, env, agent.UID)
		require.Equal(t, http.StatusAccepted, code)
		require.Equal(t, []string{agent.UID}, requester.sent)

		list, err := env.svc.ListAgents(t.Context(), env.org.Slug)
		require.NoError(t, err)
		require.Len(t, list.Data, 1)
		require.True(t, list.Data[0].CanRotateKey, "the list tells dash0 the action is available")
	})

	t.Run("409 AGENT_CANNOT_ROTATE without the capability", func(t *testing.T) {
		t.Parallel()

		env := newSetup(t)
		requester := &fakeRequester{connected: true}
		env.svc.SetRotationRequester(requester)
		agent := seedRotationAgent(t, env, &now, "rewrap")

		code, reason := postRotate(t, env, agent.UID)
		require.Equal(t, http.StatusConflict, code)
		require.Equal(t, "AGENT_CANNOT_ROTATE", reason)
		require.Empty(t, requester.sent)

		list, err := env.svc.ListAgents(t.Context(), env.org.Slug)
		require.NoError(t, err)
		require.False(t, list.Data[0].CanRotateKey)
	})

	t.Run("409 AGENT_OFFLINE for an agent not seen lately", func(t *testing.T) {
		t.Parallel()

		env := newSetup(t)
		env.svc.SetRotationRequester(&fakeRequester{connected: true})
		agent := seedRotationAgent(t, env, nil, agentcrypto.RotateKeyCapability)

		code, reason := postRotate(t, env, agent.UID)
		require.Equal(t, http.StatusConflict, code)
		require.Equal(t, "AGENT_OFFLINE", reason)
	})

	t.Run("409 AGENT_OFFLINE without a connection on this server", func(t *testing.T) {
		t.Parallel()

		env := newSetup(t)
		env.svc.SetRotationRequester(&fakeRequester{connected: false})
		agent := seedRotationAgent(t, env, &now, agentcrypto.RotateKeyCapability)

		code, reason := postRotate(t, env, agent.UID)
		require.Equal(t, http.StatusConflict, code)
		require.Equal(t, "AGENT_OFFLINE", reason)
	})

	t.Run("409 ROTATION_IN_PROGRESS while a blob lists the previous key", func(t *testing.T) {
		t.Parallel()

		env := newSetup(t)
		requester := &fakeRequester{connected: true}
		env.svc.SetRotationRequester(requester)
		agent := seedRotationAgent(t, env, &now, agentcrypto.RotateKeyCapability)
		ctx := t.Context()

		_, newKey, err := credentials.GenerateSealingKeypair()
		require.NoError(t, err)

		ok, err := db.RotateAgentSealingKey(ctx, env.dbSvc.DB(), agent.UID, agent.SealingPublicKey, newKey, now)
		require.NoError(t, err)
		require.True(t, ok)

		sealed, err := credentials.SealForRecipients([]string{agent.SealingPublicKey}, map[string]any{"password": "x"})
		require.NoError(t, err)

		check := models.NewCheck(env.org.UID, "sealed", "http")
		check.Config = models.JSONMap{"url": "https://acme.example.com"}
		check.ConfigSealed = &sealed
		require.NoError(t, env.dbSvc.CreateCheck(ctx, check))

		code, reason := postRotate(t, env, agent.UID)
		require.Equal(t, http.StatusConflict, code)
		require.Equal(t, "ROTATION_IN_PROGRESS", reason)
		require.Empty(t, requester.sent)
	})

	t.Run("404 for another org's agent", func(t *testing.T) {
		t.Parallel()

		env := newSetup(t)
		code, _ := postRotate(t, env, "00000000-0000-0000-0000-000000000000")
		require.Equal(t, http.StatusNotFound, code)
	})
}
