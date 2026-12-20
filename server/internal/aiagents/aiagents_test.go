package aiagents_test

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/aiagents"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/handlers/auth"
	"github.com/fclairamb/solidping/server/internal/handlers/integrations"
	"github.com/fclairamb/solidping/server/internal/httpx"
)

type env struct {
	db     *sqlite.Service
	auth   *auth.Service
	svc    *aiagents.Service
	integr *integrations.Service
	org    *models.Organization
	a2a    *models.Integration
	router *httpx.Router
}

func newEnv(t *testing.T) *env {
	t.Helper()

	ctx := t.Context()
	r := require.New(t)

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	org := models.NewOrganization("acme", "Acme")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	cfg := &config.Config{}
	authSvc := auth.NewService(dbSvc, cfg.Auth, cfg, nil, nil)
	svc := aiagents.NewService(dbSvc, authSvc, "https://sp.acme.test")

	kek := make([]byte, 32)
	_, err = rand.Read(kek)
	r.NoError(err)
	creds, err := credentials.NewService(kek, credentials.NewParamStore(dbSvc))
	r.NoError(err)

	integr := integrations.NewService(dbSvc, creds, nil, cfg)
	integr.SetAgentRemover(svc)

	a2a := models.NewIntegration(org.UID, models.ConnectionTypeA2A, "Triage bot")
	r.NoError(dbSvc.CreateChannel(ctx, a2a))

	handler := aiagents.NewHandler(svc, cfg)
	router := httpx.New()
	group := router.NewGroup("/orgs/:org/integrations")
	group.GET("/:uid/agent-tokens", handler.List)
	group.POST("/:uid/agent-tokens", handler.Create)
	group.DELETE("/:uid/agent-tokens/:tokenUid", handler.Revoke)

	return &env{db: dbSvc, auth: authSvc, svc: svc, integr: integr, org: org, a2a: a2a, router: router}
}

func (e *env) do(t *testing.T, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), method, path, bytes.NewBufferString(body))
	rec := httptest.NewRecorder()
	e.router.ServeHTTP(rec, req)

	return rec
}

