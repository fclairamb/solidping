//go:build linux

package netcap

import (
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"
)

// Raise never errors and never grants what is not permitted: as root it finds
// the capability effective, as a plain user it finds it not permitted. The
// "raised" path needs a binary with a file capability; the Docker image test
// covers it (scripts/test-image-icmp.sh).
func TestRaiseMatchesTheProcessCapabilities(t *testing.T) {
	t.Parallel()

	header := unix.CapUserHeader{Version: unix.LINUX_CAPABILITY_VERSION_3}

	var before [2]unix.CapUserData
	require.NoError(t, unix.Capget(&header, &before[0]))

	got, err := Raise()
	require.NoError(t, err)

	switch {
	case before[0].Effective&netRawBit != 0:
		require.Equal(t, RaiseResultAlreadyEffective, got)
	case before[0].Permitted&netRawBit == 0:
		require.Equal(t, RaiseResultNotPermitted, got)
	default:
		require.Equal(t, RaiseResultRaised, got)
	}

	var after [2]unix.CapUserData
	require.NoError(t, unix.Capget(&header, &after[0]))
	require.Equal(t, before[0].Permitted, after[0].Permitted, "Raise never changes the permitted set")
}
