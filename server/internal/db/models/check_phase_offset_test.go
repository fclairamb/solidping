package models_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

func TestCheckPhaseOffsetDuration(t *testing.T) {
	t.Parallel()

	c := &models.Check{}
	require.Nil(t, c.PhaseOffsetDuration())

	off := 37
	c.PhaseOffset = &off
	require.Equal(t, 37*time.Second, *c.PhaseOffsetDuration())
}
