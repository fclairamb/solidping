package agentreleases_test

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/agentreleases"
	"github.com/fclairamb/solidping/server/internal/httpx"
)

type fakeAgentStore struct {
	agent *models.Agent
}

func (f *fakeAgentStore) GetAgent(_ context.Context, uid string) (*models.Agent, error) {
	if f.agent != nil && f.agent.UID == uid {
		return f.agent, nil
	}

	return nil, sql.ErrNoRows
}

type env struct {
	router *httpx.Router
	keys   *agents.AgentKeys
	agent  *models.Agent
}

func newEnv(t *testing.T) *env {
	t.Helper()

	keys, err := agents.GenerateAgentKeys()
	require.NoError(t, err)

	agent := &models.Agent{
		UID: uuid.NewString(), Status: models.AgentStatusActive, Ed25519PublicKey: keys.Ed25519PublicKey,
	}
	handler := agentreleases.NewHandler(&config.Config{}, &fakeAgentStore{agent: agent}, agents.NewNonceCache())

	router := httpx.New()
	handler.Register(router.NewGroup("/api/v1"))

	return &env{router: router, keys: keys, agent: agent}
}

func (e *env) get(t *testing.T, path string, signed bool) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)

	if signed {
		timestamp := time.Now().UTC().Format(time.RFC3339)
		nonce := uuid.NewString()

		signature, err := e.keys.SignV2(http.MethodGet, path, timestamp, nonce, nil)
		require.NoError(t, err)

		req.Header.Set("X-Sp-Agent-Uid", e.agent.UID)
		req.Header.Set("X-Sp-Timestamp", timestamp)
		req.Header.Set("X-Sp-Nonce", nonce)
		req.Header.Set("X-Sp-Signature", signature)
		req.Header.Set(agents.HeaderSignatureVersion, agents.SignatureVersionV2)
	}

	rec := httptest.NewRecorder()
	e.router.ServeHTTP(rec, req)

	return rec
}

func TestDownloadRedirects(t *testing.T) {
	t.Parallel()

	e := newEnv(t)

	for _, asset := range []string{"solidping-linux-amd64.gz", "solidping-linux-arm64.gz", "solidping-checksums.txt"} {
		rec := e.get(t, "/api/v1/agent/releases/1.2.3/"+asset, true)
		require.Equal(t, http.StatusTemporaryRedirect, rec.Code, asset)
		require.Equal(t, "https://github.com/fclairamb/solidping/releases/download/v1.2.3/"+asset,
			rec.Header().Get("Location"))
	}
}

func TestDownloadRequiresTheAgentSignature(t *testing.T) {
	t.Parallel()

	e := newEnv(t)

	rec := e.get(t, "/api/v1/agent/releases/1.2.3/solidping-checksums.txt", false)
	require.Equal(t, http.StatusUnauthorized, rec.Code)
	require.Empty(t, rec.Header().Get("Location"), "not an open redirector")

	e.agent.Status = models.AgentStatusRevoked
	rec = e.get(t, "/api/v1/agent/releases/1.2.3/solidping-checksums.txt", true)
	require.Equal(t, http.StatusUnauthorized, rec.Code, "a revoked agent cannot download")
}

func TestDownloadValidatesItsInput(t *testing.T) {
	t.Parallel()

	e := newEnv(t)

	for _, path := range []string{
		"/api/v1/agent/releases/dev/solidping-linux-amd64.gz",
		"/api/v1/agent/releases/1.2.3-rc1/solidping-linux-amd64.gz",
		"/api/v1/agent/releases/1.2/solidping-linux-amd64.gz",
		"/api/v1/agent/releases/1.2.3/solidping-darwin-arm64.gz",
		"/api/v1/agent/releases/1.2.3/sp-linux-amd64.gz",
		"/api/v1/agent/releases/1.2.3/solidping-linux-amd64",
	} {
		rec := e.get(t, path, true)
		require.Equal(t, http.StatusBadRequest, rec.Code, path)
		require.Empty(t, rec.Header().Get("Location"), path)
	}
}
