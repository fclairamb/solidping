package integration

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/urfave/cli/v3"

	solidcli "github.com/fclairamb/solidping/server/pkg/cli"
	"github.com/fclairamb/solidping/server/pkg/client"
)

// TestCLI_StatusPageUpdateKeepsUntouchedFields runs the real `sp status-pages
// update` command: a field with no flag must be left alone by the server, not
// sent as an explicit null (which clears it).
func TestCLI_StatusPageUpdateKeepsUntouchedFields(t *testing.T) {
	r := require.New(t)
	ts := NewTestServer(t)
	ctx := t.Context()

	apiClient := ts.NewClient()
	login, err := apiClient.Login(ctx, TestOrgSlug, TestUserEmail, TestUserPassword)
	r.NoError(err)
	r.NotNil(login.AccessToken)

	// An empty HOME, so no token file of the developer's wins over the config.
	home := t.TempDir()
	t.Setenv("HOME", home)

	cfg, err := json.Marshal(map[string]any{
		"url": ts.HTTPServer.URL, "org": TestOrgSlug,
		"auth": map[string]string{"pat": *login.AccessToken},
	})
	r.NoError(err)

	cfgPath := filepath.Join(home, "settings.json")
	r.NoError(os.WriteFile(cfgPath, cfg, 0o600))

	created, err := apiClient.CreateStatusPageWithResponse(ctx, TestOrgSlug, client.CreateStatusPageJSONRequestBody{
		Name: "Acme status", Slug: ptrOf("acme-cli-update"), Language: ptrOf("fr"),
	})
	r.NoError(err)
	r.Equal(201, created.StatusCode())
	uid := created.JSON201.Uid.String()

	domain := "status.acme.example"
	set, err := apiClient.UpdateStatusPageWithResponse(ctx, TestOrgSlug, uid,
		client.UpdateStatusPageJSONRequestBody{CustomDomain: &domain})
	r.NoError(err)
	r.Equal(200, set.StatusCode(), string(set.Body))

	update := func(args ...string) {
		t.Helper()

		root := &cli.Command{
			Name: "sp", Flags: solidcli.GetGlobalFlags(), Commands: solidcli.GetCommands(),
			ExitErrHandler: func(context.Context, *cli.Command, error) {},
		}
		full := append([]string{"sp", "--config", cfgPath, "status-pages", "update", uid}, args...)
		r.NoError(root.Run(ctx, full))
	}

	page := func() *client.StatusPage {
		t.Helper()

		got, gErr := apiClient.GetStatusPageWithResponse(ctx, TestOrgSlug, uid, &client.GetStatusPageParams{})
		r.NoError(gErr)
		r.NotNil(got.JSON200)

		return got.JSON200
	}

	assertKept := func(name string) {
		t.Helper()

		got := page()
		r.Equal(name, got.Name)
		r.NotNil(got.Language, "language was cleared")
		r.Equal("fr", *got.Language)
		r.NotNil(got.CustomDomain, "custom domain was cleared")
		r.Equal(domain, *got.CustomDomain)
	}

	assertKept("Acme status")

	update("--name", "Renamed")
	assertKept("Renamed")

	update("--name", "Themed", "--reset-theme")
	assertKept("Themed")

	themeFile := filepath.Join(home, "theme.json")
	r.NoError(os.WriteFile(themeFile, []byte(`{"radius": 8}`), 0o600))
	update("--name", "Themed again", "--theme-file", themeFile)
	assertKept("Themed again")

	// The typed client on its own behaves the same way.
	newName := "From the client"
	resp, err := apiClient.UpdateStatusPageWithResponse(ctx, TestOrgSlug, uid,
		client.UpdateStatusPageJSONRequestBody{Name: &newName})
	r.NoError(err)
	r.Equal(200, resp.StatusCode())
	assertKept(newName)

	// Clearing stays possible with an explicit empty value.
	update("--language", "")
	r.Nil(page().Language)

	empty := ""
	resp, err = apiClient.UpdateStatusPageWithResponse(ctx, TestOrgSlug, uid,
		client.UpdateStatusPageJSONRequestBody{CustomDomain: &empty})
	r.NoError(err)
	r.Equal(200, resp.StatusCode())
	r.Nil(page().CustomDomain)
}
