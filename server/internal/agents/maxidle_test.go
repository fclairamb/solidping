package agents_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/agents"
)

func TestParseMaxIdle(t *testing.T) {
	t.Parallel()

	for value, want := range map[string]time.Duration{
		"":      0,
		"junk":  0,
		"0":     0,
		"-30":   0,
		"4m":    0, // the header is whole seconds; the env var parses durations
		"30":    30 * time.Second,
		" 240 ": 4 * time.Minute,
	} {
		require.Equal(t, want, agents.ParseMaxIdle(value), "value %q", value)
	}
}

func TestFormatMaxIdle(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	r.Empty(agents.FormatMaxIdle(0))
	r.Equal("1", agents.FormatMaxIdle(10*time.Millisecond), "never rounds a request down to none")
	r.Equal("240", agents.FormatMaxIdle(4*time.Minute))
	r.Equal(4*time.Minute, agents.ParseMaxIdle(agents.FormatMaxIdle(4*time.Minute)))
}

func TestClampMaxIdle(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	lo, hi := agents.MinMaxIdle, agents.MaxMaxIdle

	r.Zero(agents.ClampMaxIdle(0, lo, hi), "no request stays no request")
	r.Equal(lo, agents.ClampMaxIdle(time.Second, lo, hi))
	r.Equal(time.Minute, agents.ClampMaxIdle(time.Minute, lo, hi))
	r.Equal(hi, agents.ClampMaxIdle(time.Hour, lo, hi))
	r.Less(agents.MaxMaxIdle, 5*time.Minute, "must stay inside the worker liveness window")
}
