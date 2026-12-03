package statuspages

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

func themeStr(v string) *string { return &v }

func themeInt(v int) *int { return &v }

func themeInput(theme *models.ThemeSettings) *UpdateStatusPageRequest {
	return &UpdateStatusPageRequest{
		Settings:        &SettingsInput{Theme: theme, ThemeSet: true},
		SettingsPresent: true,
	}
}

func TestParseSettingsField_Theme(t *testing.T) {
	t.Parallel()

	settings, present, err := parseSettingsField(
		[]byte(`{"settings":{"theme":{"radius":8,"light":{"brand":"#AABBCC","statusOk":"#00ff00"}}}}`))
	require.NoError(t, err)
	require.True(t, present)
	require.True(t, settings.ThemeSet)
	require.False(t, settings.AvailabilitySet)
	require.Equal(t, 8, *settings.Theme.Radius)
	require.Equal(t, "#AABBCC", *settings.Theme.Light.Brand)

	settings, _, err = parseSettingsField([]byte(`{"settings":{"theme":null}}`))
	require.NoError(t, err)
	require.True(t, settings.ThemeSet)
	require.Nil(t, settings.Theme)

	settings, _, err = parseSettingsField([]byte(`{"settings":{}}`))
	require.NoError(t, err)
	require.False(t, settings.ThemeSet)

	for _, body := range []string{
		`{"settings":{"theme":{"bogus":1}}}`,
		`{"settings":{"theme":{"light":{"accent":"#ffffff"}}}}`,
		`{"settings":{"theme":{"dark":{"nope":"#ffffff"}}}}`,
	} {
		_, _, err = parseSettingsField([]byte(body))
		require.ErrorIs(t, err, ErrSettingsUnknownField, body)
	}
}

func TestValidateThemeSettings(t *testing.T) {
	t.Parallel()

	require.NoError(t, validateThemeSettings(nil))
	require.NoError(t, validateThemeSettings(&models.ThemeSettings{}))
	require.NoError(t, validateThemeSettings(
		&models.ThemeSettings{Light: &models.ThemeTokens{}, Dark: &models.ThemeTokens{}}))
	require.NoError(t, validateThemeSettings(&models.ThemeSettings{Radius: themeInt(0)}))
	require.NoError(t, validateThemeSettings(&models.ThemeSettings{Radius: themeInt(24)}))

	tests := []struct {
		name  string
		theme *models.ThemeSettings
		field string
	}{
		{
			"short hex", &models.ThemeSettings{Light: &models.ThemeTokens{Brand: themeStr("#fff")}},
			"settings.theme.light.brand",
		},
		{"named color", &models.ThemeSettings{Dark: &models.ThemeTokens{Card: themeStr("red")}}, "settings.theme.dark.card"},
		{
			"bad digit", &models.ThemeSettings{Dark: &models.ThemeTokens{StatusError: themeStr("#12345g")}},
			"settings.theme.dark.statusError",
		},
		{
			"partial outage color", &models.ThemeSettings{Light: &models.ThemeTokens{StatusPartial: themeStr("orange")}},
			"settings.theme.light.statusPartial",
		},
		{"radius -1", &models.ThemeSettings{Radius: themeInt(-1)}, "settings.theme.radius"},
		{"radius 25", &models.ThemeSettings{Radius: themeInt(25)}, "settings.theme.radius"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var themeErr *ThemeValidationError

			require.ErrorAs(t, validateThemeSettings(tc.theme), &themeErr)
			require.Equal(t, tc.field, themeErr.Field)
		})
	}
}

