package auth_test

// The passkey step-up of the org two-factor requirement (spec 2026-12-20-02),
// through the real RequireAuth middleware and the real step-up handlers.

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/handlers/auth"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/httpx"
	"github.com/fclairamb/solidping/server/internal/middleware"
	"github.com/fclairamb/solidping/server/internal/signingkeys"
	"github.com/fclairamb/solidping/server/internal/utils/passwords"
)

const stepUpPassword = "stepUp-pass-1234"

type stepUpWorld struct {
	t       *testing.T
	cfg     *config.Config
	dbSvc   *sqlite.Service
	svc     *auth.Service
	pk      *auth.PasskeyService
	router  *httpx.Router
	strict  *models.Organization
	relaxed *models.Organization
}

func newStepUpWorld(t *testing.T) *stepUpWorld {
	t.Helper()
	r := require.New(t)
	ctx := t.Context()

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	cfg := &config.Config{
		Auth: config.AuthConfig{
			Keys:               signingkeys.Static([]byte("step-up-test-secret-1234567890")),
			AccessTokenExpiry:  time.Hour,
			RefreshTokenExpiry: 24 * time.Hour,
			WebAuthn:           config.WebAuthnConfig{Enabled: true},
		},
		Server: config.ServerConfig{BaseURL: passkeyTestOrigin},
	}

	svc := auth.NewService(dbSvc, cfg.Auth, cfg, nil, nil)
	pk := auth.NewPasskeyService(svc, dbSvc)
	pkHandler := auth.NewPasskeyHandler(pk, base.NewHandlerBase(cfg))
	mw := middleware.NewAuthMiddleware(svc, dbSvc, cfg)

	w := &stepUpWorld{t: t, cfg: cfg, dbSvc: dbSvc, svc: svc, pk: pk}

	w.strict = models.NewOrganization("strict", "Strict")
	r.NoError(dbSvc.CreateOrganization(ctx, w.strict))
	r.NoError(dbSvc.SetOrgParameter(ctx, w.strict.UID, models.ParamKeyAuthRequireTwoFactor, true, false))

	w.relaxed = models.NewOrganization("relaxed", "Relaxed")
	r.NoError(dbSvc.CreateOrganization(ctx, w.relaxed))

	ok := func(writer http.ResponseWriter, _ *http.Request) error {
		writer.WriteHeader(http.StatusOK)

		return nil
	}

	w.router = httpx.New()
	group := w.router.NewGroup("/api/v1").Use(mw.RequireAuth)
	group.GET("/orgs/:org/checks", ok)
	group.POST("/auth/passkeys/step-up/begin", pkHandler.StepUpBegin)
	group.POST("/auth/passkeys/step-up/finish", pkHandler.StepUpFinish)

	return w
}

// member seeds a user with a password, a membership in both orgs and, when
// withPasskey, a passkey registered through the real ceremony.
func (w *stepUpWorld) member(email string, withPasskey bool) (*models.User, *softAuthenticator) {
	w.t.Helper()
	r := require.New(w.t)
	ctx := w.t.Context()

	user := models.NewUser(email)
	hash, err := passwords.Hash(stepUpPassword)
	r.NoError(err)
	user.PasswordHash = &hash
	r.NoError(w.dbSvc.CreateUser(ctx, user))

	for _, org := range []*models.Organization{w.strict, w.relaxed} {
		r.NoError(w.dbSvc.CreateOrganizationMember(ctx,
			models.NewOrganizationMember(org.UID, user.UID, models.MemberRoleUser)))
	}

	if !withPasskey {
		return user, nil
	}

	device := newSoftAuthenticator(w.t)
	password := stepUpPassword
	begin, err := w.pk.BeginRegistration(ctx, user.UID, &password)
	r.NoError(err)
	created := device.register(w.t, begin.Options.Response.Challenge.String())
	_, err = w.pk.FinishRegistration(ctx, begin.Session, created, "")
	r.NoError(err)

	return user, device
}

func (w *stepUpWorld) do(method, path, bearer string, body any) *httptest.ResponseRecorder {
	w.t.Helper()

	var reader *bytes.Reader
	if body == nil {
		reader = bytes.NewReader(nil)
	} else {
		raw, err := json.Marshal(body)
		require.NoError(w.t, err)
		reader = bytes.NewReader(raw)
	}

	req := httptest.NewRequestWithContext(w.t.Context(), method, path, reader)
	req.Header.Set("Authorization", "Bearer "+bearer)
	rec := httptest.NewRecorder()
	w.router.ServeHTTP(rec, req)

	return rec
}

