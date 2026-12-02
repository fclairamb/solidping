package backend

import (
	"log/slog"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
)

func newRotationTestBackend(t *testing.T, fps *agents.SealingFingerprints) (*WSBackend, *[]Identity) {
	t.Helper()

	keys, err := agents.GenerateAgentKeys()
	require.NoError(t, err)

	saves := &[]Identity{}

	return &WSBackend{
		identity:            &Identity{AgentKeys: *keys, AgentUID: "agent-1"},
		sealingFingerprints: fps,
		logger:              slog.New(slog.DiscardHandler),
		rotation: rotation{saver: func(identity *Identity) error {
			*saves = append(*saves, *identity)

			return nil
		}},
	}, saves
}

// TestConfirmSealingKey: the previous key recorded with a confirmed key is the
// one given, else the server's former current key, else its former previous
// key when the confirmed key was already current (a reconnect raced the ack).
func TestConfirmSealingKey(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name         string
		known        func(current string) *agents.SealingFingerprints
		previous     string
		wantPrevious string
	}{
		{"given previous", func(string) *agents.SealingFingerprints {
			return &agents.SealingFingerprints{Current: "fp-old"}
		}, "fp-given", "fp-given"},
		{"former current", func(string) *agents.SealingFingerprints {
			return &agents.SealingFingerprints{Current: "fp-old", Previous: "fp-older"}
		}, "", "fp-old"},
		{"already current", func(current string) *agents.SealingFingerprints {
			return &agents.SealingFingerprints{Current: current, Previous: "fp-older"}
		}, "", "fp-older"},
		{"nothing known", func(string) *agents.SealingFingerprints { return nil }, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			b, saves := newRotationTestBackend(t, nil)

			newest, err := b.identity.AddSealingIdentity()
			r.NoError(err)

			current := credentials.RecipientFingerprint(newest)
			b.sealingFingerprints = tc.known(current)

			b.confirmSealingKey(t.Context(), current, tc.previous)

			r.Equal(&agents.SealingFingerprints{Current: current, Previous: tc.wantPrevious}, b.sealingFingerprints)
			r.Equal(newest, b.identity.X25519Recipient)
			r.Len(*saves, 1)

			// Confirming the same key again changes nothing on disk.
			b.confirmSealingKey(t.Context(), current, "")
			r.Len(*saves, 1)
		})
	}
}

// TestSyncSealingKeyWithoutKnownKey: a hello naming neither a current nor a
// next key leaves the identities alone; one naming the current key drops the
// identities the server no longer uses.
func TestSyncSealingKeyWithoutKnownKey(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name      string
		fps       func(newest string) *agents.SealingFingerprints
		wantKept  int
		wantSaves int
	}{
		{"previous only", func(string) *agents.SealingFingerprints {
			return &agents.SealingFingerprints{Previous: "fp-unknown"}
		}, 2, 0},
		{"current named", func(newest string) *agents.SealingFingerprints {
			return &agents.SealingFingerprints{Current: newest}
		}, 1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			b, saves := newRotationTestBackend(t, nil)

			newest, err := b.identity.AddSealingIdentity()
			r.NoError(err)

			b.sealingFingerprints = tc.fps(credentials.RecipientFingerprint(newest))
			b.syncSealingKey(t.Context())

			r.Len(b.identity.SealingIdentityList(), tc.wantKept)
			r.Len(*saves, tc.wantSaves)
		})
	}
}

// TestUseClassicKeyForLegacyServer: only a never-enrolled agent holding its
// one generated hybrid key switches to a classic key.
func TestUseClassicKeyForLegacyServer(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name        string
		agentUID    string
		wantClassic bool
	}{
		{"never enrolled", "", true},
		{"already enrolled", "agent-1", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			b, _ := newRotationTestBackend(t, nil)
			b.identity.AgentUID = tc.agentUID

			r.NoError(b.useClassicKeyForLegacyServer(t.Context()))
			r.Equal(tc.wantClassic, b.identity.HasOnlyClassicSealingKey())
		})
	}
}
