package checkicmp

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
)

// TestGetSampleConfigsSeedsOwnHost: the first-boot ICMP sample pings our own
// host, never a public resolver that home routers block (#1513).
func TestGetSampleConfigsSeedsOwnHost(t *testing.T) {
	t.Parallel()

	seeded := map[string]string{}

	for _, spec := range (&ICMPChecker{}).GetSampleConfigs(&checkerdef.ListSampleOptions{Type: checkerdef.Default}) {
		if spec.SeedOnInstall {
			seeded[spec.Slug] = spec.Config["host"].(string)
		}
	}

	require.Equal(t, map[string]string{"icmp-solidping": demoHost}, seeded)
}
