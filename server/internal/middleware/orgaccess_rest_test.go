package middleware_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/handlers/auth"
	"github.com/fclairamb/solidping/server/internal/httpx"
	"github.com/fclairamb/solidping/server/internal/middleware"
	"github.com/fclairamb/solidping/server/internal/signingkeys"
)

// TestRequireOrgAccess_RESTRoutesRejectForeignOrg is the REST half of the
// cross-tenant fix (spec 2026-07-15-01): it drives the real
// RequireAuth -> RequireOrgAccess chain over the exact routes the leak exposed
// (/orgs/:org/checks, /members, /incidents) with real minted tokens, and
// asserts a non-super-admin whose token is scoped to another org (or who is a
// non-member) is refused with 403 — before the bug they all returned 200.
func TestRequireOrgAccess_RESTRoutesRejectForeignOrg(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := require.New(t)

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	authCfg := config.AuthConfig{
		Keys:               signingkeys.Static([]byte("test-jwt-secret")),
		AccessTokenExpiry:  time.Hour,
		RefreshTokenExpiry: 7 * 24 * time.Hour,
	}
	fullCfg := &config.Config{Auth: authCfg}
	authService := auth.NewService(dbSvc, authCfg, fullCfg, nil, nil)
	authMw := middleware.NewAuthMiddleware(authService, dbSvc, fullCfg)

	orgTest := models.NewOrganization("test", "Test Org")
	orgDefault := models.NewOrganization("default", "Default Org")
	r.NoError(dbSvc.CreateOrganization(ctx, orgTest))
	r.NoError(dbSvc.CreateOrganization(ctx, orgDefault))

	// A non-super-admin who is a member of "test" ONLY.
	user := models.NewUser("member@example.com")
	pwd := "$plaintext$pw"
	user.PasswordHash = &pwd
	r.NoError(dbSvc.CreateUser(ctx, user))
	r.NoError(dbSvc.CreateOrganizationMember(
		ctx, models.NewOrganizationMember(orgTest.UID, user.UID, models.MemberRoleAdmin)))

	loginResp, err := authService.Login(ctx, "test", "member@example.com", "pw", auth.Context{})
	r.NoError(err)
	testToken := loginResp.AccessToken

	ok := func(w http.ResponseWriter, _ *http.Request) error {
		w.WriteHeader(http.StatusOK)

		return nil
	}
	guard := func(h httpx.HandlerFunc) httpx.HandlerFunc {
		return authMw.RequireAuth(authMw.RequireOrgAccess(h))
	}

	router := httpx.New()
	for _, suffix := range []string{"/checks", "/members", "/incidents"} {
		router.GET("/api/v1/orgs/:org"+suffix, guard(ok))
	}
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)

	get := func(t *testing.T, org, suffix, token string) int {
		t.Helper()
		rr := require.New(t)
		req, err := http.NewRequestWithContext(
			t.Context(), http.MethodGet, server.URL+"/api/v1/orgs/"+org+suffix, http.NoBody)
		rr.NoError(err)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		rr.NoError(err)
		t.Cleanup(func() { _ = resp.Body.Close() })

		return resp.StatusCode
	}

	for _, suffix := range []string{"/checks", "/members", "/incidents"} {
		t.Run("member reaches own org"+suffix, func(t *testing.T) {
			t.Parallel()
			require.New(t).Equal(http.StatusOK, get(t, "test", suffix, testToken))
		})
		t.Run("member of test is 403 on default"+suffix, func(t *testing.T) {
			t.Parallel()
			// The bug: this returned 200 and leaked default's data (member
			// emails on /members). With the fix the foreign-org token is denied.
			require.New(t).Equal(http.StatusForbidden, get(t, "default", suffix, testToken))
		})
		t.Run("no token is 401"+suffix, func(t *testing.T) {
			t.Parallel()
			require.New(t).Equal(http.StatusUnauthorized, get(t, "test", suffix, ""))
		})
	}
}

