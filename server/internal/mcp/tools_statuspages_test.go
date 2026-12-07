package mcp

import (
	"context"
	"math"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/statuspages"
)

type statusPageToolCase struct {
	def             ToolDefinition
	wantTitle       string
	wantReadOnly    bool
	wantDestructive bool
}

func statusPageToolCases() []statusPageToolCase {
	return []statusPageToolCase{
		{listStatusPagesDef(), "List status pages", true, false},
		{getStatusPageDef(), "Get status page", true, false},
		{createStatusPageDef(), "Create status page", false, false},
		{updateStatusPageDef(), "Update status page", false, false},
		{deleteStatusPageDef(), "Delete status page", false, true},
		{listStatusPageSectionsDef(), "List status page sections", true, false},
		{createStatusPageSectionDef(), "Create status page section", false, false},
		{updateStatusPageSectionDef(), "Update status page section", false, false},
		{deleteStatusPageSectionDef(), "Delete status page section", false, true},
		{listStatusPageResourcesDef(), "List status page resources", true, false},
		{createStatusPageResourceDef(), "Create status page resource", false, false},
		{updateStatusPageResourceDef(), "Update status page resource", false, false},
		{deleteStatusPageResourceDef(), "Delete status page resource", false, true},
	}
}

func TestStatusPageToolDefinitions(t *testing.T) {
	t.Parallel()

	for _, tc := range statusPageToolCases() {
		t.Run(tc.def.Name, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)
			r.NotEmpty(tc.def.Name)
			r.NotEmpty(tc.def.Description)
			r.NotNil(tc.def.InputSchema)

			r.NotNil(tc.def.Annotations, "%s must declare annotations", tc.def.Name)
			r.Equal(tc.wantTitle, tc.def.Annotations.Title)
			r.Equal(tc.wantReadOnly, tc.def.Annotations.ReadOnlyHint)
			r.Equal(tc.wantDestructive, tc.def.Annotations.DestructiveHint)
			r.False(tc.def.Annotations.OpenWorldHint)

			r.NotNil(tc.def.OutputSchema, "%s must declare an output schema", tc.def.Name)
			schema, ok := tc.def.OutputSchema.(map[string]any)
			r.True(ok, "%s output schema must be an object schema", tc.def.Name)
			r.Equal(schemaTypeObject, schema[schemaKeyType])
		})
	}
}

// TestStatusPageToolDescriptionsDiscloseAuth pins the exact auth sentences the
// tool descriptions are required to carry.
func TestStatusPageToolDescriptionsDiscloseAuth(t *testing.T) {
	t.Parallel()

	const readSentence = "Read-only: works with mcp:read tokens."
	const writeSentence = "Requires the mcp scope (mcp:read tokens are refused) and at least the " +
		"user role in the organization."

	for _, tc := range statusPageToolCases() {
		t.Run(tc.def.Name, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)

			if tc.wantReadOnly {
				r.Contains(tc.def.Description, readSentence)
				return
			}

			r.Contains(tc.def.Description, writeSentence)
		})
	}
}

