package checkworker

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"log/slog"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
)

func TestMasterKeyCapabilities(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	current, previous := make([]byte, 32), make([]byte, 32)
	_, err := rand.Read(current)
	r.NoError(err)
	_, err = rand.Read(previous)
	r.NoError(err)

	cfg := &config.Config{}
	cfg.Encryption.MasterKey = base64.StdEncoding.EncodeToString(current)
	cfg.Encryption.MasterKeyPrevious = base64.StdEncoding.EncodeToString(previous)

	worker := newCheckWorker(cfg, &captureHeartbeatBackend{})
	r.Equal(
		[]string{"kek-" + credentials.Fingerprint(current), "kek-" + credentials.Fingerprint(previous)},
		worker.masterKeyCapabilities(context.Background()),
	)

	// No master key: nothing to report.
	r.Empty(newCheckWorker(&config.Config{}, &captureHeartbeatBackend{}).masterKeyCapabilities(context.Background()))

	// An unreadable key reports none, and does not stop the worker.
	cfg.Encryption.MasterKey = "!!!"
	r.Empty(newCheckWorker(cfg, &captureHeartbeatBackend{}).masterKeyCapabilities(context.Background()))

	// No config at all.
	r.Empty((&CheckWorker{}).masterKeyCapabilities(context.Background()))
}

// A worker reports `dkid` (it understands data key ids and the previous data
// key) next to the master keys it holds, so the data key rotation fleet gate
// can wait for the old builds.
func TestRegisterReportsDKIDCapability(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	cfg := &config.Config{}
	cfg.Server.CheckWorker.Region = "eu"

	fake := &captureRegisterBackend{}
	r.NoError(newCheckWorker(cfg, fake).registerWorker(context.Background()))
	r.NotNil(fake.registered)
	r.Contains(fake.registered.Capabilities, credentials.DKIDCapability)
}

// A deported agent holds no master key by design: it reports none, and does not
// warn about the missing key file. A direct-DB worker keeps the warning.
func TestMasterKeyCapabilitiesInAgentMode(t *testing.T) {
	t.Parallel()

	const warning = "Could not load the master keys to report them"

	for _, tt := range []struct {
		role     string
		wantWarn bool
	}{
		{config.NodeRoleAgent, false},
		{config.NodeRoleChecks, true},
	} {
		t.Run(tt.role, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)

			cfg := &config.Config{}
			cfg.Node.Role = tt.role
			cfg.Encryption.MasterKeyFile = filepath.Join(t.TempDir(), "missing.key")

			var logs bytes.Buffer

			worker := newCheckWorker(cfg, &captureHeartbeatBackend{})
			worker.logger = slog.New(slog.NewTextHandler(&logs, nil))

			r.Empty(worker.masterKeyCapabilities(t.Context()))
			r.Equal(tt.wantWarn, bytes.Contains(logs.Bytes(), []byte(warning)), logs.String())
		})
	}
}
