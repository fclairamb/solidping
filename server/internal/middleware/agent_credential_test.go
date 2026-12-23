package middleware_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/handlers/auth"
	"github.com/fclairamb/solidping/server/internal/httpx"
	"github.com/fclairamb/solidping/server/internal/middleware"
	"github.com/fclairamb/solidping/server/internal/signingkeys"
)

// TestAgentCredentialOnlyOnMCP: the token of an AI agent (spec 2026-12-11-12)
// is refused on REST and accepted on MCP; a session naming the agent's user,
// however it was minted, is refused on both.
func TestAgentCredentialOnlyOnMCP(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := t.Context()

	dbService, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbService.Initialize(ctx))
	t.Cleanup(func() { _ = dbService.Close() })

	cfg := &config.Config{
		Server: config.ServerConfig{BaseURL: "https://solidping.test"},
		Auth:   config.AuthConfig{Keys: signingkeys.Static([]byte("test-jwt-secret")), AccessTokenExpiry: time.Hour},
	}
	authSvc := auth.NewService(dbService, cfg.Auth, cfg, nil, nil)
	mw := middleware.NewAuthMiddleware(authSvc, dbService, cfg)

	org := models.NewOrganization("acme", "Acme")
	r.NoError(dbService.CreateOrganization(ctx, org))

	integration := models.NewIntegration(org.UID, models.ConnectionTypeA2A, "Triage bot")
	r.NoError(dbService.CreateChannel(ctx, integration))

	agent := models.NewUser("agent-1@agents.solidping.invalid")
	agent.AgentIntegrationUID = &integration.UID
	r.NoError(dbService.CreateUser(ctx, agent))
	r.NoError(dbService.CreateOrganizationMember(ctx,
		models.NewOrganizationMember(org.UID, agent.UID, models.MemberRoleViewer)))

	pat, err := authSvc.CreatePAT(ctx, "acme", agent.UID, auth.CreateTokenRequest{
		Name: "agent", Scopes: []string{"mcp:read", auth.ScopeKnowledgeWrite},
	})
	r.NoError(err)

	session, err := authSvc.GenerateMCPAccessToken(ctx, agent.UID, "acme", nil, "", time.Hour, "", "")
	r.NoError(err)

	router := httpx.New()
	reached := func(w http.ResponseWriter, _ *http.Request) error {
		w.WriteHeader(http.StatusOK)

		return nil
	}

	router.Use(mw.RequireAuth).GET("/api/v1/orgs/:org/checks", reached)
	router.Use(mw.RequireMCPAuth).POST("/api/v1/mcp", reached)

	do := func(method, path, token string) int {
		req := httptest.NewRequestWithContext(ctx, method, path, strings.NewReader("{}"))
		req.Header.Set("Authorization", "Bearer "+token)

		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		return rec.Code
	}

	r.Equal(http.StatusUnauthorized, do(http.MethodGet, "/api/v1/orgs/acme/checks", pat.Token))
	r.Equal(http.StatusOK, do(http.MethodPost, "/api/v1/mcp", pat.Token), "positive control: MCP accepts it")
	r.Equal(http.StatusUnauthorized, do(http.MethodGet, "/api/v1/orgs/acme/checks", session))
	r.Equal(http.StatusUnauthorized, do(http.MethodPost, "/api/v1/mcp", session))
}
