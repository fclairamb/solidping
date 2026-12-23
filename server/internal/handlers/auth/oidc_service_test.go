package auth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	josejwk "github.com/go-jose/go-jose/v4"
	"github.com/golang-jwt/jwt/v5"
	"github.com/pquerna/otp/totp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/signingkeys"
)

const (
	fakeIDPClientID     = "test-client-id"
	fakeIDPClientSecret = "test-client-secret"
	fakeIDPKeyID        = "test-key-1"
)

// errSSOQuotaTest is a static sentinel used by TestOIDCHandleCallback_EnforcesMaxSSOUsers
// to simulate an org that has reached its maxSsoUsers cap.
var errSSOQuotaTest = errors.New("sso membership quota exceeded")

// fakeOIDCIdP is a minimal in-repo OIDC identity provider used to drive
// end-to-end tests of the generic OIDC connector without any external
// dependency: it serves just enough of discovery + JWKS + token exchange for
// oidcService.HandleCallback to run its full real code path (discovery,
// token exchange, ID token signature/issuer/audience/expiry validation).
type fakeOIDCIdP struct {
	server  *httptest.Server
	privKey *rsa.PrivateKey

	// nextIDToken is served as the "id_token" field of the next /token
	// response. Set per (sub)test before invoking the flow under test.
	nextIDToken string

	// userInfo, when set, is served by /userinfo; nil answers 404.
	userInfo map[string]any

	// issuer, when set, is the issuer advertised by discovery and put in
	// the ID tokens; empty means the server URL.
	issuer string
}

// issuerURL returns the issuer the fake IdP advertises.
func (idp *fakeOIDCIdP) issuerURL() string {
	if idp.issuer != "" {
		return idp.issuer
	}

	return idp.server.URL
}

func newFakeOIDCIdP(t *testing.T) *fakeOIDCIdP {
	t.Helper()

	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)

	idp := &fakeOIDCIdP{privKey: priv}

	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		assert.NoError(t, json.NewEncoder(w).Encode(map[string]any{
			"issuer":                                idp.issuerURL(),
			"authorization_endpoint":                idp.server.URL + "/authorize",
			"token_endpoint":                        idp.server.URL + "/token",
			"jwks_uri":                              idp.server.URL + "/jwks",
			"userinfo_endpoint":                     idp.server.URL + "/userinfo",
			"id_token_signing_alg_values_supported": []string{"RS256"},
		}))
	})
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, _ *http.Request) {
		jwk := josejwk.JSONWebKey{
			Key:       &idp.privKey.PublicKey,
			KeyID:     fakeIDPKeyID,
			Algorithm: "RS256",
			Use:       "sig",
		}
		set := josejwk.JSONWebKeySet{Keys: []josejwk.JSONWebKey{jwk}}
		w.Header().Set("Content-Type", "application/json")
		assert.NoError(t, json.NewEncoder(w).Encode(set))
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		assert.NoError(t, json.NewEncoder(w).Encode(map[string]any{
			"access_token": "fake-access-token",
			"token_type":   "Bearer",
			"expires_in":   3600,
			"id_token":     idp.nextIDToken,
		}))
	})

	mux.HandleFunc("/userinfo", func(w http.ResponseWriter, _ *http.Request) {
		if idp.userInfo == nil {
			http.NotFound(w, nil)

			return
		}

		w.Header().Set("Content-Type", "application/json")
		assert.NoError(t, json.NewEncoder(w).Encode(idp.userInfo))
	})

	idp.server = httptest.NewServer(mux)
	t.Cleanup(idp.server.Close)

	return idp
}

// baseClaims returns a valid claim set for the fake IdP's user. Tests mutate
// a copy via issueIDToken/issueIDTokenSignedByOtherKey to exercise negative
// validation paths (wrong issuer, wrong audience, expired, bad signature).
func (idp *fakeOIDCIdP) baseClaims() jwt.MapClaims {
	now := time.Now()

	return jwt.MapClaims{
		"iss":                  idp.issuerURL(),
		"aud":                  fakeIDPClientID,
		"sub":                  "oidc-user-123",
		keyEmail:               "test@example.com",
		oidcClaimEmailVerified: true,
		keyName:                "Test User",
		"picture":              "https://example.com/avatar.png",
		"iat":                  now.Unix(),
		"exp":                  now.Add(time.Hour).Unix(),
	}
}

