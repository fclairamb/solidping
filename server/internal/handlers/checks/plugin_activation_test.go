package checks_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/handlers/checks"
	"github.com/fclairamb/solidping/server/internal/regions"
)

// A plugin type the activation gate disables (an unsafe type on a SaaS
// deployment) cannot be created or updated on a cloud region (spec
// 2026-10-17-05 §19).
func TestDisabledPluginTypeIsRefusedOnCloudRegions(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()

	const checkType = "x-checks-unsafe"

	loadTestPluginLabelled(t, checkType, []string{"unsafe"})

	env := newWarnEnv(t)
	env.setRegions([]regions.RegionDefinition{{Slug: "eu", Emoji: "🇪🇺", Name: "Europe"}})

	// Positive control: self-hosted enables the type.
	env.svc.SetActivationResolver(checkerdef.NewActivationResolver(
		&config.CheckersConfig{}, config.DeploymentModeSelfHosted))

	_, err := env.svc.CreateCheck(ctx, env.org.Slug, checks.CreateCheckRequest{
		Name: "Allowed", Slug: "allowed", Type: checkType,
		Config: map[string]any{"host": "gopher.acme.com"}, Regions: []string{"eu"},
	})
	r.NoError(err)

	env.svc.SetActivationResolver(checkerdef.NewActivationResolver(
		&config.CheckersConfig{}, config.DeploymentModeSaaS))

	_, err = env.svc.CreateCheck(ctx, env.org.Slug, checks.CreateCheckRequest{
		Name: "Refused", Slug: "refused", Type: checkType,
		Config: map[string]any{"host": "gopher.acme.com"}, Regions: []string{"eu"},
	})
	assertPluginDisabled(r, err)

	_, err = env.dbSvc.GetCheckByUidOrSlug(ctx, env.org.UID, "refused")
	r.Error(err, "a refused check must not be stored")

	// Updating the check made before the gate applied is refused too.
	_, err = env.svc.UpdateCheck(ctx, env.org.Slug, "allowed", &checks.UpdateCheckRequest{
		Config: &map[string]any{"host": "other.acme.com"},
	})
	assertPluginDisabled(r, err)
}

func assertPluginDisabled(r *require.Assertions, err error) {
	r.Error(err)

	configErr := checkerdef.IsConfigError(err)
	r.NotNil(configErr, "got %v", err)
	r.Equal("type", configErr.Parameter)
	r.Equal(checks.ErrPluginTypeDisabled.Error(), configErr.Message)
}

// A built-in type the operator disables is rejected on create, update, the
// region-only PATCH and validate; a private-only placement is still accepted
// (spec 2026-12-12-06 §3).
func TestDisabledBuiltinTypeIsRefused(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()

	env := newWarnEnv(t)
	env.setRegions([]regions.RegionDefinition{{Slug: "eu", Emoji: "🇪🇺", Name: "Europe"}})

	cfg := &config.Config{}
	cfg.EnableLivePolicy()
	env.svc.SetActivationResolver(checkerdef.NewLiveActivationResolver(cfg))

	_, err := env.svc.CreateCheck(ctx, env.org.Slug, checks.CreateCheckRequest{
		Name: "Before", Slug: "before", Type: "tcp",
		Config: map[string]any{"host": "acme.com", "port": 80}, Regions: []string{"eu"},
	})
	r.NoError(err)

	// Takes effect at runtime, without rebuilding the service.
	cfg.PublishPolicy(&config.PolicySnapshot{CheckersDisabled: []string{"tcp"}})

	assertDisabled := func(err error) {
		r.Error(err)

		configErr := checkerdef.IsConfigError(err)
		r.NotNil(configErr, "got %v", err)
		r.Equal("type", configErr.Parameter)
		r.Contains(configErr.Message, "the tcp check type is disabled on this deployment")
	}

	_, err = env.svc.CreateCheck(ctx, env.org.Slug, checks.CreateCheckRequest{
		Name: "Refused", Slug: "refused", Type: "tcp",
		Config: map[string]any{"host": "acme.com", "port": 80}, Regions: []string{"eu"},
	})
	assertDisabled(err)

	_, err = env.svc.UpdateCheck(ctx, env.org.Slug, "before", &checks.UpdateCheckRequest{
		Config: &map[string]any{"host": "other.acme.com", "port": 80},
	})
	assertDisabled(err)

	resp, err := env.svc.ValidateCheck(ctx, env.org.Slug, &checks.ValidateCheckRequest{
		Type: "tcp", Config: map[string]any{"host": "acme.com", "port": 80}, Regions: []string{"eu"},
	})
	r.NoError(err)
	r.False(resp.Valid)

	// Allowlist case: only http is enabled, so tcp is refused too.
	cfg.PublishPolicy(&config.PolicySnapshot{CheckersEnabled: []string{"http"}})

	_, err = env.svc.CreateCheck(ctx, env.org.Slug, checks.CreateCheckRequest{
		Name: "Refused2", Slug: "refused2", Type: "tcp",
		Config: map[string]any{"host": "acme.com", "port": 80}, Regions: []string{"eu"},
	})
	assertDisabled(err)

	cfg.PublishPolicy(&config.PolicySnapshot{CheckersDisabled: []string{"tcp"}})
}

// A region-only PATCH skips the config validators but still hits the type
// gate: a disabled built-in type cannot be moved to cloud regions.
func TestDisabledBuiltinTypeRegionOnlyPatchIsRefused(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()

	env := newWarnEnv(t)
	env.setRegions([]regions.RegionDefinition{
		{Slug: "eu", Emoji: "🇪🇺", Name: "Europe"},
		{Slug: "us", Emoji: "🇺🇸", Name: "US"},
	})

	cfg := &config.Config{}
	cfg.EnableLivePolicy()
	env.svc.SetActivationResolver(checkerdef.NewLiveActivationResolver(cfg))

	_, err := env.svc.CreateCheck(ctx, env.org.Slug, checks.CreateCheckRequest{
		Name: "Before", Slug: "before", Type: "tcp",
		Config: map[string]any{"host": "acme.com", "port": 80}, Regions: []string{"eu"},
	})
	r.NoError(err)

	cfg.PublishPolicy(&config.PolicySnapshot{CheckersDisabled: []string{"tcp"}})

	_, err = env.svc.UpdateCheck(ctx, env.org.Slug, "before", &checks.UpdateCheckRequest{
		Regions: &[]string{"us"},
	})
	r.Error(err)

	configErr := checkerdef.IsConfigError(err)
	r.NotNil(configErr, "got %v", err)
	r.Equal("type", configErr.Parameter)
	r.Contains(configErr.Message, "the tcp check type is disabled on this deployment")
}
