package models_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

func TestStatusPageSectionSettings(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	three := 3

	var zero models.StatusPageSectionSettings
	r.Equal(1, zero.EffectiveColumns())

	val, err := zero.Value()
	r.NoError(err)
	r.Equal("{}", val)

	val, err = models.StatusPageSectionSettings{Columns: &three}.Value()
	r.NoError(err)
	text, ok := val.(string)
	r.True(ok)
	r.JSONEq(`{"columns":3}`, text)

	var got models.StatusPageSectionSettings
	r.NoError(got.Scan([]byte(`{"columns":3}`)))
	r.Equal(3, got.EffectiveColumns())

	got = models.StatusPageSectionSettings{}
	r.NoError(got.Scan(`{"columns":2}`))
	r.Equal(2, got.EffectiveColumns())

	r.NoError(got.Scan(nil))
	r.NoError(got.Scan(""))
	r.ErrorIs(got.Scan(42), models.ErrStatusPageSectionSettingsScanType)
	r.Error(got.Scan("{"))
}
