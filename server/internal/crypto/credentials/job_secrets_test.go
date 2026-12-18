package credentials

import (
	"context"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// memDEKStore is an in-memory per-org DEKStore.
type memDEKStore struct {
	mu   sync.Mutex
	data map[string][]byte
}

func (s *memDEKStore) LoadDEK(_ context.Context, orgUID string) ([]byte, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	value, ok := s.data[orgUID]

	return value, ok, nil
}

func (s *memDEKStore) SaveDEK(_ context.Context, orgUID string, wrapped []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.data[orgUID] = wrapped

	return nil
}

func newTestJobSecrets(t *testing.T, kek []byte) *JobSecrets {
	t.Helper()

	org, err := NewService(kek, &memDEKStore{data: map[string][]byte{}})
	require.NoError(t, err)

	system, err := NewSystemSealer(kek, &memSystemParams{rows: map[string]models.JSONMap{}})
	require.NoError(t, err)

	return NewJobSecrets(org, system)
}

// TestJobSecretsRoundTrip: a system job and an org job each seal to
// ciphertext that holds no plaintext and open back to the same values.
func TestJobSecretsRoundTrip(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	secrets := newTestJobSecrets(t, testKEK(t))
	values := map[string]any{"ResetURL": "https://acme.example/d/reset-password/deadbeef"}

	for _, orgUID := range []string{"", "org-1"} {
		envelope, err := secrets.Seal(ctx, orgUID, values)
		require.NoError(t, err)
		require.NotContains(t, envelope, "deadbeef")
		require.False(t, IsPlaintextEnvelope(envelope))

		opened, err := secrets.Open(ctx, orgUID, envelope)
		require.NoError(t, err)
		require.Equal(t, values, opened)
	}
}

// TestJobSecretsPlaintextFallback: without a master key (or with no service
// at all), values go into a plaintext envelope any process can open.
func TestJobSecretsPlaintextFallback(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	values := map[string]any{"Code": "123456"}

	for name, secrets := range map[string]*JobSecrets{
		"nil":      nil,
		"disabled": newTestJobSecrets(t, nil),
		"no deps":  NewJobSecrets(nil, nil),
	} {
		for _, orgUID := range []string{"", "org-1"} {
			envelope, err := secrets.Seal(ctx, orgUID, values)
			require.NoError(t, err, name)
			require.True(t, IsPlaintextEnvelope(envelope), name)

			opened, err := secrets.Open(ctx, orgUID, envelope)
			require.NoError(t, err, name)
			require.Equal(t, values, opened, name)
		}
	}
}

// TestJobSecretsOpenFailures: an envelope sealed under another key, or one
// reaching a process that cannot open it, is an error, never empty values.
func TestJobSecretsOpenFailures(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	sealer := newTestJobSecrets(t, testKEK(t))
	other := newTestJobSecrets(t, testKEK(t))

	for _, orgUID := range []string{"", "org-1"} {
		envelope, err := sealer.Seal(ctx, orgUID, map[string]any{"InviteURL": "x"})
		require.NoError(t, err)

		_, err = other.Open(ctx, orgUID, envelope)
		require.Error(t, err, "a foreign key must not open %q", orgUID)

		var nilSecrets *JobSecrets

		_, err = nilSecrets.Open(ctx, orgUID, envelope)
		require.ErrorIs(t, err, ErrJobSecretsUnavailable)

		_, err = NewJobSecrets(nil, nil).Open(ctx, orgUID, envelope)
		require.ErrorIs(t, err, ErrJobSecretsUnavailable)
	}
}

// TestJobSecretsSealFailure: a sealing error is returned, so the caller
// queues nothing rather than the token in clear.
func TestJobSecretsSealFailure(t *testing.T) {
	t.Parallel()

	system, err := NewSystemSealer(testKEK(t), &memSystemParams{getErr: errDBDown})
	require.NoError(t, err)

	_, err = NewJobSecrets(nil, system).Seal(t.Context(), "", map[string]any{"ResetURL": "x"})
	require.ErrorIs(t, err, errDBDown)
}

// TestJobSecretsOpenTemplateData: the sealed values are merged over the
// readable template data, which is left untouched.
func TestJobSecretsOpenTemplateData(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	secrets := newTestJobSecrets(t, testKEK(t))

	envelope, err := secrets.Seal(ctx, "", map[string]any{"ResetURL": "https://acme.example/r/abc"})
	require.NoError(t, err)

	readable := map[string]any{"Providers": "Google"}

	merged, err := secrets.OpenTemplateData(ctx, "", envelope, readable)
	require.NoError(t, err)
	require.Equal(t, map[string]any{"Providers": "Google", "ResetURL": "https://acme.example/r/abc"}, merged)
	require.Equal(t, map[string]any{"Providers": "Google"}, readable)

	merged, err = secrets.OpenTemplateData(ctx, "", envelope, nil)
	require.NoError(t, err)
	require.Equal(t, map[string]any{"ResetURL": "https://acme.example/r/abc"}, merged)

	unchanged, err := secrets.OpenTemplateData(ctx, "", "", readable)
	require.NoError(t, err)
	require.Equal(t, readable, unchanged)

	_, err = secrets.OpenTemplateData(ctx, "", envelope, "not an object")
	require.ErrorIs(t, err, ErrJobSecretsBadTemplateData)

	_, err = NewJobSecrets(nil, nil).OpenTemplateData(ctx, "", envelope, readable)
	require.ErrorIs(t, err, ErrJobSecretsUnavailable)
}
