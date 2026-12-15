//go:build linux

package caps

import (
	"errors"
	"syscall"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSysCapgetReadsProcessSets(t *testing.T) {
	t.Parallel()

	sets, err := sysCapget()
	require.NoError(t, err)
	// Whatever is effective must be permitted.
	for i := range sets.effective {
		require.Zero(t, sets.effective[i]&^sets.permitted[i])
	}
}

func TestSysCapsetRoundTrip(t *testing.T) {
	t.Parallel()

	sets, err := sysCapget()
	require.NoError(t, err)

	// Writing back exactly what was read changes nothing. With cgo the
	// all-threads syscall is unsupported, which raise reports like any failure.
	err = sysCapset(sets)
	if err != nil {
		require.True(t, errors.Is(err, syscall.ENOTSUP) || errors.Is(err, syscall.EPERM), "unexpected error: %v", err)
	}
}

func TestSysCapsetRejectsEffectiveOutsidePermitted(t *testing.T) {
	t.Parallel()

	// An effective capability missing from the permitted set is invalid.
	err := sysCapset(capSets{effective: [2]uint32{^uint32(0), ^uint32(0)}})
	require.Error(t, err)
}

func TestSystemOpsWired(t *testing.T) {
	t.Parallel()

	o := systemOps()
	require.NotNil(t, o.capget)
	require.NotNil(t, o.capset)
}
