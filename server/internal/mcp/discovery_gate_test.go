package mcp

import (
	"context"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/checks"
)

// A mutating tool runs with the discovery mark of its caller (spec
// 2026-12-19-02): only an admin may change the discovery settings of a check,
// as on the REST surface.
func TestMutatingToolsCarryTheDiscoveryGate(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	env := newWriteRoleEnv(t)

	env.handler.toolMap["create_check"] = func(ctx context.Context, _ string, _ map[string]any) ToolCallResult {
		return ToolCallResult{Content: []ContentBlock{{Type: "text", Text: strconv.FormatBool(checks.CanEditDiscovery(ctx))}}}
	}

	editor := func(role models.MemberRole) string {
		resp := env.call(t, "create_check", env.claims(env.users[role], scopeMCP))
		r.Nil(resp.Error)

		return toolResult(t, resp).Content[0].Text
	}

	r.Equal("false", editor(models.MemberRoleUser))
	r.Equal("true", editor(models.MemberRoleAdmin))
	r.Equal("true", editor(models.MemberRoleOwner))
}
