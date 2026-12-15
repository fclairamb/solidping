//go:build linux

package caps

import (
	"fmt"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

func systemOps() ops {
	return ops{capget: sysCapget, capset: sysCapset}
}

func sysCapget() (capSets, error) {
	hdr := unix.CapUserHeader{Version: unix.LINUX_CAPABILITY_VERSION_3}

	var data [2]unix.CapUserData

	if err := unix.Capget(&hdr, &data[0]); err != nil {
		return capSets{}, fmt.Errorf("capget: %w", err)
	}

	var sets capSets

	for i := range data {
		sets.effective[i] = data[i].Effective
		sets.permitted[i] = data[i].Permitted
		sets.inheritable[i] = data[i].Inheritable
	}

	return sets, nil
}

// sysCapset applies the sets to every OS thread: a raw socket is opened from
// arbitrary goroutines and plain capset only changes the calling thread.
// AllThreadsSyscall needs a cgo-free binary; with cgo it fails with ENOTSUP,
// which the caller treats like any other "not raised".
func sysCapset(sets capSets) error {
	hdr := unix.CapUserHeader{Version: unix.LINUX_CAPABILITY_VERSION_3}

	var data [2]unix.CapUserData

	for i := range data {
		data[i].Effective = sets.effective[i]
		data[i].Permitted = sets.permitted[i]
		data[i].Inheritable = sets.inheritable[i]
	}

	_, _, errno := syscall.AllThreadsSyscall(unix.SYS_CAPSET,
		uintptr(unsafe.Pointer(&hdr)), uintptr(unsafe.Pointer(&data[0])), 0)
	if errno != 0 {
		return errno
	}

	return nil
}
