package models_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/utils/timeutils"
)

func TestCheckPhaseOffsetDuration(t *testing.T) {
	t.Parallel()

	c := &models.Check{}
	require.Nil(t, c.PhaseOffsetDuration())

	off := 37
	c.PhaseOffset = &off
	require.Equal(t, 37*time.Second, *c.PhaseOffsetDuration())
}

func TestCheckValidatePhaseOffset(t *testing.T) {
	t.Parallel()

	at := func(v int) *models.Check {
		return &models.Check{Period: timeutils.Duration(time.Minute), PhaseOffset: &v}
	}

	require.NoError(t, (&models.Check{Period: timeutils.Duration(time.Minute)}).ValidatePhaseOffset())
	require.NoError(t, at(0).ValidatePhaseOffset())
	require.NoError(t, at(59).ValidatePhaseOffset())
	require.ErrorIs(t, at(60).ValidatePhaseOffset(), models.ErrPhaseOffsetOutOfRange)
	require.ErrorIs(t, at(-1).ValidatePhaseOffset(), models.ErrPhaseOffsetOutOfRange)
}
