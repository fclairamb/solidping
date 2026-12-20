package dbcontract

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// runEventActorAgent: the events.actor_type check constraint admits 'agent'
// (spec 2026-12-11-12) on both engines, and still refuses an unknown actor.
func runEventActorAgent(t *testing.T, fix *fixture) {
	t.Helper()

	ctx := t.Context()
	must := require.New(t)

	event := models.NewEvent(fix.org.UID, models.EventTypeKnowledgeCreated, models.ActorTypeAgent)
	event.ActorUID = &fix.user.UID
	must.NoError(fix.svc.CreateEvent(ctx, event))

	events, err := fix.svc.ListEvents(ctx, &models.ListEventsFilter{
		OrganizationUID: fix.org.UID, EventTypes: []models.EventType{models.EventTypeKnowledgeCreated},
	})
	must.NoError(err)
	must.Len(events, 1)
	must.Equal(models.ActorTypeAgent, events[0].ActorType)

	// Negative control: the constraint is still there.
	bogus := models.NewEvent(fix.org.UID, models.EventTypeKnowledgeCreated, models.ActorType("robot"))
	must.Error(fix.svc.CreateEvent(ctx, bogus))
}
