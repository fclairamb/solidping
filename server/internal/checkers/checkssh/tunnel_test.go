package checkssh_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkers/checkssh"
	"github.com/fclairamb/solidping/server/internal/integrations/sshtunnel/sshtunneltest"
)

// An ssh check carrying a tunnel (a hop of a chained tunnel) reaches its
// server through the tunnel dialer, by hostname, without any local lookup:
// `.invalid` never resolves locally, so a passing check proves the tunnel path.
func TestSSHCheckThroughTunnel(t *testing.T) {
	t.Parallel()

	inner := sshtunneltest.Start(t)
	bastion := sshtunneltest.Start(t)
	bastion.Forward("inner.invalid:22", inner.Addr())

	cfg := &checkssh.SSHConfig{}
	require.NoError(t, cfg.FromMap(map[string]any{
		"host": "inner.invalid", "port": float64(22),
		"username": inner.Username, "password": inner.Password,
		"expected_fingerprint": inner.Fingerprint,
	}))

	ctx := checkerdef.WithTunnelDialer(t.Context(), bastion.Dialer(t))

	result, err := (&checkssh.SSHChecker{}).Execute(ctx, cfg)
	require.NoError(t, err)
	require.Equal(t, checkerdef.StatusUp, result.Status, result.Output)
	require.Equal(t, "inner.invalid", result.Output["host"])
	require.Equal(t, true, result.Output["tunneled"])
	require.Equal(t, []string{"inner.invalid:22"}, bastion.Requested())
}
