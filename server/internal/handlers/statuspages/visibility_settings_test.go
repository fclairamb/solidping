package statuspages

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

func visibilityInput(
	recent *models.RecentUpdatesSettings, recentSet bool,
	past *models.PastIncidentsSettings, pastSet bool,
) *UpdateStatusPageRequest {
	return &UpdateStatusPageRequest{
		Settings: &SettingsInput{
			RecentUpdates:    recent,
			RecentUpdatesSet: recentSet,
			PastIncidents:    past,
			PastIncidentsSet: pastSet,
		},
		SettingsPresent: true,
	}
}

func TestParseSettingsField_VisibilitySections(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	settings, present, err := parseSettingsField([]byte(
		`{"settings":{"recentUpdates":{"hidden":true},"pastIncidents":{"hidden":true}}}`,
	))
	r.NoError(err)
	r.True(present)
	r.True(settings.RecentUpdatesSet)
	r.True(settings.PastIncidentsSet)
	r.False(settings.SubscriptionsSet)
	r.False(settings.ThemeSet)
	r.True(settings.RecentUpdates.Hidden)
	r.True(settings.PastIncidents.Hidden)

	// Explicit null resets the section; the sibling key is untouched.
	settings, _, err = parseSettingsField([]byte(`{"settings":{"recentUpdates":null}}`))
	r.NoError(err)
	r.True(settings.RecentUpdatesSet)
	r.Nil(settings.RecentUpdates)
	r.False(settings.PastIncidentsSet)

	settings, _, err = parseSettingsField([]byte(`{"settings":{"pastIncidents":{"hidden":false}}}`))
	r.NoError(err)
	r.True(settings.PastIncidentsSet)
	r.False(settings.PastIncidents.Hidden)
	r.False(settings.RecentUpdatesSet)

	// Unknown keys inside a new section are rejected like every other section.
	_, _, err = parseSettingsField([]byte(`{"settings":{"recentUpdates":{"hide":true}}}`))
	r.ErrorIs(err, ErrSettingsUnknownField)

	_, _, err = parseSettingsField([]byte(`{"settings":{"pastIncidents":{"show":true}}}`))
	r.ErrorIs(err, ErrSettingsUnknownField)
}

func TestVisibilitySettings_PublicPayloadAndRecentUpdatesGate(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc, org := setupStatusPagesTest(t)

	// Default page: sections absent, updates delivered.
	_, err := svc.CreateStatusPage(ctx, org.Slug, &CreateStatusPageRequest{Name: "Shown", Slug: "shown"})
	r.NoError(err)

	shown, err := svc.ViewStatusPage(ctx, org.Slug, "shown", AllViewOptions())
	r.NoError(err)
	r.Nil(shown.Settings.RecentUpdates)
	r.Nil(shown.Settings.PastIncidents)

	// Hidden page: settings carried on the public payload, timeline absent even
	// when include=updates explicitly asks for it.
	page, err := svc.CreateStatusPage(ctx, org.Slug, &CreateStatusPageRequest{
		Name: "Quiet", Slug: "quiet",
		Settings: &SettingsInput{
			RecentUpdates: &models.RecentUpdatesSettings{Hidden: true},
			PastIncidents: &models.PastIncidentsSettings{Hidden: true},
		},
	})
	r.NoError(err)
	r.True(page.Settings.RecentUpdates.Hidden)
	r.True(page.Settings.PastIncidents.Hidden)

	seedUpdate(ctx, t, svc, org, page.UID, "recent update", 2*time.Hour)

	// The feed reads status_updates directly and keeps delivering when the
	// on-page timeline is hidden.
	feed, err := svc.db.ListPublicStatusUpdates(ctx, page.UID, page.HistoryDays)
	r.NoError(err)
	r.Len(feed, 1, "feeds keep delivering updates when recentUpdates is hidden")

	hidden, err := svc.ViewStatusPage(ctx, org.Slug, "quiet", ViewOptions{Updates: true, UpdatesDays: DefaultUpdatesDays})
	r.NoError(err)
	r.Empty(hidden.RecentUpdates, "recentUpdates.hidden must suppress the timeline even with include=updates")

	raw, err := json.Marshal(hidden)
	r.NoError(err)

	var wire struct {
		RecentUpdates json.RawMessage `json:"recentUpdates"`
		Settings      struct {
			RecentUpdates struct {
				Hidden bool `json:"hidden"`
			} `json:"recentUpdates"`
			PastIncidents struct {
				Hidden bool `json:"hidden"`
			} `json:"pastIncidents"`
		} `json:"settings"`
	}
	r.NoError(json.Unmarshal(raw, &wire))
	r.Empty(wire.RecentUpdates, "the public payload must omit recentUpdates when hidden")
	r.True(wire.Settings.RecentUpdates.Hidden, "status0 needs settings.recentUpdates.hidden on the public payload")
	r.True(wire.Settings.PastIncidents.Hidden, "status0 needs settings.pastIncidents.hidden on the public payload")

	// Unhide only the timeline: it comes back without touching pastIncidents.
	_, err = svc.UpdateStatusPage(ctx, org.Slug, page.UID, visibilityInput(
		&models.RecentUpdatesSettings{Hidden: false}, true, nil, false,
	))
	r.NoError(err)

	timeline, err := svc.ViewStatusPage(
		ctx, org.Slug, "quiet", ViewOptions{Updates: true, UpdatesDays: DefaultUpdatesDays},
	)
	r.NoError(err)
	r.Len(timeline.RecentUpdates, 1)
	r.Equal("recent update", timeline.RecentUpdates[0].Title)
	r.True(timeline.Settings.PastIncidents.Hidden, "sibling retained")

	// Reset recentUpdates with null: back to the default (shown) and the title
	// is still gone; pastIncidents stays hidden.
	reset, err := svc.UpdateStatusPage(ctx, org.Slug, page.UID, visibilityInput(nil, true, nil, false))
	r.NoError(err)
	r.Nil(reset.Settings.RecentUpdates)
	r.True(reset.Settings.PastIncidents.Hidden)
}