func TestUpdateStatusPage_ThemePatchSemantics(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc, org := setupStatusPagesTest(t)

	page, err := svc.CreateStatusPage(ctx, org.Slug, &CreateStatusPageRequest{Name: "Main", Slug: "main"})
	r.NoError(err)
	r.Nil(page.Settings.Theme)

	// Availability set first, to prove the theme leaves it alone.
	_, err = svc.UpdateStatusPage(ctx, org.Slug, page.UID, &UpdateStatusPageRequest{
		Settings: &SettingsInput{
			Availability:    &AvailabilitySettingsInput{ThresholdUp: f64(99.5), ThresholdDegraded: f64(98)},
			AvailabilitySet: true,
		},
		SettingsPresent: true,
	})
	r.NoError(err)

	set, err := svc.UpdateStatusPage(ctx, org.Slug, page.UID, themeInput(&models.ThemeSettings{
		Radius: themeInt(6),
		Light:  &models.ThemeTokens{Brand: themeStr("#AABBCC"), Background: themeStr("#ffffff")},
		Dark:   &models.ThemeTokens{Brand: themeStr("#112233")},
	}))
	r.NoError(err)
	r.Equal("#aabbcc", *set.Settings.Theme.Light.Brand, "colors are stored lowercased")
	r.Equal(6, *set.Settings.Theme.Radius)
	r.NotNil(set.Settings.Availability, "availability untouched by a theme write")

	// A PATCH replaces the section as a whole, it does not merge.
	replaced, err := svc.UpdateStatusPage(ctx, org.Slug, page.UID, themeInput(&models.ThemeSettings{
		Dark: &models.ThemeTokens{Primary: themeStr("#000000")},
	}))
	r.NoError(err)
	r.Nil(replaced.Settings.Theme.Light)
	r.Nil(replaced.Settings.Theme.Radius)
	r.Equal("#000000", *replaced.Settings.Theme.Dark.Primary)

	// Settings present without "theme": untouched.
	untouched, err := svc.UpdateStatusPage(ctx, org.Slug, page.UID, &UpdateStatusPageRequest{
		Settings:        &SettingsInput{},
		SettingsPresent: true,
	})
	r.NoError(err)
	r.NotNil(untouched.Settings.Theme)
	r.NotNil(untouched.Settings.Availability)

	// An update not mentioning settings: untouched.
	other, err := svc.UpdateStatusPage(ctx, org.Slug, page.UID, &UpdateStatusPageRequest{Name: strptr("Renamed")})
	r.NoError(err)
	r.NotNil(other.Settings.Theme)

	// An empty theme is valid and stored as given.
	empty, err := svc.UpdateStatusPage(ctx, org.Slug, page.UID, themeInput(&models.ThemeSettings{}))
	r.NoError(err)
	r.NotNil(empty.Settings.Theme)

	// A rejected update does not persist.
	_, err = svc.UpdateStatusPage(ctx, org.Slug, page.UID, themeInput(&models.ThemeSettings{
		Light: &models.ThemeTokens{Brand: themeStr("red")},
	}))
	var themeErr *ThemeValidationError

	r.ErrorAs(err, &themeErr)
	r.Equal("settings.theme.light.brand", themeErr.Field)

	// null resets.
	reset, err := svc.UpdateStatusPage(ctx, org.Slug, page.UID, themeInput(nil))
	r.NoError(err)
	r.Nil(reset.Settings.Theme)
	r.NotNil(reset.Settings.Availability)
}

func TestCreateStatusPage_ThemeAndPublicPayload(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc, org := setupStatusPagesTest(t)

	_, err := svc.CreateStatusPage(ctx, org.Slug, &CreateStatusPageRequest{
		Name: "Public", Slug: testPublicSlug,
		Settings: &SettingsInput{
			Theme: &models.ThemeSettings{Radius: themeInt(10), Light: &models.ThemeTokens{Brand: themeStr("#abcdef")}},
		},
	})
	r.NoError(err)

	view, err := svc.ViewStatusPage(ctx, org.Slug, testPublicSlug, AllViewOptions())
	r.NoError(err)
	r.NotNil(view.Settings.Theme, "the public payload carries settings.theme")
	r.Equal("#abcdef", *view.Settings.Theme.Light.Brand)

	_, err = svc.CreateStatusPage(ctx, org.Slug, &CreateStatusPageRequest{
		Name: "Bad", Slug: "bad",
		Settings: &SettingsInput{Theme: &models.ThemeSettings{Radius: themeInt(99)}},
	})
	var themeErr *ThemeValidationError

	r.ErrorAs(err, &themeErr)
}

func TestMapThemeError_ValidationFieldName(t *testing.T) {
	t.Parallel()

	handler := &Handler{}
	rec := httptest.NewRecorder()

	handled, _ := handler.mapAvailabilityThresholdsError(rec,
		&ThemeValidationError{Field: "settings.theme.light.brand", Message: "must be a #rrggbb color"})
	require.True(t, handled)
	require.Equal(t, http.StatusUnprocessableEntity, rec.Code)
	require.Contains(t, rec.Body.String(), "settings.theme.light.brand")
	require.Contains(t, rec.Body.String(), "VALIDATION_ERROR")
}

func TestMapSettingsErrors(t *testing.T) {
	t.Parallel()

	handler := &Handler{}

	rec := httptest.NewRecorder()
	handled, _ := handler.mapAvailabilityThresholdsError(rec, ErrInvalidAvailabilityThresholds)
	require.True(t, handled)
	require.Equal(t, http.StatusUnprocessableEntity, rec.Code)

	rec = httptest.NewRecorder()
	handled, _ = handler.mapAvailabilityThresholdsError(rec, ErrSettingsUnknownField)
	require.True(t, handled)
	require.Equal(t, http.StatusUnprocessableEntity, rec.Code)

	handled, _ = handler.mapAvailabilityThresholdsError(httptest.NewRecorder(), http.ErrAbortHandler)
	require.False(t, handled)
}