// checks is GET /orgs/:org/checks with the bearer: the status and the error
// code (empty on success).
func (w *stepUpWorld) checks(org, bearer string) (int, string) {
	w.t.Helper()

	rec := w.do(http.MethodGet, "/api/v1/orgs/"+org+"/checks", bearer, nil)
	if rec.Code == http.StatusOK {
		return rec.Code, ""
	}

	var body struct {
		Code string `json:"code"`
	}
	require.NoError(w.t, json.Unmarshal(rec.Body.Bytes(), &body))

	return rec.Code, body.Code
}

// stepUpBegin calls the begin endpoint and returns its answer.
func (w *stepUpWorld) stepUpBegin(bearer string) *auth.LoginBeginResponse {
	w.t.Helper()

	rec := w.do(http.MethodPost, "/api/v1/auth/passkeys/step-up/begin", bearer, nil)
	require.Equal(w.t, http.StatusOK, rec.Code, rec.Body.String())

	var begin auth.LoginBeginResponse
	require.NoError(w.t, json.Unmarshal(rec.Body.Bytes(), &begin))

	return &begin
}

func (w *stepUpWorld) stepUpFinish(bearer, session string, credential []byte) *httptest.ResponseRecorder {
	w.t.Helper()

	return w.do(http.MethodPost, "/api/v1/auth/passkeys/step-up/finish", bearer,
		map[string]any{"session": session, "credential": json.RawMessage(credential)})
}

func (w *stepUpWorld) passwordLogin(org string, user *models.User) *auth.LoginResponse {
	w.t.Helper()

	resp, err := w.svc.Login(w.t.Context(), org, user.Email, stepUpPassword, auth.Context{})
	require.NoError(w.t, err)
	require.NotEmpty(w.t, resp.AccessToken)

	return resp
}

const stepUpCode = "TWO_FACTOR_STEP_UP_REQUIRED"

// TestStepUpPasswordSessionIsRefused is the finding itself: a password sign-in
// of a member whose only second factor is a passkey no longer reaches an org
// that requires 2FA, and a refresh does not change that.
func TestStepUpPasswordSessionIsRefused(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	w := newStepUpWorld(t)
	user, _ := w.member("pk-only@acme.com", true)

	login := w.passwordLogin(w.strict.Slug, user)
	r.True(login.User.TwoFactorStepUpRequired, "the login response tells the dashboard")
	r.False(login.User.TwoFactorEnrollmentRequired)

	status, code := w.checks(w.strict.Slug, login.AccessToken)
	r.Equal(http.StatusForbidden, status)
	r.Equal(stepUpCode, code)

	claims, err := w.svc.ValidateToken(t.Context(), login.AccessToken)
	r.NoError(err)
	me, err := w.svc.GetUserInfo(t.Context(), claims)
	r.NoError(err)
	r.True(me.User.TwoFactorStepUpRequired, "/auth/me carries it too")

	refreshed, err := w.svc.Refresh(t.Context(), login.RefreshToken)
	r.NoError(err)
	r.True(refreshed.User.TwoFactorStepUpRequired)
	status, code = w.checks(w.strict.Slug, refreshed.AccessToken)
	r.Equal(http.StatusForbidden, status, "a refresh never upgrades the session")
	r.Equal(stepUpCode, code)

	// An org switch keeps the session's sign-in too.
	callerCtx := context.WithValue(t.Context(), base.ContextKeyClaims, claims)
	switched, err := w.svc.SwitchOrg(callerCtx, user.UID, w.strict.Slug, auth.Context{})
	r.NoError(err)
	status, _ = w.checks(w.strict.Slug, switched.AccessToken)
	r.Equal(http.StatusForbidden, status, "an org switch never upgrades the session")
}

// TestStepUpRelaxedOrgUnchanged: on an org that does not require 2FA, the same
// password sign-in keeps working.
func TestStepUpRelaxedOrgUnchanged(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	w := newStepUpWorld(t)
	user, _ := w.member("pk-relaxed@acme.com", true)

	login := w.passwordLogin(w.relaxed.Slug, user)
	r.False(login.User.TwoFactorStepUpRequired)

	status, _ := w.checks(w.relaxed.Slug, login.AccessToken)
	r.Equal(http.StatusOK, status)
}

