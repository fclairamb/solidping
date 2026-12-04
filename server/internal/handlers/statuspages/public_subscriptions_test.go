package statuspages

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// TestPublicViewCarriesShowSubscriptions pins that the public page payload
// (what /s/ renders from) exposes showSubscriptions — status0 cannot decide
// whether to render the email-subscription widget without it — and that the
// opt-out flag actually changes the value the public view reports
// (spec 2026-12-01-13).
func TestPublicViewCarriesShowSubscriptions(t *testing.T) {
	t.Parallel()

	ctx, svc, _, org := memoTestSetup(t)

	// Default page: the widget is on (backward compatible), like every other
	// Show* flag.
	hidden, err := svc.CreateStatusPage(ctx, org.Slug, &CreateStatusPageRequest{
		Name:              "Hidden",
		Slug:              "hidden",
		ShowSubscriptions: boolPtr(false),
	})
	require.NoError(t, err)

	view, err := svc.ViewStatusPage(ctx, org.Slug, "hidden", AllViewOptions())
	require.NoError(t, err)

	raw, err := json.Marshal(view)
	require.NoError(t, err)

	var wire struct {
		ShowSubscriptions *bool `json:"showSubscriptions"`
	}
	require.NoError(t, json.Unmarshal(raw, &wire))
	require.NotNil(t, wire.ShowSubscriptions, "showSubscriptions must be present on the public payload")
	require.False(t, *wire.ShowSubscriptions)

	// The admin surface agrees with the public one — it is the same response
	// struct, but the assertion keeps a future split honest.
	require.False(t, hidden.ShowSubscriptions)

	// Opting back in via the update path flips the public payload too.
	updated, err := svc.UpdateStatusPage(ctx, org.Slug, hidden.UID,
		&UpdateStatusPageRequest{ShowSubscriptions: boolPtr(true)})
	require.NoError(t, err)
	require.True(t, updated.ShowSubscriptions)

	view, err = svc.ViewStatusPage(ctx, org.Slug, "hidden", AllViewOptions())
	require.NoError(t, err)
	raw, err = json.Marshal(view)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(raw, &wire))
	require.True(t, *wire.ShowSubscriptions)

	// Positive control: the default page ships with the widget on.
	page := models.NewStatusPage(org.UID, "Loud", "loud")
	require.NoError(t, svc.db.CreateStatusPage(ctx, page))
	view, err = svc.ViewStatusPage(ctx, org.Slug, "loud", AllViewOptions())
	require.NoError(t, err)
	require.True(t, view.ShowSubscriptions)
}
