//go:build !unix

package app

import "errors"

var errDiskSpaceUnsupported = errors.New("free disk space is not available on this platform")

// diskSpace is not implemented here: the registry then caches without a
// free-space margin.
func diskSpace(string) (uint64, uint64, error) { return 0, 0, errDiskSpaceUnsupported }
