package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/discordlink"
)

func TestSignInPage(t *testing.T) {
	t.Parallel()

	app := appSignInPath + "?client=android&challenge=" + strings.Repeat("A", deviceCodeChallengeLength)
	mcpLogin := "/d/orgs/acme/login?returnTo=%2Fapi%2Fv1%2Foauth%2Fauthorize%3Fclient_id%3Dabc"

	tests := []struct{ name, returnTo, orgSlug, want string }{
		{"deep link", "/d/orgs/acme/checks?q=a", "acme", "/d/orgs/acme/login?returnTo=%2Fd%2Forgs%2Facme%2Fchecks%3Fq%3Da"},
		{"org root", "/d/orgs/acme", "acme", "/d/orgs/acme/login"},
		{"no org", "/d/device?user_code=X", "", "/d/login?returnTo=%2Fd%2Fdevice%3Fuser_code%3DX"},
		{"no org, no destination", "/", "", "/d/login"},
		{"org, no destination", "/", "acme", "/d/orgs/acme/login"},
		{
			"page named login elsewhere", "/d/orgs/acme/checks/login", "acme",
			"/d/orgs/acme/login?returnTo=%2Fd%2Forgs%2Facme%2Fchecks%2Flogin",
		},
		{"login page wrapping an MCP consent", mcpLogin, "acme", mcpLogin},
		{"invitation", "/d/invite/tok", "acme", "/d/invite/tok"},
		{"mobile app", app, "acme", app},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tt.want, signInPage(tt.returnTo, tt.orgSlug))
		})
	}
}

// refusedLocation runs redirectUnusableCallback over a state holding
// redirectURI for acme.
func refusedLocation(t *testing.T, query, redirectURI string) *url.URL {
	t.Helper()

	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/callback?"+query, nil)

	require.True(t, isUnusableCallback(req))
	require.NoError(t, redirectUnusableCallback(rec, req, "google",
		func(context.Context, string) (*OAuthState, error) {
			return &OAuthState{RedirectURI: redirectURI, OrgSlug: "acme"}, nil
		}))

	location, err := url.Parse(rec.Header().Get("Location"))
	require.NoError(t, err)

	return location
}

// TestRefusedCallbackIsNoOpenRedirect: a state an older deploy minted
// unchecked must not send the browser away, now or after the retry.
func TestRefusedCallbackIsNoOpenRedirect(t *testing.T) {
	t.Parallel()

	for _, foreign := range []string{attackerRedirectURI, "//evil.example", "/\\evil.example"} {
		location := refusedLocation(t, "error=access_denied&state=s", foreign)
		require.Empty(t, location.Host, foreign)
		require.Equal(t, "/d/orgs/acme/login", location.Path, foreign)
		require.Empty(t, location.Query().Get("returnTo"), foreign)
	}
}

// TestRefusedCallbackKeepsALongReturnTo: escaping the return path once more
// takes it over the redirect cap, which must not cost the org or the path.
func TestRefusedCallbackKeepsALongReturnTo(t *testing.T) {
	t.Parallel()

	returnTo := "/d/orgs/acme/checks?q=" + strings.Repeat("%26", 600)
	require.True(t, isSafePostLoginRedirect(returnTo))

	location := refusedLocation(t, "error=access_denied&state=s", returnTo)
	require.Equal(t, "/d/orgs/acme/login", location.Path)
	require.Equal(t, returnTo, location.Query().Get("returnTo"))
}

func TestRefusedCallbackCodes(t *testing.T) {
	t.Parallel()

	// The provider's own code and text are not echoed.
	location := refusedLocation(t, "error=server_error&error_description=call+me&state=s", "/d/orgs/acme")
	require.Equal(t, oauthCodeProviderError, location.Query().Get("error"))
	require.Equal(t, oauthDescProviderError, location.Query().Get("error_description"))

	// A missing code still finds its way back through the state.
	location = refusedLocation(t, "state=s", "/d/orgs/acme/checks")
	require.Equal(t, "/d/orgs/acme/login", location.Path)
	require.Equal(t, oauthCodeInvalidRequest, location.Query().Get("error"))
	require.Equal(t, "/d/orgs/acme/checks", location.Query().Get("returnTo"))
}

// TestDiscordLinkCanceled: canceling an account link goes back to the page it
// started from, not to a login page: the user is signed in.
func TestDiscordLinkCanceled(t *testing.T) {
	t.Parallel()

	env := setupLinkEnv(t)
	page := "/d/orgs/acme/account/notifications"

	token, err := discordlink.Mint(t.Context(), env.db, discordlink.Payload{
		UserUID: env.user.UID, OrgUID: env.org.UID, RedirectURI: page,
	})
	require.NoError(t, err)

	handler := NewDiscordOAuthHandler(env.svc, env.svc.cfg)
	path, code, _ := errorRedirect(t, serveRoute(t, handler.Callback,
		"/api/v1/auth/discord/callback?error=access_denied&state="+url.QueryEscape(discordlink.StatePrefix+token)))
	require.Equal(t, page, path)
	require.Equal(t, discordLinkErrorCode, code)
}