func TestVisibilitySettings_SiblingSectionsPreserved(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc, org := setupStatusPagesTest(t)

	radius := 4
	page, err := svc.CreateStatusPage(ctx, org.Slug, &CreateStatusPageRequest{
		Name: "Siblings", Slug: "siblings",
		Settings: &SettingsInput{
			Theme:         &models.ThemeSettings{Radius: &radius},
			Subscriptions: &models.SubscriptionsSettings{Hidden: true},
			RecentUpdates: &models.RecentUpdatesSettings{Hidden: true},
		},
	})
	r.NoError(err)

	updated, err := svc.UpdateStatusPage(ctx, org.Slug, page.UID, visibilityInput(
		&models.RecentUpdatesSettings{Hidden: false}, true,
		&models.PastIncidentsSettings{Hidden: true}, true,
	))
	r.NoError(err)
	r.False(updated.Settings.RecentUpdates.Hidden)
	r.True(updated.Settings.PastIncidents.Hidden)
	r.NotNil(updated.Settings.Theme, "theme untouched by a visibility write")
	r.Equal(4, *updated.Settings.Theme.Radius)
	r.NotNil(updated.Settings.Subscriptions, "subscriptions untouched")
	r.True(updated.Settings.Subscriptions.Hidden)

	// Reset pastIncidents with null; the other sections stay.
	reset, err := svc.UpdateStatusPage(ctx, org.Slug, page.UID, visibilityInput(nil, false, nil, true))
	r.NoError(err)
	r.Nil(reset.Settings.PastIncidents)
	r.NotNil(reset.Settings.RecentUpdates)
	r.NotNil(reset.Settings.Subscriptions)
	r.NotNil(reset.Settings.Theme)
}

func TestVisibilitySettings_PastIncidentsRoundTrip(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc, org := setupStatusPagesTest(t)

	page, err := svc.CreateStatusPage(ctx, org.Slug, &CreateStatusPageRequest{
		Name: "Past", Slug: "past",
		Settings: &SettingsInput{PastIncidents: &models.PastIncidentsSettings{Hidden: true}},
	})
	r.NoError(err)

	view, err := svc.ViewStatusPage(ctx, org.Slug, page.Slug, AllViewOptions())
	r.NoError(err)
	r.NotNil(view.Settings)
	r.NotNil(view.Settings.PastIncidents)
	r.True(view.Settings.PastIncidents.Hidden)

	// The public incidents endpoint does not consult this setting (TV boards
	// and API consumers keep reading it); verify the settings are stored without
	// interfering with the page record read back from the DB.
	stored, err := svc.GetStatusPage(ctx, org.Slug, page.UID, GetStatusPageOptions{})
	r.NoError(err)
	r.True(stored.Settings.PastIncidents.Hidden)
}
