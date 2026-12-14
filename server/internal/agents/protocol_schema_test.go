package agents_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/invopop/jsonschema"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/agents"
)

// The agent protocol is public: third-party workers implement it from the
// reference page internal/agent-websocket-protocol.md of the docs site
// (fclairamb/solidping-docs) and from the JSON Schemas in schema/ (issue #1404).
// These tests keep the schemas from drifting away from the Go frame types; the
// reference page is updated by hand in the docs repository.
//
// Regenerate the schemas after a frame change:
//
//	UPDATE_GOLDEN=1 go test ./internal/agents/ -run TestProtocolSchemas

const schemaIDBase = "https://solidping.io/schemas/agent-protocol/"

// protocolSchemas are the published documents: the two frame envelopes.
//
//nolint:gochecknoglobals // test table
var protocolSchemas = []struct {
	file        string
	frame       any
	title       string
	description string
}{
	{
		file:  "client-frame.schema.json",
		frame: &agents.ClientFrame{},
		title: "SolidPing agent protocol: worker to server frame",
		description: "Every frame a worker sends on GET /api/v1/agent/ws. `type` selects the frame; " +
			"fields that do not belong to it are omitted. Generated from agents.ClientFrame: " +
			"see https://solidping.io/docs/internal/agent-websocket-protocol for which fields each frame carries.",
	},
	{
		file:  "server-frame.schema.json",
		frame: &agents.ServerFrame{},
		title: "SolidPing agent protocol: server to worker frame",
		description: "Every frame the server sends on GET /api/v1/agent/ws. `type` selects the frame; " +
			"fields that do not belong to it are omitted. A worker ignores unknown frame types and " +
			"unknown fields. Generated from agents.ServerFrame: " +
			"see https://solidping.io/docs/internal/agent-websocket-protocol.",
	},
}

// requiredByDef are the properties always present in an object of that $defs
// entry (or of the root, ""). Everything else is optional on the wire.
//
//nolint:gochecknoglobals // test table
var requiredByDef = map[string][]string{
	"":                  {"type"},
	"AgentJob":          {"uid", "checkUid", "type", "period"},
	"AgentJobTunnel":    {"checkUid"},
	"TraceRequestFrame": {"address"},
}

func buildProtocolSchema(frame any, id, title, description string) ([]byte, error) {
	reflector := &jsonschema.Reflector{
		// Nothing is required unless requiredByDef says so: every field but
		// `type` belongs to some frame types only.
		RequiredFromJSONSchemaTags: true,
		AllowAdditionalProperties:  true,
		Mapper: func(t reflect.Type) *jsonschema.Schema {
			// A raw JSON value (set-parameter's value), not base64 bytes.
			if t == reflect.TypeFor[json.RawMessage]() {
				return &jsonschema.Schema{}
			}

			return nil
		},
	}

	schema := reflector.Reflect(frame)
	schema.ID = jsonschema.ID(id)
	schema.Title = title
	schema.Description = description

	root := schema
	if ref := strings.TrimPrefix(schema.Ref, "#/$defs/"); ref != "" && schema.Definitions[ref] != nil {
		root = schema.Definitions[ref]
	}

	for def, required := range requiredByDef {
		target := root
		if def != "" {
			target = schema.Definitions[def]
		}

		if target != nil {
			target.Required = required
		}
	}

	// capabilities is three-state: absent or null means "not reported", []
	// means "none" (see ClientFrame.Capabilities).
	if root.Properties != nil {
		if caps, ok := root.Properties.Get("capabilities"); ok {
			caps.Type = ""
			caps.OneOf = []*jsonschema.Schema{{Type: "array", Items: caps.Items}, {Type: "null"}}
			caps.Items = nil
		}
	}

	raw, err := json.MarshalIndent(schema, "", "  ")
	if err != nil {
		return nil, err
	}

	return append(raw, '\n'), nil
}

func TestProtocolSchemas(t *testing.T) {
	t.Parallel()

	for _, spec := range protocolSchemas {
		t.Run(spec.file, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)

			got, err := buildProtocolSchema(spec.frame, schemaIDBase+spec.file, spec.title, spec.description)
			r.NoError(err)

			path := filepath.Join("schema", spec.file)

			if os.Getenv("UPDATE_GOLDEN") != "" {
				r.NoError(os.WriteFile(path, got, 0o600))
			}

			want, err := os.ReadFile(path)
			r.NoError(err)
			r.True(bytes.Equal(want, got),
				"%s is stale: run `UPDATE_GOLDEN=1 go test ./internal/agents/ -run TestProtocolSchemas` and commit it",
				path)
		})
	}
}
