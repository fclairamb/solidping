//go:build !linux

package caps

import "errors"

var errUnsupported = errors.New("capabilities are Linux only")

func systemOps() ops {
	return ops{
		capget: func() (capSets, error) { return capSets{}, errUnsupported },
		capset: func(capSets) error { return errUnsupported },
	}
}
