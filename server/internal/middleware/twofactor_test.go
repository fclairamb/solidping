package middleware_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/handlers/auth"
	"github.com/fclairamb/solidping/server/internal/httpx"
	"github.com/fclairamb/solidping/server/internal/middleware"
	"github.com/fclairamb/solidping/server/internal/signingkeys"
)

// twoFactorFixture serves a few real routes behind RequireAuth, on SQLite and
// a real auth.Service, with two orgs: "strict" requires 2FA, "relaxed" does not
// (spec 2026-12-13-10).
type twoFactorFixture struct {
	mw      *middleware.AuthMiddleware
	authSvc *auth.Service
	dbSvc   db.Service
	router  *httpx.Router
	strict  *models.Organization
	relaxed *models.Organization
	ctx     context.Context //nolint:containedctx // test fixture
}

func setupTwoFactorFixture(t *testing.T, serverSwitch bool) *twoFactorFixture {
	t.Helper()
	r := require.New(t)
	ctx := t.Context()

	dbService, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbService.Initialize(ctx))
	t.Cleanup(func() { _ = dbService.Close() })

	cfg := &config.Config{
		Server: config.ServerConfig{BaseURL: "https://solidping.test"},
		Auth: config.AuthConfig{
			Keys:               signingkeys.Static([]byte("test-jwt-secret")),
			AccessTokenExpiry:  time.Hour,
			RefreshTokenExpiry: 7 * 24 * time.Hour,
			RequireTwoFactor:   serverSwitch,
		},
	}

	authSvc := auth.NewService(dbService, cfg.Auth, cfg, nil, nil)
	fx := &twoFactorFixture{
		mw: middleware.NewAuthMiddleware(authSvc, dbService, cfg), authSvc: authSvc, dbSvc: dbService, ctx: ctx,
	}

	fx.strict = models.NewOrganization("strict", "Strict")
	r.NoError(dbService.CreateOrganization(ctx, fx.strict))
	r.NoError(dbService.SetOrgParameter(ctx, fx.strict.UID, models.ParamKeyAuthRequireTwoFactor, true, false))

	fx.relaxed = models.NewOrganization("relaxed", "Relaxed")
	r.NoError(dbService.CreateOrganization(ctx, fx.relaxed))

	ok := func(w http.ResponseWriter, _ *http.Request) error {
		w.WriteHeader(http.StatusOK)

		return nil
	}

	fx.router = httpx.New()
	group := fx.router.NewGroup("/api/v1").Use(fx.mw.RequireAuth)
	group.GET("/orgs/:org/checks", ok)
	group.GET("/auth/me", ok)
	group.POST("/auth/logout", ok)
	group.POST("/auth/2fa/setup", ok)
	group.POST("/auth/2fa/confirm", ok)
	group.POST("/auth/passkeys/register/begin", ok)
	group.POST("/auth/change-password", ok)
	group.POST("/auth/switch-org", ok)
	group.GET("/auth/tokens", ok)
	group.POST("/auth/passkeys/step-up/begin", ok)
	group.POST("/auth/passkeys/step-up/finish", ok)

	return fx
}

// member seeds a user, a membership in both orgs and a session token bound to
// orgSlug. totp gives the user a second factor.
func (fx *twoFactorFixture) member(t *testing.T, email string, totp bool, orgSlug string) (*models.User, string) {
	t.Helper()
	r := require.New(t)

	user := models.NewUser(email)
	user.TOTPEnabled = totp
	r.NoError(fx.dbSvc.CreateUser(fx.ctx, user))

	for _, org := range []*models.Organization{fx.strict, fx.relaxed} {
		r.NoError(fx.dbSvc.CreateOrganizationMember(fx.ctx,
			models.NewOrganizationMember(org.UID, user.UID, models.MemberRoleUser)))
	}

	token, err := fx.authSvc.GenerateMCPAccessToken(fx.ctx, user.UID, orgSlug, nil, "", time.Hour, "", "")
	r.NoError(err)

	return user, token
}

func (fx *twoFactorFixture) call(t *testing.T, token, method, path string) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequestWithContext(fx.ctx, method, path, http.NoBody)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	fx.router.ServeHTTP(rec, req)

	return rec
}

