package discovery_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/checks"
	"github.com/fclairamb/solidping/server/internal/handlers/discovery"
)

// insertPterodactylSuggestion stores a server check suggested by a
// pterodactyl listing check, without its API key, as the suggester does.
func (f *discoveryFixture) insertPterodactylSuggestion(
	t *testing.T, sourceUID, panelURL string,
) *models.DiscoveredCheck {
	t.Helper()

	config := json.RawMessage(`{"url":"` + panelURL + `","server":"1a2b3c4d"}`)
	row := models.NewDiscoveredCheck(f.org.UID, "", models.DiscoverySource("pterodactyl"), "uuid:1a2b3c4d",
		"Survival", "Survival", "survival", "pterodactyl", config, json.RawMessage(`{"owned":["name"]}`), "")
	row.SourceCheckUID = &sourceUID
	row.ItemKey = "server"

	relation := models.DiscoveryRelationDepends
	row.Relation = &relation

	_, err := f.dbSvc.DB().NewInsert().Model(row).Exec(t.Context())
	require.NoError(t, err)

	return row
}

// Promoting a server a panel check listed gives it the panel's API key.
func TestPromotePterodactylInheritsAPIKey(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	f := newDiscoveryFixture(t)

	source, err := f.checks.CreateCheck(ctx, f.org.Slug, checks.CreateCheckRequest{
		Name: "Panel", Slug: "panel", Type: "pterodactyl",
		Config: map[string]any{"url": "https://panel.acme.com", "apiKey": "ptlc_secret", "discovery": map[string]any{}},
	})
	r.NoError(err)

	row := f.insertPterodactylSuggestion(t, source.UID, "https://panel.acme.com")

	resp, err := f.svc.PromoteChecks(ctx, f.org.UID, f.org.Slug, discovery.PromoteRequest{UIDs: []string{row.UID}})
	r.NoError(err)
	r.Len(resp, 1)

	promoted, err := f.dbSvc.GetCheck(ctx, f.org.UID, resp[0].UID)
	r.NoError(err)
	r.Equal("1a2b3c4d", promoted.Config["server"])
	r.NotContains(promoted.Config, "apiKey", "the key is stored apart from the config")
	r.NotNil(promoted.ConfigPrivateKeys)
	r.Contains(*promoted.ConfigPrivateKeys, "apiKey")
}

// A panel check whose key was sealed in the browser cannot lend it: the
// promotion answers 409 and creates nothing.
func TestPromotePterodactylSealedSource(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	f := newDiscoveryFixture(t)

	source := models.NewCheck(f.org.UID, "panel", "pterodactyl")
	source.Config = models.JSONMap{"url": "https://panel.acme.com", "discovery": map[string]any{}}
	keys := `["apiKey"]`
	source.ConfigPrivateKeys = &keys
	r.NoError(f.dbSvc.CreateCheck(ctx, source))

	row := f.insertPterodactylSuggestion(t, source.UID, "https://panel.acme.com")

	router := f.newRouter(t)
	rec := f.doAdminRequest(t, router, http.MethodPost,
		"/api/v1/orgs/"+f.org.Slug+"/discovery/checks/promote", map[string]any{"uids": []string{row.UID}})
	r.Equal(http.StatusConflict, rec.Code, rec.Body.String())

	stored, err := f.svc.GetCheck(ctx, f.org.UID, row.UID)
	r.NoError(err)
	r.Nil(stored.PromotedToCheckUID)
}
