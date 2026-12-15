//go:build linux

package netcap

import (
	"errors"
	"syscall"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"
)

// Raise against the real process never errors and never grants what is not
// permitted: as root it finds the capability effective, as a plain user it
// finds it not permitted.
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

var errSyscall = errors.New("operation not permitted")

// fakeSets returns the given sets from capget and records what capset gets.
func fakeSets(permitted, effective uint32, getErr, setErr error) (capSets, *[2]unix.CapUserData, *int) {
	var written [2]unix.CapUserData

	calls := 0

	return capSets{
		get: func(_ *unix.CapUserHeader, data *[2]unix.CapUserData) error {
			data[0].Permitted, data[0].Effective = permitted, effective

			return getErr
		},
		set: func(_ *unix.CapUserHeader, data *[2]unix.CapUserData) error {
			calls++
			written = *data

			return setErr
		},
	}, &written, &calls
}

func TestRaiseOutcomes(t *testing.T) {
	t.Parallel()

	const other = uint32(1) << unix.CAP_CHOWN

	tests := []struct {
		name                 string
		permitted, effective uint32
		getErr, setErr       error
		want                 RaiseResult
		wantErr              string
		wantSet              bool
	}{
		{
			name: "permitted only: raised", permitted: netRawBit | other, effective: other,
			want: RaiseResultRaised, wantSet: true,
		},
		{
			name: "already effective (root)", permitted: netRawBit, effective: netRawBit,
			want: RaiseResultAlreadyEffective,
		},
		{
			name: "not permitted (dropped, or no file capability)", permitted: other, effective: other,
			want: RaiseResultNotPermitted,
		},
		{name: "capget fails", getErr: errSyscall, wantErr: "capget"},
		{name: "capset fails", permitted: netRawBit, setErr: errSyscall, wantErr: "capset", wantSet: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			sets, written, calls := fakeSets(tc.permitted, tc.effective, tc.getErr, tc.setErr)

			got, err := raise(sets)
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
				require.ErrorIs(t, err, errSyscall)
			} else {
				require.NoError(t, err)
				require.Equal(t, tc.want, got)
			}

			if !tc.wantSet {
				require.Zero(t, *calls, "nothing to raise, no capset")

				return
			}

			require.Equal(t, 1, *calls)
			require.Equal(t, tc.permitted, written[0].Permitted, "the permitted set is never widened")
			require.Equal(t, tc.effective|netRawBit, written[0].Effective, "only CAP_NET_RAW is added")
		})
	}
}

// The real capset accepts the sets the process already has (a no-op change)
// and reports a malformed request as an error. A cgo build (the test binary
// may be one) cannot change all threads: AllThreadsSyscall answers ENOTSUP,
// which Raise reports as an error, logged as a warning. The image is cgo-free.
func TestSystemCapset(t *testing.T) {
	t.Parallel()

	header := unix.CapUserHeader{Version: unix.LINUX_CAPABILITY_VERSION_3}

	var data [2]unix.CapUserData
	require.NoError(t, system.get(&header, &data))

	err := system.set(&header, &data)
	if errors.Is(err, syscall.ENOTSUP) {
		return
	}

	require.NoError(t, err, "rewriting the current sets is always allowed")

	bad := unix.CapUserHeader{Version: 0x12345678}
	require.Error(t, system.set(&bad, &data))
}
