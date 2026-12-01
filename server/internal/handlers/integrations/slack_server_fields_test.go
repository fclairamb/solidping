package integrations_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/handlers/integrations"
)

// TestUpdateIntegrationRestoresSlackServerFields pins that a Slack
// connection's workspace identity, bot identity, token and scopes are written
// only by the OAuth exchange: a PATCH carrying other values leaves them as
// stored, while operator choices still update.
func TestUpdateIntegrationRestoresSlackServerFields(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := require.New(t)

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	creds, err := credentials.NewService(newKEK(t), newMemDEKStore())
	r.NoError(err)

	org := models.NewOrganization("slack-patch", "")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	conn := models.NewIntegration(org.UID, models.ConnectionTypeSlack, "Slack")
	conn.Settings = models.JSONMap{
		"team_id":              "T-OWN",
		"team_name":            "Acme",
		"bot_user_id":          "B-OWN",
		"installed_by_user_id": "U-OWN",
		"scopes":               []any{"chat:write"},
		"access_token":         "xoxb-own",
		"mention_on_call":      false,
	}
	r.NoError(dbSvc.CreateChannel(ctx, conn))

	svc := integrations.NewService(dbSvc, creds, nil, nil)

	_, err = svc.UpdateIntegration(ctx, org.Slug, conn.UID, integrations.UpdateIntegrationRequest{
		Settings: models.JSONMap{
			"team_id":              "T-OTHER",
			"team_name":            "Other",
			"bot_user_id":          "B-OTHER",
			"installed_by_user_id": "U-OTHER",
			"scopes":               []any{"chat:write", "im:history"},
			"access_token":         "xoxb-other",
			"mention_on_call":      true,
		},
	})
	r.NoError(err)

	stored, err := dbSvc.GetChannel(ctx, conn.UID)
	r.NoError(err)

	effective, err := svc.EffectiveSettings(ctx, stored)
	r.NoError(err)

	r.Equal("T-OWN", effective["team_id"])
	r.Equal("Acme", effective["team_name"])
	r.Equal("B-OWN", effective["bot_user_id"])
	r.Equal("U-OWN", effective["installed_by_user_id"])
	r.Equal([]any{"chat:write"}, effective["scopes"])
	r.Equal("xoxb-own", effective["access_token"])

	// Positive control: the operator choice carried by the same PATCH is stored.
	r.Equal(true, effective["mention_on_call"])
}

// TestUpdateIntegrationCannotAddSlackTeamID covers a connection with no stored
// workspace: a PATCH cannot add one either.
func TestUpdateIntegrationCannotAddSlackTeamID(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := require.New(t)

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	creds, err := credentials.NewService(newKEK(t), newMemDEKStore())
	r.NoError(err)

	org := models.NewOrganization("slack-add", "")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	conn := models.NewIntegration(org.UID, models.ConnectionTypeSlack, "Slack")
	r.NoError(dbSvc.CreateChannel(ctx, conn))

	svc := integrations.NewService(dbSvc, creds, nil, nil)

	_, err = svc.UpdateIntegration(ctx, org.Slug, conn.UID, integrations.UpdateIntegrationRequest{
		Settings: models.JSONMap{"team_id": "T-OTHER", "access_token": "xoxb-other"},
	})
	r.NoError(err)

	stored, err := dbSvc.GetChannel(ctx, conn.UID)
	r.NoError(err)

	effective, err := svc.EffectiveSettings(ctx, stored)
	r.NoError(err)
	r.NotContains(effective, "team_id")
	r.NotContains(effective, "access_token")
}