// TestStepUpPasskeyAndTOTPSessionsPass are the positive controls: a passkey
// sign-in, refreshed or not, and a TOTP member who passed the code.
func TestStepUpPasskeyAndTOTPSessionsPass(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := t.Context()
	w := newStepUpWorld(t)
	user, device := w.member("pk-login@acme.com", true)

	begin, err := w.pk.BeginLogin(ctx, user.Email)
	r.NoError(err)
	login, err := w.pk.FinishLogin(ctx, begin.Session,
		device.assert(t, begin.Options.Response.Challenge.String(), []byte(user.UID)), w.strict.Slug, auth.Context{})
	r.NoError(err)
	r.False(login.User.TwoFactorStepUpRequired)

	status, _ := w.checks(w.strict.Slug, login.AccessToken)
	r.Equal(http.StatusOK, status)

	refreshed, err := w.svc.Refresh(ctx, login.RefreshToken)
	r.NoError(err)
	status, _ = w.checks(w.strict.Slug, refreshed.AccessToken)
	r.Equal(http.StatusOK, status, "a refreshed passkey session is still allowed")

	totpUser, _ := w.member("totp@acme.com", false)
	key, err := totp.Generate(totp.GenerateOpts{Issuer: "SolidPing Test", AccountName: totpUser.Email})
	r.NoError(err)
	secret := key.Secret()
	enabled := true
	r.NoError(w.dbSvc.UpdateUser(ctx, totpUser.UID, &models.UserUpdate{TOTPSecret: &secret, TOTPEnabled: &enabled}))

	challenge, err := w.svc.Login(ctx, w.strict.Slug, totpUser.Email, stepUpPassword, auth.Context{})
	r.NoError(err)
	r.True(challenge.Requires2FA)
	code, err := totp.GenerateCode(secret, time.Now())
	r.NoError(err)
	session, err := w.svc.Verify2FA(ctx, challenge.TempToken, code, auth.Context{})
	r.NoError(err)

	status, _ = w.checks(w.strict.Slug, session.AccessToken)
	r.Equal(http.StatusOK, status)

	refreshed, err = w.svc.Refresh(ctx, session.RefreshToken)
	r.NoError(err)
	status, _ = w.checks(w.strict.Slug, refreshed.AccessToken)
	r.Equal(http.StatusOK, status)
}

// TestStepUpFederatedSessionIsRefused: a federated sign-in (the OIDC path every
// connector shares) of a passkey-only member is refused the same way.
func TestStepUpFederatedSessionIsRefused(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	w := newStepUpWorld(t)
	user, _ := w.member("pk-oidc@acme.com", true)

	login, err := w.svc.CompleteOrgLogin(t.Context(), w.strict, user, auth.WithLoginMethod("oidc"))
	r.NoError(err)
	r.False(login.Requires2FA)
	r.NotEmpty(login.AccessToken)

	status, code := w.checks(w.strict.Slug, login.AccessToken)
	r.Equal(http.StatusForbidden, status)
	r.Equal(stepUpCode, code)

	refreshed, err := w.svc.Refresh(t.Context(), login.RefreshToken)
	r.NoError(err)
	status, _ = w.checks(w.strict.Slug, refreshed.AccessToken)
	r.Equal(http.StatusForbidden, status)
}

// TestStepUpFlow: the step-up mints a session that passes, signs the old one
// out, and its challenge works once.
func TestStepUpFlow(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	w := newStepUpWorld(t)
	user, device := w.member("pk-step@acme.com", true)
	login := w.passwordLogin(w.strict.Slug, user)

	begin := w.stepUpBegin(login.AccessToken)
	credential := device.assert(t, begin.Options.Response.Challenge.String(), []byte(user.UID))
	rec := w.stepUpFinish(login.AccessToken, begin.Session, credential)
	r.Equal(http.StatusOK, rec.Code, rec.Body.String())

	var stepped auth.LoginResponse
	r.NoError(json.Unmarshal(rec.Body.Bytes(), &stepped))
	r.False(stepped.User.TwoFactorStepUpRequired)
	r.NotNil(stepped.Organization)
	r.Equal(w.strict.Slug, stepped.Organization.Slug, "the step-up keeps the caller's org")

	status, _ := w.checks(w.strict.Slug, stepped.AccessToken)
	r.Equal(http.StatusOK, status)

	refreshed, err := w.svc.Refresh(t.Context(), stepped.RefreshToken)
	r.NoError(err)
	status, _ = w.checks(w.strict.Slug, refreshed.AccessToken)
	r.Equal(http.StatusOK, status, "the stepped-up session keeps the claim across refreshes")

	_, err = w.svc.Refresh(t.Context(), login.RefreshToken)
	r.Error(err, "the session the step-up replaced is signed out")

	// The same challenge, even with a fresh valid signature, is refused.
	replay := device.assert(t, begin.Options.Response.Challenge.String(), []byte(user.UID))
	rec = w.stepUpFinish(stepped.AccessToken, begin.Session, replay)
	r.Equal(http.StatusUnauthorized, rec.Code, rec.Body.String())
	r.Contains(rec.Body.String(), "PASSKEY_VERIFICATION_FAILED")
}

