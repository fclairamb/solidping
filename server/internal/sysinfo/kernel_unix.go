//go:build unix

package sysinfo

import "golang.org/x/sys/unix"

// kernelRelease is the `uname -r` release, empty on error.
func kernelRelease() string {
	var uts unix.Utsname
	if err := unix.Uname(&uts); err != nil {
		return ""
	}

	return unix.ByteSliceToString(uts.Release[:])
}
