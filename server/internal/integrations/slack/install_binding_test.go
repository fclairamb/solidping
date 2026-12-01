package slack

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// TestMemberInstallRequiresMintingBrowser pins security finding BC5: an
// org-scoped install URL minted by a member only completes in the browser that
// minted it. Opened anywhere else (no binding cookie, or another browser's),
// the callback is refused with state_invalid before the code exchange, and
// nothing is written: no connection, no identity link, no home org.
func TestMemberInstallRequiresMintingBrowser(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		cookie func(binding string) string
	}{
		{"no cookie", func(string) string { return "" }},
		{"another browser's cookie", func(string) string { return "another-browser-binding" }},
		{"tampered cookie", func(binding string) string { return binding + "x" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			ctx, svc := setupInstallService(t, memberTeamID, nil)
			org, member := seedMemberOrgWithEmail(ctx, t, svc, models.MemberRoleOwner, slackInstallerEmail, true)

			var exchanges atomic.Int32

			exchangeServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				exchanges.Add(1)
				w.WriteHeader(http.StatusInternalServerError)
			}))
			t.Cleanup(exchangeServer.Close)

			svc.oauthURL = exchangeServer.URL

			authorizeURL, binding, err := svc.BuildOrgInstallURL(ctx, org.UID, org.Slug, "", member.UID)
			r.NoError(err)
			r.NotEmpty(binding)

			rec := driveMemberCallback(ctx, t, svc, authorizeURL, tc.cookie(binding))

			r.Equal(http.StatusFound, rec.Code)
			r.Equal(installErrorPage+"?reason=state_invalid", rec.Header().Get("Location"))
			r.Zero(exchanges.Load(), "no code exchange for an unbound install")

			_, err = svc.db.GetChannelByPropertyForOrg(
				ctx, org.UID, string(models.ConnectionTypeSlack), "team_id", memberTeamID)
			r.ErrorIs(err, sql.ErrNoRows, "no connection written")

			_, err = svc.db.GetUserProviderByProviderID(ctx, models.ProviderTypeSlack, "U-installer")
			r.ErrorIs(err, sql.ErrNoRows, "no identity link written")

			_, err = svc.db.GetOrganizationProviderByProviderID(ctx, models.ProviderTypeSlack, memberTeamID)
			r.ErrorIs(err, sql.ErrNoRows, "no home org written")
		})
	}
}

// TestMemberInstallCompletesInMintingBrowser is the positive control: the
// browser that minted the URL comes back with its cookie and the install
// completes as before, linking the identity since the emails match.
func TestMemberInstallCompletesInMintingBrowser(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc := setupInstallService(t, memberTeamID, nil)
	org, member := seedMemberOrgWithEmail(ctx, t, svc, models.MemberRoleOwner, slackInstallerEmail, true)

	rec := runMemberCallback(ctx, t, svc, org, member)

	conn, err := svc.db.GetChannelByPropertyForOrg(
		ctx, org.UID, string(models.ConnectionTypeSlack), "team_id", memberTeamID)
	r.NoError(err)
	r.Equal(http.StatusFound, rec.Code)
	r.Equal("http://localhost:4000/d/orgs/acme/integrations/"+conn.UID, rec.Header().Get("Location"))

	link, err := svc.db.GetUserProviderByProviderID(ctx, models.ProviderTypeSlack, "U-installer")
	r.NoError(err)
	r.Equal(member.UID, link.UserUID, "a matching verified email links the identity")

	home, err := svc.db.GetOrganizationProviderByProviderID(ctx, models.ProviderTypeSlack, memberTeamID)
	r.NoError(err)
	r.Equal(org.UID, home.OrganizationUID)

	// The binding cookie is single-use: the callback clears it.
	assertBindingCookieCleared(t, rec)
}

// TestMemberInstallBindingCookieOnMint checks the install-url endpoint sets the
// binding cookie the callback expects: HttpOnly, Lax, scoped to the callback.
func TestMemberInstallBindingCookieOnMint(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	_, svc := setupInstallService(t, memberTeamID, nil)

	r.Equal("/api/v1/integrations/slack/oauth", svc.InstallBindingCookiePath())

	writer := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/orgs/acme/integrations/slack/install-url", nil)
	req.Header.Set("X-Forwarded-Proto", "https")

	setInstallBindingCookie(writer, req, svc, "value")

	cookies := writer.Result().Cookies()
	r.Len(cookies, 1)
	r.Equal(InstallBindingCookie, cookies[0].Name)
	r.Equal("value", cookies[0].Value)
	r.Equal("/api/v1/integrations/slack/oauth", cookies[0].Path)
	r.True(cookies[0].HttpOnly)
	r.True(cookies[0].Secure)
	r.Equal(http.SameSiteLaxMode, cookies[0].SameSite)
	r.Positive(cookies[0].MaxAge)
}

// TestMemberInstallClearsCookieOnRefusal: the cookie is cleared on a refused
// callback too.
func TestMemberInstallClearsCookieOnRefusal(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc := setupInstallService(t, memberTeamID, nil)
	org, member := seedMemberOrg(ctx, t, svc, models.MemberRoleOwner)

	authorizeURL, _, err := svc.BuildOrgInstallURL(ctx, org.UID, org.Slug, "", member.UID)
	r.NoError(err)

	rec := driveMemberCallback(ctx, t, svc, authorizeURL, "stale-binding")
	r.Equal(installErrorPage+"?reason=state_invalid", rec.Header().Get("Location"))
	assertBindingCookieCleared(t, rec)
}

func assertBindingCookieCleared(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()

	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == InstallBindingCookie {
			require.Negative(t, cookie.MaxAge)
			require.Equal(t, "/api/v1/integrations/slack/oauth", cookie.Path)

			return
		}
	}

	t.Fatalf("the callback did not clear the %s cookie", InstallBindingCookie)
}

// TestLinkInstallerIdentityRequiresMatchingVerifiedEmail pins the defense in
// depth of BC5: the Slack identity is linked to the installing member only
// when both carry the same verified email.
func TestLinkInstallerIdentityRequiresMatchingVerifiedEmail(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name          string
		memberEmail   string
		memberVerify  bool
		slackEmail    string
		slackVerified bool
		wantLink      bool
	}{
		{"matching verified emails", "installer@acme.example", true, "installer@acme.example", true, true},
		{"case differs", "Installer@Acme.example", true, "installer@acme.example", true, true},
		{"different email", "owner@acme.test", true, "installer@acme.example", true, false},
		{"member email unverified", "installer@acme.example", false, "installer@acme.example", true, false},
		{"slack email unverified", "installer@acme.example", true, "installer@acme.example", false, false},
		{"slack email missing", "installer@acme.example", true, "", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			ctx, svc := setupInstallService(t, memberTeamID, nil)
			_, member := seedMemberOrgWithEmail(
				ctx, t, svc, models.MemberRoleOwner, tc.memberEmail, tc.memberVerify)

			userInfo := &OpenIDUserInfo{Sub: "U-installer", Email: tc.slackEmail, EmailVerified: tc.slackVerified}
			r.NoError(svc.linkInstallerIdentity(ctx, member, userInfo, memberTeamID, "Acme"))

			link, err := svc.db.GetUserProviderByProviderID(ctx, models.ProviderTypeSlack, "U-installer")
			if tc.wantLink {
				r.NoError(err)
				r.Equal(member.UID, link.UserUID)
			} else {
				r.ErrorIs(err, sql.ErrNoRows, "no user_providers row")
			}
		})
	}
}
