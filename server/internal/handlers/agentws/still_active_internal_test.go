package agentws

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestAgentStillActiveKeepsTheConnectionOnALookupError: a database error while
// re-checking revocation is not a revocation, so the connection stays up and
// no "revoked" close reason is recorded (it used to close with 4403
// "agent revoked", and the agent dropped its connection for nothing).
func TestAgentStillActiveKeepsTheConnectionOnALookupError(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	harness := newUpgradeHarness(t)
	state := newUpgradeState(newOrgAgent())

	r.NoError(harness.svc.Close())

	// conn is nil: closing it would panic, so the test also proves no close is sent.
	r.True(harness.handler.agentStillActive(t.Context(), nil, state))
	r.Empty(state.closeReason)
	r.Contains(harness.logs.String(), "agent revocation check failed")
}