// issueIDToken signs an ID token with the fake IdP's key. mutate lets tests
// override individual claims to exercise the negative validation paths.
func (idp *fakeOIDCIdP) issueIDToken(t *testing.T, mutate func(jwt.MapClaims)) string {
	t.Helper()

	claims := idp.baseClaims()
	if mutate != nil {
		mutate(claims)
	}

	return idp.signClaims(t, idp.privKey, claims)
}

// issueIDTokenSignedByOtherKey signs a token with a different (unpublished)
// key, simulating a forged/incorrectly-signed token.
func (idp *fakeOIDCIdP) issueIDTokenSignedByOtherKey(t *testing.T, mutate func(jwt.MapClaims)) string {
	t.Helper()

	otherKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)

	claims := idp.baseClaims()
	if mutate != nil {
		mutate(claims)
	}

	return idp.signClaims(t, otherKey, claims)
}

func (idp *fakeOIDCIdP) signClaims(t *testing.T, key *rsa.PrivateKey, claims jwt.MapClaims) string {
	t.Helper()

	token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	token.Header["kid"] = fakeIDPKeyID

	signed, err := token.SignedString(key)
	require.NoError(t, err)

	return signed
}

// stubEntitlementsChecker lets tests force CheckMembership to succeed or
// fail without pulling in the full entitlements service.
type stubEntitlementsChecker struct {
	err error
}

func (s *stubEntitlementsChecker) CheckMembership(_ context.Context, _ string) error {
	return s.err
}

// setupOIDCTestService wires an OIDCOAuthService against the given fake IdP.
// entitlements may be nil (no-op, matching production default when no
// entitlements service is configured).
func setupOIDCTestService(
	t *testing.T, idp *fakeOIDCIdP, entitlements EntitlementsChecker,
) (*OIDCOAuthService, context.Context) {
	t.Helper()

	ctx := t.Context()

	dbService, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	require.NoError(t, err)
	require.NoError(t, dbService.Initialize(ctx))
	t.Cleanup(func() { _ = dbService.Close() })

	cfg := &config.Config{
		OIDC: config.OIDCOAuthConfig{
			Enabled:      true,
			IssuerURL:    idp.server.URL,
			ClientID:     fakeIDPClientID,
			ClientSecret: fakeIDPClientSecret,
		},
		Auth: config.AuthConfig{
			Keys:               signingkeys.Static([]byte("test-jwt-secret")),
			AccessTokenExpiry:  time.Hour,
			RefreshTokenExpiry: 7 * 24 * time.Hour,
		},
		Server: config.ServerConfig{
			BaseURL: "http://localhost:4000",
		},
	}

	authService := NewService(dbService, cfg.Auth, cfg, nil, entitlements)
	svc := NewOIDCOAuthService(dbService, cfg, authService)

	return svc, ctx
}

func setupOIDCTestOrg(ctx context.Context, t *testing.T, svc *OIDCOAuthService) *models.Organization {
	t.Helper()

	org := models.NewOrganization("test-org", "")
	require.NoError(t, svc.db.CreateOrganization(ctx, org))

	return org
}

func TestOIDCHandleCallback_HappyPath(t *testing.T) {
	t.Parallel()

	idp := newFakeOIDCIdP(t)
	svc, ctx := setupOIDCTestService(t, idp, nil)
	org := setupOIDCTestOrg(ctx, t, svc)

	idp.nextIDToken = idp.issueIDToken(t, nil)

	result, err := svc.HandleCallback(ctx, "fake-code", org.Slug)
	require.NoError(t, err)
	assert.NotEmpty(t, result.AccessToken)
	assert.NotEmpty(t, result.RefreshToken)
	assert.Equal(t, org.Slug, result.OrgSlug)

	// A User + UserProvider(ProviderTypeOIDC) must have been created.
	user, err := svc.db.GetUserByEmail(ctx, "test@example.com")
	require.NoError(t, err)
	require.NotNil(t, user)
	assert.Equal(t, "Test User", user.Name)

	provider, err := svc.db.GetUserProviderByProviderID(ctx, models.ProviderTypeOIDC, "oidc-user-123")
	require.NoError(t, err)
	require.NotNil(t, provider)
	assert.Equal(t, user.UID, provider.UserUID)

	// A session (org membership) must exist too.
	member, err := svc.db.GetMemberByUserAndOrg(ctx, user.UID, org.UID)
	require.NoError(t, err)
	assert.Equal(t, user.UID, member.UserUID)
}

