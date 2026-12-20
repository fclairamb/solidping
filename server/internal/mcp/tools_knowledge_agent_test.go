package mcp

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/audit"
	"github.com/fclairamb/solidping/server/internal/db/models"
	knowledgehandlers "github.com/fclairamb/solidping/server/internal/handlers/knowledge"
	"github.com/fclairamb/solidping/server/internal/knowledge"
)

// newAgent creates the service-account user of an A2A integration (spec
// 2026-12-11-12), as the integration page does.
func (e *knowledgeEnv) newAgent(t *testing.T, name string) *models.User {
	t.Helper()

	ctx := t.Context()
	integration := models.NewIntegration(e.org.UID, models.ConnectionTypeA2A, name)
	require.NoError(t, e.handler.dbService.CreateChannel(ctx, integration))

	user := models.NewUser("agent-" + integration.UID + "@agents.solidping.invalid")
	user.AgentIntegrationUID = &integration.UID
	require.NoError(t, e.handler.dbService.CreateUser(ctx, user))
	require.NoError(t, e.handler.dbService.CreateOrganizationMember(ctx,
		models.NewOrganizationMember(e.org.UID, user.UID, models.MemberRoleViewer)))

	return user
}

func TestAgentTokenOverMCP(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	env := newKnowledgeEnv(t)
	agent := env.newAgent(t, "Triage bot")
	other := env.newAgent(t, "Other bot")
	token := env.claims(agent, scopeMCPRead, scopeKnowledgeWrite)

	// Positive control: it reads.
	_, isError := env.tool(t, toolListKnowledge, map[string]any{}, token)
	r.False(isError)

	// It writes a note on a scope it has no edit right on.
	note, isError := env.tool(t, toolWriteKnowledge, map[string]any{
		"scopeType": "check", "scopeUid": env.check.UID, "kind": "note", "title": "Hint", "body": "Logs in journald",
	}, token)
	r.False(isError, "%v", note)
	r.Equal("agent", note["authorType"])
	r.Equal(true, note["unverified"])

	events, err := env.handler.dbService.ListEvents(t.Context(), &models.ListEventsFilter{
		OrganizationUID: env.org.UID, EventTypes: []models.EventType{models.EventTypeKnowledgeCreated},
	})
	r.NoError(err)
	r.Len(events, 1)
	r.Equal(models.ActorTypeAgent, events[0].ActorType)
	r.Equal(*agent.AgentIntegrationUID, events[0].Payload[audit.PayloadKeyAgentIntegration])

	// It edits its own note.
	_, isError = env.tool(t, toolWriteKnowledge, map[string]any{"uid": note["uid"], "body": "Logs in /var/log"}, token)
	r.False(isError)

	// Another agent cannot.
	_, isError = env.tool(t, toolWriteKnowledge, map[string]any{"uid": note["uid"], "body": "x"},
		env.claims(other, scopeMCPRead, scopeKnowledgeWrite))
	r.True(isError)

	// No context, no runbook.
	for _, kind := range []string{"context", "runbook"} {
		_, isError = env.tool(t, toolWriteKnowledge, map[string]any{
			"scopeType": "check", "scopeUid": env.check.UID, "kind": kind, "title": "t", "body": "b",
		}, token)
		r.True(isError, kind)
	}

	// No other write tool.
	resp := env.rpc(t, "tools/call", map[string]any{"name": toolCreateCheck, "arguments": map[string]any{}}, token)
	r.NotNil(resp.Error)
	r.Equal(CodeForbidden, resp.Error.Code)

	// Not even with a full scope, which its tokens never carry.
	resp = env.rpc(t, "tools/call", map[string]any{"name": toolCreateCheck, "arguments": map[string]any{}},
		env.claims(agent, scopeMCP))
	r.NotNil(resp.Error)
	r.Contains(resp.Error.Message, "only writes with "+toolWriteKnowledge)

	// It reads one entry by uid.
	got, isError := env.tool(t, toolGetKnowledge, map[string]any{"uid": note["uid"]}, token)
	r.False(isError)
	r.Equal("Logs in /var/log", got["body"])

	_, isError = env.tool(t, toolGetKnowledge, map[string]any{}, token)
	r.True(isError)
	_, isError = env.tool(t, toolGetKnowledge, map[string]any{"uid": "00000000-0000-0000-0000-000000000000"}, token)
	r.True(isError)
}

func TestKnowledgeWriteScopeForPeople(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	env := newKnowledgeEnv(t)
	args := map[string]any{
		"scopeType": "check", "scopeUid": env.check.UID, "kind": "runbook", "title": "Disk full",
		"body": "Clean /var", "trigger": map[string]any{"checkTypes": []any{"http"}, "on": "any"},
	}

	// A person's knowledge:write token keeps the role gate: a viewer is refused.
	resp := env.rpc(t, "tools/call", map[string]any{"name": toolWriteKnowledge, "arguments": args},
		env.claims(env.users[models.MemberRoleViewer], scopeMCPRead, scopeKnowledgeWrite))
	r.NotNil(resp.Error)

	book, isError := env.tool(t, toolWriteKnowledge, args,
		env.claims(env.users[models.MemberRoleUser], scopeMCPRead, scopeKnowledgeWrite))
	r.False(isError, "%v", book)
	r.Equal("runbook", book["kind"])

	trigger, _ := book["trigger"].(map[string]any)
	r.Equal("any", trigger["on"])

	_, isError = env.tool(t, toolWriteKnowledge, map[string]any{"uid": book["uid"], "trigger": map[string]any{"on": 3}},
		env.claims(env.users[models.MemberRoleUser], scopeMCP))
	r.True(isError, "a malformed trigger")
}

// TestAgentNoteRateLimitedOverMCP: past the daily note limit of a scope, the
// write is refused with the RATE_LIMITED code, as over REST (spec 2026-12-11-12).
func TestAgentNoteRateLimitedOverMCP(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	env := newKnowledgeEnv(t)
	token := env.claims(env.newAgent(t, "Triage bot"), scopeMCPRead, scopeKnowledgeWrite)
	args := func(i int) map[string]any {
		return map[string]any{
			"scopeType": "check", "scopeUid": env.check.UID, "kind": "note",
			"title": fmt.Sprintf("Hint %d", i), "body": fmt.Sprintf("Logs in journald, unit %d", i),
		}
	}

	for i := range knowledge.MaxAgentNotesPerScopePerDay {
		_, isError := env.tool(t, toolWriteKnowledge, args(i), token)
		r.False(isError, "note %d", i)
	}

	resp := env.rpc(t, "tools/call", map[string]any{
		"name": toolWriteKnowledge, "arguments": args(knowledge.MaxAgentNotesPerScopePerDay),
	}, token)
	r.Nil(resp.Error)

	result, _ := resp.Result.(map[string]any)
	r.Equal(true, result["isError"])
	structured, _ := result["structuredContent"].(map[string]any)
	r.Equal("RATE_LIMITED", structured["code"])

	content, _ := result["content"].([]any)
	first, _ := content[0].(map[string]any)
	r.Contains(first["text"], "RATE_LIMITED")
}

func TestKnowledgeWriteErrorResultKeepsOtherErrors(t *testing.T) {
	t.Parallel()

	result := knowledgeWriteErrorResult(knowledgehandlers.ErrTooManyUnvalidated)
	require.True(t, result.IsError)
	require.Nil(t, result.StructuredContent)
	require.Equal(t, knowledgehandlers.ErrTooManyUnvalidated.Error(), result.Content[0].Text)
}
