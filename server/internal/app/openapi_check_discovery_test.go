package app

import (
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"github.com/fclairamb/solidping/server/internal/handlers/checks"
)

// TestOpenAPI_CheckDiscoveryMatchesTheResponse pins the discovery object of a
// check (spec 2026-12-19-03): the Check schema references CheckDiscovery,
// whose properties are exactly the JSON fields the server writes, and the list
// declares the goneFromSource filter.
func TestOpenAPI_CheckDiscoveryMatchesTheResponse(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	raw, err := openAPIFiles.ReadFile("openapi/openapi.yaml")
	r.NoError(err)

	var doc openAPISchemas
	r.NoError(yaml.Unmarshal(raw, &doc))

	r.Equal("#/components/schemas/CheckDiscovery", doc.Components.Schemas["Check"].Properties["discovery"].Ref)

	schema, ok := doc.Components.Schemas["CheckDiscovery"]
	r.True(ok)

	declared := make([]string, 0, len(schema.Properties))
	for name := range schema.Properties {
		declared = append(declared, name)
	}

	typ := reflect.TypeFor[checks.CheckDiscovery]()
	written := make([]string, 0, typ.NumField())

	for i := range typ.NumField() {
		name, _, _ := strings.Cut(typ.Field(i).Tag.Get("json"), ",")
		written = append(written, name)
	}

	sort.Strings(declared)
	sort.Strings(written)
	r.Equal(written, declared)

	r.Contains(string(raw), "- name: goneFromSource")
}
