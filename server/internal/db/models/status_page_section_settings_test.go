package models

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestStatusPageSectionSettings(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	three, zero, four := 3, 0, 4

	r.Equal(1, StatusPageSectionSettings{}.EffectiveColumns())
	r.Equal(3, StatusPageSectionSettings{Columns: &three}.EffectiveColumns())

	r.NoError(StatusPageSectionSettings{}.Validate())
	r.NoError(StatusPageSectionSettings{Columns: &three}.Validate())
	r.ErrorIs(StatusPageSectionSettings{Columns: &zero}.Validate(), ErrSectionColumnsOutOfRange)
	r.ErrorIs(StatusPageSectionSettings{Columns: &four}.Validate(), ErrSectionColumnsOutOfRange)

	r.Equal("{}", StatusPageSectionSettings{}.PatchJSON())
	r.Equal(`{"columns":3}`, StatusPageSectionSettings{Columns: &three}.PatchJSON())

	value, err := StatusPageSectionSettings{Columns: &three}.Value()
	r.NoError(err)
	r.Equal(`{"columns":3}`, value)

	var got StatusPageSectionSettings

	r.NoError(got.Scan(nil))
	r.NoError(got.Scan([]byte{}))
	r.Nil(got.Columns)
	r.NoError(got.Scan(`{"columns":2}`))
	r.Equal(2, *got.Columns)
	r.NoError(got.Scan([]byte(`{"columns":3}`)))
	r.Equal(3, *got.Columns)
	yes := true
	r.Equal(`{"collapsedByDefault":true}`, StatusPageSectionSettings{CollapsedByDefault: &yes}.PatchJSON())
	r.Equal(`{"columns":3,"collapsedByDefault":true}`,
		StatusPageSectionSettings{Columns: &three, CollapsedByDefault: &yes}.PatchJSON())

	// The settings key wins over the legacy column, which is only a fallback.
	no := false
	r.True((&StatusPageSection{CollapsedByDefault: true}).IsCollapsedByDefault())
	r.False((&StatusPageSection{}).IsCollapsedByDefault())
	r.False((&StatusPageSection{CollapsedByDefault: true, Settings: StatusPageSectionSettings{CollapsedByDefault: &no}}).
		IsCollapsedByDefault())
	r.True((&StatusPageSection{Settings: StatusPageSectionSettings{CollapsedByDefault: &yes}}).IsCollapsedByDefault())

	r.ErrorIs(got.Scan(42), ErrStatusPageSectionSettingsScanType)
}