// TestRequireOrgAccess_LiveRoleOnClaims drives RequireAuth -> RequireOrgAccess
// with credentials issued BEFORE a role change: the handler must see the role
// of the membership row, not the one the token was minted with
// (GHSA-99px-gffg-hq45). Everything else on the claims must survive, and the
// claims RequireAuth produced must not be written to.
func TestRequireOrgAccess_LiveRoleOnClaims(t *testing.T) {
	t.Parallel()

	const (
		credSession       = "session"
		credPAT           = "cached PAT"
		credImpersonation = "impersonation"
	)

	admin, plain, viewer := models.MemberRoleAdmin, models.MemberRoleUser, models.MemberRoleViewer

	tests := []struct {
		name       string
		credential string
		initial    models.MemberRole
		changes    []models.MemberRole
	}{
		{"unchanged admin", credSession, admin, []models.MemberRole{admin}},
		{"admin demoted to user then viewer", credSession, admin, []models.MemberRole{plain, viewer}},
		{"user promoted to admin", credSession, plain, []models.MemberRole{admin}},
		{"PAT of an admin demoted to user then viewer", credPAT, admin, []models.MemberRole{plain, viewer}},
		{"impersonated admin demoted to user", credImpersonation, admin, []models.MemberRole{plain}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)
			ctx := t.Context()
			fx := setupImpersonationFixture(t)

			org, err := fx.dbSvc.GetOrganizationBySlug(ctx, "acme")
			r.NoError(err)
			member, err := fx.dbSvc.GetMemberByUserAndOrg(ctx, fx.target.UID, org.UID)
			r.NoError(err)

			setRole := func(role models.MemberRole) {
				r.NoError(fx.dbSvc.UpdateOrganizationMember(
					ctx, member.UID, models.OrganizationMemberUpdate{Role: &role}))
			}
			setRole(tc.initial)

			var token string

			switch tc.credential {
			case credPAT:
				pat, patErr := fx.authSvc.CreatePAT(ctx, "acme", fx.target.UID, auth.CreateTokenRequest{Name: "ci"})
				r.NoError(patErr)
				token = pat.Token
			case credImpersonation:
				resp, impErr := fx.authSvc.Impersonate(ctx, fx.admin.UID, fx.target.UID, "acme", auth.Context{})
				r.NoError(impErr)
				token = resp.AccessToken
			default:
				resp, genErr := fx.authSvc.GenerateTokensForOAuth(
					ctx, fx.target, org, string(tc.initial), "", auth.Context{})
				r.NoError(genErr)
				token = resp.AccessToken
			}

			// minted is the very value RequireAuth put on the context, before is
			// a snapshot of it taken ahead of RequireOrgAccess.
			var (
				minted, seen *auth.Claims
				before       auth.Claims
			)

			handler := func(w http.ResponseWriter, req *http.Request) error {
				seen, _ = middleware.GetClaimsFromContext(req.Context())
				w.WriteHeader(http.StatusOK)

				return nil
			}
			capture := func(next httpx.HandlerFunc) httpx.HandlerFunc {
				return func(w http.ResponseWriter, req *http.Request) error {
					minted, _ = middleware.GetClaimsFromContext(req.Context())
					before = *minted

					return next(w, req)
				}
			}

			router := httpx.New()
			router.GET("/api/v1/orgs/:org/role", fx.mw.RequireAuth(capture(fx.mw.RequireOrgAccess(handler))))

			check := func(want models.MemberRole) {
				req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/v1/orgs/acme/role", http.NoBody)
				req.Header.Set("Authorization", "Bearer "+token)

				rec := httptest.NewRecorder()
				router.ServeHTTP(rec, req)
				r.Equal(http.StatusOK, rec.Code, rec.Body.String())

				r.Equal(string(want), seen.Role)
				r.Equal(want.AtLeast(models.MemberRoleAdmin), seen.HasOrgRole(models.MemberRoleAdmin))

				// The credential itself still carries the old role: the test
				// would prove nothing otherwise.
				r.Equal(string(tc.initial), before.Role)
				r.Equal(before, *minted, "the original claims must not be modified")

				// Only the role differs.
				restored := *seen
				restored.Role = before.Role
				r.Equal(before, restored)
			}

			// Positive control; it also puts the PAT in the cache.
			check(tc.initial)

			r.Equal(tc.credential == credPAT, seen.IsPAT())
			r.Equal(tc.credential == credImpersonation, seen.ImpersonatedBy == fx.admin.UID)

			for _, role := range tc.changes {
				setRole(role)
				check(role)
			}
		})
	}
}

// TestRequireOrgAccess_SuperAdminClaims: a super admin has no membership to
// read a role from and keeps their claims, on any org; once the right is
// revoked, the same token opens no organization they are not a member of.
func TestRequireOrgAccess_SuperAdminClaims(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := t.Context()
	fx := setupImpersonationFixture(t)

	r.NoError(fx.dbSvc.CreateOrganization(ctx, models.NewOrganization("other", "Other")))

	acme, err := fx.dbSvc.GetOrganizationBySlug(ctx, "acme")
	r.NoError(err)
	minted, err := fx.authSvc.GenerateTokensForOAuth(ctx, fx.admin, acme, auth.RoleSuperAdmin, "", auth.Context{})
	r.NoError(err)

	seenRole := ""
	router := httpx.New()
	router.GET("/api/v1/orgs/:org/role", fx.mw.RequireAuth(fx.mw.RequireOrgAccess(
		func(w http.ResponseWriter, req *http.Request) error {
			claims, _ := middleware.GetClaimsFromContext(req.Context())
			seenRole = claims.Role
			w.WriteHeader(http.StatusOK)

			return nil
		})))

	get := func(org string) int {
		req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/v1/orgs/"+org+"/role", http.NoBody)
		req.Header.Set("Authorization", "Bearer "+minted.AccessToken)

		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		return rec.Code
	}

	for _, org := range []string{"acme", "other"} {
		seenRole = ""
		r.Equal(http.StatusOK, get(org), org)
		r.Equal(auth.RoleSuperAdmin, seenRole, org)
	}

	revoked := false
	r.NoError(fx.dbSvc.UpdateUser(ctx, fx.admin.UID, &models.UserUpdate{SuperAdmin: &revoked}))

	for _, org := range []string{"acme", "other"} {
		r.Equal(http.StatusForbidden, get(org), org)
	}
}
