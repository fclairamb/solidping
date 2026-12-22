package checks

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/config"
)

// TestValidateDockerDeploymentConfig is the pure-function half of spec
// 2026-09-25-22: it exercises validateHostLocalDeploymentConfig directly (no DB,
// no placement resolution) across every combination of deployment mode, check
// type and resolved region shape.
func TestValidateDockerDeploymentConfig(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	saas := &Service{deploymentMode: config.DeploymentModeSaaS}
	selfHosted := &Service{deploymentMode: config.DeploymentModeSelfHosted}
	unset := &Service{}

	// Non-docker types are never gated, whatever the mode or regions.
	r.NoError(saas.validateHostLocalDeploymentConfig(string(checkerdef.CheckTypeHTTP), nil, nil))
	r.NoError(saas.validateHostLocalDeploymentConfig(string(checkerdef.CheckTypeHTTP), nil, []string{"eu-west"}))

	// Self-hosted (and the unset zero value, which behaves like self-hosted)
	// never gates docker — running against the local daemon is the feature.
	r.NoError(selfHosted.validateHostLocalDeploymentConfig(string(checkerdef.CheckTypeDocker), nil, nil))
	r.NoError(selfHosted.validateHostLocalDeploymentConfig(string(checkerdef.CheckTypeDocker), nil, []string{"eu-west"}))
	r.NoError(unset.validateHostLocalDeploymentConfig(string(checkerdef.CheckTypeDocker), nil, []string{"eu-west"}))

	// SaaS + no regions (auto placement never resolves onto a private region,
	// so an empty/shared resolved list must always be rejected).
	err := saas.validateHostLocalDeploymentConfig(string(checkerdef.CheckTypeDocker), nil, nil)
	assertDockerRejected(r, err)

	// SaaS + a shared region.
	err = saas.validateHostLocalDeploymentConfig(string(checkerdef.CheckTypeDocker), nil, []string{"eu-west"})
	assertDockerRejected(r, err)

	// SaaS + a mix of private and shared: still rejected — EVERY resolved
	// region must be private, not just one of them.
	err = saas.validateHostLocalDeploymentConfig(string(checkerdef.CheckTypeDocker), nil, []string{"@office", "eu-west"})
	assertDockerRejected(r, err)

	// SaaS + private-only regions: allowed. This is the "an agent in the
	// customer's own network" path the spec carves out.
	r.NoError(saas.validateHostLocalDeploymentConfig(string(checkerdef.CheckTypeDocker), nil, []string{"@office"}))
	r.NoError(saas.validateHostLocalDeploymentConfig(
		string(checkerdef.CheckTypeDocker), nil, []string{"@office", "@warehouse"}))
}

// assertDockerRejected asserts the gate's error shape: a *checkerdef.ConfigError
// (so the handler maps it to 400 VALIDATION_ERROR, same as every other config
// rule) carrying ErrDockerNotAvailableInSaaS's exact message.
func assertDockerRejected(r *require.Assertions, err error) {
	r.Error(err)

	configErr := checkerdef.IsConfigError(err)
	r.NotNil(configErr, "docker-in-SaaS rejection must be a *checkerdef.ConfigError")
	r.Equal(ErrDockerNotAvailableInSaaS.Error(), configErr.Message)
}

// A systemd check reads a unit of the executing host (issue #1000): the same
// SaaS rule applies, with its own message, on its `unit` field.
func TestValidateHostLocalDeploymentConfig_Systemd(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	saas := &Service{deploymentMode: config.DeploymentModeSaaS}
	selfHosted := &Service{deploymentMode: config.DeploymentModeSelfHosted}
	systemd := string(checkerdef.CheckTypeSystemd)

	r.NoError(selfHosted.validateHostLocalDeploymentConfig(systemd, nil, nil))
	r.NoError(selfHosted.validateHostLocalDeploymentConfig(systemd, nil, []string{"eu-west"}))
	r.NoError(saas.validateHostLocalDeploymentConfig(systemd, nil, []string{"@office"}))

	for _, placement := range [][]string{nil, {"eu-west"}, {"@office", "eu-west"}} {
		err := saas.validateHostLocalDeploymentConfig(systemd, nil, placement)
		configErr := checkerdef.IsConfigError(err)
		r.NotNil(configErr, "placement %v must be rejected", placement)
		r.Equal("unit", configErr.Parameter)
		r.Equal(ErrSystemdNotAvailableInSaaS.Error(), configErr.Message)
	}
}

// An in-cluster kubernetes check uses the service account of the pod that runs
// it: on SaaS, only a private location may run it. One on a cluster connection
// keeps running anywhere.
func TestValidateHostLocalDeploymentConfig_InCluster(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	saas := &Service{deploymentMode: config.DeploymentModeSaaS}
	selfHosted := &Service{deploymentMode: config.DeploymentModeSelfHosted}
	kubernetes := string(checkerdef.CheckTypeKubernetes)
	workload := map[string]any{"namespace": "prod", "kind": "Deployment", "name": "web"}

	workload["clusterUid"] = "c-1"
	connected := parsedConfigForType(kubernetes, workload)
	r.NoError(saas.validateHostLocalDeploymentConfig(kubernetes, connected, []string{"eu-west"}))

	delete(workload, "clusterUid")
	workload["inCluster"] = true
	inCluster := parsedConfigForType(kubernetes, workload)

	r.NoError(saas.validateHostLocalDeploymentConfig(kubernetes, inCluster, []string{"@dev"}))
	r.NoError(selfHosted.validateHostLocalDeploymentConfig(kubernetes, inCluster, []string{"eu-west"}))

	for _, regions := range [][]string{nil, {"eu-west"}, {"@dev", "eu-west"}} {
		configErr := checkerdef.IsConfigError(saas.validateHostLocalDeploymentConfig(kubernetes, inCluster, regions))
		r.NotNil(configErr)
		r.Equal("inCluster", configErr.Parameter)
		r.Equal(ErrInClusterNotAvailableInSaaS.Error(), configErr.Message)
	}
}
