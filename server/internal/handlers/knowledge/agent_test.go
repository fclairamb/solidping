package knowledge_test

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/audit"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/knowledge"
	kn "github.com/fclairamb/solidping/server/internal/knowledge"
	"github.com/fclairamb/solidping/server/internal/teamaccess"
)

// agentCtx is the context of an AI agent's MCP call: its service-account user
// as the actor, and the integration it belongs to.
func (s *setup) agentCtx(t *testing.T, email string) context.Context {
	t.Helper()

	user := models.NewUser(email)
	require.NoError(t, s.db.CreateUser(t.Context(), user))

	integration := "integration-" + email

	return kn.WithAgent(audit.WithActor(t.Context(), audit.Actor{
		Type: models.ActorTypeAgent, UserUID: user.UID, AgentIntegrationUID: integration,
	}), integration)
}

func agentNote(scopeType, scopeUID, title, body string) *knowledge.CreateRequest {
	return &knowledge.CreateRequest{ScopeType: scopeType, ScopeUID: scopeUID, Kind: "note", Title: &title, Body: body}
}

func TestRunbookCreateAndTrigger(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	s := newSetup(t)

	book := s.create(t, &knowledge.CreateRequest{
		ScopeType: "group", ScopeUID: s.group.UID, Kind: "runbook", Title: strPtr("Disk full"), Body: "Clean /var",
		Trigger: &models.KnowledgeTrigger{CheckTypes: []string{"http"}, On: "any"},
	})
	r.Equal("runbook", book.Kind)
	r.Equal([]string{"http"}, book.Trigger.CheckTypes)

	updated, err := s.svc.Update(s.ctx, s.org.Slug, book.UID, &knowledge.UpdateRequest{
		Trigger: &models.KnowledgeTrigger{CheckTypes: []string{"tcp"}},
	})
	r.NoError(err)
	r.Equal(2, updated.Version, "a trigger change is a new version")
	r.Equal([]string{"tcp"}, updated.Trigger.CheckTypes)

	_, err = s.svc.Update(s.ctx, s.org.Slug, book.UID, &knowledge.UpdateRequest{
		Trigger: &models.KnowledgeTrigger{On: "never"},
	})
	r.ErrorIs(err, kn.ErrValidation)

	_, err = s.svc.Create(s.ctx, s.org.Slug, &knowledge.CreateRequest{
		ScopeType: "org", Kind: "runbook", Body: "no title",
	})
	r.ErrorIs(err, kn.ErrValidation)

	_, err = s.svc.Create(s.ctx, s.org.Slug, &knowledge.CreateRequest{
		ScopeType: "org", Kind: "note", Title: strPtr("t"), Body: "b", Trigger: &models.KnowledgeTrigger{On: "any"},
	})
	r.ErrorIs(err, kn.ErrValidation, "only a runbook has a trigger")
}

func TestTriggerMatches(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	s := newSetup(t)
	ctx := t.Context()

	tcp := models.NewCheck(s.org.UID, "db-port", "tcp")
	tcp.CheckGroupUID = &s.group.UID
	r.NoError(s.db.CreateCheck(ctx, tcp))

	outside := models.NewCheck(s.org.UID, "elsewhere", "http")
	r.NoError(s.db.CreateCheck(ctx, outside))

	label, err := s.db.GetOrCreateLabel(ctx, s.org.UID, "env", "prod")
	r.NoError(err)
	r.NoError(s.db.SetCheckLabels(ctx, s.check.UID, []string{label.UID}))

	match := func(scopeType, scopeUID string, trigger *models.KnowledgeTrigger) []string {
		resp, errMatch := s.svc.TriggerMatches(s.ctx, s.org.Slug, &knowledge.TriggerMatchRequest{
			ScopeType: scopeType, ScopeUID: scopeUID, Trigger: trigger,
		})
		r.NoError(errMatch)

		slugs := make([]string, 0, len(resp.Data))
		for _, check := range resp.Data {
			slugs = append(slugs, check.Slug)
		}

		return slugs
	}

	// The group covers its sub-group's check; a check outside never matches.
	r.ElementsMatch([]string{"api-health", "db-port"}, match("group", s.group.UID, nil))
	r.Equal([]string{"api-health"}, match("group", s.group.UID, &models.KnowledgeTrigger{CheckTypes: []string{"http"}}))
	r.Equal([]string{"api-health"}, match("group", s.group.UID, &models.KnowledgeTrigger{Labels: []string{"env:prod"}}))
	r.Empty(match("group", s.group.UID, &models.KnowledgeTrigger{Labels: []string{"env:dev"}}))
	r.Contains(match("org", "", nil), "elsewhere")
	r.Equal([]string{"api-health"}, match("check", s.check.UID, nil))

	_, err = s.svc.TriggerMatches(s.ctx, s.org.Slug, &knowledge.TriggerMatchRequest{
		ScopeType: "org", Trigger: &models.KnowledgeTrigger{On: "never"},
	})
	r.ErrorIs(err, kn.ErrValidation)
	_, err = s.svc.TriggerMatches(s.ctx, s.org.Slug, &knowledge.TriggerMatchRequest{ScopeType: "group", ScopeUID: "x"})
	r.ErrorIs(err, knowledge.ErrScopeNotFound)
	_, err = s.svc.TriggerMatches(s.ctx, "nope", &knowledge.TriggerMatchRequest{ScopeType: "org"})
	r.ErrorIs(err, knowledge.ErrOrganizationNotFound)
}

