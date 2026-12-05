package statuspages

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

func subscriptionsInput(section *models.SubscriptionsSettings) *UpdateStatusPageRequest {
	return &UpdateStatusPageRequest{
		Settings:        &SettingsInput{Subscriptions: section, SubscriptionsSet: true},
		SettingsPresent: true,
	}
}

func TestParseSettingsField_Subscriptions(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	settings, present, err := parseSettingsField([]byte(`{"settings":{"subscriptions":{"hidden":true}}}`))
	r.NoError(err)
	r.True(present)
	r.True(settings.SubscriptionsSet)
	r.False(settings.ThemeSet)
	r.True(settings.Subscriptions.Hidden)

	settings, _, err = parseSettingsField([]byte(`{"settings":{"subscriptions":null}}`))
	r.NoError(err)
	r.True(settings.SubscriptionsSet)
	r.Nil(settings.Subscriptions)

	settings, _, err = parseSettingsField([]byte(`{"settings":{"theme":null}}`))
	r.NoError(err)
	r.False(settings.SubscriptionsSet)

	_, _, err = parseSettingsField([]byte(`{"settings":{"subscriptions":{"hide":true}}}`))
	r.ErrorIs(err, ErrSettingsUnknownField)
}

// TestSubscriptionsHidden_PublicPayload pins that the public payload (what
// status0 renders from) carries settings.subscriptions.hidden, and that the
// update path flips it without touching the sibling sections (spec
// 2026-12-05-01).
func TestSubscriptionsHidden_PublicPayload(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc, org := setupStatusPagesTest(t)

	// Positive control: a default page shows the widget, so the section is
	// absent from the payload.
	_, err := svc.CreateStatusPage(ctx, org.Slug, &CreateStatusPageRequest{Name: "Loud", Slug: "loud"})
	r.NoError(err)

	view, err := svc.ViewStatusPage(ctx, org.Slug, "loud", AllViewOptions())
	r.NoError(err)
	r.Nil(view.Settings.Subscriptions)

	page, err := svc.CreateStatusPage(ctx, org.Slug, &CreateStatusPageRequest{
		Name: "Quiet", Slug: "quiet",
		Settings: &SettingsInput{
			Theme:         &models.ThemeSettings{Radius: themeInt(4)},
			Subscriptions: &models.SubscriptionsSettings{Hidden: true},
		},
	})
	r.NoError(err)
	r.True(page.Settings.Subscriptions.Hidden)

	view, err = svc.ViewStatusPage(ctx, org.Slug, "quiet", AllViewOptions())
	r.NoError(err)

	raw, err := json.Marshal(view)
	r.NoError(err)

	var wire struct {
		Settings struct {
			Subscriptions struct {
				Hidden bool `json:"hidden"`
			} `json:"subscriptions"`
		} `json:"settings"`
	}
	r.NoError(json.Unmarshal(raw, &wire))
	r.True(wire.Settings.Subscriptions.Hidden, "the public payload carries settings.subscriptions.hidden")

	// Showing it again leaves the theme alone.
	shown, err := svc.UpdateStatusPage(ctx, org.Slug, page.UID,
		subscriptionsInput(&models.SubscriptionsSettings{Hidden: false}))
	r.NoError(err)
	r.False(shown.Settings.Subscriptions.Hidden)
	r.NotNil(shown.Settings.Theme, "theme untouched by a subscriptions write")

	// Hidden again, then reset with null: back to the default (shown).
	_, err = svc.UpdateStatusPage(ctx, org.Slug, page.UID,
		subscriptionsInput(&models.SubscriptionsSettings{Hidden: true}))
	r.NoError(err)

	reset, err := svc.UpdateStatusPage(ctx, org.Slug, page.UID, subscriptionsInput(nil))
	r.NoError(err)
	r.Nil(reset.Settings.Subscriptions)
	r.NotNil(reset.Settings.Theme)
}
