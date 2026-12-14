package checkmqtt

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
)

// A config that still names its integration at execution time was never
// resolved by the server: the checker reports an error instead of dialing an
// empty host.
func TestExecuteRefusesUnresolvedConnection(t *testing.T) {
	t.Parallel()

	result, err := (&MQTTChecker{}).Execute(context.Background(), &MQTTConfig{ConnectionUID: "0190c0de"})
	require.NoError(t, err)
	require.Equal(t, checkerdef.StatusError, result.Status)
	require.Equal(t, "MQTT integration not resolved", result.Output[checkerdef.OutputKeyError])
}
