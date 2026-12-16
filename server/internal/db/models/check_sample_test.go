package models_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

func TestCheckSampleHelpers(t *testing.T) {
	t.Parallel()

	state := func(s string) *string { return &s }

	tests := []struct {
		name        string
		sampleState *string
		isSample    bool
		isPending   bool
	}{
		{name: "not a sample", sampleState: nil},
		{name: "pending", sampleState: state(models.SampleStatePending), isSample: true, isPending: true},
		{name: "ok", sampleState: state(models.SampleStateOK), isSample: true},
		{name: "unavailable", sampleState: state(models.SampleStateUnavailable), isSample: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			check := &models.Check{SampleState: tc.sampleState}
			require.Equal(t, tc.isSample, check.IsSample())
			require.Equal(t, tc.isPending, check.IsPendingSample())
		})
	}
}

func TestIsSampleState(t *testing.T) {
	t.Parallel()

	for _, value := range []string{models.SampleStatePending, models.SampleStateOK, models.SampleStateUnavailable} {
		require.True(t, models.IsSampleState(value), value)
	}

	for _, value := range []string{"", "bogus", "PENDING"} {
		require.False(t, models.IsSampleState(value), value)
	}
}

func TestCheckLiveStateApplyCopiesSampleState(t *testing.T) {
	t.Parallel()

	unavailable := models.SampleStateUnavailable
	pending := models.SampleStatePending
	check := &models.Check{SampleState: &pending}

	(&models.CheckLiveState{SampleState: &unavailable}).Apply(check)
	require.Equal(t, &unavailable, check.SampleState, "a sample paused since the claim reads its current state")

	(&models.CheckLiveState{}).Apply(check)
	require.Nil(t, check.SampleState, "a sample the user kept reads NULL")
}
