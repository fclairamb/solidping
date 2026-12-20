package mcp

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/auth"
	knowledgehandlers "github.com/fclairamb/solidping/server/internal/handlers/knowledge"
)

type knowledgeEnv struct {
	*writeRoleEnv

	check *models.Check
}

func newKnowledgeEnv(t *testing.T) *knowledgeEnv {
	t.Helper()

	env := &knowledgeEnv{writeRoleEnv: newWriteRoleEnv(t)}
	env.handler.knowledgeSvc = knowledgehandlers.NewService(env.handler.dbService)

	env.check = models.NewCheck(env.org.UID, "api-health", "http")
	require.NoError(t, env.handler.dbService.CreateCheck(t.Context(), env.check))

	return env
}

// rpc drives one JSON-RPC call through the full Handle path.
func (e *knowledgeEnv) rpc(t *testing.T, method string, params any, claims *auth.Claims) Response {
	t.Helper()

	raw, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	require.NoError(t, err)

	rec, req := makeRequest(t, http.MethodPost, string(raw), claims)
	require.NoError(t, e.handler.Handle(rec, req))
	require.Equal(t, http.StatusOK, rec.Code)

	return decodeResponse(t, rec)
}

func (e *knowledgeEnv) tool(
	t *testing.T, name string, args map[string]any, claims *auth.Claims,
) (map[string]any, bool) {
	t.Helper()

	resp := e.rpc(t, "tools/call", map[string]any{"name": name, "arguments": args}, claims)
	require.Nil(t, resp.Error, "%v", resp.Error)

	result, _ := resp.Result.(map[string]any)
	isError, _ := result["isError"].(bool)
	structured, _ := result["structuredContent"].(map[string]any)

	if isError {
		content, _ := result["content"].([]any)
		first, _ := content[0].(map[string]any)

		return map[string]any{"error": first["text"]}, true
	}

	return structured, false
}

func TestWriteKnowledgeRefusesReadOnlyTokens(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	env := newKnowledgeEnv(t)
	readOnly := env.claims(env.users[models.MemberRoleOwner], scopeMCPRead)

	resp := env.rpc(t, "tools/call", map[string]any{"name": toolWriteKnowledge, "arguments": map[string]any{
		"scopeType": "check", "scopeUid": env.check.UID, "kind": "context", "body": "x",
	}}, readOnly)
	r.NotNil(resp.Error)
	r.Equal(CodeForbidden, resp.Error.Code)
	r.Contains(resp.Error.Message, "mcp:read")

	// Positive control: the same token reads.
	out, isError := env.tool(t, toolListKnowledge, map[string]any{}, readOnly)
	r.False(isError, "%v", out)

	// A viewer's write token is refused by the role gate.
	resp = env.rpc(t, "tools/call", map[string]any{"name": toolWriteKnowledge, "arguments": map[string]any{}},
		env.claims(env.users[models.MemberRoleViewer], scopeMCP))
	r.NotNil(resp.Error)
	r.Equal(CodeForbidden, resp.Error.Code)
}

