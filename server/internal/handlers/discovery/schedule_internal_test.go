package discovery

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

func TestScheduleOf(t *testing.T) {
	t.Parallel()

	check := models.NewCheck("org", "s", "docker")
	check.Config = models.JSONMap{"discovery": map[string]any{"schedule": "manual"}}
	require.Equal(t, "manual", scheduleOf(check))

	check.Config = models.JSONMap{"discovery": "bad"}
	require.Equal(t, "periodic", scheduleOf(check))
}
