package usage_test

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/usage"
)

const (
	schemaPath = "schema/usage-ping.v1.schema.json"
	samplePath = "schema/usage-ping.v1.sample.json"
)

func compileSchema(t *testing.T) *jsonschema.Schema {
	t.Helper()

	compiler := jsonschema.NewCompiler()
	compiler.AssertFormat()

	schema, err := compiler.Compile(schemaPath)
	require.NoError(t, err)

	return schema
}

// validate checks one JSON document against the published schema.
func validate(t *testing.T, schema *jsonschema.Schema, raw []byte) error {
	t.Helper()

	instance, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	require.NoError(t, err)

	return schema.Validate(instance)
}

func readSample(t *testing.T) map[string]any {
	t.Helper()

	raw, err := os.ReadFile(samplePath)
	require.NoError(t, err)

	var sample map[string]any
	require.NoError(t, json.Unmarshal(raw, &sample))

	return sample
}

func TestSampleMatchesSchema(t *testing.T) {
	t.Parallel()

	raw, err := os.ReadFile(samplePath)
	require.NoError(t, err)
	require.NoError(t, validate(t, compileSchema(t), raw))
}

// TestSchemaRejects is the positive control of the two other tests: the schema
// must be able to say no.
func TestSchemaRejects(t *testing.T) {
	t.Parallel()

	section := func(sample map[string]any, name string) map[string]any {
		out, ok := sample[name].(map[string]any)
		require.True(t, ok)

		return out
	}

	cases := map[string]func(sample map[string]any){
		"missing installUid":    func(s map[string]any) { delete(s, "installUid") },
		"installUid not a UUID": func(s map[string]any) { s["installUid"] = "acme" },
		"another schemaVersion": func(s map[string]any) { s["schemaVersion"] = 2 },
		"date without a time":   func(s map[string]any) { s["date"] = "2026-12-04" },
		"unknown root field":    func(s map[string]any) { s["orgName"] = "acme" },
		"unknown context field": func(s map[string]any) { section(s, "context")["hostname"] = "acme" },
		"unknown metrics field": func(s map[string]any) { section(s, "metrics")["checkNames"] = 3 },
		"unknown runtime":       func(s map[string]any) { section(s, "context")["runtime"] = "acme" },
		"negative count":        func(s map[string]any) { section(s, "metrics")["users"] = -1 },
		"unknown agent wrapper": func(s map[string]any) {
			section(section(s, "metrics"), "agents")["byWrapper24h"] = map[string]any{"acme": 1}
		},
		"type key typed by a user": func(s map[string]any) {
			section(s, "metrics")["checksByType"] = map[string]any{"My Check": 1}
		},
	}

	schema := compileSchema(t)

	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			sample := readSample(t)
			mutate(sample)

			raw, err := json.Marshal(sample)
			require.NoError(t, err)
			require.Error(t, validate(t, schema, raw))
		})
	}
}

// TestBuiltReportMatchesSchema keeps the schema and the code together: a field
// added to Report without its schema entry fails here.
func TestBuiltReportMatchesSchema(t *testing.T) {
	t.Parallel()

	svc := newDB(t)
	_, err := usage.EnsureIdentity(t.Context(), svc, time.Now())
	require.NoError(t, err)

	report := build(t, usage.Deps{DB: svc, Config: testConfig()})

	require.NoError(t, validate(t, compileSchema(t), []byte(mustJSON(t, report))))
}
