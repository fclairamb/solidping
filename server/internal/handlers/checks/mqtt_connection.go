package checks

import (
	"context"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	mqttconfig "github.com/fclairamb/solidping/server/internal/checkers/checkmqtt/config"
	"github.com/fclairamb/solidping/server/internal/checkworker/checkjobsvc"
)

// validateMQTTConnectionConfig holds an mqtt check's connectionUid (issue
// #1410) to an enabled MQTT integration of the check's organization. Another
// organization's integration answers exactly as an unknown UID, so a check
// cannot probe which UIDs exist elsewhere. The run re-checks all of it, as the
// integration can change after the save.
func (s *Service) validateMQTTConnectionConfig(
	ctx context.Context, orgUID, checkType string, effective map[string]any,
) error {
	if checkerdef.CheckType(checkType) != checkerdef.CheckTypeMQTT {
		return nil
	}

	uid, _ := effective[mqttconfig.KeyConnectionUID].(string)
	if uid == "" {
		return nil
	}

	if _, err := checkjobsvc.LoadMQTTConnection(
		ctx, checkjobsvc.ConnectionSource{Store: s.db}, orgUID, uid,
	); err != nil {
		return checkerdef.NewConfigError(mqttconfig.KeyConnectionUID, err.Error())
	}

	return nil
}
