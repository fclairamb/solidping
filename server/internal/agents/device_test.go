package agents_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/agents"
)

func TestDeviceCode(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	// The firmware's own test pins the same vector.
	const key = "11qYAYKxCrfVS/7TyWQHOg7hcvPapiMlrwIaaPcHURo="

	code := agents.DeviceCode(key)
	r.Equal("S7Y2-Y5FJ-4G0P", code)

	normalized, err := agents.NormalizeDeviceCode(code)
	r.NoError(err)
	r.Equal(code, normalized)

	for range 50 {
		keys, err := agents.GenerateAgentKeys()
		r.NoError(err)

		prefix, err := agents.DeviceFingerprintPrefix(agents.DeviceCode(keys.Ed25519PublicKey))
		r.NoError(err)
		r.Len(prefix, 15)
		r.True(strings.HasPrefix(agents.KeyFingerprint(keys.Ed25519PublicKey), prefix))
	}
}

func TestNormalizeDeviceCode(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		input string
		want  string
	}{
		"as displayed":         {input: "7K3M-Q9WD-2HXA", want: "7K3M-Q9WD-2HXA"},
		"lower case, no dash":  {input: "7k3mq9wd2hxa", want: "7K3M-Q9WD-2HXA"},
		"spaces":               {input: " 7K3M Q9WD 2HXA ", want: "7K3M-Q9WD-2HXA"},
		"look-alike letters":   {input: "OIL0-0000-0000", want: "0110-0000-0000"},
		"too short":            {input: "7K3M-Q9WD"},
		"too long":             {input: "7K3M-Q9WD-2HXA-1"},
		"letter outside (U)":   {input: "UK3M-Q9WD-2HXA"},
		"U in the middle":      {input: "7K3M-Q9UD-2HXA"},
		"multi-byte character": {input: "7K3M-Q9WD-2Hé"},
		"empty":                {input: ""},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got, err := agents.NormalizeDeviceCode(tt.input)
			if tt.want == "" {
				require.ErrorIs(t, err, agents.ErrInvalidDeviceCode)

				return
			}

			require.NoError(t, err)
			require.Equal(t, tt.want, got)
		})
	}
}
