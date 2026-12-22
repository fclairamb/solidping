package app

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// ssoRefusedProviders are the providers whose callback reports a refused
// consent with `?error=…`.
//
//nolint:gochecknoglobals // test table
var ssoRefusedProviders = []string{"google", "github", "gitlab", "microsoft", "oidc", "slack", "discord"}

// bootWithSSOProviders boots the real server with every redirect-based provider
// configured, and an `acme` org.
func bootWithSSOProviders(t *testing.T) *httptest.Server {
	t.Helper()

	// The OIDC login reads the issuer's discovery document.
	var idp *httptest.Server

	idp = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, strings.ReplaceAll(`{"issuer":"IDP","authorization_endpoint":"IDP/authorize",
			"token_endpoint":"IDP/token","jwks_uri":"IDP/jwks"}`, "IDP", idp.URL))
	}))
	t.Cleanup(idp.Close)

	server, ts := bootWithConfig(t.Context(), t, func(cfg *config.Config) {
		cfg.Google = config.GoogleOAuthConfig{Enabled: true, ClientID: "g", ClientSecret: "s"}
		cfg.GitHub = config.GitHubOAuthConfig{Enabled: true, ClientID: "g", ClientSecret: "s"}
		cfg.GitLab = config.GitLabOAuthConfig{Enabled: true, ClientID: "g", ClientSecret: "s"}
		cfg.Microsoft = config.MicrosoftOAuthConfig{Enabled: true, ClientID: "m", ClientSecret: "s"}
		cfg.OIDC = config.OIDCOAuthConfig{Enabled: true, IssuerURL: idp.URL, ClientID: "o", ClientSecret: "s"}
		cfg.Slack = config.SlackConfig{Enabled: true, ClientID: "sc", ClientSecret: "ss"}
		cfg.Discord = config.DiscordOAuthConfig{Enabled: true, ClientID: "d", ClientSecret: "s"}
	})

	require.NoError(t, server.dbService.CreateOrganization(t.Context(), models.NewOrganization("acme", "Acme")))

	return ts
}

// ssoGet returns the URL the request ended on and, when that answer is itself a
// redirect the client did not follow, where it points.
func ssoGet(t *testing.T, client *http.Client, target string) (*url.URL, *url.URL) {
	t.Helper()

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, target, nil)
	require.NoError(t, err)

	resp, err := client.Do(req)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())

	if location, err := resp.Location(); err == nil {
		return resp.Request.URL, location
	}

	return resp.Request.URL, nil
}

// TestRefusedSSOSignInReachesTheLoginPage follows every redirect after the
// provider sends the browser back. Checking the callback's Location alone
// missed that "/" drops the query string: the error was in the first redirect
// and never reached a page.
func TestRefusedSSOSignInReachesTheLoginPage(t *testing.T) {
	t.Parallel()

	const returnTo = "/d/orgs/acme/checks?status=down"

	ts := bootWithSSOProviders(t)
	follow := &http.Client{}
	noFollow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}

	for _, provider := range ssoRefusedProviders {
		t.Run(provider, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)

			base := ts.URL + "/api/v1/auth/" + provider

			_, consent := ssoGet(t, noFollow, base+"/login?org=acme&redirect_uri="+url.QueryEscape(returnTo))
			r.NotNil(consent, "the login must redirect to the provider")

			state := consent.Query().Get("state")
			r.NotEmpty(state)

			refused := base + "/callback?error=access_denied&state=" + url.QueryEscape(state)

			landed, _ := ssoGet(t, follow, refused)
			r.Equal("/d/orgs/acme/login", landed.Path)
			r.Equal("access_denied", landed.Query().Get("error"))
			r.Equal(returnTo, landed.Query().Get("returnTo"))

			// The state is single use: the replay still says why, and names no org.
			replayed, _ := ssoGet(t, follow, refused)
			r.Equal("/d/login", replayed.Path)
			r.Equal("access_denied", replayed.Query().Get("error"))
			r.Empty(replayed.Query().Get("returnTo"))

			// Same for a code that comes back with an unknown state.
			unknown, _ := ssoGet(t, follow, base+"/callback?code=abc&state=never-minted")
			r.Equal("/d/login", unknown.Path)
			r.Equal("INVALID_STATE", unknown.Query().Get("error"))
		})
	}
}
