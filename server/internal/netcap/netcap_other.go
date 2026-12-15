//go:build !linux

package netcap

// Raise does nothing outside Linux, which has no capabilities.
func Raise() (RaiseResult, error) { return RaiseResultUnsupported, nil }