func TestOIDCHandleCallback_ExistingUserLogsInAgain(t *testing.T) {
	t.Parallel()

	idp := newFakeOIDCIdP(t)
	svc, ctx := setupOIDCTestService(t, idp, nil)
	org := setupOIDCTestOrg(ctx, t, svc)

	idp.nextIDToken = idp.issueIDToken(t, nil)
	first, err := svc.HandleCallback(ctx, "fake-code-1", org.Slug)
	require.NoError(t, err)

	idp.nextIDToken = idp.issueIDToken(t, nil)
	second, err := svc.HandleCallback(ctx, "fake-code-2", org.Slug)
	require.NoError(t, err)

	assert.Equal(t, first.UserUID, second.UserUID)
}

func TestOIDCHandleCallback_RejectsInvalidTokens(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		token func(t *testing.T, idp *fakeOIDCIdP) string
	}{
		{
			name: "wrong issuer",
			token: func(t *testing.T, idp *fakeOIDCIdP) string {
				t.Helper()

				return idp.issueIDToken(t, func(c jwt.MapClaims) {
					c["iss"] = "https://not-the-real-idp.example.com"
				})
			},
		},
		{
			name: "wrong audience",
			token: func(t *testing.T, idp *fakeOIDCIdP) string {
				t.Helper()

				return idp.issueIDToken(t, func(c jwt.MapClaims) {
					c["aud"] = "some-other-client-id"
				})
			},
		},
		{
			name: "expired token",
			token: func(t *testing.T, idp *fakeOIDCIdP) string {
				t.Helper()

				return idp.issueIDToken(t, func(c jwt.MapClaims) {
					c["iat"] = time.Now().Add(-2 * time.Hour).Unix()
					c["exp"] = time.Now().Add(-time.Hour).Unix()
				})
			},
		},
		{
			name: "bad signature (unpublished key)",
			token: func(t *testing.T, idp *fakeOIDCIdP) string {
				t.Helper()

				return idp.issueIDTokenSignedByOtherKey(t, nil)
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			idp := newFakeOIDCIdP(t)
			svc, ctx := setupOIDCTestService(t, idp, nil)
			org := setupOIDCTestOrg(ctx, t, svc)

			idp.nextIDToken = tc.token(t, idp)

			_, err := svc.HandleCallback(ctx, "fake-code", org.Slug)
			require.Error(t, err)
			assert.ErrorIs(t, err, ErrOIDCTokenInvalid)
		})
	}
}

func TestOIDCHandleCallback_EnforcesMaxSSOUsers(t *testing.T) {
	t.Parallel()

	idp := newFakeOIDCIdP(t)
	svc, ctx := setupOIDCTestService(t, idp, &stubEntitlementsChecker{err: errSSOQuotaTest})
	org := setupOIDCTestOrg(ctx, t, svc)

	idp.nextIDToken = idp.issueIDToken(t, nil)

	_, err := svc.HandleCallback(ctx, "fake-code", org.Slug)
	require.Error(t, err)
	require.ErrorIs(t, err, errSSOQuotaTest)

	// The membership must not have been created since the quota check
	// (CheckMembershipSlot -> entitlements.CheckMembership) failed before
	// CreateOrganizationMember ran.
	members, err := svc.db.ListMembersByOrg(ctx, org.UID)
	require.NoError(t, err)
	assert.Empty(t, members)
}

