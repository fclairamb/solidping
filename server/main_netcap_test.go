package main

import (
	"errors"
	"testing"

	"github.com/fclairamb/solidping/server/internal/netcap"
)

var errCapset = errors.New("capset: operation not permitted")

// raiseNetRaw logs every outcome of netcap.Raise and never fails the start:
// pinging is optional, serving is not.
func TestRaiseNetRawNeverFailsTheStart(t *testing.T) {
	t.Parallel()

	outcomes := []struct {
		result netcap.RaiseResult
		err    error
	}{
		{result: netcap.RaiseResultRaised},
		{result: netcap.RaiseResultAlreadyEffective},
		{result: netcap.RaiseResultNotPermitted},
		{result: netcap.RaiseResultUnsupported},
		{err: errCapset},
	}

	for _, outcome := range outcomes {
		raiseNetRaw(t.Context(), func() (netcap.RaiseResult, error) { return outcome.result, outcome.err })
	}
}
