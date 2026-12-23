package agents_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/invopop/jsonschema"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
)

// The agent protocol is public: third-party workers implement it from the
// reference page web/docs/docs/internal/agent-websocket-protocol.md and from the JSON
// Schemas in schema/ (issue #1404). These tests keep both from drifting away
// from the Go frame types.
//
// Regenerate the schemas after a frame change:
//
//	UPDATE_GOLDEN=1 go test ./internal/agents/ -run TestProtocolSchemas

// protocolDocPath is the public reference page, relative to this package.
const protocolDocPath = "../../../web/docs/docs/internal/agent-websocket-protocol.md"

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
			"see https://docs.solidping.io/internal/agent-websocket-protocol for which fields each frame carries.",
	},
	{
		file:  "server-frame.schema.json",
		frame: &agents.ServerFrame{},
		title: "SolidPing agent protocol: server to worker frame",
		description: "Every frame the server sends on GET /api/v1/agent/ws. `type` selects the frame; " +
			"fields that do not belong to it are omitted. A worker ignores unknown frame types and " +
			"unknown fields. Generated from agents.ServerFrame: " +
			"see https://docs.solidping.io/internal/agent-websocket-protocol.",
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

// TestProtocolDocCoversFrames fails when a frame type, a wire field or an error
// code exists in the Go protocol but is not named in the public reference page.
func TestProtocolDocCoversFrames(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	raw, err := os.ReadFile(protocolDocPath)
	r.NoError(err)

	doc := string(raw)

	var names []string

	names = append(names,
		agents.MsgTypeEnroll, agents.MsgTypeDescribe, agents.MsgTypeClaim, agents.MsgTypeResult, agents.MsgTypeRotateKey,
		agents.MsgTypeRotateKeyProof, agents.MsgTypeSetParameter,
		agents.MsgTypeHello, agents.MsgTypeEnrolled, agents.MsgTypeJobs, agents.MsgTypeAck, agents.MsgTypeError,
		agents.MsgTypeJobsAvailable, agents.MsgTypeUploadRequest, agents.MsgTypeTraceRequest, agents.MsgTypeUpgrade,
		agents.MsgTypeRotateKeyChallenge, agents.MsgTypeRotateKeyRequest, agents.MsgTypeParameter,
		agents.RotationInvalidKey, agents.RotationInProgress, agents.RotationWeakerKey,
		agents.RotationDuplicateKey, agents.RotationNoChallenge, agents.RotationInvalidProof,
		agents.RotationConflict, agents.SealingKeyClassicCode, agents.UnknownParameterCode,
		agents.InvalidParameterCode, agents.RotateKeyCapability, agents.ParamMaxIdleSeconds,
		agents.HeaderBootID, agents.HeaderSignatureVersion, agents.SealingKindHybrid,
	)

	for _, frame := range []any{
		agents.ClientFrame{},
		agents.ServerFrame{},
		agents.AgentJob{},
		agents.AgentJobTunnel{},
		agents.TraceRequestFrame{},
		agents.SealingFingerprints{},
		checkerdef.Diagnostics{},
	} {
		names = append(names, jsonFieldNames(reflect.TypeOf(frame))...)
	}

	slices.Sort(names)
	names = slices.Compact(names)

	var missing []string

	for _, name := range names {
		// In prose (`name`) or as a key of a JSON example ("name":).
		quoted := regexp.QuoteMeta(name)
		pattern := regexp.MustCompile("`" + quoted + "`|\"" + quoted + "\":")
		if !pattern.MatchString(doc) {
			missing = append(missing, name)
		}
	}

	r.Empty(missing, "%s does not mention these protocol names: document them", protocolDocPath)

	// The versions the page quotes must be the current ones.
	r.Contains(doc, "`"+agents.MinAgentVersion+"`", "update MinAgentVersion in %s", protocolDocPath)
	r.Contains(doc, "`"+agents.MinSupportedAgentVersion+"`", "update MinSupportedAgentVersion in %s", protocolDocPath)
}

func jsonFieldNames(typ reflect.Type) []string {
	names := make([]string, 0, typ.NumField())

	for field := range typ.Fields() {
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		if name == "" || name == "-" {
			continue
		}

		names = append(names, name)
	}

	return names
}
