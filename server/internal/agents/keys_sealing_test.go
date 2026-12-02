package agents_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	agentcrypto "github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
)

// The agent's sealing identities (issue #1177 part B).

// TestAgentKeysWithoutSealingIdentities: a keys file written before the
// field reads as its one classic identity.
func TestAgentKeysWithoutSealingIdentities(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	keys, err := agentcrypto.GenerateAgentKeys()
	r.NoError(err)
	r.Equal([]string{keys.X25519Identity}, keys.SealingIdentities)

	legacy := map[string]string{
		"ed25519PublicKey": keys.Ed25519PublicKey, "ed25519PrivateKey": keys.Ed25519PrivateKey,
		"x25519Recipient": keys.X25519Recipient, "x25519Identity": keys.X25519Identity,
	}
	raw, err := json.Marshal(legacy)
	r.NoError(err)

	var loaded agentcrypto.AgentKeys
	r.NoError(json.Unmarshal(raw, &loaded))
	r.Empty(loaded.SealingIdentities)
	r.Equal([]string{keys.X25519Identity}, loaded.SealingIdentityList())

	loaded.NormalizeSealing()
	r.Equal([]string{keys.X25519Identity}, loaded.SealingIdentities)

	newest, err := loaded.NewestSealingRecipient()
	r.NoError(err)
	r.Equal(keys.X25519Recipient, newest)
}

// TestAgentKeysRotationKeepsTheClassicFields: a new identity goes first, the
// classic fields keep the key the server seals to (an older binary reading
// the file still starts) until the server confirms the new one.
func TestAgentKeysRotationKeepsTheClassicFields(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	keys, err := agentcrypto.GenerateAgentKeys()
	r.NoError(err)

	oldIdentity, oldRecipient := keys.X25519Identity, keys.X25519Recipient

	recipient, err := keys.AddSealingIdentity()
	r.NoError(err)
	r.Len(keys.SealingIdentities, 2)
	r.Equal(oldIdentity, keys.SealingIdentities[1])
	r.Equal(oldIdentity, keys.X25519Identity, "the server still seals to the old key")
	r.Equal(oldRecipient, keys.X25519Recipient)

	newest, err := keys.NewestSealingRecipient()
	r.NoError(err)
	r.Equal(recipient, newest)

	// Serialized, both are there; an older binary reads its classic fields.
	raw, err := json.Marshal(keys)
	r.NoError(err)

	var older struct {
		X25519Identity string `json:"x25519Identity"`
	}
	r.NoError(json.Unmarshal(raw, &older))
	r.Equal(oldIdentity, older.X25519Identity)

	// The server confirms the new key.
	r.True(keys.SetServerSealingKey(credentials.RecipientFingerprint(recipient)))
	r.Equal(recipient, keys.X25519Recipient)
	r.Equal(keys.SealingIdentities[0], keys.X25519Identity)
	r.False(keys.SetServerSealingKey(credentials.RecipientFingerprint(recipient)), "idempotent")

	// The old one is kept while the server names it as previous...
	r.False(keys.KeepSealingIdentities(
		credentials.RecipientFingerprint(recipient), credentials.RecipientFingerprint(oldRecipient)))
	r.Len(keys.SealingIdentities, 2)

	// ...and dropped once it does not.
	r.True(keys.KeepSealingIdentities(credentials.RecipientFingerprint(recipient)))
	r.Equal([]string{keys.X25519Identity}, keys.SealingIdentities)
}

// TestAgentKeysNeverDropTheNewest: the newest identity stays even when the
// server names neither (a rotation not registered yet).
func TestAgentKeysNeverDropTheNewest(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	keys, err := agentcrypto.GenerateAgentKeys()
	r.NoError(err)

	_, err = keys.AddSealingIdentity()
	r.NoError(err)

	newest := keys.SealingIdentities[0]
	r.True(keys.KeepSealingIdentities("unknown"))
	r.Equal([]string{newest}, keys.SealingIdentities)
}

// TestAgentKeysWithoutAnySealingIdentity: keys holding no sealing identity
// have no newest recipient and are not "classic only".
func TestAgentKeysWithoutAnySealingIdentity(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	var keys agentcrypto.AgentKeys

	_, err := keys.NewestSealingRecipient()
	r.ErrorIs(err, credentials.ErrInvalidIdentity)
	r.False(keys.HasOnlyClassicSealingKey())
	r.False(keys.SetServerSealingKey("unknown"))
}

// TestAgentKeysSetServerSealingKeyUnknownFingerprint: a fingerprint the agent
// holds no identity for leaves the classic fields alone.
func TestAgentKeysSetServerSealingKeyUnknownFingerprint(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	keys, err := agentcrypto.GenerateAgentKeys()
	r.NoError(err)

	before := *keys
	r.False(keys.SetServerSealingKey("not-a-held-fingerprint"))
	r.Equal(before.X25519Identity, keys.X25519Identity)
	r.Equal(before.X25519Recipient, keys.X25519Recipient)
}

// TestWriteFileAtomic: the file is replaced in full and private; a failed
// write leaves the previous content and no temporary file.
func TestWriteFileAtomic(t *testing.T) {
	t.Parallel()

	t.Run("replaces the file", func(t *testing.T) {
		t.Parallel()

		r := require.New(t)
		dir := t.TempDir()
		path := filepath.Join(dir, "keys.json")
		r.NoError(os.WriteFile(path, []byte("old"), 0o644))

		r.NoError(agentcrypto.WriteFileAtomic(path, []byte("new")))

		got, err := os.ReadFile(path)
		r.NoError(err)
		r.Equal("new", string(got))

		info, err := os.Stat(path)
		r.NoError(err)
		r.Equal(os.FileMode(0o600), info.Mode().Perm())
	})

	t.Run("missing directory", func(t *testing.T) {
		t.Parallel()

		err := agentcrypto.WriteFileAtomic(filepath.Join(t.TempDir(), "missing", "keys.json"), []byte("x"))
		require.ErrorContains(t, err, "create temporary keys file")
	})

	t.Run("target is a directory", func(t *testing.T) {
		t.Parallel()

		r := require.New(t)
		dir := t.TempDir()
		target := filepath.Join(dir, "keys.json")
		r.NoError(os.MkdirAll(filepath.Join(target, "occupied"), 0o700))

		r.ErrorContains(agentcrypto.WriteFileAtomic(target, []byte("x")), "rename keys file")

		entries, err := os.ReadDir(dir)
		r.NoError(err)
		r.Len(entries, 1, "the temporary file is removed")
	})
}
