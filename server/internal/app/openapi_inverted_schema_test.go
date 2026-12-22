package app

// The `inverted` flag on the published API surface (issue #1732): Check,
// CreateCheckRequest, UpdateCheckRequest and UpsertCheckRequest must all
// declare it, so the generated client (server/pkg/client) can carry it.

import (
	"testing"

	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

// TestOpenAPI_CheckSchemasDeclareInverted pins the inverted property onto the
// four check schemas it belongs on. BulkCheckChanges deliberately does NOT
// have it (bulk PATCH is a per-check decision, documented non-goal) and
// CheckVersionSnapshot deliberately does not either (a toggle is not a new
// version, same rule as degradedEnabled).
func TestOpenAPI_CheckSchemasDeclareInverted(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	raw, err := openAPIFiles.ReadFile("openapi/openapi.yaml")
	r.NoError(err)

	var doc openAPIPropertyNames
	r.NoError(yaml.Unmarshal(raw, &doc))

	for _, name := range []string{"Check", "CreateCheckRequest", "UpdateCheckRequest", "UpsertCheckRequest"} {
		schema, ok := doc.Components.Schemas[name]
		r.Truef(ok, "%s schema exists", name)
		_, found := schema.Properties["inverted"]
		r.Truef(found, "%s declares inverted", name)
	}

	// Non-goals stay clean of the field.
	for _, name := range []string{"BulkCheckChanges", "CheckVersionSnapshot"} {
		schema, ok := doc.Components.Schemas[name]
		if !ok {
			continue
		}
		_, found := schema.Properties["inverted"]
		r.Falsef(found, "%s must not declare inverted", name)
	}
}
