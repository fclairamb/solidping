package notifications

import (
	"errors"
	"fmt"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// ErrTypeDisabled is returned when the operator's integrations.enabled /
// integrations.disabled policy forbids a connection type (spec 2026-12-12-06).
var ErrTypeDisabled = errors.New("integration type is disabled on this deployment")

// CheckTypeAllowed returns ErrTypeDisabled when the live policy of cfg forbids
// connType. It is the one gate every delivery path runs right before
// GetSender, so the notification job and the test button cannot diverge.
func CheckTypeAllowed(cfg *config.Config, connType models.ConnectionType) error {
	if cfg.IntegrationTypeAllowed(string(connType)) {
		return nil
	}

	return fmt.Errorf("%w: %s", ErrTypeDisabled, connType)
}