func TestRequireAuthTwoFactorRequirement(t *testing.T) {
	t.Parallel()

	fx := setupTwoFactorFixture(t, false)
	_, noFactor := fx.member(t, "nofactor@example.com", false, "strict")
	_, withTOTP := fx.member(t, "totp@example.com", true, "strict")
	_, relaxedSession := fx.member(t, "relaxed@example.com", false, "relaxed")

	passkeyUser, passkeyToken := fx.member(t, "passkey@example.com", false, "strict")
	require.NoError(t, fx.dbSvc.CreateUserPasskey(fx.ctx,
		models.NewUserPasskey(passkeyUser.UID, "key", []byte("cred-1"), []byte("pub"))))

	const (
		stepUpBegin  = "/api/v1/auth/passkeys/step-up/begin"
		stepUpFinish = "/api/v1/auth/passkeys/step-up/finish"
	)

	cases := []struct {
		name   string
		token  string
		method string
		path   string
		want   int
	}{
		{"blocked on the requiring org", noFactor, http.MethodGet, "/api/v1/orgs/strict/checks", http.StatusForbidden},
		{"blocked on a strict user route", noFactor, http.MethodGet, "/api/v1/auth/tokens", http.StatusForbidden},
		{"me stays reachable", noFactor, http.MethodGet, "/api/v1/auth/me", http.StatusOK},
		{"logout stays reachable", noFactor, http.MethodPost, "/api/v1/auth/logout", http.StatusOK},
		{"totp setup stays reachable", noFactor, http.MethodPost, "/api/v1/auth/2fa/setup", http.StatusOK},
		{"totp confirm stays reachable", noFactor, http.MethodPost, "/api/v1/auth/2fa/confirm", http.StatusOK},
		{"passkey begin", noFactor, http.MethodPost, "/api/v1/auth/passkeys/register/begin", http.StatusOK},
		{"change password stays reachable", noFactor, http.MethodPost, "/api/v1/auth/change-password", http.StatusOK},
		{"switch org stays reachable", noFactor, http.MethodPost, "/api/v1/auth/switch-org", http.StatusOK},
		{"an org that does not require 2FA", noFactor, http.MethodGet, "/api/v1/orgs/relaxed/checks", http.StatusOK},
		{"a relaxed session on a user route", relaxedSession, http.MethodGet, "/api/v1/auth/tokens", http.StatusOK},
		{"an unknown org is left alone", noFactor, http.MethodGet, "/api/v1/orgs/ghost/checks", http.StatusOK},
		{"a member with TOTP passes", withTOTP, http.MethodGet, "/api/v1/orgs/strict/checks", http.StatusOK},
		// Spec 2026-12-20-02: a passkey-only member whose session did not
		// prove the passkey is asked for it, and reaches the step-up.
		{"a passkey-only session is asked for it", passkeyToken, http.MethodGet, "/api/v1/orgs/strict/checks", 403},
		{"the step-up begin stays reachable", passkeyToken, http.MethodPost, stepUpBegin, http.StatusOK},
		{"the step-up finish stays reachable", passkeyToken, http.MethodPost, stepUpFinish, http.StatusOK},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			rec := fx.call(t, tc.token, tc.method, tc.path)
			require.Equal(t, tc.want, rec.Code, rec.Body.String())

			if tc.want == http.StatusForbidden {
				want := "TWO_FACTOR_REQUIRED"
				if tc.token == passkeyToken {
					want = "TWO_FACTOR_STEP_UP_REQUIRED"
				}

				require.Equal(t, want, decodeErrorCode(t, rec))
			}
		})
	}
}

// TestRequireAuthTwoFactorServerSwitch: the server switch makes every org
// require 2FA, even one without the parameter.
func TestRequireAuthTwoFactorServerSwitch(t *testing.T) {
	t.Parallel()

	fx := setupTwoFactorFixture(t, true)
	_, token := fx.member(t, "nofactor@example.com", false, "relaxed")

	rec := fx.call(t, token, http.MethodGet, "/api/v1/orgs/relaxed/checks")
	require.Equal(t, http.StatusForbidden, rec.Code)
	require.Equal(t, "TWO_FACTOR_REQUIRED", decodeErrorCode(t, rec))
}

