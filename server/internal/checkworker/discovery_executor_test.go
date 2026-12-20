package checkworker

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checklanscan"
	"github.com/fclairamb/solidping/server/internal/checkworker/tasks"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// An agent scans networks only when its operator enabled discovery with a
// valid allow-list (spec 2026-12-19-05, A6); a server is not restricted.
func TestLANScanSettingsNeedTheOperator(t *testing.T) {
	t.Parallel()

	agent := func(enabled bool, cidrs ...string) *config.Config {
		return &config.Config{
			Node:  config.NodeConfig{Role: config.NodeRoleAgent},
			Agent: config.AgentConfig{DiscoveryEnabled: enabled, DiscoveryCIDRs: cidrs},
		}
	}

	r := require.New(t)
	r.Equal(checklanscan.Settings{Agent: true}, lanScanSettings(agent(false, "10.0.0.0/24")), "disabled")
	r.Equal(checklanscan.Settings{Agent: true}, lanScanSettings(agent(true)), "no allow-list")
	r.Equal(checklanscan.Settings{}, lanScanSettings(&config.Config{
		Node:  config.NodeConfig{Role: config.NodeRoleAll},
		Agent: config.AgentConfig{DiscoveryEnabled: true, DiscoveryCIDRs: []string{"10.0.0.0/24"}},
	}), "not an agent")

	r.Equal(checklanscan.Settings{
		Agent: true, Enabled: true, Allowed: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/24")},
	}, lanScanSettings(agent(true, "10.0.0.0/24")), "positive control")
}

// A worker built without discovery enabled reports no "discovery"
// capability; the crawl executor is the control. No executor of the removed
// "discovery" kind is registered.
func TestDisabledDiscoveryPublishesNoCapability(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	cfg := &config.Config{Node: config.NodeConfig{Role: config.NodeRoleAgent}}
	_ = NewAgentCheckWorker(cfg, nil)

	r.NotContains(tasks.Capabilities(), models.CapabilityDiscovery)
	r.Contains(tasks.Capabilities(), "crawl")

	for _, executor := range tasks.Registered() {
		r.NotEqual("discovery", executor.Kind())
	}
}
