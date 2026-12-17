package checkversion_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkversion"
)

// TestTemplateHash (spec 2026-12-17-30): parsed and canonical, so key order
// and formatting do not matter, and only type, config and period count.
func TestTemplateHash(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	decode := func(raw string) map[string]any {
		out := map[string]any{}
		r.NoError(json.Unmarshal([]byte(raw), &out))

		return out
	}

	base := &checkversion.Snapshot{
		Name: "Keycloak login", Slug: "keycloak-login", Type: "js", Period: "00:05:00",
		Config: decode(`{"script": "return {}", "env": {"A": "1", "B": "2"}, "timeout": 30}`),
	}

	hash, err := checkversion.TemplateHash(base)
	r.NoError(err)
	r.Len(hash, 64)

	reordered := &checkversion.Snapshot{
		Name: "Another name", Slug: "another", Type: "js", Period: "00:05:00",
		Description: "different", Regions: []string{"eu1"}, Enabled: true,
		Labels: map[string]string{"env": "prod"},
		Config: map[string]any{"timeout": 30, "env": map[string]any{"B": "2", "A": "1"}, "script": "return {}"},
	}

	same, err := checkversion.TemplateHash(reordered)
	r.NoError(err)
	r.Equal(hash, same, "key order, name, labels and regions are not part of the hash")

	for _, changed := range []*checkversion.Snapshot{
		{Type: "js", Period: "00:10:00", Config: base.Config},
		{Type: "http", Period: "00:05:00", Config: base.Config},
		{Type: "js", Period: "00:05:00", Config: decode(`{"script": "return {}", "env": {"A": "1"}, "timeout": 30}`)},
	} {
		other, otherErr := checkversion.TemplateHash(changed)
		r.NoError(otherErr)
		r.NotEqual(hash, other)
	}

	empty, err := checkversion.TemplateHash(&checkversion.Snapshot{Type: "js"})
	r.NoError(err)
	r.Len(empty, 64)

	_, err = checkversion.TemplateHash(&checkversion.Snapshot{Type: "js", Config: map[string]any{"bad": func() {}}})
	r.Error(err)
}
