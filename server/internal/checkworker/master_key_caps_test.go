package checkworker

import (
	"context"
	"crypto/rand"
	"encoding/base64"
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