func TestStatusPageRequiredArgs(t *testing.T) {
	t.Parallel()

	handler := newTestHandler()

	tests := []struct {
		name        string
		tool        toolFunc
		args        map[string]any
		errContains string
	}{
		{
			name:        "get_status_page rejects empty identifier",
			tool:        handler.toolGetStatusPage,
			args:        map[string]any{},
			errContains: "identifier is required",
		},
		{
			name:        "create_status_page rejects missing name and slug",
			tool:        handler.toolCreateStatusPage,
			args:        map[string]any{},
			errContains: "name and slug are required",
		},
		{
			name:        "update_status_page rejects empty identifier",
			tool:        handler.toolUpdateStatusPage,
			args:        map[string]any{},
			errContains: "identifier is required",
		},
		{
			name:        "delete_status_page rejects empty identifier",
			tool:        handler.toolDeleteStatusPage,
			args:        map[string]any{},
			errContains: "identifier is required",
		},
		{
			name:        "list_status_page_sections rejects missing pageIdentifier",
			tool:        handler.toolListStatusPageSections,
			args:        map[string]any{},
			errContains: "pageIdentifier is required",
		},
		{
			name:        "create_status_page_section rejects missing args",
			tool:        handler.toolCreateStatusPageSection,
			args:        map[string]any{},
			errContains: "pageIdentifier, name, and slug are required",
		},
		{
			name:        "update_status_page_section rejects missing identifiers",
			tool:        handler.toolUpdateStatusPageSection,
			args:        map[string]any{"pageIdentifier": "p"},
			errContains: "pageIdentifier and sectionIdentifier are required",
		},
		{
			name:        "delete_status_page_section rejects missing identifiers",
			tool:        handler.toolDeleteStatusPageSection,
			args:        map[string]any{},
			errContains: "pageIdentifier and sectionIdentifier are required",
		},
		{
			name:        "list_status_page_resources rejects missing identifiers",
			tool:        handler.toolListStatusPageResources,
			args:        map[string]any{},
			errContains: "pageIdentifier and sectionIdentifier are required",
		},
		{
			name:        "create_status_page_resource rejects missing args",
			tool:        handler.toolCreateStatusPageResource,
			args:        map[string]any{},
			errContains: "pageIdentifier and sectionIdentifier are required",
		},
		{
			// A resource targets exactly one of a check or a check group
			// (spec 2026-08-01-03); neither is as invalid as both.
			name:        "create_status_page_resource rejects a missing target",
			tool:        handler.toolCreateStatusPageResource,
			args:        map[string]any{"pageIdentifier": "public", "sectionIdentifier": "core"},
			errContains: "exactly one of checkUid, checkGroupUid or selector is required",
		},
		{
			name: "create_status_page_resource rejects both targets",
			tool: handler.toolCreateStatusPageResource,
			args: map[string]any{
				"pageIdentifier": "public", "sectionIdentifier": "core",
				propCheckUID: "api", propCheckGroupUID: "web-frontend",
			},
			errContains: "exactly one of checkUid, checkGroupUid or selector is required",
		},
		{
			name:        "update_status_page_resource rejects missing args",
			tool:        handler.toolUpdateStatusPageResource,
			args:        map[string]any{},
			errContains: "pageIdentifier, sectionIdentifier, and resourceUid are required",
		},
		{
			name:        "delete_status_page_resource rejects missing args",
			tool:        handler.toolDeleteStatusPageResource,
			args:        map[string]any{},
			errContains: "pageIdentifier, sectionIdentifier, and resourceUid are required",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)
			result := tc.tool(context.Background(), "test-org", tc.args)
			r.True(result.IsError, "expected error for %s", tc.name)
			r.Contains(result.Content[0].Text, tc.errContains)
		})
	}
}

func TestBuildUpdateStatusPageRequest_PassThrough(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	args := map[string]any{
		schemaKeyName:        "New name",
		schemaKeySlug:        "new-slug",
		schemaKeyDescription: "details",
		"visibility":         "public",
		propIsDefault:        true,
		schemaKeyEnabled:     false,
		"showAvailability":   true,
		"showResponseTime":   false,
		"historyDays":        float64(30),
		"language":           "fr",
	}
	req := buildUpdateStatusPageRequest(args)

	r.NotNil(req.Name)
	r.Equal("New name", *req.Name)
	r.NotNil(req.Slug)
	r.Equal("new-slug", *req.Slug)
	r.NotNil(req.Description)
	r.Equal("details", *req.Description)
	r.NotNil(req.Visibility)
	r.Equal("public", *req.Visibility)
	r.NotNil(req.IsDefault)
	r.True(*req.IsDefault)
	r.NotNil(req.Enabled)
	r.False(*req.Enabled)
	r.NotNil(req.ShowAvailability)
	r.True(*req.ShowAvailability)
	r.NotNil(req.ShowResponseTime)
	r.False(*req.ShowResponseTime)
	r.NotNil(req.HistoryDays)
	r.Equal(30, *req.HistoryDays)
	r.NotNil(req.Language)
	r.Equal("fr", *req.Language)
}

func TestBuildUpdateStatusPageRequest_OmittedFieldsStayNil(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	req := buildUpdateStatusPageRequest(map[string]any{})
	r.Nil(req.Name)
	r.Nil(req.Slug)
	r.Nil(req.Description)
	r.Nil(req.Visibility)
	r.Nil(req.IsDefault)
	r.Nil(req.Enabled)
	r.Nil(req.ShowAvailability)
	r.Nil(req.ShowResponseTime)
	r.Nil(req.HistoryDays)
	r.Nil(req.Language)
}

