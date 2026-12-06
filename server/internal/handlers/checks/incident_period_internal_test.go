package checks

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestValidateIncidentPeriod(t *testing.T) {
	t.Parallel()

	require.Equal(t, 2592000, MaxIncidentPeriodSeconds)

	for _, ok := range []int{0, 120, 86400, 86401, 7 * 86400, 2592000} {
		require.NoError(t, validateIncidentPeriod(ok), "%d", ok)
	}

	for _, bad := range []int{-1, 2592001} {
		require.ErrorIs(t, validateIncidentPeriod(bad), errIncidentPeriodOutOfRange, "%d", bad)
	}
}
