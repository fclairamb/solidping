package backend

import (
	"bytes"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/version"
)

// The agent logs one ERROR when the server's minimum agent version is above its
// own, and nothing otherwise (issue #1177 part A).
//
//nolint:paralleltest // mutates version.Version
func TestWarnIfBelowMinimum(t *testing.T) {
	saved := version.Version

	t.Cleanup(func() { version.Version = saved })

	cases := []struct {
		name, own, minimum string
		logs               bool
	}{
		{"below", "0.50.0", "0.54.0", true},
		{"equal", "0.54.0", "0.54.0", false},
		{"above", "0.60.0", "0.54.0", false},
		{"dev", "dev", "0.54.0", false},
		{"old server sends none", "0.50.0", "", false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			version.Version = tc.own

			var buf bytes.Buffer

			b := &WSBackend{logger: slog.New(slog.NewTextHandler(&buf, nil))}
			b.warnIfBelowMinimum(t.Context(), tc.minimum)

			if tc.logs {
				require.Contains(t, buf.String(), "level=ERROR")
				require.Contains(t, buf.String(), "agent_version="+tc.own)
				require.Contains(t, buf.String(), "min_agent_version="+tc.minimum)
			} else {
				require.Empty(t, buf.String())
			}
		})
	}
}
