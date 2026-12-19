package checkdocker

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/netip"
	"strings"
	"testing"

	"github.com/moby/moby/api/types/container"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkers/checksleep"
	"github.com/fclairamb/solidping/server/internal/discovery"
	"github.com/fclairamb/solidping/server/internal/egress"
)

func listingDaemon(t *testing.T, summaries []container.Summary) *DockerConfig {
	t.Helper()

	body, err := json.Marshal(summaries)
	require.NoError(t, err)

	return fakeDaemon(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/_ping"):
			w.Header().Set("Api-Version", "1.45")
			w.WriteHeader(http.StatusOK)
		case strings.HasSuffix(r.URL.Path, "/containers/json"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(body)
		default:
			http.NotFound(w, r)
		}
	})
}

func TestDiscoverListsRunningContainers(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := egress.WithGuard(t.Context(), egress.New(true))

	cfg := listingDaemon(t, []container.Summary{
		{
			ID: "b", Names: []string{"/web"}, Image: "nginx:1", State: "running", Status: "Up 2 hours (healthy)",
			Ports: []container.PortSummary{
				{IP: netip.MustParseAddr("0.0.0.0"), PrivatePort: 80, PublicPort: 8080, Type: "tcp"},
				{PrivatePort: 443, Type: "tcp"},
			},
		},
		{ID: "a", Names: []string{"/api"}, Image: "acme/api", State: "running", Status: "Up 1 hour"},
		{ID: "c", Names: nil, Image: "anonymous"},
	})

	page, err := (&DockerChecker{}).Discover(ctx, cfg, "")
	r.NoError(err)
	r.Empty(page.Next)
	r.False(page.Partial)
	r.Len(page.Items, 2, "a container without a name is not listed")

	r.Equal("name:api", page.Items[0].Key, "sorted by name")
	r.Equal("api", page.Items[0].Label)
	r.Equal("name:web", page.Items[1].Key)
	r.Equal("healthy", page.Items[1].Facts["health"])
	r.Equal("nginx:1", page.Items[1].Facts["image"])
	r.Equal([]any{
		map[string]any{"private": 80, "public": 8080, "protocol": "tcp", "ip": "0.0.0.0"},
		map[string]any{"private": 443, "public": 0, "protocol": "tcp", "ip": ""},
	}, page.Items[1].Facts["ports"])

	r.NoError(checkerdef.ValidateFindings(page.Items))
}

func TestDiscoverErrors(t *testing.T) {
	t.Parallel()

	ctx := egress.WithGuard(t.Context(), egress.New(true))

	_, err := (&DockerChecker{}).Discover(ctx, &checksleep.SleepConfig{}, "")
	require.Error(t, err, "a config of another type")

	cfg := fakeDaemon(t, func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	})

	_, err = (&DockerChecker{}).Discover(ctx, cfg, "")
	require.ErrorContains(t, err, "list containers")

	_, err = (&DockerChecker{}).Discover(ctx, &DockerConfig{Host: "unix:///nowhere.sock"}, "")
	require.ErrorContains(t, err, "create docker client")
}

func TestPageContainers(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	containers := make([]discovery.DiscoveredContainer, 0, 5)
	for i := 5; i >= 1; i-- {
		containers = append(containers, discovery.DiscoveredContainer{Name: fmt.Sprintf("c%d", i)})
	}

	first := pageContainers(containers, "", 2)
	r.Equal([]string{"c1", "c2"}, labels(first))
	r.Equal("c2", first.Next)

	second := pageContainers(containers, first.Next, 2)
	r.Equal([]string{"c3", "c4"}, labels(second))
	r.Equal("c4", second.Next)

	last := pageContainers(containers, second.Next, 2)
	r.Equal([]string{"c5"}, labels(last))
	r.Empty(last.Next)

	exact := pageContainers(containers[:2], "", 2)
	r.Len(exact.Items, 2)
	r.Empty(exact.Next, "a full last page has no next page")
}

func labels(page *checkerdef.Findings) []string {
	out := make([]string, 0, len(page.Items))
	for _, item := range page.Items {
		out = append(out, item.Label)
	}

	return out
}