// TestStatusPageResourceToolsCrossOrg pins finding N3 (security scan
// 2026-10-12) on the MCP surface: a member of evilco addressing acme's
// component through evilco's own page and section gets an error from
// update_status_page_resource and delete_status_page_resource, and the
// component is left as it was.
func TestStatusPageResourceToolsCrossOrg(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		tool func(h *Handler) toolFunc
		args map[string]any
	}{
		{
			name: "update",
			tool: func(h *Handler) toolFunc { return h.toolUpdateStatusPageResource },
			args: map[string]any{propPublicName: "pwned", propExplanation: "attacker text"},
		},
		{
			name: "delete",
			tool: func(h *Handler) toolFunc { return h.toolDeleteStatusPageResource },
			args: map[string]any{},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			env := newCoverEnv(t)
			ctx := t.Context()
			svc := env.handler.statusPagesSvc

			victimPage, err := svc.CreateStatusPage(ctx, env.org.Slug,
				&statuspages.CreateStatusPageRequest{Name: "Acme", Slug: "acme"})
			r.NoError(err)

			victimSection, err := svc.CreateSection(ctx, env.org.Slug, victimPage.UID,
				statuspages.CreateSectionRequest{Name: "Core", Slug: "core"})
			r.NoError(err)

			victimName := "Victim API"
			victimRes, err := svc.CreateResource(ctx, env.org.Slug, victimPage.UID, victimSection.UID,
				statuspages.CreateResourceRequest{CheckUID: env.check.UID, PublicName: &victimName})
			r.NoError(err)

			attacker := models.NewOrganization("evilco", "Evilco")
			r.NoError(env.handler.dbService.CreateOrganization(ctx, attacker))

			attackerPage, err := svc.CreateStatusPage(ctx, attacker.Slug,
				&statuspages.CreateStatusPageRequest{Name: "Evil", Slug: "evil"})
			r.NoError(err)

			attackerSection, err := svc.CreateSection(ctx, attacker.Slug, attackerPage.UID,
				statuspages.CreateSectionRequest{Name: "Core", Slug: "core"})
			r.NoError(err)

			args := map[string]any{
				propPageIdentifier:    attackerPage.UID,
				propSectionIdentifier: attackerSection.UID,
				propResourceUID:       victimRes.UID,
			}
			for k, v := range tc.args {
				args[k] = v
			}

			res := tc.tool(env.handler)(ctx, attacker.Slug, args)
			r.True(res.IsError, "a foreign resource must be refused: %v", res.Content)
			r.Contains(res.Content[0].Text, statuspages.ErrStatusPageResourceNotFound.Error())

			resources, err := svc.ListResources(ctx, env.org.Slug, victimPage.UID, victimSection.UID)
			r.NoError(err)
			r.Len(resources, 1, "the victim's component must still be listed")
			r.NotNil(resources[0].PublicName)
			r.Equal(victimName, *resources[0].PublicName)
			r.Nil(resources[0].Explanation)
		})
	}
}

// TestStatusPageToolsRefuseOutOfRangeHistoryDays: both MCP write tools refuse a
// historyDays outside 1..90 (spec 2026-11-16-01), and accept an in-range one.
func TestStatusPageToolsRefuseOutOfRangeHistoryDays(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	env := newCoverEnv(t)
	ctx := t.Context()

	for _, days := range []any{0, -1, 91, 2000000000} {
		res := env.handler.toolCreateStatusPage(ctx, env.org.Slug, map[string]any{
			schemaKeyName: "Acme", schemaKeySlug: "acme-bad", propHistoryDays: days,
		})
		r.True(res.IsError, "create with historyDays=%v must be refused", days)
		r.Contains(res.Content[0].Text, statuspages.ErrInvalidHistoryDays.Error())
	}

	created := env.handler.toolCreateStatusPage(ctx, env.org.Slug, map[string]any{
		schemaKeyName: "Acme", schemaKeySlug: "acme", propHistoryDays: 30,
	})
	r.False(created.IsError, "historyDays=30 must be accepted: %v", created.Content)

	for _, days := range []any{0, -1, 91, 2000000000} {
		res := env.handler.toolUpdateStatusPage(ctx, env.org.Slug, map[string]any{
			propIdentifier: "acme", propHistoryDays: days,
		})
		r.True(res.IsError, "update with historyDays=%v must be refused", days)
		r.Contains(res.Content[0].Text, statuspages.ErrInvalidHistoryDays.Error())
	}

	schema, ok := createStatusPageDef().InputSchema.(map[string]any)
	r.True(ok)
	props, ok := schema["properties"].(map[string]any)
	r.True(ok)
	prop, ok := props[propHistoryDays].(map[string]any)
	r.True(ok)
	r.Equal(statuspages.MaxHistoryDays, prop["maximum"])
	r.Equal(statuspages.MinHistoryDays, prop["minimum"])
}