func TestAgentWritesOnlyItsNotes(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	s := newSetup(t)
	agent := s.agentCtx(t, "agent-a@agents.test")
	other := s.agentCtx(t, "agent-b@agents.test")

	// Any scope of its org, the org itself included, without any edit right.
	note, err := s.svc.Create(agent, s.org.Slug, agentNote("org", "", "Hint", "The VM reboots at 3am"))
	r.NoError(err)
	r.Equal("agent", note.AuthorType)
	r.Equal("active", note.Status)
	r.True(note.Unverified)
	r.False(note.CanEdit)

	created := s.events(t, models.EventTypeKnowledgeCreated)
	r.Len(created, 1)
	r.Equal(models.ActorTypeAgent, created[0].ActorType)
	r.Equal("integration-agent-a@agents.test", created[0].Payload[audit.PayloadKeyAgentIntegration])

	// Its own note: edited and archived.
	edited, err := s.svc.Update(agent, s.org.Slug, note.UID, &knowledge.UpdateRequest{Body: strPtr("Reboots at 4am")})
	r.NoError(err)
	r.Equal("agent", edited.AuthorType)
	r.True(edited.Unverified)

	// No context, runbook, nor anyone else's note.
	for _, kind := range []string{"context", "runbook"} {
		_, err = s.svc.Create(agent, s.org.Slug, &knowledge.CreateRequest{
			ScopeType: "org", Kind: kind, Title: strPtr("t"), Body: "b",
		})
		r.ErrorIs(err, knowledge.ErrAgentForbidden, kind)
	}

	human := s.create(t, &knowledge.CreateRequest{ScopeType: "org", Kind: "note", Title: strPtr("Human"), Body: "h"})
	ctxEntry := s.create(t, &knowledge.CreateRequest{ScopeType: "org", Kind: "context", Body: "ctx"})

	for _, uid := range []string{human.UID, ctxEntry.UID} {
		_, err = s.svc.Update(agent, s.org.Slug, uid, &knowledge.UpdateRequest{Body: strPtr("x")})
		r.ErrorIs(err, knowledge.ErrAgentForbidden)
	}

	_, err = s.svc.Update(other, s.org.Slug, note.UID, &knowledge.UpdateRequest{Body: strPtr("x")})
	r.ErrorIs(err, knowledge.ErrAgentForbidden, "another agent's note")
	r.ErrorIs(s.svc.Delete(agent, s.org.Slug, note.UID), knowledge.ErrAgentForbidden)
	_, err = s.svc.Validate(agent, s.org.Slug, note.UID)
	r.ErrorIs(err, knowledge.ErrAgentForbidden)
	_, err = s.svc.Revert(agent, s.org.Slug, note.UID, 1)
	r.ErrorIs(err, knowledge.ErrAgentForbidden)

	archived, err := s.svc.Update(agent, s.org.Slug, note.UID, &knowledge.UpdateRequest{Status: strPtr("archived")})
	r.NoError(err)
	r.Equal("archived", archived.Status)
}

