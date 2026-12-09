package backend

import (
	"log/slog"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/sysinfo"
	"github.com/fclairamb/solidping/server/internal/version"
)

// TestUpgradeRequestFollowsOnlyANewerServer: the agent drains and exits on an
// upgrade frame only when the server's version is newer than its own. A server
// from before issue #1110 asks on any difference, and an agent upgraded before
// its server would otherwise exit for nothing.
//
//nolint:paralleltest // mutates version.Version
func TestUpgradeRequestFollowsOnlyANewerServer(t *testing.T) {
	saved := version.Version
	version.Version = "1.2.3"

	t.Cleanup(func() { version.Version = saved })

	cases := []struct {
		name   string
		target string
		drains bool
	}{
		{name: "newer server", target: "1.3.0", drains: true},
		{name: "older server", target: "1.2.0", drains: false},
		{name: "unparsable target", target: "custom-build", drains: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b := &WSBackend{
				upgradeRequested: make(chan struct{}),
				logger:           slog.New(slog.DiscardHandler),
			}

			b.handleUpgradeRequest(t.Context(), &agents.ServerFrame{
				Type: agents.MsgTypeUpgrade, TargetVersion: tc.target,
			})

			select {
			case <-b.UpgradeRequested():
				require.True(t, tc.drains, "drained on an upgrade to %s", tc.target)
				require.Equal(t, tc.target, b.UpgradeTarget(), "the target is kept for the self-update")
			default:
				require.False(t, tc.drains, "ignored an upgrade to %s", tc.target)
			}
		})
	}
}

// TestRuntimeInfoOnFrames: the runtime report rides on the enroll and claim
// frames; the image version only when the binary was downloaded.
func TestRuntimeInfoOnFrames(t *testing.T) {
	t.Parallel()

	b := &WSBackend{runtimeInfo: RuntimeInfo{Runtime: "docker", ImageVersion: "1.0.0"}}

	var frame agents.ClientFrame
	b.addRuntimeInfo(&frame)
	require.Equal(t, "docker", frame.Runtime)
	require.False(t, frame.SelfUpdated)
	require.Empty(t, frame.ImageVersion)

	b.runtimeInfo.SelfUpdated = true
	b.addRuntimeInfo(&frame)
	require.True(t, frame.SelfUpdated)
	require.Equal(t, "1.0.0", frame.ImageVersion)
	require.Nil(t, frame.System)

	b.runtimeInfo.System = &sysinfo.Info{OS: "linux", Arch: "amd64"}
	b.addRuntimeInfo(&frame)
	require.Equal(t, "linux", frame.System.OS)
}
