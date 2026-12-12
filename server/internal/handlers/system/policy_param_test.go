package system

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/systemconfig"
)

// Saving a policy parameter through the system API is live at once, deleting
// it falls back to the startup value (spec 2026-12-12-06 §2).
func TestSetParameterPolicyIsLive(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := context.Background()

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	cfg := &config.Config{}
	cfg.Checkers.Disabled = []string{"dns"}

	svc := NewService(dbSvc)
	svc.SetAppConfig(cfg)

	_, err = svc.SetParameter(ctx, string(systemconfig.KeyCheckersDisabled), "tcp, icmp", false)
	r.NoError(err)
	r.Equal([]string{"tcp", "icmp"}, cfg.Policy().CheckersDisabled)

	_, err = svc.SetParameter(ctx, string(systemconfig.KeyIntegrationsDisabled), []any{"telegram-bot"}, false)
	r.NoError(err)
	r.False(cfg.IntegrationTypeAllowed("telegram-bot"))

	r.NoError(svc.DeleteParameter(ctx, string(systemconfig.KeyCheckersDisabled)))
	r.Equal([]string{"dns"}, cfg.Policy().CheckersDisabled)

	// Without an app config the save still succeeds.
	bare := NewService(dbSvc)
	_, err = bare.SetParameter(ctx, string(systemconfig.KeyCheckersEnabled), "http", false)
	r.NoError(err)
}
