package discord

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// TestOrgInstallRequiresMintingBrowser pins security finding BC5 for Discord:
// an org-scoped bot install only completes in the browser that minted the URL.
// Without the binding cookie (or with another one) the callback is refused with
// state_invalid before the code exchange, and no connection or guild mapping
// is written into the org.
func TestOrgInstallRequiresMintingBrowser(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		cookie func(binding string) string
	}{
		{"no cookie", func(string) string { return "" }},
		{"another browser's cookie", func(string) string { return "another-browser-binding" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			ctx, svc, fake := setupDiscordService(t)

			org := models.NewOrganization("acme", "acme")
			r.NoError(svc.db.CreateOrganization(ctx, org))

			var exchanges atomic.Int32

			exchangeServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				exchanges.Add(1)
				w.WriteHeader(http.StatusInternalServerError)
			}))
			t.Cleanup(exchangeServer.Close)

			svc.oauthTokenURL = exchangeServer.URL

			authorizeURL, binding, err := svc.BuildOrgInstallURL(ctx, org.UID, org.Slug, "")
			r.NoError(err)
			r.NotEmpty(binding)

			req := httptest.NewRequestWithContext(ctx, http.MethodGet,
				"/api/v1/integrations/discord/oauth?code=fake-code&state="+stateOf(t, authorizeURL), nil)
			if value := tc.cookie(binding); value != "" {
				req.AddCookie(&http.Cookie{Name: InstallBindingCookie, Value: value})
			}

			rec := httptest.NewRecorder()
			r.NoError(NewHandler(svc, svc.cfg).OAuthCallback(rec, req))

			r.Equal(http.StatusFound, rec.Code)
			r.Equal(installErrorPage+"?reason=state_invalid", rec.Header().Get("Location"))
			r.Zero(exchanges.Load(), "no code exchange for an unbound install")

			count, err := svc.CountInstalledGuilds(ctx)
			r.NoError(err)
			r.Zero(count, "no connection written")

			_, err = svc.db.GetOrganizationProviderByProviderID(ctx, models.ProviderTypeDiscord, fake.guild.ID)
			r.ErrorIs(err, sql.ErrNoRows, "no guild mapping written")
		})
	}
}

// TestOrgInstallBindingCookie checks the install-url endpoint sets the binding
// cookie (HttpOnly, Lax, on the callback path) and the callback clears it.
func TestOrgInstallBindingCookie(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc, _ := setupDiscordService(t)

	r.Equal("/api/v1/integrations/discord/oauth", svc.InstallBindingCookiePath())

	writer := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(ctx, http.MethodGet,
		"/api/v1/integrations/discord/oauth?code=fake-code&state=forged", nil)
	req.AddCookie(&http.Cookie{Name: InstallBindingCookie, Value: "stale"})
	r.NoError(NewHandler(svc, svc.cfg).OAuthCallback(writer, req))

	cookies := writer.Result().Cookies()
	r.Len(cookies, 1)
	r.Equal(InstallBindingCookie, cookies[0].Name)
	r.Negative(cookies[0].MaxAge, "the callback clears the binding")
	r.Equal("/api/v1/integrations/discord/oauth", cookies[0].Path)
	r.True(cookies[0].HttpOnly)
	r.Equal(http.SameSiteLaxMode, cookies[0].SameSite)
}

// stateOf extracts the state parameter of an authorize URL.
func stateOf(t *testing.T, authorizeURL string) string {
	t.Helper()

	parsed, err := url.Parse(authorizeURL)
	require.NoError(t, err)

	return parsed.Query().Get("state")
}
