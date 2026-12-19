package checkworker

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/checkers/checkdocker"
	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkers/registry"
	"github.com/fclairamb/solidping/server/internal/checkworker/backend"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

func dockerJob() *models.CheckJob {
	job := models.NewCheckJob("org", "check", 0)
	job.Type = string(checkerdef.CheckTypeDocker)
	job.Config = models.JSONMap{"containerName": "acme-web", "host": "tcp://10.0.0.5:2376"}

	return job
}

// A check whose credentials are sealed for an agent lists from that agent:
// the listing config opens the envelope there, the way a run does. The
// server never decrypts on this path: it hands the envelope verbatim.
func TestListingConfigOpensSealedSecretsOnTheAgent(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()

	keys, err := agents.GenerateAgentKeys()
	r.NoError(err)

	other, err := agents.GenerateAgentKeys()
	r.NoError(err)

	ws := backend.NewWSBackend("http://127.0.0.1:1", "spe_token", "agent", &backend.Identity{AgentKeys: *keys}, nil)
	worker := &CheckWorker{backend: ws, config: &config.Config{}, parseConfig: registry.ParseConfig}

	sealed := func(recipient string) *models.CheckJob {
		blob, sealErr := credentials.SealForRecipients([]string{recipient}, map[string]any{"tlsKey": "s3cr3t"})
		r.NoError(sealErr)

		job := dockerJob()
		job.ConfigSealed = &blob

		return job
	}

	listed, secrets, err := worker.listingConfig(ctx, sealed(keys.X25519Recipient))
	r.NoError(err)

	docker, err := checkerdef.AssertConfig[*checkdocker.DockerConfig](listed)
	r.NoError(err)
	r.Equal("acme-web", docker.ContainerName)
	r.NotContains(secrets, "acme-web")

	// Sealed for another agent: refused, never listed.
	_, _, err = worker.listingConfig(ctx, sealed(other.X25519Recipient))
	r.ErrorIs(err, backend.ErrSealedForOthers)

	// A backend that cannot open envelopes refuses a sealed job.
	inProcess := &CheckWorker{config: &config.Config{}, parseConfig: registry.ParseConfig}
	_, _, err = inProcess.listingConfig(ctx, sealed(keys.X25519Recipient))
	r.ErrorIs(err, backend.ErrSealedForOthers)

	// Plain jobs: parsed as a run parses them.
	_, _, err = inProcess.listingConfig(ctx, dockerJob())
	r.NoError(err)

	bad := dockerJob()
	bad.Config["containerName"] = 12
	_, _, err = inProcess.listingConfig(ctx, bad)
	r.ErrorIs(err, ErrFailedToParseConf)

	unknown := dockerJob()
	unknown.Type = "nope"
	_, _, err = inProcess.listingConfig(ctx, unknown)
	r.ErrorIs(err, ErrUnknownCheckType)

	refs := dockerJob()
	refs.Config["host"] = "${env:SP_NOT_ALLOWED_IN_TESTS}"
	_, _, err = inProcess.listingConfig(ctx, refs)
	r.Error(err)
}

// An agent with SP_AGENT_CHECK_DISCOVERY_ENABLED=false registers no listing
// executor: no capability, so it never claims the kind.
func TestListsChecks(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	agent := &config.Config{Node: config.NodeConfig{Role: "agent"}}
	r.True(listsChecks(agent))

	agent.Agent.CheckDiscoveryDisabled = true
	r.False(listsChecks(agent))

	server := &config.Config{}
	server.Agent.CheckDiscoveryDisabled = true
	r.True(listsChecks(server))
}
