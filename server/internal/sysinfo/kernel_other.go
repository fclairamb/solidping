//go:build !unix

package sysinfo

// kernelRelease is not available outside unix.
func kernelRelease() string { return "" }
