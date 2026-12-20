package config_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
)

func TestPolicyIntegrationTypeAllowed(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	r.True((&config.PolicySnapshot{}).IntegrationTypeAllowed("telegram-bot"))

	deny := &config.PolicySnapshot{IntegrationsDisabled: []string{"telegram-bot"}}
	r.False(deny.IntegrationTypeAllowed("telegram-bot"))
	r.True(deny.IntegrationTypeAllowed("webhook"))

	allow := &config.PolicySnapshot{
		IntegrationsEnabled: []string{"webhook", "email"}, IntegrationsDisabled: []string{"email"},
	}
	r.True(allow.IntegrationTypeAllowed("webhook"))
	r.False(allow.IntegrationTypeAllowed("email"), "disabled is removed after the allowlist")
	r.False(allow.IntegrationTypeAllowed("slack"))

	r.Equal([]string{"telegram-bot"}, deny.DisabledIntegrationTypes([]string{"webhook", "telegram-bot"}))

	var nilCfg *config.Config
	r.True(nilCfg.IntegrationTypeAllowed("x"))
}

func TestPolicyLifecycle(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	cfg := &config.Config{}
	cfg.Checkers.Disabled = []string{"dns"}

	// Not live: a copy of the fields.
	r.Equal([]string{"dns"}, cfg.Policy().CheckersDisabled)
	cfg.PublishPolicy(&config.PolicySnapshot{})
	cfg.SetPolicyReloader(context.Background(), nil)

	cfg.EnableLivePolicy()
	cfg.EnableLivePolicy()
	r.Equal([]string{"dns"}, cfg.Policy().CheckersDisabled, "no snapshot yet")
	r.Equal([]string{"dns"}, cfg.PolicyBase().CheckersDisabled)

	cfg.PublishPolicy(nil)
	cfg.PublishPolicy(&config.PolicySnapshot{CheckersDisabled: []string{"tcp"}})
	r.Equal([]string{"tcp"}, cfg.Policy().CheckersDisabled)

	scratch := &config.Config{}
	scratch.ApplyPolicy(&config.PolicySnapshot{IntegrationsEnabled: []string{"a"}})
	r.Equal([]string{"a"}, scratch.Integrations.Enabled)
}

var errBoomPolicy = errors.New("boom")

func TestPolicyTTLReload(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	cfg := &config.Config{}
	cfg.EnableLivePolicy()

	calls := make(chan struct{}, 4)
	fail := false

	cfg.SetPolicyReloader(context.Background(), func(context.Context) (*config.PolicySnapshot, error) {
		calls <- struct{}{}
		if fail {
			return nil, errBoomPolicy
		}

		return &config.PolicySnapshot{CheckersDisabled: []string{"reloaded"}}, nil
	})

	// Stale snapshot: published long ago.
	cfg.PublishPolicy(&config.PolicySnapshot{})
	cfg.BackdatePolicyForTest(2 * config.PolicyRefreshTTL)

	r.Empty(cfg.Policy().CheckersDisabled, "serves the stale snapshot while refreshing")
	<-calls
	r.Eventually(func() bool { return len(cfg.Policy().CheckersDisabled) == 1 }, 2*time.Second, 5*time.Millisecond)

	// A failing reload keeps the previous snapshot.
	fail = true

	cfg.BackdatePolicyForTest(2 * config.PolicyRefreshTTL)
	cfg.Policy()
	<-calls
	time.Sleep(50 * time.Millisecond)
	r.Equal([]string{"reloaded"}, cfg.Policy().CheckersDisabled)
}
