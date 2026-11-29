package incidents_test

import (
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/incidents"
)

const postmortemGolden = "testdata/postmortem_draft.golden.md"

// TestRenderPostmortemDraftGolden pins the deterministic post-mortem template
// (spec 2026-11-29-04) against a fixture timeline. Regenerate with
// UPDATE_GOLDEN=1 go test -run TestRenderPostmortemDraftGolden.
func TestRenderPostmortemDraftGolden(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	start := time.Date(2026, 11, 29, 9, 58, 0, 0, time.UTC)
	resolved := start.Add(92 * time.Minute)
	title := "Payments are slow"
	description := "Checkout takes 30 s; customers complain on the support line."
	bob := "user-bob"

	incident := &models.Incident{
		UID: "inc-1", Number: 42, Title: &title, Description: &description,
		Source: models.IncidentSourceDeclared, State: models.IncidentStateResolved,
		StartedAt: start, ResolvedAt: &resolved,
		Details: models.JSONMap{"severity": "critical"},
	}

	event := func(offset time.Duration, kind models.EventType, actor *string, payload models.JSONMap) *models.Event {
		return &models.Event{EventType: kind, ActorUID: actor, Payload: payload, CreatedAt: start.Add(offset)}
	}

	events := []*models.Event{
		event(0, models.EventTypeIncidentCreated, &bob, models.JSONMap{
			"source": "declared", "via": "slack", "slack_username": "bob",
		}),
		event(3*time.Minute, models.EventTypeIncidentAcknowledged, nil, models.JSONMap{
			"via": "slack", "slack_username": "alice",
		}),
		event(10*time.Minute, models.EventTypeIncidentEscalated, nil, models.JSONMap{}),
		event(20*time.Minute, models.EventTypeIncidentComment, &bob, models.JSONMap{
			"text": "Update (identified): the payment\nprovider is rate limiting us", "authorName": "bob",
		}),
		event(30*time.Minute, models.EventTypeStatusPageIncidentPublished, nil, models.JSONMap{}),
		event(40*time.Minute, models.EventTypeIncidentComment, &bob, models.JSONMap{"text": "web note"}),
		event(50*time.Minute, models.EventTypeIncidentPostmortemUpdated, &bob, models.JSONMap{}),
		event(92*time.Minute, models.EventTypeIncidentResolved, &bob, models.JSONMap{
			"via": "web", "note": "provider lifted the limit", "resolution_type": "manual",
		}),
	}

	got := incidents.RenderPostmortemDraft(&incidents.PostmortemDraftInput{
		Incident:  incident,
		CheckName: "Checkout API",
		Events:    events,
		UserNames: map[string]string{bob: "Bob Martin"},
	})

	if os.Getenv("UPDATE_GOLDEN") != "" {
		r.NoError(os.WriteFile(postmortemGolden, []byte(got), 0o600))
	}

	want, err := os.ReadFile(postmortemGolden)
	r.NoError(err)
	r.Equal(string(want), got)
}

// TestRenderPostmortemDraftCheckIncident: an auto-resolved check incident
// with no description and no events still renders every section.
func TestRenderPostmortemDraftCheckIncident(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	start := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	resolved := start.Add(45 * time.Second)
	title := "api is down"

	got := incidents.RenderPostmortemDraft(&incidents.PostmortemDraftInput{
		Incident: &models.Incident{Title: &title, StartedAt: start, ResolvedAt: &resolved},
	})

	r.Contains(got, "# Post-mortem: api is down\n")
	r.Contains(got, "- **Duration:** 45s\n")
	r.Contains(got, "- **Affected:** no check (declared incident)\n")
	r.Contains(got, "_No events recorded._")
	r.NotContains(got, "Severity")
}
