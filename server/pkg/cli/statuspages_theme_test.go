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

func TestBodyWithThemeErrors(t *testing.T) {
	t.Parallel()

	_, err := bodyWithTheme(make(chan int), json.RawMessage("null"))
	require.ErrorContains(t, err, "marshal request")

	_, err = bodyWithTheme([]string{"a"}, json.RawMessage("null"))
	require.ErrorContains(t, err, "marshal request")

	_, err = bodyWithTheme(map[string]string{"name": "a"}, json.RawMessage("{broken"))
	require.ErrorContains(t, err, "marshal request")
}

func TestThemeFlagReadErrors(t *testing.T) {
	t.Parallel()

	_, _, err := runThemeFlag(t, "", "--theme-file", filepath.Join(t.TempDir(), "missing.json"))
	require.ErrorContains(t, err, "cannot read theme file")
}

// TestStatusPagesThemeCommands drives create and update with a theme through a
// fake server and checks the settings.theme the server receives.
//
//nolint:paralleltest // coverRun swaps process-global stdio and HOME
func TestStatusPagesThemeCommands(t *testing.T) {
	file := filepath.Join(t.TempDir(), "theme.json")
	require.NoError(t, os.WriteFile(file, []byte(`{"radius": 8}`), 0o600))

	page := `{"data":{"uid":"` + cuid + `","name":"n","slug":"s","visibility":"public","enabled":true}}`
	bad := filepath.Join(t.TempDir(), "bad.json")
	require.NoError(t, os.WriteFile(bad, []byte("{nope"), 0o600))

	require.NoError(t, coverRun(t, []coverRoute{{"", "", 201, page}},
		"status-pages", "create", "--name", "n", "--slug", "s", "--theme-file", file))
	require.NoError(t, coverRun(t, []coverRoute{{"", "", 200, page}},
		"status-pages", "update", cuid, "--theme-file", file))
	require.NoError(t, coverRun(t, []coverRoute{{"", "", 200, page}},
		"status-pages", "update", cuid, "--reset-theme"))
	require.Error(t, coverRun(t, []coverRoute{{"", "", 500, `{}`}},
		"status-pages", "create", "--name", "n", "--slug", "s", "--theme-file", file))
	require.Error(t, coverRun(t, []coverRoute{{"", "", 500, `{}`}},
		"status-pages", "update", cuid, "--theme-file", file))
	require.Error(t, coverRun(t, nil,
		"status-pages", "create", "--name", "n", "--slug", "s", "--theme-file", bad))
	require.Error(t, coverRun(t, nil,
		"status-pages", "update", cuid, "--theme-file", bad))
}

//nolint:paralleltest // coverRun swaps process-global stdio and HOME
func TestStatusPagesRefreshIntervalFlag(t *testing.T) {
	page := `{"data":{"uid":"` + cuid + `","name":"n","slug":"s","visibility":"public","enabled":true,` +
		`"refreshIntervalSeconds":15}}`

	require.NoError(t, coverRun(t, []coverRoute{{"", "", 201, page}},
		"status-pages", "create", "--name", "n", "--slug", "s", "--refresh-interval", "15"))
	require.NoError(t, coverRun(t, []coverRoute{{"", "", 200, page}},
		"status-pages", "update", cuid, "--refresh-interval", "0"))
}
