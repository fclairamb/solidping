//go:build linux

package netcap

import (
	"fmt"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

// netRawBit is CAP_NET_RAW in the first 32-bit word of the capability sets.
const netRawBit = uint32(1) << unix.CAP_NET_RAW

// capSets is the capget/capset pair Raise works with, injectable for tests:
// the "raised" path needs a binary with a file capability, which a test
// process does not have.
type capSets struct {
	get func(header *unix.CapUserHeader, data *[2]unix.CapUserData) error
	set func(header *unix.CapUserHeader, data *[2]unix.CapUserData) error
}

//nolint:gochecknoglobals // the real system calls, replaced only in tests
var system = capSets{
	get: func(header *unix.CapUserHeader, data *[2]unix.CapUserData) error {
		return unix.Capget(header, &data[0]) //nolint:wrapcheck // raise wraps it
	},
	// Capabilities are per thread on Linux, and the Go runtime already runs
	// several: AllThreadsSyscall applies the change to all of them, and the
	// threads it creates later inherit it. It needs a cgo-free build, which
	// is how the image builds (CGO_ENABLED=0).
	set: func(header *unix.CapUserHeader, data *[2]unix.CapUserData) error {
		_, _, errno := syscall.AllThreadsSyscall(unix.SYS_CAPSET,
			uintptr(unsafe.Pointer(header)), uintptr(unsafe.Pointer(&data[0])), 0)
		if errno != 0 {
			return errno
		}

		return nil
	},
}

// Raise makes CAP_NET_RAW effective on every thread of the process when it is
// in the permitted set. See the package documentation for why.
func Raise() (RaiseResult, error) { return raise(system) }

func raise(sets capSets) (RaiseResult, error) {
	header := unix.CapUserHeader{Version: unix.LINUX_CAPABILITY_VERSION_3}

	var data [2]unix.CapUserData

	if err := sets.get(&header, &data); err != nil {
		return "", fmt.Errorf("capget: %w", err)
	}

	switch {
	case data[0].Effective&netRawBit != 0:
		return RaiseResultAlreadyEffective, nil
	case data[0].Permitted&netRawBit == 0:
		return RaiseResultNotPermitted, nil
	}

	data[0].Effective |= netRawBit

	if err := sets.set(&header, &data); err != nil {
		return "", fmt.Errorf("capset: %w", err)
	}

	return RaiseResultRaised, nil
}
