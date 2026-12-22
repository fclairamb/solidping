package mcp

// The `inverted` flag on the check tools (issue #1732): create_check and
// update_check expose a boolean input, map it onto the REST request via
// getBoolArg, and an omitted argument stays nil (leave-unchanged on update).

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/notifier"
)

func newInvertedToolEnv(t *testing.T) (*Handler, *sqlite.Service, context.Context, string, string) {
	t.Helper()
	r := require.New(t)
	ctx := t.Context()

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	creds, err := credentials.NewService(nil, nil)
	r.NoError(err)

	org := models.NewOrganization("inverted-org", "Inverted Org")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	h := NewHandler(dbSvc, notifier.NewLocalEventNotifier(), nil, nil, creds, nil, nil, nil)
	return h, dbSvc, ctx, org.Slug, org.UID
}

// TestCheckDefsExposeInverted pins the schema half: both tools document the
// boolean `inverted` argument.
func TestCheckDefsExposeInverted(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	for name, def := range map[string]ToolDefinition{"create": createCheckDef(), "update": updateCheckDef()} {
		schema, ok := def.InputSchema.(map[string]any)
		r.True(ok)
		props, ok := schema[schemaKeyProperties].(map[string]any)
		r.True(ok)
		prop, found := props["inverted"].(map[string]any)
		r.Truef(found, "%s exposes inverted", name)
		typ, _ := prop[schemaKeyType].(string)
		r.Equal("boolean", typ)
	}
}

// TestCheckToolsInvertedMapping proves the argument reaches the service:
// create with inverted:true stores true; update with inverted:false clears
// it; update with omitted stays nil (untouched).
func TestCheckToolsInvertedMapping(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	h, dbSvc, ctx, org, orgUID := newInvertedToolEnv(t)

	created := h.toolCreateCheck(ctx, org, map[string]any{
		"name": "Acme Flipped", "slug": "acme-flipped", "type": "http",
		"config": map[string]any{"url": "https://acme.com"}, "inverted": true,
	})
	r.False(created.IsError, "%v", created.Content)

	var createdCheck struct {
		UID      string `json:"uid"`
		Inverted bool   `json:"inverted"`
	}
	r.NoError(json.Unmarshal([]byte(created.Content[0].Text), &createdCheck))
	r.True(createdCheck.Inverted, "create_check with inverted:true must create an inverted check")

	// update with inverted:false clears the flag.
	updated := h.toolUpdateCheck(ctx, org, map[string]any{
		propIdentifier: createdCheck.UID, "inverted": false,
	})
	r.False(updated.IsError, "%v", updated.Content)
	var updatedCheck struct {
		Inverted bool `json:"inverted"`
	}
	r.NoError(json.Unmarshal([]byte(updated.Content[0].Text), &updatedCheck))
	r.False(updatedCheck.Inverted)

	// Re-set, then update WITHOUT the argument: the request must carry nil.
	reset := h.toolUpdateCheck(ctx, org, map[string]any{
		propIdentifier: createdCheck.UID, "inverted": true,
	})
	r.False(reset.IsError, "%v", reset.Content)

	omitted := h.toolUpdateCheck(ctx, org, map[string]any{
		propIdentifier: createdCheck.UID, "description": "still inverted",
	})
	r.False(omitted.IsError, "%v", omitted.Content)
	var omittedCheck struct {
		Inverted bool `json:"inverted"`
	}
	r.NoError(json.Unmarshal([]byte(omitted.Content[0].Text), &omittedCheck))
	r.True(omittedCheck.Inverted, "an omitted inverted argument must leave the flag untouched")

	// And the stored row agrees.
	stored, err := dbSvc.GetCheckByUidOrSlug(ctx, orgUID, "acme-flipped")
	r.NoError(err)
	r.True(stored.Inverted)
}
