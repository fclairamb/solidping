package listingtask

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/discovery"
)

// daemonImage is a small image the CI runners hold or pull quickly.
const daemonImage = "debian:bookworm-slim"

// A real target on the worker path (spec 2026-12-19-02, Tests): a docker check
// against the local daemon is listed by a listing task, claimed and run by
// the executor over the checker registry, and its page is recorded by the
// server. The container the test started becomes a row with a docker check
// and a check of its published port.
//
//nolint:paralleltest // AfterResult reaches the last server registered
func TestDockerListingAgainstTheLocalDaemon(t *testing.T) {
	if testing.Short() {
		t.Skip("needs a Docker daemon")
	}

	if err := exec.CommandContext(t.Context(), "docker", "info").Run(); err != nil {
		t.Skipf("no Docker daemon: %v", err)
	}

	r := require.New(t)
	ctx := t.Context()
	name := "acme-task-" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")

	out, err := exec.CommandContext(ctx, "docker", "run", "-d", "--rm", "--name", name,
		"-p", "127.0.0.1::8080", daemonImage, "sleep", "120").CombinedOutput()
	r.NoError(err, string(out))

	t.Cleanup(func() {
		_ = exec.Command("docker", "rm", "-f", name).Run() //nolint:noctx // the test context is gone at cleanup
	})

	h := newHarness(t, newSQLite(t), "acme-daemon", nil, nil)
	worker := cloudWorker("worker-daemon")

	check := models.NewCheck(h.org.UID, "docker-host", string(checkerdef.CheckTypeDocker))
	check.Config = models.JSONMap{"containerName": name, "discovery": map[string]any{}}
	r.NoError(h.db.CreateCheck(ctx, check))
	r.NoError(SyncStates(ctx, h.db.DB(), check))

	r.Positive(h.listUp(check, worker))
	r.Zero(h.taskCount(check), "the listing task ends")

	state := h.state(check, "")
	r.Nil(state.Error)
	r.True(*state.Complete)

	var listed []*models.DiscoveredCheck

	for _, row := range h.rows(check, "") {
		if row.GroupKey == "name:"+name {
			listed = append(listed, row)
		}
	}

	r.Len(listed, 2, "a docker check and a check of the published port")

	keys := []string{listed[0].ItemKey, listed[1].ItemKey}
	r.Contains(keys, discovery.ItemKeyDocker)

	for _, row := range listed {
		r.Equal(models.DiscoverySourceContainer, row.Source)
		r.Equal(models.DiscoveryRelationDepends, *row.Relation)

		if row.ItemKey != discovery.ItemKeyDocker {
			r.True(strings.HasPrefix(row.ItemKey, "port:"), row.ItemKey)
		}
	}
}