func TestAgentTokenLifecycle(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	e := newEnv(t)
	ctx := t.Context()
	base := "/orgs/acme/integrations/" + e.a2a.UID + "/agent-tokens"

	rec := e.do(t, http.MethodGet, base, "")
	r.Equal(http.StatusOK, rec.Code)
	r.Contains(rec.Body.String(), `"data":[]`)

	rec = e.do(t, http.MethodPost, base, `{"name":"claude"}`)
	r.Equal(http.StatusCreated, rec.Code, rec.Body.String())

	var created aiagents.TokenResponse
	r.NoError(json.Unmarshal(rec.Body.Bytes(), &created))
	r.NotEmpty(created.Token)
	r.Equal("https://sp.acme.test/api/v1/mcp", created.MCPURL)
	r.Equal([]string{"mcp:read", "knowledge:write"}, created.Scopes)

	// The agent user: viewer, named after the integration, hidden everywhere.
	agent, err := e.db.GetUserByAgentIntegration(ctx, e.a2a.UID)
	r.NoError(err)
	r.Equal("AI agent (A2A): Triage bot", agent.Name)
	r.Nil(agent.PasswordHash)

	member, err := e.db.GetMemberByUserAndOrg(ctx, agent.UID, e.org.UID)
	r.NoError(err)
	r.Equal(models.MemberRoleViewer, member.Role)

	members, err := e.db.ListMembersByOrg(ctx, e.org.UID)
	r.NoError(err)
	r.Empty(members, "absent from the members list and every picker built on it")

	seats, err := e.db.CountMembersForOrg(ctx, e.org.UID)
	r.NoError(err)
	r.Zero(seats, "not counted as a seat")

	// The token works as a scoped PAT of that user.
	claims, err := e.auth.ValidatePATToken(ctx, created.Token)
	r.NoError(err)
	r.Equal(agent.UID, claims.UserUID)
	r.True(claims.IsMCPCredential(), "refused on REST")

	// A second token reuses the user; a second integration gets its own.
	rec = e.do(t, http.MethodPost, base, "")
	r.Equal(http.StatusCreated, rec.Code)

	other := models.NewIntegration(e.org.UID, models.ConnectionTypeA2A, "Other bot")
	r.NoError(e.db.CreateChannel(ctx, other))
	_, err = e.svc.CreateToken(ctx, "acme", other.UID, &aiagents.CreateTokenRequest{})
	r.NoError(err)

	otherAgent, err := e.db.GetUserByAgentIntegration(ctx, other.UID)
	r.NoError(err)
	r.NotEqual(agent.UID, otherAgent.UID)

	list, err := e.svc.ListTokens(ctx, "acme", e.a2a.UID)
	r.NoError(err)
	r.Len(list.Data, 2)
	r.Equal(agent.Name, list.AgentName)

	// Revoke one.
	rec = e.do(t, http.MethodDelete, base+"/"+created.UID, "")
	r.Equal(http.StatusNoContent, rec.Code)
	_, err = e.auth.ValidatePATToken(ctx, created.Token)
	r.Error(err)
	rec = e.do(t, http.MethodDelete, base+"/"+created.UID, "")
	r.Equal(http.StatusNotFound, rec.Code)

	// A renamed integration renames its agent.
	r.NoError(e.db.UpdateChannel(ctx, e.a2a.UID, &models.IntegrationUpdate{Name: strPtr("Night bot")}))
	_, err = e.svc.CreateToken(ctx, "acme", e.a2a.UID, &aiagents.CreateTokenRequest{})
	r.NoError(err)
	agent, err = e.db.GetUserByAgentIntegration(ctx, e.a2a.UID)
	r.NoError(err)
	r.Equal("AI agent (A2A): Night bot", agent.Name)

	// Deleting the integration deletes the user and its tokens.
	tokens, err := e.db.ListUserTokens(ctx, agent.UID)
	r.NoError(err)
	r.NotEmpty(tokens)
	r.NoError(e.integr.DeleteIntegration(ctx, "acme", e.a2a.UID))

	_, err = e.db.GetUserByAgentIntegration(ctx, e.a2a.UID)
	r.Error(err)

	tokens, err = e.db.ListUserTokens(ctx, agent.UID)
	r.NoError(err)
	r.Empty(tokens)

	// The other integration's agent stays.
	_, err = e.db.GetUserByAgentIntegration(ctx, other.UID)
	r.NoError(err)

	r.NoError(e.svc.RemoveForIntegration(ctx, e.a2a), "no agent left is a no-op")
}

func TestAgentTokenErrors(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	e := newEnv(t)
	ctx := t.Context()

	webhook := models.NewIntegration(e.org.UID, models.ConnectionTypeWebhook, "Hook")
	r.NoError(e.db.CreateChannel(ctx, webhook))

	cases := []struct {
		method, path, body string
		want               int
	}{
		{http.MethodPost, "/orgs/acme/integrations/" + webhook.UID + "/agent-tokens", "", http.StatusBadRequest},
		{http.MethodPost, "/orgs/nope/integrations/" + e.a2a.UID + "/agent-tokens", "", http.StatusNotFound},
		{
			http.MethodGet, "/orgs/acme/integrations/00000000-0000-0000-0000-000000000000/agent-tokens", "",
			http.StatusNotFound,
		},
		{http.MethodPost, "/orgs/acme/integrations/" + e.a2a.UID + "/agent-tokens", "{", http.StatusBadRequest},
		{http.MethodDelete, "/orgs/acme/integrations/" + e.a2a.UID + "/agent-tokens/x", "", http.StatusNotFound},
		{http.MethodDelete, "/orgs/acme/integrations/" + webhook.UID + "/agent-tokens/x", "", http.StatusBadRequest},
	}

	for _, tc := range cases {
		rec := e.do(t, tc.method, tc.path, tc.body)
		r.GreaterOrEqual(rec.Code, tc.want, tc.path)
		r.Less(rec.Code, http.StatusInternalServerError, tc.path)
	}
}

func strPtr(value string) *string {
	return &value
}
