package app

import (
	"bytes"
	"context"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
)

func TestWarnUnknownPolicyIDs(t *testing.T) { //nolint:paralleltest // swaps the process-wide slog default
	var buf bytes.Buffer

	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	cfg := &config.Config{}
	cfg.Checkers.Disabled = []string{"dns", "gameserver-typo"}
	cfg.Integrations.Enabled = []string{"webhook", "telegrm-bot"}

	warnUnknownPolicyIDs(context.Background(), cfg)

	out := buf.String()
	require.Contains(t, out, "gameserver-typo")
	require.Contains(t, out, "telegrm-bot")
	require.NotContains(t, out, "id=dns")
	require.NotContains(t, out, "id=webhook")
}
