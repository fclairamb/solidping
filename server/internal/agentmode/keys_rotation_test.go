package agentmode

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
)

// The keys file and sealing key rotation (issue #1177 part B).

// TestLoadIdentityWithoutSealingIdentities: a keys file of an older agent
// (no sealingIdentities) loads its one classic identity, from the file and
// from SP_AGENT_KEYS.
func TestLoadIdentityWithoutSealingIdentities(t *testing.T) {
	t.Chdir(t.TempDir())

	r := require.New(t)
	identity, _ := newTestIdentity(t)

	legacy, err := json.Marshal(map[string]string{
		"ed25519PublicKey": identity.Ed25519PublicKey, "ed25519PrivateKey": identity.Ed25519PrivateKey,
		"x25519Recipient": identity.X25519Recipient, "x25519Identity": identity.X25519Identity,
		"agentUid": identity.AgentUID,
	})
	r.NoError(err)

	path := filepath.Join(t.TempDir(), "keys.json")
	r.NoError(os.WriteFile(path, legacy, 0o600))

	cfg := &config.Config{}
	cfg.Agent.KeysFile = path

	got, _, err := loadIdentity(cfg)
	r.NoError(err)
	r.Equal([]string{identity.X25519Identity}, got.SealingIdentities)
	r.Equal(identity.AgentUID, got.AgentUID)

	cfg = &config.Config{}
	cfg.Agent.Keys = base64.StdEncoding.EncodeToString(legacy)

	got, fromEnv, err := loadIdentity(cfg)
	r.NoError(err)
	r.True(fromEnv)
	r.Equal([]string{identity.X25519Identity}, got.SealingIdentities)
}

// TestKeysSaverWritesAtomically: the saver of a writable keys file replaces
// it in full, leaving no temporary file, and keeps it private.
func TestKeysSaverWritesAtomically(t *testing.T) {
	t.Chdir(t.TempDir())

	r := require.New(t)
	identity, _ := newTestIdentity(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "keys.json")

	cfg := &config.Config{}
	cfg.Agent.KeysFile = path

	saver := keysSaver(cfg, false)
	r.NotNil(saver, "a writable keys file lets the agent rotate")

	_, err := identity.AddSealingIdentity()
	r.NoError(err)
	r.NoError(saver(identity))

	got, _, err := loadIdentity(cfg)
	r.NoError(err)
	r.Equal(identity.SealingIdentities, got.SealingIdentities)
	r.Equal(identity.X25519Identity, got.X25519Identity)

	entries, err := os.ReadDir(dir)
	r.NoError(err)
	r.Len(entries, 1, "no temporary file left behind")

	info, err := os.Stat(path)
	r.NoError(err)
	r.Equal(os.FileMode(0o600), info.Mode().Perm())
}

// TestKeysSaverNeedsAKeysFile: an identity from SP_AGENT_KEYS has no file to
// save a new key to, so the agent does not report rotate-key.
func TestKeysSaverNeedsAKeysFile(t *testing.T) {
	t.Chdir(t.TempDir())

	cfg := &config.Config{}
	cfg.Agent.KeysFile = filepath.Join(t.TempDir(), "keys.json")

	require.Nil(t, keysSaver(cfg, true))
}

// TestKeysSaverWithoutWritableLocation: when neither the keys file nor the
// fallback location accepts a file, the agent cannot rotate on its own and
// writing the keys file fails.
func TestKeysSaverWithoutWritableLocation(t *testing.T) {
	r := require.New(t)

	dir := t.TempDir()
	t.Chdir(dir)
	r.NoError(os.Chmod(dir, 0o500))
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })

	cfg := &config.Config{}
	cfg.Agent.KeysFile = filepath.Join(dir, "keys.json")

	r.False(keysFileWritable(cfg))
	r.Nil(keysSaver(cfg, false))

	_, err := writeKeysFile(cfg, []byte("{}"))
	r.ErrorContains(err, "create temporary keys file")
}

// TestLogSealingFingerprints logs the fingerprint of the agent's key and of
// each region key, never the key material.
func TestLogSealingFingerprints(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	identity, _ := newTestIdentity(t)

	regionIdentity, regionRecipient, err := credentials.GenerateSealingKeypair()
	r.NoError(err)

	var buf bytes.Buffer

	logger := slog.New(slog.NewTextHandler(&buf, nil))
	logSealingFingerprints(t.Context(), logger, identity, []string{regionIdentity, "not-an-identity"})

	r.Contains(buf.String(), credentials.RecipientFingerprint(identity.X25519Recipient))
	r.Contains(buf.String(), "regionKeyFingerprint="+credentials.RecipientFingerprint(regionRecipient))
	r.Equal(1, strings.Count(buf.String(), "Region sealing key loaded"))
	r.NotContains(buf.String(), "AGE-SECRET-KEY")
}
