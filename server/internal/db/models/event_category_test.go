package models_test

import (
	"os"
	"regexp"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// TestEventCategoriesCoverEveryEventType parses the EventType constants of
// event.go and fails when one's family is missing from EventCategories: a new
// family must be classed as default or opt-in for the audit streams.
func TestEventCategoriesCoverEveryEventType(t *testing.T) {
	t.Parallel()

	source, err := os.ReadFile("event.go")
	require.NoError(t, err)

	matches := regexp.MustCompile(`EventType\w+\s+EventType\s*=\s*"([^"]+)"`).FindAllStringSubmatch(string(source), -1)
	require.Greater(t, len(matches), 50, "the parser must find the constants")

	for _, match := range matches {
		require.True(t, models.IsEventCategory(models.EventCategory(match[1])),
			"family of %s is missing from models.EventCategories", match[1])
	}
}

func TestAuditStreamCategorySets(t *testing.T) {
	t.Parallel()

	must := require.New(t)

	must.Len(models.DefaultAuditStreamCategories(), 13)
	must.Len(models.OptInAuditStreamCategories(), 6)
	must.Len(models.EventCategories(), 19)
	must.NotContains(models.DefaultAuditStreamCategories(), "check", "check is opt-in")
	must.False(models.IsEventCategory("nope"))
	must.Equal("member", models.EventCategory("member.role_changed"))
	must.Contains(models.AuditStreamSelfTypes(), models.EventTypeIntegrationDeleted)
	must.Equal([]string{"org.activation"}, models.AuditStreamExcludedPrefixes())
	must.Equal([]models.EventType{models.EventTypeAIUsage}, models.AuditStreamExcludedTypes())
}