func TestAgentNoteDuplicateAndValidation(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	s := newSetup(t)
	agent := s.agentCtx(t, "agent@agents.test")

	first, err := s.svc.Create(agent, s.org.Slug, agentNote("check", s.check.UID, "Hint", "Logs in /var/log/app"))
	r.NoError(err)

	again, err := s.svc.Create(agent, s.org.Slug, agentNote("check", s.check.UID, "Other title", "Logs in /var/log/app"))
	r.NoError(err)
	r.Equal(first.UID, again.UID, "the same body returns the first note")

	queue, err := s.svc.List(s.ctx, s.org.Slug, &knowledge.ListRequest{Unvalidated: true})
	r.NoError(err)
	r.Len(queue.Data, 1)

	// A viewer without team rights cannot validate.
	viewer := teamaccess.WithScope(kn.WithOrgEditor(s.ctx, false), teamaccess.None())
	_, err = s.svc.Validate(viewer, s.org.Slug, first.UID)
	r.ErrorIs(err, knowledge.ErrForbidden)

	validated, err := s.svc.Validate(s.ctx, s.org.Slug, first.UID)
	r.NoError(err)
	r.NotNil(validated.ValidatedAt)
	r.Equal(s.user.UID, *validated.ValidatedBy)
	r.False(validated.Unverified)
	r.Len(s.events(t, models.EventTypeKnowledgeValidated), 1)

	twice, err := s.svc.Validate(s.ctx, s.org.Slug, first.UID)
	r.NoError(err)
	r.Equal(validated.ValidatedAt.Unix(), twice.ValidatedAt.Unix())

	queue, err = s.svc.List(s.ctx, s.org.Slug, &knowledge.ListRequest{Unvalidated: true})
	r.NoError(err)
	r.Empty(queue.Data)

	// Editing an agent's note validates it.
	second, err := s.svc.Create(agent, s.org.Slug, agentNote("check", s.check.UID, "Hint 2", "Restart with systemctl"))
	r.NoError(err)

	edited, err := s.svc.Update(s.ctx, s.org.Slug, second.UID, &knowledge.UpdateRequest{Body: strPtr("Restart the unit")})
	r.NoError(err)
	r.NotNil(edited.ValidatedAt)
	r.Equal("user", edited.AuthorType)

	human := s.create(t, &knowledge.CreateRequest{ScopeType: "org", Kind: "note", Title: strPtr("H"), Body: "h"})
	_, err = s.svc.Validate(s.ctx, s.org.Slug, human.UID)
	r.ErrorIs(err, knowledge.ErrNotAgentNote)
	_, err = s.svc.Validate(s.ctx, s.org.Slug, "00000000-0000-0000-0000-000000000000")
	r.ErrorIs(err, knowledge.ErrEntryNotFound)
}

func TestAgentNoteLimits(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	s := newSetup(t)
	agent := s.agentCtx(t, "agent@agents.test")

	for i := range kn.MaxAgentNotesPerScopePerDay {
		_, err := s.svc.Create(agent, s.org.Slug, agentNote("check", s.check.UID, "n", "note "+strconv.Itoa(i)))
		r.NoError(err)
	}

	_, err := s.svc.Create(agent, s.org.Slug, agentNote("check", s.check.UID, "n", "note 21"))
	r.ErrorIs(err, knowledge.ErrAgentRateLimited)

	// Another scope has its own budget.
	_, err = s.svc.Create(agent, s.org.Slug, agentNote("group", s.group.UID, "n", "note 21"))
	r.NoError(err)

	// 50 unvalidated notes written over several days: the 51st is refused.
	old := time.Now().Add(-48 * time.Hour)

	for i := range kn.MaxUnvalidatedAgentNotesPerScope - 1 {
		entry := models.NewKnowledgeEntry(s.org.UID, models.KnowledgeKindNote)
		entry.CheckGroupUID = &s.sub.UID
		entry.Title = strPtr("old")
		entry.Body = "old " + strconv.Itoa(i)
		entry.AuthorType = models.KnowledgeAuthorAgent
		entry.CreatedAt = old
		r.NoError(s.db.CreateKnowledgeEntry(t.Context(), entry))
	}

	_, err = s.svc.Create(agent, s.org.Slug, agentNote("group", s.sub.UID, "n", "the 50th"))
	r.NoError(err)
	_, err = s.svc.Create(agent, s.org.Slug, agentNote("group", s.sub.UID, "n", "the 51st"))
	r.ErrorIs(err, knowledge.ErrTooManyUnvalidated)
}

func TestIncidentNotes(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	s := newSetup(t)
	agent := s.agentCtx(t, "agent@agents.test")

	incident := models.NewIncident(s.org.UID, s.check.UID, time.Now().Add(-time.Minute), "down")
	r.NoError(s.db.CreateIncident(t.Context(), incident))

	onGroup, err := s.svc.Create(agent, s.org.Slug, agentNote("group", s.group.UID, "g", "on the group"))
	r.NoError(err)
	_, err = s.svc.Create(s.ctx, s.org.Slug, agentNote("check", s.check.UID, "human", "by a person"))
	r.NoError(err)

	elsewhere := models.NewCheck(s.org.UID, "elsewhere", "http")
	r.NoError(s.db.CreateCheck(t.Context(), elsewhere))
	_, err = s.svc.Create(agent, s.org.Slug, agentNote("check", elsewhere.UID, "e", "elsewhere"))
	r.NoError(err)

	resp, err := s.svc.List(s.ctx, s.org.Slug, &knowledge.ListRequest{IncidentUID: incident.UID})
	r.NoError(err)
	r.Len(resp.Data, 1)
	r.Equal(onGroup.UID, resp.Data[0].UID)

	_, err = s.svc.List(s.ctx, s.org.Slug, &knowledge.ListRequest{IncidentUID: "00000000-0000-0000-0000-000000000000"})
	r.ErrorIs(err, knowledge.ErrIncidentNotFound)
}
