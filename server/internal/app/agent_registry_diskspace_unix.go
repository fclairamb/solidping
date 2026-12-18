//go:build unix

package app

import (
	"fmt"

	"golang.org/x/sys/unix"
)

// diskSpace returns the bytes available to this process on the volume holding
// dir, and the volume's size.
func diskSpace(dir string) (uint64, uint64, error) {
	var stat unix.Statfs_t
	if err := unix.Statfs(dir, &stat); err != nil {
		return 0, 0, fmt.Errorf("statfs %s: %w", dir, err)
	}

	blockSize := nonNegative(stat.Bsize)

	return nonNegative(stat.Bavail) * blockSize, nonNegative(stat.Blocks) * blockSize, nil
}

// nonNegative converts a statfs field, whose integer type varies by OS.
func nonNegative[T ~int32 | ~int64 | ~uint32 | ~uint64](value T) uint64 {
	if value < 0 {
		return 0
	}

	return uint64(value)
}