// TestStatusPageResourceToolsAggregate covers the selector argument of the
// resource tools (spec 2026-12-06-02): an aggregate created from an object,
// its rule replaced from a JSON string, and the target rules.
func TestStatusPageResourceToolsAggregate(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	env := newCoverEnv(t)
	ctx := t.Context()
	svc := env.handler.statusPagesSvc

	page, err := svc.CreateStatusPage(ctx, env.org.Slug,
		&statuspages.CreateStatusPageRequest{Name: "Acme", Slug: "acme"})
	r.NoError(err)

	section, err := svc.CreateSection(ctx, env.org.Slug, page.UID,
		statuspages.CreateSectionRequest{Name: "Core", Slug: "core"})
	r.NoError(err)

	base := map[string]any{propPageIdentifier: page.UID, propSectionIdentifier: section.UID}
	with := func(extra map[string]any) map[string]any {
		args := map[string]any{}
		for k, v := range base {
			args[k] = v
		}

		for k, v := range extra {
			args[k] = v
		}

		return args
	}

	res := env.handler.toolCreateStatusPageResource(ctx, env.org.Slug, with(map[string]any{
		propCheckUID: env.check.UID, propResourceSelector: map[string]any{"checkUids": []string{env.check.UID}},
	}))
	r.True(res.IsError)
	r.Contains(res.Content[0].Text, "exactly one of checkUid, checkGroupUid or selector is required")

	res = env.handler.toolCreateStatusPageResource(ctx, env.org.Slug, with(map[string]any{
		propResourceSelector: math.Inf(1),
	}))
	r.True(res.IsError)
	r.Contains(res.Content[0].Text, "selector must be a JSON object")

	res = env.handler.toolCreateStatusPageResource(ctx, env.org.Slug, with(map[string]any{
		propResourceSelector: map[string]any{"checkUids": []string{env.check.UID}},
	}))
	r.True(res.IsError, "an aggregate needs a public name")

	res = env.handler.toolCreateStatusPageResource(ctx, env.org.Slug, with(map[string]any{
		propResourceSelector: map[string]any{"checkUids": []string{env.check.UID}},
		propPublicName:       "Core services",
	}))
	r.False(res.IsError, "%v", res.Content)

	resources, err := svc.ListResources(ctx, env.org.Slug, page.UID, section.UID)
	r.NoError(err)
	r.Len(resources, 1)
	r.NotNil(resources[0].Selector)
	r.Equal(1, *resources[0].MemberCount)

	res = env.handler.toolUpdateStatusPageResource(ctx, env.org.Slug, with(map[string]any{
		propResourceUID: resources[0].UID, propResourceSelector: `{"labels":{"tier":"core"}}`,
	}))
	r.False(res.IsError, "%v", res.Content)

	res = env.handler.toolUpdateStatusPageResource(ctx, env.org.Slug, with(map[string]any{
		propResourceUID: resources[0].UID, propResourceSelector: math.Inf(1),
	}))
	r.True(res.IsError)

	res = env.handler.toolUpdateStatusPageResource(ctx, env.org.Slug, with(map[string]any{
		propResourceUID: resources[0].UID, propResourceSelector: " ", propExplanation: "Our core",
	}))
	r.False(res.IsError, "%v", res.Content)

	resources, err = svc.ListResources(ctx, env.org.Slug, page.UID, section.UID)
	r.NoError(err)
	r.Equal(map[string]string{"tier": "core"}, resources[0].Selector.Labels)
	r.Equal("Our core", *resources[0].Explanation)
}
