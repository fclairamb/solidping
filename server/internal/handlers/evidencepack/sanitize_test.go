package evidencepack

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSanitizeTarget(t *testing.T) {
	t.Parallel()

	for raw, want := range map[string]string{
		"":                                "",
		"example.com":                     "example.com",
		"db.example.com:5432":             "db.example.com:5432",
		"https://example.com/a":           "https://example.com/a",
		"https://user:pass@example.com/a": "https://example.com/a",
		"https://example.com/a?token=abc&x=1&token=def": "https://example.com/a?token=REDACTED&x=REDACTED",
		"https://example.com/a?k=v#frag-secret":         "https://example.com/a?k=REDACTED",
		"postgres://u:p@db:5432/app?sslmode=disable":    "postgres://db:5432/app?sslmode=REDACTED",
		"redis://:secret@cache:6379/0":                  "redis://cache:6379/0",
		"user:pass@host:22":                             "host:22",
		"host?password=abc#x":                           "host?password=REDACTED",
		"postgres://u:p%zz@h/db?password=hunter2":       "postgres://h/db?password=REDACTED",
		"postgres://u:p%zz@h/db#frag":                   "postgres://h/db",
		"  https://example.com  ":                       "https://example.com",
	} {
		require.Equal(t, want, SanitizeTarget(raw), raw)
	}
}

func TestTargetOf(t *testing.T) {
	t.Parallel()

	require.Equal(t, "https://h/p?a=REDACTED", targetOf(map[string]any{"url": "https://u:p@h/p?a=1", "host": "ignored"}))
	require.Equal(t, "h:25", targetOf(map[string]any{"host": "h", "port": float64(25)}))
	require.Equal(t, "h:25", targetOf(map[string]any{"host": "h", "port": 25}))
	require.Equal(t, "h:25", targetOf(map[string]any{"host": "h", "port": int64(25)}))
	require.Equal(t, "h:25", targetOf(map[string]any{"host": "h", "port": "25"}))
	require.Equal(t, "h", targetOf(map[string]any{"host": "h", "port": true}))
	require.Equal(t, "tcp://h:1", targetOf(map[string]any{"host": "tcp://h:1", "port": 9}))
	require.Equal(t, "t.example", targetOf(map[string]any{"url": " ", "target": "t.example"}))
	require.Empty(t, targetOf(map[string]any{"token": "secret", "password": "secret"}))
	require.Empty(t, targetOf(nil))
}
