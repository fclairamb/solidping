package db_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db"
)

func TestMergeConfigPatch(t *testing.T) {
	t.Parallel()

	stored := map[string]any{"url": "https://acme.com", "format": "statuspage"}

	merged, changed := db.MergeConfigPatch(stored,
		map[string]any{"url": "https://acme.com", "format": "x", "pageSlug": "acme"})
	require.True(t, changed)
	require.Equal(t, map[string]any{"url": "https://acme.com", "format": "statuspage", "pageSlug": "acme"}, merged)
	require.NotContains(t, stored, "pageSlug", "the stored map is not mutated")

	_, changed = db.MergeConfigPatch(stored, map[string]any{"url": "https://other.com", "pageSlug": "acme"})
	require.False(t, changed, "url guard")

	_, changed = db.MergeConfigPatch(stored, map[string]any{"pageSlug": "acme"})
	require.False(t, changed, "no guard")

	_, changed = db.MergeConfigPatch(stored, nil)
	require.False(t, changed)
}