// TestRequireAuthTwoFactorRefusesPAT: a personal access token of a member
// without 2FA is refused on the requiring org by the same gate.
func TestRequireAuthTwoFactorRefusesPAT(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	fx := setupTwoFactorFixture(t, false)
	user, _ := fx.member(t, "pat@example.com", false, "relaxed")

	pat, err := fx.authSvc.CreatePAT(fx.ctx, "strict", user.UID, auth.CreateTokenRequest{Name: "ci"})
	r.NoError(err)

	rec := fx.call(t, pat.Token, http.MethodGet, "/api/v1/orgs/strict/checks")
	r.Equal(http.StatusForbidden, rec.Code)
	r.Equal("TWO_FACTOR_REQUIRED", decodeErrorCode(t, rec))
}

// TestRequireMCPAuthTwoFactorRequirement: the MCP resource server refuses a
// member without 2FA on the org the credential is bound to, and lets the same
// member through on an org that does not require it.
func TestRequireMCPAuthTwoFactorRequirement(t *testing.T) {
	t.Parallel()

	fx := setupTwoFactorFixture(t, false)
	user, _ := fx.member(t, "mcp@example.com", false, "strict")
	resource := "https://solidping.test/api/v1/mcp"

	for _, tc := range []struct {
		org  string
		want int
	}{{"strict", http.StatusForbidden}, {"relaxed", http.StatusOK}} {
		t.Run(tc.org, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)

			token, err := fx.authSvc.GenerateMCPAccessToken(
				fx.ctx, user.UID, tc.org, []string{"mcp"}, resource, time.Hour, "", "")
			r.NoError(err)

			handler := fx.mw.RequireMCPAuth(func(w http.ResponseWriter, _ *http.Request) error {
				w.WriteHeader(http.StatusOK)

				return nil
			})

			req := httptest.NewRequestWithContext(fx.ctx, http.MethodPost, "/api/v1/mcp", http.NoBody)
			req.Header.Set("Authorization", "Bearer "+token)
			rec := httptest.NewRecorder()
			r.NoError(handler(rec, req))

			r.Equal(tc.want, rec.Code)

			if tc.want == http.StatusForbidden {
				r.Equal("TWO_FACTOR_REQUIRED", decodeErrorCode(t, rec))
			}
		})
	}
}

// TestTwoFactorStepUpSparesNonInteractiveCredentials: a personal access token
// and an MCP (OAuth) token are not interactive sign-ins, so a passkey-only
// member keeps using them on an org that requires 2FA (spec 2026-12-20-02).
func TestTwoFactorStepUpSparesNonInteractiveCredentials(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	fx := setupTwoFactorFixture(t, false)
	user, _ := fx.member(t, "pk-pat@example.com", false, "relaxed")
	r.NoError(fx.dbSvc.CreateUserPasskey(fx.ctx,
		models.NewUserPasskey(user.UID, "key", []byte("cred-pk-pat"), []byte("pub"))))

	pat, err := fx.authSvc.CreatePAT(fx.ctx, "strict", user.UID, auth.CreateTokenRequest{Name: "ci"})
	r.NoError(err)

	rec := fx.call(t, pat.Token, http.MethodGet, "/api/v1/orgs/strict/checks")
	r.Equal(http.StatusOK, rec.Code, rec.Body.String())

	token, err := fx.authSvc.GenerateMCPAccessToken(
		fx.ctx, user.UID, "strict", []string{"mcp"}, "https://solidping.test/api/v1/mcp", time.Hour, "", "")
	r.NoError(err)

	handler := fx.mw.RequireMCPAuth(func(w http.ResponseWriter, _ *http.Request) error {
		w.WriteHeader(http.StatusOK)

		return nil
	})

	req := httptest.NewRequestWithContext(fx.ctx, http.MethodPost, "/api/v1/mcp", http.NoBody)
	req.Header.Set("Authorization", "Bearer "+token)
	mcpRec := httptest.NewRecorder()
	r.NoError(handler(mcpRec, req))
	r.Equal(http.StatusOK, mcpRec.Code, mcpRec.Body.String())
}
