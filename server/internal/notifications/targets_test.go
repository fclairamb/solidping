package notifications

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/app/services"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/i18n"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
)

func TestTargetsText(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	r.Empty(TargetsText(nil))
	r.Empty(TargetsLine(&Payload{}))

	two := &Payload{Targets: []IncidentTarget{
		{CheckUID: "c1", Name: "API"},
		{CheckGroupUID: "g1", Name: "Payments"},
	}}
	r.Equal("API, Payments (group)", TargetsText(two))
	r.Equal("Affects: API, Payments (group)", TargetsLine(two))

	many := &Payload{}
	for i := range 13 {
		many.Targets = append(many.Targets, IncidentTarget{CheckUID: strconv.Itoa(i), Name: fmt.Sprintf("check-%d", i)})
	}

	text := TargetsText(many)
	r.True(strings.HasSuffix(text, "check-9 and 3 more"), text)
	r.NotContains(text, "check-10")

	var builder strings.Builder
	builder.WriteString("Body")
	writeRegionLine(&builder, two)
	r.Equal("Body\nAffects: API, Payments (group)", builder.String())
}

func TestIncidentTargetJSON(t *testing.T) {
	t.Parallel()

	raw, err := json.Marshal(IncidentTarget{CheckGroupUID: "g1", Slug: "payments", Name: "Payments"})
	require.NoError(t, err)
	require.JSONEq(t, `{"checkGroupUid":"g1","slug":"payments","name":"Payments"}`, string(raw))
}

// TestTargetsInBodies: the webhook carries every target, Slack and email name
// them, and a payload without targets is unchanged.
func TestTargetsInBodies(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	name := "Payments are slow"
	payload := &Payload{
		EventType: "incident.created",
		Incident:  &models.Incident{UID: "i1", Source: models.IncidentSourceDeclared, Title: &name},
		Check:     &models.Check{Name: &name},
		Targets:   []IncidentTarget{{CheckUID: "c1", Name: "API"}, {CheckGroupUID: "g1", Name: "Payments"}},
	}

	webhook := (&WebhookSender{}).buildPayload(payload)
	r.Len(webhook.Data.Incident.Targets, 2)

	fields := appendSlackRegionField(nil, payload)
	r.Len(fields, 1)
	r.Contains(fields[0].Text, "API, Payments (group)")

	payload.Targets = nil
	r.Empty((&WebhookSender{}).buildPayload(payload).Data.Incident.Targets)
	r.Empty(appendSlackRegionField(nil, payload))
}

// TestTargetsInEmail: the incident email names the declared incident's targets.
func TestTargetsInEmail(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	name := "Payments are slow"
	payload := &Payload{
		EventType: "incident.created",
		Incident:  &models.Incident{UID: "i1", Source: models.IncidentSourceDeclared, Title: &name},
		Check:     &models.Check{Name: &name},
		Targets:   []IncidentTarget{{CheckUID: "c1", Name: "API"}, {CheckGroupUID: "g1", Name: "Payments"}},
	}

	jctx := &jobdef.JobContext{Services: &services.Registry{EmailFormatter: newTestFormatter(t)}}
	content, err := (&EmailSender{}).buildEmailContent(jctx, i18n.English, payload, "", "")
	r.NoError(err)
	r.Contains(content.htmlBody, "API, Payments (group)")
	r.Contains(content.textBody, "Affects: API, Payments (group)")
}
