package mcp

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkfilter"
)

func TestParseLabelsArg(t *testing.T) {
	t.Parallel()

	t.Run("nil-typed object → empty map", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)
		out, errMsg := parseLabelsArg(map[string]any{})
		r.Empty(errMsg)
		r.NotNil(out)
		r.Empty(out)
	})

	t.Run("string values are forwarded", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)
		out, errMsg := parseLabelsArg(map[string]any{
			"env":  "prod",
			"team": "api",
		})
		r.Empty(errMsg)
		r.Equal(map[string]string{"env": "prod", "team": "api"}, out)
	})

	t.Run("non-object (string) is rejected with helpful message", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)
		out, errMsg := parseLabelsArg("env:prod")
		r.Nil(out)
		r.Contains(errMsg, "labels must be a JSON object")
	})

	t.Run("non-object (array) is rejected", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)
		out, errMsg := parseLabelsArg([]any{"env", "prod"})
		r.Nil(out)
		r.Contains(errMsg, "labels must be a JSON object")
	})

	t.Run("non-string value is rejected with key in message", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)
		out, errMsg := parseLabelsArg(map[string]any{"env": 123})
		r.Nil(out)
		r.Contains(errMsg, "labels.env must be a string")
	})

	t.Run("nil value is rejected", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)
		out, errMsg := parseLabelsArg(map[string]any{"env": nil})
		r.Nil(out)
		r.Contains(errMsg, "labels.env must be a string")
	})
}

func TestToolListChecks_LabelsTypeError(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	handler := newTestHandler()
	result := handler.toolListChecks(context.Background(), "test-org", map[string]any{
		"labels": "env:prod", // legacy string form, now rejected
	})
	r.True(result.IsError)
	r.Contains(result.Content[0].Text, "labels must be a JSON object")
}

// TestToolListChecks_CapsLabels: more than MaxLabelPairs labels is a tool
// error, while a small map still lists the matching checks.
func TestToolListChecks_CapsLabels(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := t.Context()
	h, org, _, _ := newServiceEnv(t)

	tooMany := make(map[string]any, checkfilter.MaxLabelPairs+1)
	for idx := range checkfilter.MaxLabelPairs + 1 {
		tooMany[fmt.Sprintf("key-%d", idx)] = "val"
	}

	result := h.toolListChecks(ctx, org.Slug, map[string]any{"labels": tooMany})
	r.True(result.IsError)
	r.Contains(result.Content[0].Text, checkfilter.ErrTooManyLabelPairs.Error())

	result = h.toolListChecks(ctx, org.Slug, map[string]any{"labels": map[string]any{"env": "prod"}})
	r.False(result.IsError, "%v", result.Content)
	r.Contains(result.Content[0].Text, "acme-api")
}

func TestListChecksDef_LabelsIsObject(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	def := listChecksDef()
	schema, ok := def.InputSchema.(map[string]any)
	r.True(ok)
	props, ok := schema[schemaKeyProperties].(map[string]any)
	r.True(ok)
	labelsProp, ok := props[propLabels].(map[string]any)
	r.True(ok)
	r.Equal(schemaTypeObject, labelsProp[schemaKeyType])
	desc, ok := labelsProp[schemaKeyDescription].(string)
	r.True(ok)
	r.Contains(desc, "JSON object")
	r.Contains(desc, "env")
}

func TestUpdateCheckDef_RegionsDoesNotClaimToPause(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	def := updateCheckDef()
	schema, ok := def.InputSchema.(map[string]any)
	r.True(ok)
	props, ok := schema[schemaKeyProperties].(map[string]any)
	r.True(ok)
	regionsProp, ok := props[schemaKeyRegions].(map[string]any)
	r.True(ok)
	desc, ok := regionsProp[schemaKeyDescription].(string)
	r.True(ok)
	r.NotContains(strings.ToLower(desc), "pause")
	r.Contains(strings.ToLower(desc), "default")
}

func TestUpdateCheckDef_EnabledMentionsPause(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	def := updateCheckDef()
	schema, ok := def.InputSchema.(map[string]any)
	r.True(ok)
	props, ok := schema[schemaKeyProperties].(map[string]any)
	r.True(ok)
	enabledProp, ok := props[schemaKeyEnabled].(map[string]any)
	r.True(ok)
	desc, ok := enabledProp[schemaKeyDescription].(string)
	r.True(ok)
	r.Contains(strings.ToLower(desc), "pause")
}

func TestCreateCheckDef_RegionsDoesNotClaimAllOrgRegions(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	def := createCheckDef()
	schema, ok := def.InputSchema.(map[string]any)
	r.True(ok)
	props, ok := schema[schemaKeyProperties].(map[string]any)
	r.True(ok)
	regionsProp, ok := props[schemaKeyRegions].(map[string]any)
	r.True(ok)
	desc, ok := regionsProp[schemaKeyDescription].(string)
	r.True(ok)
	r.NotContains(desc, "all org regions")
}

// TestCheckDefsExposePlacement: create_check and update_check expose the
// placement fields (spec 2026-09-25-06), and the regions wording explains that
// an explicit list pins while an omitted one is placed automatically.
func TestCheckDefsExposePlacement(t *testing.T) {
	t.Parallel()

	for name, def := range map[string]ToolDefinition{"create": createCheckDef(), "update": updateCheckDef()} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			schema, ok := def.InputSchema.(map[string]any)
			r.True(ok)
			props, ok := schema[schemaKeyProperties].(map[string]any)
			r.True(ok)

			for _, key := range []string{schemaKeyPlacement, "regionCount", "regionPool"} {
				prop, found := props[key].(map[string]any)
				r.Truef(found, "%s exposes %s", name, key)
				desc, _ := prop[schemaKeyDescription].(string)
				r.NotEmpty(desc)
			}

			regionsProp, ok := props[schemaKeyRegions].(map[string]any)
			r.True(ok)
			desc, _ := regionsProp[schemaKeyDescription].(string)
			r.Contains(strings.ToLower(desc), "pinned")
			r.Contains(strings.ToLower(desc), "automatic")
			r.Contains(strings.ToLower(desc), "default")
		})
	}
}

// TestCheckDefsExposeFailQuorum: create_check and update_check expose the
// multi-region quorum (spec 2026-09-25-10), and the argument is read as a
// string or a number.
func TestCheckDefsExposeFailQuorum(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	for name, def := range map[string]ToolDefinition{"create": createCheckDef(), "update": updateCheckDef()} {
		schema, ok := def.InputSchema.(map[string]any)
		r.True(ok)
		props, ok := schema[schemaKeyProperties].(map[string]any)
		r.True(ok)
		prop, found := props["failQuorum"].(map[string]any)
		r.Truef(found, "%s exposes failQuorum", name)
		desc, _ := prop[schemaKeyDescription].(string)
		r.Contains(desc, "majority")
		r.Contains(desc, "regional issue")
	}

	r.Nil(failQuorumArg(map[string]any{}))
	r.Nil(failQuorumArg(map[string]any{"failQuorum": nil}))
	r.Equal("majority", string(*failQuorumArg(map[string]any{"failQuorum": "majority"})))
	r.Equal("2", string(*failQuorumArg(map[string]any{"failQuorum": float64(2)})))
	r.Equal("2.5", string(*failQuorumArg(map[string]any{"failQuorum": 2.5})))
}
