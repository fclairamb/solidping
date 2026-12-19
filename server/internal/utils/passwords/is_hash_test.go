package passwords

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestIsHash checks the mixed-storage discriminator used by callers that hold
// hashes beside legacy plaintext (2FA recovery codes): a hash marker means
// verify-by-hash, anything else means constant-time plaintext comparison.
func TestIsHash(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	argon2, err := Hash("some secret value")
	r.NoError(err)

	bcrypt, err := HashBcrypt("some secret value")
	r.NoError(err)

	tests := []struct {
		name  string
		value string
		want  bool
	}{
		{"argon2id hash", argon2, true},
		{"bcrypt hash", bcrypt, true},
		{"plaintext 10 hex", "0a1b2c3d4e", false},
		{"plaintext 32 hex", strings.Repeat("ab", 16), false},
		{"empty", "", false},
		{"json envelope", `{"value":"x"}`, false},
		{"malformed hash-like", "$argon2id$not-parseable", false},
		{"bcrypt marker only", "$2a$", true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, IsHash(tc.value))
		})
	}
}

// TestIsHashRoundTrip: every hash Hash mints is recognized, and no plaintext
// ever is — the property the recovery-code migration relies on to pick what
// to re-hash.
func TestIsHashRoundTrip(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	for _, value := range []string{"short", "a longer plaintext value", "1234567890abcdef"} {
		hash, err := Hash(value)
		r.NoError(err)
		r.True(IsHash(hash), "Hash output must be recognized as a hash")
		r.False(IsHash(value), "the plaintext itself must not be")
	}
}