// TestStepUpRefusesAnotherUsersAssertion: neither another user's passkey over
// the caller's challenge nor another user's step-up session opens a session.
func TestStepUpRefusesAnotherUsersAssertion(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	w := newStepUpWorld(t)
	alice, _ := w.member("alice-step@acme.com", true)
	bob, bobDevice := w.member("bob-step@acme.com", true)

	aliceLogin := w.passwordLogin(w.strict.Slug, alice)
	bobLogin := w.passwordLogin(w.strict.Slug, bob)

	// Bob's passkey over Alice's challenge.
	begin := w.stepUpBegin(aliceLogin.AccessToken)
	rec := w.stepUpFinish(aliceLogin.AccessToken, begin.Session,
		bobDevice.assert(t, begin.Options.Response.Challenge.String(), []byte(bob.UID)))
	r.Equal(http.StatusUnauthorized, rec.Code, rec.Body.String())

	// Bob's own step-up session and assertion, presented with Alice's bearer.
	bobBegin := w.stepUpBegin(bobLogin.AccessToken)
	rec = w.stepUpFinish(aliceLogin.AccessToken, bobBegin.Session,
		bobDevice.assert(t, bobBegin.Options.Response.Challenge.String(), []byte(bob.UID)))
	r.Equal(http.StatusUnauthorized, rec.Code, rec.Body.String())

	status, _ := w.checks(w.strict.Slug, aliceLogin.AccessToken)
	r.Equal(http.StatusForbidden, status, "Alice's session was not upgraded")
}

// TestStepUpHandlerRefusals covers the request validation and the service
// refusals of the two endpoints.
func TestStepUpHandlerRefusals(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := t.Context()
	w := newStepUpWorld(t)
	noPasskey, _ := w.member("no-pk@acme.com", false)
	user, _ := w.member("pk-refusals@acme.com", true)
	login := w.passwordLogin(w.relaxed.Slug, user)

	// A user without a passkey has nothing to step up with.
	other := w.passwordLogin(w.relaxed.Slug, noPasskey)
	rec := w.do(http.MethodPost, "/api/v1/auth/passkeys/step-up/begin", other.AccessToken, nil)
	r.Equal(http.StatusNotFound, rec.Code, rec.Body.String())

	// Malformed bodies.
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/v1/auth/passkeys/step-up/finish",
		bytes.NewBufferString("{"))
	req.Header.Set("Authorization", "Bearer "+login.AccessToken)
	rec = httptest.NewRecorder()
	w.router.ServeHTTP(rec, req)
	r.Equal(http.StatusUnprocessableEntity, rec.Code)

	rec = w.do(http.MethodPost, "/api/v1/auth/passkeys/step-up/finish", login.AccessToken, map[string]any{})
	r.Equal(http.StatusUnprocessableEntity, rec.Code)

	// A login session is not a step-up session; a garbage credential fails.
	loginBegin, err := w.pk.BeginLogin(ctx, user.Email)
	r.NoError(err)
	rec = w.stepUpFinish(login.AccessToken, loginBegin.Session, []byte(`{"id":"x"}`))
	r.Equal(http.StatusUnauthorized, rec.Code)

	begin := w.stepUpBegin(login.AccessToken)
	rec = w.stepUpFinish(login.AccessToken, begin.Session, []byte(`{"id":"x"}`))
	r.Equal(http.StatusUnauthorized, rec.Code)

	// Without a caller, or with WebAuthn off, the service refuses.
	_, err = w.pk.FinishStepUp(ctx, nil, begin.Session, []byte(`{}`), auth.Context{})
	r.ErrorIs(err, auth.ErrPasskeyVerificationFailed)

	plainCfg := *w.cfg
	plainCfg.Server.BaseURL = "http://plain.example.com"
	disabled := auth.NewPasskeyService(auth.NewService(w.dbSvc, plainCfg.Auth, &plainCfg, nil, nil), w.dbSvc)
	_, err = disabled.BeginStepUp(ctx, user.UID)
	r.ErrorIs(err, auth.ErrWebAuthnNotConfigured)
	_, err = disabled.FinishStepUp(ctx, &auth.Claims{UserUID: user.UID}, begin.Session, []byte(`{}`), auth.Context{})
	r.ErrorIs(err, auth.ErrWebAuthnNotConfigured)

	_, err = w.pk.BeginStepUp(ctx, "no-such-user")
	r.Error(err)

	// Reached without RequireAuth, the handlers ask for authentication.
	pkHandler := auth.NewPasskeyHandler(w.pk, base.NewHandlerBase(w.cfg))
	for _, handler := range []httpx.HandlerFunc{pkHandler.StepUpBegin, pkHandler.StepUpFinish} {
		rec = httptest.NewRecorder()
		r.NoError(handler(rec, httptest.NewRequestWithContext(ctx, http.MethodPost, "/", http.NoBody)))
		r.Equal(http.StatusUnauthorized, rec.Code)
	}
}