// createExistingLocalUser simulates a pre-existing, password-based account
// (e.g. the documented default super-admin) that a malicious/misconfigured
// OIDC IdP might try to take over by asserting the same email address.
func createExistingLocalUser(ctx context.Context, t *testing.T, svc *OIDCOAuthService, email string) *models.User {
	t.Helper()

	hash := "not-a-real-hash"
	user := models.NewUser(email)
	user.Name = "Existing Local User"
	user.PasswordHash = &hash

	require.NoError(t, svc.db.CreateUser(ctx, user))

	return user
}

// TestOIDCHandleCallback_UnverifiedEmailDoesNotAutoLink is the regression test
// for the account-takeover vulnerability: findOrCreateUser used to fall
// through to GetUserByEmail (and then link + issue a session) whenever
// email_verified was absent, false, or a non-boolean value, because mapClaims
// defaulted EmailVerified to true unless the claim was literally a JSON
// boolean. A malicious/misconfigured IdP could exploit this to assert any
// existing user's email - including the documented default super-admin
// admin@solidping.io - and obtain a fully valid session with no password
// check.
func TestOIDCHandleCallback_UnverifiedEmailDoesNotAutoLink(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name           string
		targetEmail    string
		mutateClaims   func(c jwt.MapClaims)
		wantErrIs      error
		superAdminUser bool
	}{
		{
			name:        "email_verified claim absent",
			targetEmail: "victim@example.com",
			mutateClaims: func(c jwt.MapClaims) {
				delete(c, oidcClaimEmailVerified)
			},
			wantErrIs: ErrEmailNotVerified,
		},
		{
			name:        "email_verified claim is a non-boolean string",
			targetEmail: "victim2@example.com",
			mutateClaims: func(c jwt.MapClaims) {
				c[oidcClaimEmailVerified] = "false"
			},
			wantErrIs: ErrEmailNotVerified,
		},
		{
			name:        "email_verified explicitly false",
			targetEmail: "victim3@example.com",
			mutateClaims: func(c jwt.MapClaims) {
				c[oidcClaimEmailVerified] = false
			},
			wantErrIs: ErrEmailNotVerified,
		},
		{
			name:        "documented default super-admin email, unverified",
			targetEmail: "admin@solidping.io",
			mutateClaims: func(c jwt.MapClaims) {
				delete(c, oidcClaimEmailVerified)
			},
			wantErrIs:      ErrEmailNotVerified,
			superAdminUser: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			idp := newFakeOIDCIdP(t)
			svc, ctx := setupOIDCTestService(t, idp, nil)
			org := setupOIDCTestOrg(ctx, t, svc)

			existing := createExistingLocalUser(ctx, t, svc, tc.targetEmail)
			if tc.superAdminUser {
				existing.SuperAdmin = true
				require.NoError(t, svc.db.UpdateUser(ctx, existing.UID, &models.UserUpdate{
					SuperAdmin: &existing.SuperAdmin,
				}))
			}

			idp.nextIDToken = idp.issueIDToken(t, func(c jwt.MapClaims) {
				c[keyEmail] = tc.targetEmail
				tc.mutateClaims(c)
			})

			result, err := svc.HandleCallback(ctx, "fake-code", org.Slug)
			require.Error(t, err)
			require.ErrorIs(t, err, tc.wantErrIs)
			assert.Nil(t, result)

			// No session/takeover: no OIDC provider link was created for the
			// pre-existing account, and it gained no new org membership.
			_, err = svc.db.GetUserProviderByProviderID(ctx, models.ProviderTypeOIDC, "oidc-user-123")
			require.Error(t, err)

			members, err := svc.db.ListMembersByOrg(ctx, org.UID)
			require.NoError(t, err)
			assert.Empty(t, members)

			// The existing account itself must be completely untouched.
			unchanged, err := svc.db.GetUserByEmail(ctx, tc.targetEmail)
			require.NoError(t, err)
			assert.Equal(t, existing.UID, unchanged.UID)
			assert.Equal(t, existing.PasswordHash, unchanged.PasswordHash)
		})
	}
}

