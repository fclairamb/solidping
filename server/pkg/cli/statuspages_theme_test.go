package cli

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/urfave/cli/v3"
)

// runThemeFlag runs themeFlag inside a throwaway command with the two theme flags.
func runThemeFlag(t *testing.T, stdin string, args ...string) (json.RawMessage, bool, error) {
	t.Helper()

	var (
		raw json.RawMessage
		set bool
		err error
	)

	cmd := &cli.Command{
		Name: "x",
		Flags: []cli.Flag{
			&cli.StringFlag{Name: flagThemeFile},
			&cli.BoolFlag{Name: flagResetTheme},
		},
		Action: func(_ context.Context, c *cli.Command) error {
			raw, set, err = themeFlag(c, strings.NewReader(stdin))

			return nil
		},
	}

	require.NoError(t, cmd.Run(context.Background(), append([]string{"x"}, args...)))

	return raw, set, err
}

func TestThemeFlag(t *testing.T) {
	t.Parallel()

	file := filepath.Join(t.TempDir(), "theme.json")
	require.NoError(t, os.WriteFile(file, []byte(`{"radius": 8}`), 0o600))

	raw, set, err := runThemeFlag(t, "", "--theme-file", file)
	require.NoError(t, err)
	require.True(t, set)
	require.JSONEq(t, `{"radius":8}`, string(raw))

	raw, set, err = runThemeFlag(t, `{"light":{"brand":"#112233"}}`, "--theme-file", "-")
	require.NoError(t, err)
	require.True(t, set)
	require.JSONEq(t, `{"light":{"brand":"#112233"}}`, string(raw))

	raw, set, err = runThemeFlag(t, "", "--reset-theme")
	require.NoError(t, err)
	require.True(t, set)
	require.Equal(t, "null", string(raw))

	_, set, err = runThemeFlag(t, "")
	require.NoError(t, err)
	require.False(t, set)

	_, _, err = runThemeFlag(t, "", "--theme-file", file, "--reset-theme")
	require.Error(t, err)
	require.Contains(t, err.Error(), "mutually exclusive")

	_, _, err = runThemeFlag(t, "not json", "--theme-file", "-")
	require.Error(t, err)
}

func TestBodyWithTheme(t *testing.T) {
	t.Parallel()

	type body struct {
		Name string `json:"name"`
	}

	for _, tc := range []struct{ theme, want string }{
		{`{"radius":4}`, `{"name":"a","settings":{"theme":{"radius":4}}}`},
		{`null`, `{"name":"a","settings":{"theme":null}}`},
	} {
		reader, err := bodyWithTheme(body{Name: "a"}, json.RawMessage(tc.theme))
		require.NoError(t, err)

		data, err := io.ReadAll(reader)
		require.NoError(t, err)
		require.JSONEq(t, tc.want, string(data))
	}
}
