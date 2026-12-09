package models_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

func TestExcludeMaintenanceFromParam(t *testing.T) {
	t.Parallel()

	require.True(t, models.ExcludeMaintenanceFromParam(nil))
	require.True(t, models.ExcludeMaintenanceFromParam(&models.Parameter{Value: models.ParameterValue("junk")}))
	require.True(t, models.ExcludeMaintenanceFromParam(&models.Parameter{Value: models.ParameterValue(true)}))
	require.False(t, models.ExcludeMaintenanceFromParam(&models.Parameter{Value: models.ParameterValue(false)}))
}
