package checkdocker

import (
	"encoding/json"
	"os/exec"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/discovery"
)

// listingImage is a small image the CI runners hold or pull quickly.
const listingImage = "debian:bookworm-slim"

// A real target (spec 2026-12-19-02, Tests): a docker check against the local
// daemon lists a container the test started, with its published port, and
// the suggester turns it into a docker check and a port check.
func TestDiscoverAgainstTheLocalDaemon(t *testing.T) {
	t.Parallel()

	if testing.Short() {
		t.Skip("needs a Docker daemon")
	}

	if err := exec.CommandContext(t.Context(), "docker", "info").Run(); err != nil {
		t.Skipf("no Docker daemon: %v", err)
	}

	r := require.New(t)
	name := "acme-listing-" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")

	out, err := exec.CommandContext(t.Context(), "docker", "run", "-d", "--rm", "--name", name,
		"-p", "127.0.0.1::8080", listingImage, "sleep", "120").CombinedOutput()
	r.NoError(err, string(out))

	t.Cleanup(func() {
		_ = exec.Command("docker", "rm", "-f", name).Run() //nolint:noctx // the test context is gone at cleanup
	})

	cfg := &DockerConfig{ContainerName: name}

	var found *checkerdef.Finding

	cursor := ""

	for {
		page, discoverErr := (&DockerChecker{}).Discover(t.Context(), cfg, cursor)
		r.NoError(discoverErr)

		for i := range page.Items {
			if page.Items[i].Key == "name:"+name {
				found = &page.Items[i]
			}
		}

		if page.Next == "" {
			break
		}

		cursor = page.Next
	}

	r.NotNil(found, "the container started by the test is listed")
	r.Equal(listingImage, found.Facts["image"])
	r.Equal("running", found.Facts["state"])

	// Through JSON, as a page travels from an agent.
	raw, err := json.Marshal(found)
	r.NoError(err)

	var listed checkerdef.Finding
	r.NoError(json.Unmarshal(raw, &listed))

	source := models.NewCheck("org", "docker-host", string(checkerdef.CheckTypeDocker))
	suggested := discovery.SuggestDockerFinding(source, "", listed)
	r.Len(suggested, 2, "a docker check and a check of the published port")
	r.Equal(discovery.ItemKeyDocker, suggested[0].ItemKey)
	r.True(strings.HasPrefix(suggested[1].ItemKey, "port:"), suggested[1].ItemKey)
}
