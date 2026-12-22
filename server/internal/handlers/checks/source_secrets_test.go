package checks_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/handlers/checks"
)

// A check a pterodactyl listing suggests takes the panel's API key when it is
// promoted, only from a source of the same type on the same panel.
func TestInheritSourceSecrets(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	svc, dbSvc, org := setupEncryptedChecksService(t)

	source, err := svc.CreateCheck(ctx, org.Slug, checks.CreateCheckRequest{
		Name: "Panel", Slug: "panel", Type: "pterodactyl",
		Config: map[string]any{"url": "https://panel.acme.com", "apiKey": "ptlc_secret"},
	})
	r.NoError(err)

	stored, err := dbSvc.GetCheck(ctx, org.UID, source.UID)
	r.NoError(err)
	r.NotContains(stored.Config, "apiKey")

	// Same panel: the key is copied.
	config := map[string]any{"url": "https://panel.acme.com", "server": "1a2b3c4d"}
	r.NoError(svc.InheritSourceSecrets(ctx, org.UID, source.UID, "pterodactyl", config))
	r.Equal("ptlc_secret", config["apiKey"])

	// A key already given is kept.
	config = map[string]any{"url": "https://panel.acme.com", "server": "1a2b3c4d", "apiKey": "ptlc_mine"}
	r.NoError(svc.InheritSourceSecrets(ctx, org.UID, source.UID, "pterodactyl", config))
	r.Equal("ptlc_mine", config["apiKey"])

	// Another panel: nothing is copied.
	config = map[string]any{"url": "https://other.acme.com", "server": "1a2b3c4d"}
	r.NoError(svc.InheritSourceSecrets(ctx, org.UID, source.UID, "pterodactyl", config))
	r.NotContains(config, "apiKey")

	// Another type: nothing to inherit.
	config = map[string]any{"host": "panel.acme.com", "port": 25565}
	r.NoError(svc.InheritSourceSecrets(ctx, org.UID, source.UID, "minecraft", config))
	r.NotContains(config, "apiKey")

	// A source of another type than the promoted check.
	config = map[string]any{"url": "https://panel.acme.com"}
	r.NoError(svc.InheritSourceSecrets(ctx, org.UID, "00000000-0000-0000-0000-000000000000", "pterodactyl", config))
	r.NotContains(config, "apiKey")
}

// A source whose secrets were sealed in the browser cannot lend them.
func TestInheritSourceSecretsSealed(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	svc, dbSvc, org := setupEncryptedChecksService(t)

	source, err := svc.CreateCheck(ctx, org.Slug, checks.CreateCheckRequest{
		Name: "Panel", Slug: "panel", Type: "pterodactyl",
		Config: map[string]any{"url": "https://panel.acme.com", "apiKey": "ptlc_secret"},
	})
	r.NoError(err)

	stored, err := dbSvc.GetCheck(ctx, org.UID, source.UID)
	r.NoError(err)

	keys := `["apiKey"]`
	stored.ConfigPrivate = nil
	stored.ConfigPrivateKeys = &keys
	_, err = dbSvc.DB().NewUpdate().Model(stored).Column("config_private", "config_private_keys").
		WherePK().Exec(ctx)
	r.NoError(err)

	config := map[string]any{"url": "https://panel.acme.com", "server": "1a2b3c4d"}
	r.ErrorIs(svc.InheritSourceSecrets(ctx, org.UID, source.UID, "pterodactyl", config), checks.ErrSourceSecretsSealed)

	// A source with no secret at all lends nothing, without an error.
	empty := `[]`
	stored.ConfigPrivateKeys = &empty
	_, err = dbSvc.DB().NewUpdate().Model(stored).Column("config_private_keys").WherePK().Exec(ctx)
	r.NoError(err)
	r.NoError(svc.InheritSourceSecrets(ctx, org.UID, source.UID, "pterodactyl", config))
	r.NotContains(config, "apiKey")
}