// TestOIDCHandleCallback_VerifiedEmailStillLinksToExistingUser is the
// regression guard for the legitimate path: an IdP that properly asserts
// email_verified as a real JSON boolean `true` must still be able to link its
// asserted identity to a pre-existing local user by email (e.g. a user who
// signed up with a password and later enables SSO with a matching, verified
// IdP account).
func TestOIDCHandleCallback_VerifiedEmailStillLinksToExistingUser(t *testing.T) {
	t.Parallel()

	idp := newFakeOIDCIdP(t)
	svc, ctx := setupOIDCTestService(t, idp, nil)
	org := setupOIDCTestOrg(ctx, t, svc)

	const email = "legit-user@example.com"

	existing := createExistingLocalUser(ctx, t, svc, email)

	idp.nextIDToken = idp.issueIDToken(t, func(c jwt.MapClaims) {
		c[keyEmail] = email
		c[oidcClaimEmailVerified] = true
	})

	result, err := svc.HandleCallback(ctx, "fake-code", org.Slug)
	require.NoError(t, err)
	assert.Equal(t, existing.UID, result.UserUID)

	provider, err := svc.db.GetUserProviderByProviderID(ctx, models.ProviderTypeOIDC, "oidc-user-123")
	require.NoError(t, err)
	assert.Equal(t, existing.UID, provider.UserUID)

	member, err := svc.db.GetMemberByUserAndOrg(ctx, existing.UID, org.UID)
	require.NoError(t, err)
	assert.Equal(t, existing.UID, member.UserUID)
}

// TestOIDCHandleCallback_AsksForTOTP drives a real connector end to end (spec
// 2026-10-16-14): a user with TOTP enabled gets the 2FA challenge from the
// callback, not a session, and the existing Verify2FA / Recovery2FA finish it.
func TestOIDCHandleCallback_AsksForTOTP(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	idp := newFakeOIDCIdP(t)
	svc, ctx := setupOIDCTestService(t, idp, nil)
	org := setupOIDCTestOrg(ctx, t, svc)

	const email = "totp-user@example.com"

	user := createExistingLocalUser(ctx, t, svc, email)
	r.NoError(svc.db.CreateOrganizationMember(ctx,
		models.NewOrganizationMember(org.UID, user.UID, models.MemberRoleAdmin)))
	secret := enableTestTOTP(ctx, t, svc.db, user)

	callback := func() *OIDCOAuthResult {
		idp.nextIDToken = idp.issueIDToken(t, func(c jwt.MapClaims) { c[keyEmail] = email })

		result, err := svc.HandleCallback(ctx, "fake-code", org.Slug)
		r.NoError(err)
		r.True(result.Requires2FA, "a TOTP user must be challenged on SSO sign-in")
		r.NotEmpty(result.TempToken)
		r.Empty(result.AccessToken)
		r.Empty(result.RefreshToken)
		r.Equal(user.UID, result.UserUID)

		return result
	}

	refreshRows := func() int {
		rows, err := svc.db.ListUserTokensByType(ctx, user.UID, models.TokenTypeRefresh)
		r.NoError(err)

		return len(rows)
	}

	loginMethods := func() []any {
		rows, err := svc.db.ListEvents(ctx, &models.ListEventsFilter{
			OrganizationUID: org.UID, EventTypePrefixes: []string{"auth"}, Limit: 10,
		})
		r.NoError(err)

		methods := make([]any, 0, len(rows))
		for _, row := range rows {
			if row.EventType == models.EventTypeAuthLoginSucceeded {
				methods = append(methods, row.Payload["auth_method"])
			}
		}

		return methods
	}

	result := callback()

	// The temp token is no bearer token.
	_, err := svc.authService.ValidateToken(ctx, result.TempToken)
	r.Error(err)

	// A wrong code gives no session.
	_, err = svc.authService.Verify2FA(ctx, result.TempToken, wrongTOTPCode(t, secret), Context{})
	r.ErrorIs(err, ErrInvalid2FACode)
	r.Zero(refreshRows(), "a wrong code must mint nothing")
	r.Empty(loginMethods())

	// The right code gives a full session on the org.
	code, err := totp.GenerateCode(secret, time.Now())
	r.NoError(err)

	login, err := svc.authService.Verify2FA(ctx, result.TempToken, code, Context{})
	r.NoError(err)
	r.NotEmpty(login.RefreshToken)

	claims, err := svc.authService.ValidateToken(ctx, login.AccessToken)
	r.NoError(err)
	r.Equal(org.Slug, claims.OrgSlug)
	r.Equal(string(models.MemberRoleAdmin), claims.Role)
	r.Equal(1, refreshRows())
	r.Equal([]any{"oidc+totp"}, loginMethods())

	// A recovery code finishes a second federated sign-in too.
	second := callback()

	login, err = svc.authService.Recovery2FA(ctx, second.TempToken, "recovery-one", Context{})
	r.NoError(err)
	r.NotEmpty(login.AccessToken)
	r.Equal(2, refreshRows())
	r.ElementsMatch([]any{"oidc+totp", "oidc+recovery_code"}, loginMethods())
}