func TestKnowledgeTools(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	env := newKnowledgeEnv(t)
	user := env.claims(env.users[models.MemberRoleUser], scopeMCP)
	admin := env.claims(env.users[models.MemberRoleAdmin], scopeMCP)

	// A context by scope, then the same call again replaces it as a version.
	out, isError := env.tool(t, toolWriteKnowledge, map[string]any{
		"scopeType": "check", "scopeUid": "api-health", "kind": "context", "body": "Runs on web-01",
		"fields": map[string]any{"owner": "core team"},
	}, user)
	r.False(isError, "%v", out)
	uid, _ := out["uid"].(string)
	r.InEpsilon(1.0, out["version"], 0)

	out, isError = env.tool(t, toolWriteKnowledge, map[string]any{
		"scopeType": "check", "scopeUid": "api-health", "kind": "context", "body": "Runs on web-02",
	}, user)
	r.False(isError, "%v", out)
	r.Equal(uid, out["uid"])
	r.InEpsilon(2.0, out["version"], 0)

	// A note, then archived by uid.
	out, isError = env.tool(t, toolWriteKnowledge, map[string]any{
		"scopeType": "check", "scopeUid": env.check.UID, "kind": "note", "title": "Disk", "body": "fills on Sunday",
	}, user)
	r.False(isError, "%v", out)
	noteUID, _ := out["uid"].(string)

	out, isError = env.tool(t, toolWriteKnowledge, map[string]any{"uid": noteUID, "status": "archived"}, user)
	r.False(isError, "%v", out)
	r.Equal("archived", out["status"])

	// The org's knowledge needs an admin.
	args := map[string]any{"scopeType": "org", "kind": "context", "body": "x"}
	out, isError = env.tool(t, toolWriteKnowledge, args, user)
	r.True(isError)
	r.Contains(out["error"], "admin")

	out, isError = env.tool(t, toolWriteKnowledge, map[string]any{
		"scopeType": "org", "kind": "context", "body": "Acme runs on two datacenters",
	}, admin)
	r.False(isError, "%v", out)

	// Secrets are refused.
	out, isError = env.tool(t, toolWriteKnowledge, map[string]any{
		"scopeType": "check", "scopeUid": env.check.UID, "kind": "note", "title": "k",
		"body": "-----BEGIN OPENSSH PRIVATE KEY-----",
	}, user)
	r.True(isError)
	r.Contains(out["error"], "line 1")

	_, isError = env.tool(t, toolWriteKnowledge, map[string]any{"scopeType": "nope", "kind": "context"}, user)
	r.True(isError)
	_, isError = env.tool(t, toolWriteKnowledge, map[string]any{"uid": "00000000-0000-0000-0000-000000000000"}, user)
	r.True(isError)

	// Reads.
	out, isError = env.tool(t, toolListKnowledge, map[string]any{"scopeType": "check", "scopeUid": "api-health"}, user)
	r.False(isError, "%v", out)
	r.Len(out["data"], 2)

	_, isError = env.tool(t, toolListKnowledge, map[string]any{"kind": "playbook"}, user)
	r.True(isError)

	out, isError = env.tool(t, toolGetOpsContext, map[string]any{"checkUid": "api-health"}, user)
	r.False(isError, "%v", out)
	r.Contains(out["markdown"], "Runs on web-02")
	r.Contains(out["markdown"], "Acme runs on two datacenters")
	r.NotContains(out["markdown"], "fills on Sunday", "an archived note is not shown")
	r.Len(out["sources"], 2)

	incident := models.NewIncident(env.org.UID, env.check.UID, env.check.CreatedAt, "down")
	r.NoError(env.handler.dbService.CreateIncident(t.Context(), incident))

	out, isError = env.tool(t, toolGetOpsContext, map[string]any{"incidentUid": incident.UID}, user)
	r.False(isError, "%v", out)
	r.Contains(out["markdown"], "Runs on web-02")

	_, isError = env.tool(t, toolGetOpsContext, map[string]any{}, user)
	r.True(isError)
	_, isError = env.tool(t, toolGetOpsContext, map[string]any{"checkUid": "nope"}, user)
	r.True(isError)
}

func TestCheckContextResource(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	env := newKnowledgeEnv(t)
	user := env.claims(env.users[models.MemberRoleUser], scopeMCPRead)

	templates := env.rpc(t, "resources/templates/list", map[string]any{}, user)
	r.Nil(templates.Error)
	r.Contains(templates.Result, "resourceTemplates")

	uri := "solidping://orgs/" + env.org.Slug + "/checks/" + env.check.UID + "/context"
	resp := env.rpc(t, "resources/read", map[string]any{"uri": uri}, user)
	r.Nil(resp.Error, "%v", resp.Error)

	result, _ := resp.Result.(map[string]any)
	contents, _ := result["contents"].([]any)
	r.Len(contents, 1)

	first, _ := contents[0].(map[string]any)
	r.Equal(uri, first["uri"])
	r.Contains(first["text"], `"budgetBytes":32768`)

	for _, bad := range []string{
		"solidping://orgs/other-org/checks/" + env.check.UID + "/context",
		"solidping://orgs/" + env.org.Slug + "/checks//context",
		"solidping://orgs/" + env.org.Slug + "/checks/a/b/context",
		"solidping://orgs/" + env.org.Slug + "/checks/" + env.check.UID,
	} {
		resp = env.rpc(t, "resources/read", map[string]any{"uri": bad}, user)
		r.NotNil(resp.Error, bad)
		r.Equal(CodeNotFound, resp.Error.Code, bad)
	}

	resp = env.rpc(t, "resources/read", map[string]any{
		"uri": "solidping://orgs/" + env.org.Slug + "/checks/missing/context",
	}, user)
	r.NotNil(resp.Error)
	r.Equal(CodeNotFound, resp.Error.Code)
}
