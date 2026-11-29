package postgres

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// TestThemeSettingsRoundTrip_Postgres checks settings.theme survives the jsonb
// column and sits next to the availability section without clobbering it.
func TestThemeSettingsRoundTrip_Postgres(t *testing.T) {
	t.Parallel()

	if testing.Short() {
		t.Skip("skipping embedded-postgres test in -short mode")
	}

	r := require.New(t)
	ctx, svc, org := brandingSettingsPG(t)

	page := brandingPagePG(ctx, t, svc, org, "pg-theme-one")

	radius := 12
	brand := "#aabbcc"
	next := page.Settings
	next.Theme = &models.ThemeSettings{
		Radius: &radius,
		Light:  &models.ThemeTokens{Brand: &brand},
	}
	r.NoError(svc.UpdateStatusPage(ctx, page.UID, &models.StatusPageUpdate{Settings: &next}))

	got := reloadPG(ctx, t, svc, org, page.UID)
	r.NotNil(got.Settings.Theme)
	r.Equal(12, *got.Settings.Theme.Radius)
	r.Equal(brand, *got.Settings.Theme.Light.Brand)
	r.Nil(got.Settings.Theme.Dark)
	r.NotNil(got.Settings.Availability)
}
