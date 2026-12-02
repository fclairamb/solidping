package cli

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
)

// `solidping agent keys rotate` (issue #1177 part B).

func agentIdentityJSON(t *testing.T) (*agents.AgentKeys, []byte) {
	t.Helper()

	keys, err := agents.GenerateAgentKeys()
	require.NoError(t, err)

	// A file of an older agent: no sealingIdentities, plus its enrollment.
	raw, err := json.Marshal(map[string]string{
		"ed25519PublicKey": keys.Ed25519PublicKey, "ed25519PrivateKey": keys.Ed25519PrivateKey,
		"x25519Recipient": keys.X25519Recipient, "x25519Identity": keys.X25519Identity,
		"agentUid": "agent-1", "region": "@dc1",
	})
	require.NoError(t, err)

	return keys, raw
}

// assertRotated checks a rotated identity: both sealing identities, the old
// one second, the classic fields and every other field unchanged.
func assertRotated(t *testing.T, keys *agents.AgentKeys, raw []byte) {
	t.Helper()

	r := require.New(t)

	var loaded agents.AgentKeys
	r.NoError(json.Unmarshal(raw, &loaded))
	r.Len(loaded.SealingIdentities, 2)
	r.Equal(keys.X25519Identity, loaded.SealingIdentities[1])
	r.Equal(keys.X25519Identity, loaded.X25519Identity, "the server still seals to the old key")
	r.Equal(keys.Ed25519PrivateKey, loaded.Ed25519PrivateKey)

	_, err := credentials.RecipientOf(loaded.SealingIdentities[0])
	r.NoError(err)

	var fields map[string]any
	r.NoError(json.Unmarshal(raw, &fields))
	r.Equal("agent-1", fields["agentUid"])
	r.Equal("@dc1", fields["region"])
}

func TestAgentKeysRotateFile(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	keys, raw := agentIdentityJSON(t)
	path := filepath.Join(t.TempDir(), "agent-keys.json")
	r.NoError(os.WriteFile(path, raw, 0o600))

	var out bytes.Buffer
	r.NoError(rotateAgentKeys(path, "", &out))
	r.Contains(out.String(), "restart the agent")

	rotated, err := os.ReadFile(path)
	r.NoError(err)
	assertRotated(t, keys, rotated)

	info, err := os.Stat(path)
	r.NoError(err)
	r.Equal(os.FileMode(0o600), info.Mode().Perm())
}

func TestAgentKeysRotateEnv(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	keys, raw := agentIdentityJSON(t)

	var out bytes.Buffer
	r.NoError(rotateAgentKeys("", base64.StdEncoding.EncodeToString(raw), &out))

	var value string

	for _, line := range strings.Split(out.String(), "\n") {
		if after, ok := strings.CutPrefix(line, "SP_AGENT_KEYS="); ok {
			value = after
		}
	}

	r.NotEmpty(value)

	decoded, err := base64.StdEncoding.DecodeString(value)
	r.NoError(err)
	assertRotated(t, keys, decoded)
}

func TestAgentKeysRotateNeedsAnIdentity(t *testing.T) {
	t.Parallel()

	require.ErrorIs(t, rotateAgentKeys("", "", &bytes.Buffer{}), ErrAgentKeysNoInput)
	require.ErrorIs(t, rotateAgentKeys("", base64.StdEncoding.EncodeToString([]byte(`{}`)), &bytes.Buffer{}),
		ErrAgentKeysInvalid)
}

// TestAgentKeysRotateErrors: unreadable or malformed identities, and a keys
// file the rotation cannot rewrite, fail without touching anything.
func TestAgentKeysRotateErrors(t *testing.T) {
	t.Parallel()

	_, raw := agentIdentityJSON(t)

	for _, tc := range []struct {
		name, file, env, wantErr string
	}{
		{name: "missing file", file: filepath.Join(t.TempDir(), "missing.json"), wantErr: "read "},
		{name: "env not base64", env: "%%%", wantErr: "decode SP_AGENT_KEYS"},
		{name: "env not JSON", env: base64.StdEncoding.EncodeToString([]byte("nope")), wantErr: "parse the agent identity"},
		{
			name:    "env with a mistyped field",
			env:     base64.StdEncoding.EncodeToString([]byte(`{"x25519Identity":5}`)),
			wantErr: "parse the agent identity",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var out bytes.Buffer
			require.ErrorContains(t, rotateAgentKeys(tc.file, tc.env, &out), tc.wantErr)
			require.Empty(t, out.String())
		})
	}

	t.Run("read-only directory", func(t *testing.T) {
		t.Parallel()

		r := require.New(t)
		dir := t.TempDir()
		path := filepath.Join(dir, "agent-keys.json")
		r.NoError(os.WriteFile(path, raw, 0o600))
		r.NoError(os.Chmod(dir, 0o500))
		t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })

		r.ErrorContains(rotateAgentKeys(path, "", &bytes.Buffer{}), "create temporary keys file")

		unchanged, err := os.ReadFile(path)
		r.NoError(err)
		r.Equal(raw, unchanged)
	})
}

// TestAgentKeysRotateCommand runs `agent keys rotate --file` end to end.
func TestAgentKeysRotateCommand(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	keys, raw := agentIdentityJSON(t)
	path := filepath.Join(t.TempDir(), "agent-keys.json")
	r.NoError(os.WriteFile(path, raw, 0o600))

	r.NoError(agentKeysCommand().Run(t.Context(), []string{"keys", "rotate", "--file", path}))

	rotated, err := os.ReadFile(path)
	r.NoError(err)
	assertRotated(t, keys, rotated)
}
