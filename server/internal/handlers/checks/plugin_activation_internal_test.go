package checks

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkers/checksleep"
	"github.com/fclairamb/solidping/server/internal/checkers/registry"
	"github.com/fclairamb/solidping/server/internal/config"
)

// A disabled plugin type is still allowed when every region is a private
// location: the org's own agent runs it (spec 2026-10-17-05 §19).
func TestValidatePluginActivationAllowsPrivateLocations(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	const checkType = checkerdef.CheckType("x-checks-gate")

	r.NoError(registry.RegisterPlugin(&checkerdef.CheckTypeMeta{
		Type: checkType, Labels: []string{"unsafe"}, Plugin: &checkerdef.PluginRef{Name: "gate", Version: "1"},
	},
		func() checkerdef.Checker { return &checksleep.SleepChecker{} },
		func() checkerdef.Config { return &checksleep.SleepConfig{} },
		func(*checkerdef.CheckSpec) error { return nil }))
	t.Cleanup(func() { registry.UnregisterPlugin(checkType) })

	svc := &Service{activation: checkerdef.NewActivationResolver(
		&config.CheckersConfig{}, config.DeploymentModeSaaS)}

	r.NoError(svc.validateTypeActivation(string(checkType), []string{"@office"}))
	r.NoError(svc.validateTypeActivation(string(checkType), []string{"@office", "@warehouse"}))
	r.Error(svc.validateTypeActivation(string(checkType), nil))
	r.Error(svc.validateTypeActivation(string(checkType), []string{"@office", "eu"}))
	r.NoError(svc.validateTypeActivation(string(checkerdef.CheckTypeHTTP), []string{"eu"}))

	r.NoError((&Service{}).validateTypeActivation(string(checkType), []string{"eu"}), "unwired: no gate")
}

// A disabled built-in type is refused unless every region is private, and the
// region-only gate runs the same check.
func TestValidateTypeActivationBuiltin(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	svc := &Service{activation: checkerdef.NewActivationResolver(
		&config.CheckersConfig{Disabled: []string{"dns"}}, config.DeploymentModeSelfHosted)}

	r.NoError(svc.validateTypeActivation("dns", []string{"@office"}))
	r.Error(svc.validateTypeActivation("dns", []string{"eu"}))
	r.Error(svc.validateTypeActivation("dns", nil))
	r.NoError(svc.validateTypeActivation("http", []string{"eu"}))
	r.NoError(svc.validateTypeActivation("agent-only-type", []string{"eu"}), "unknown type never reaches the gate")

	r.Error(svc.validateRegionGates("dns", map[string]any{"host": "acme.com"}, []string{"eu"}))
	r.NoError(svc.validateRegionGates("dns", map[string]any{"host": "acme.com"}, []string{"@office"}))
}
