package agents_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/agents"
)

func TestVersionOlder(t *testing.T) {
	t.Parallel()

	cases := []struct {
		a, b string
		want bool
	}{
		{"0.57.0", "0.58.0", true},
		{"v0.57.0", "0.58.0", true},
		{"0.58.0-rc.1", "0.58.0", true},
		{"0.9.0", "0.10.0", true},
		{"0.58.0", "0.58.0", false},
		{"0.58.0", "0.57.0", false},
		// Unknown order: never "older".
		{"", "0.58.0", false},
		{"dev", "0.58.0", false},
		{"0.57.0", "dev", false},
		{"custom-build", "0.58.0", false},
	}

	for _, tc := range cases {
		require.Equal(t, tc.want, agents.VersionOlder(tc.a, tc.b), "%q < %q", tc.a, tc.b)
	}
}
