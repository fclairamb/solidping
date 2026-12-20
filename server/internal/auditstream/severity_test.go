package auditstream

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

func TestSeverity(t *testing.T) {
	t.Parallel()

	for _, eventType := range []models.EventType{
		models.EventTypeAuthLoginFailed,
		models.EventTypeAuthTokenMisuse,
		models.EventTypeIntegrationAuditStreamDisabled,
		models.EventTypeIntegrationAuditStreamSkipped,
		models.EventTypeIntegrationAuditStreamFailing,
	} {
		require.Equal(t, LevelWarning, Severity(string(eventType)), eventType)
	}

	for _, eventType := range []string{
		string(models.EventTypeIntegrationAuditStreamRecovered),
		string(models.EventTypeIntegrationAuditStreamEnabled),
		"member.role_changed",
		TestEventType,
	} {
		require.Equal(t, LevelNotice, Severity(eventType), eventType)
	}
}