// TestOIDCHandleCallback_EmailClaimsFromUserInfo is the regression test of
// issue #1047: IdPs that keep the ID token minimal (Authelia, Authentik…)
// only expose email/email_verified on the userinfo endpoint, and every login
// failed with "Email address not verified with the OIDC provider".
func TestOIDCHandleCallback_EmailClaimsFromUserInfo(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		mutate   func(c jwt.MapClaims)
		userInfo map[string]any
		wantErr  bool
	}{
		{
			name: "email and email_verified only in userinfo",
			mutate: func(c jwt.MapClaims) {
				delete(c, keyEmail)
				delete(c, oidcClaimEmailVerified)
				delete(c, keyName)
			},
			userInfo: map[string]any{
				"sub": "oidc-user-123", keyEmail: "test@example.com",
				oidcClaimEmailVerified: true, keyName: "Test User",
			},
		},
		{
			name:   "email_verified only in userinfo",
			mutate: func(c jwt.MapClaims) { delete(c, oidcClaimEmailVerified) },
			userInfo: map[string]any{
				"sub": "oidc-user-123", keyEmail: "test@example.com", oidcClaimEmailVerified: true,
			},
		},
		{
			name:   "email_verified as the string true",
			mutate: func(c jwt.MapClaims) { c[oidcClaimEmailVerified] = "true" },
		},
		{
			name:   "userinfo verifies another address than the ID token's",
			mutate: func(c jwt.MapClaims) { delete(c, oidcClaimEmailVerified) },
			userInfo: map[string]any{
				"sub": "oidc-user-123", keyEmail: "other@example.com", oidcClaimEmailVerified: true,
			},
			wantErr: true,
		},
		{
			name: "userinfo of another subject",
			mutate: func(c jwt.MapClaims) {
				delete(c, keyEmail)
				delete(c, oidcClaimEmailVerified)
			},
			userInfo: map[string]any{
				"sub": "someone-else", keyEmail: "test@example.com", oidcClaimEmailVerified: true,
			},
			wantErr: true,
		},
		{
			name: "userinfo email unverified",
			mutate: func(c jwt.MapClaims) {
				delete(c, keyEmail)
				delete(c, oidcClaimEmailVerified)
			},
			userInfo: map[string]any{
				"sub": "oidc-user-123", keyEmail: "test@example.com", oidcClaimEmailVerified: false,
			},
			wantErr: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			idp := newFakeOIDCIdP(t)
			svc, ctx := setupOIDCTestService(t, idp, nil)
			org := setupOIDCTestOrg(ctx, t, svc)

			idp.userInfo = tc.userInfo
			idp.nextIDToken = idp.issueIDToken(t, tc.mutate)

			result, err := svc.HandleCallback(ctx, "fake-code", org.Slug)
			if tc.wantErr {
				require.ErrorIs(t, err, ErrEmailNotVerified)
				assert.Nil(t, result)

				return
			}

			require.NoError(t, err)

			user, err := svc.db.GetUserByEmail(ctx, "test@example.com")
			require.NoError(t, err)
			assert.Equal(t, user.UID, result.UserUID)
			assert.Equal(t, "Test User", user.Name)
		})
	}
}
