package mcp

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// TestIncidentPublicationToolsCarryComponents (spec 2026-12-03-03): the
// publication tools take components with an impact level and return them,
// and an update that only changes impacts needs no body.
func TestIncidentPublicationToolsCarryComponents(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	env := newCoverEnv(t)
	ctx := t.Context()
	h := env.handler
	org := env.org.Slug

	page := models.NewStatusPage(env.org.UID, "Public", "public")
	r.NoError(h.dbService.CreateStatusPage(ctx, page))

	section := models.NewStatusPageSection(page.UID, "Core", "core", 1)
	r.NoError(h.dbService.CreateStatusPageSection(ctx, section))

	resource := models.NewStatusPageResource(section.UID, env.check.UID, 1)
	name := "API"
	resource.PublicName = &name
	r.NoError(h.dbService.CreateStatusPageResource(ctx, resource))

	pub := decodeResult(t, h.toolCreateStatusPageIncident(ctx, org, map[string]any{
		propPageIdentifier: "public", propTitle: "API trouble",
		propComponents: []any{
			map[string]any{"resourceUid": resource.UID, "impact": "major_outage"},
			"ignored",
		},
	}))
	pubUID, ok := pub["uid"].(string)
	r.True(ok)

	components, ok := pub[propComponents].([]any)
	r.True(ok)
	r.Len(components, 1)

	upd := decodeResult(t, h.toolCreateStatusPageIncidentUpdate(ctx, org, map[string]any{
		propPageIdentifier: "public", propPublicationUID: pubUID, propKind: "identified",
		propComponents: []any{map[string]any{"resourceUid": resource.UID, "impact": "partial_outage"}},
	}))
	changes, ok := upd["componentChanges"].([]any)
	r.True(ok)
	r.Len(changes, 1)

	patched := decodeResult(t, h.toolUpdateStatusPageIncident(ctx, org, map[string]any{
		propPageIdentifier: "public", propPublicationUID: pubUID,
		propComponents: []any{map[string]any{"resourceUid": resource.UID, "impact": "operational"}},
	}))
	r.Nil(patched[propComponents])

	bad := h.toolCreateStatusPageIncidentUpdate(ctx, org, map[string]any{
		propPageIdentifier: "public", propPublicationUID: pubUID, propKind: "info",
	})
	r.True(bad.IsError, "no body and no components")

	foreign := h.toolCreateStatusPageIncident(ctx, org, map[string]any{
		propPageIdentifier: "public", propTitle: "x",
		propComponents: []any{map[string]any{"resourceUid": "not-a-resource", "impact": "major_outage"}},
	})
	r.True(foreign.IsError)
}
