package notifications

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
)

// a2aKnowledgeEnv is an org, a check with a context, and an incident of it,
// in a real database the sender assembles the knowledge from.
type a2aKnowledgeEnv struct {
	db       *sqlite.Service
	org      *models.Organization
	check    *models.Check
	incident *models.Incident
}

func newA2AKnowledgeEnv(t *testing.T, withKnowledge bool) *a2aKnowledgeEnv {
	t.Helper()

	r := require.New(t)
	ctx := t.Context()

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	org := models.NewOrganization("acme", "Acme")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	check := models.NewCheck(org.UID, "api-health", "http")
	r.NoError(dbSvc.CreateCheck(ctx, check))

	incident := models.NewIncident(org.UID, check.UID, check.CreatedAt, "down")
	r.NoError(dbSvc.CreateIncident(ctx, incident))

	if withKnowledge {
		entry := models.NewKnowledgeEntry(org.UID, models.KnowledgeKindContext)
		entry.CheckUID = &check.UID
		entry.Body = "Runs on web-01, logs in /var/log/api"
		r.NoError(dbSvc.CreateKnowledgeEntry(ctx, entry))
	}

	return &a2aKnowledgeEnv{db: dbSvc, org: org, check: check, incident: incident}
}

func (e *a2aKnowledgeEnv) payload(agentURL, eventType string) *Payload {
	payload := a2aTestPayload(models.JSONMap{
		A2ASettingAgentCardURL: agentURL,
		"instructions":         "INTEGRATION-INSTRUCTIONS",
	}, eventType)
	payload.Incident.UID = e.incident.UID
	payload.Incident.OrganizationUID = e.org.UID
	payload.Check.UID = e.check.UID

	return payload
}

func sentText(t *testing.T, agent *fakeA2AAgent, index int) (string, map[string]any) {
	t.Helper()

	calls, _ := agent.snapshot()
	require.Greater(t, len(calls), index)

	msg, _ := calls[index].Params["message"].(map[string]any)
	parts, _ := msg["parts"].([]any)
	require.Len(t, parts, 2)

	text, _ := parts[0].(map[string]any)["text"].(string)
	data, _ := parts[1].(map[string]any)["data"].(map[string]any)

	return text, data
}

func TestA2AHandoffCarriesTheKnowledge(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	env := newA2AKnowledgeEnv(t, true)
	agent := newFakeA2AAgent(t, nil)
	h := newA2AHarness(nil)
	h.jctx.DBService = env.db

	events := []string{
		eventTypeIncidentCreated, eventTypeIncidentReopened,
		eventTypeIncidentResolved, eventTypeIncidentAcknowledged,
	}

	for _, eventType := range events {
		payload := env.payload(agent.base(), eventType)
		payload.EventKey = "job-" + eventType
		r.NoError((&A2ASender{}).Send(t.Context(), h.jctx, payload))
	}

	contextURL := "https://solidping.acme.com/api/v1/orgs/acme/incidents/" + env.incident.UID + "/context"

	for i, eventType := range events {
		text, data := sentText(t, agent, i)
		r.Equal(contextURL, data["contextUrl"], eventType)

		if eventType == eventTypeIncidentCreated || eventType == eventTypeIncidentReopened {
			r.Contains(text, "Runs on web-01", eventType)
			r.Contains(text, "Knowledge written by the operators of this organization")

			// The integration's instructions first, then the knowledge, then the MCP hint.
			r.Less(strings.Index(text, "INTEGRATION-INSTRUCTIONS"), strings.Index(text, "Runs on web-01"))
			r.Less(strings.Index(text, "Runs on web-01"), strings.Index(text, "MCP tools"))
		} else {
			r.NotContains(text, "Runs on web-01", eventType)
		}
	}
}

func TestA2AHandoffSurvivesAnAssemblyError(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	env := newA2AKnowledgeEnv(t, true)
	agent := newFakeA2AAgent(t, nil)
	h := newA2AHarness(nil)
	h.jctx.DBService = env.db

	// The incident's check is gone: assembling fails, the message still goes.
	payload := env.payload(agent.base(), eventTypeIncidentCreated)
	payload.Check.UID = "00000000-0000-0000-0000-000000000000"
	payload.Incident.UID = "00000000-0000-0000-0000-000000000001"

	r.NoError((&A2ASender{}).Send(t.Context(), h.jctx, payload))

	text, data := sentText(t, agent, 0)
	r.NotContains(text, "Knowledge written by the operators")
	r.Contains(text, "INTEGRATION-INSTRUCTIONS")
	r.Contains(text, "record it as a note with write_knowledge", "the agent is invited to leave a note")
	r.NotEmpty(data["contextUrl"])

	// No database at all: same.
	h.jctx.DBService = nil
	payload = env.payload(agent.base(), eventTypeIncidentCreated)
	payload.EventKey = "job-nodb"
	r.NoError((&A2ASender{}).Send(t.Context(), h.jctx, payload))

	// Positive control: the same incident with knowledge carries it.
	h.jctx.DBService = env.db
	payload = env.payload(agent.base(), eventTypeIncidentCreated)
	payload.EventKey = "job-control"
	r.NoError((&A2ASender{}).Send(t.Context(), h.jctx, payload))

	text, _ = sentText(t, agent, 2)
	r.Contains(text, "Runs on web-01")
}

func TestA2AContextURL(t *testing.T) {
	t.Parallel()

	require.Empty(t, a2aContextURL("", "acme", "x"))
	require.Equal(t, "https://h/api/v1/orgs/acme/incidents/i-1/context", a2aContextURL("https://h/", "acme", "i-1"))
}
