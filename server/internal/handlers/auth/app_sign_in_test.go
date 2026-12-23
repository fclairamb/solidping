package auth

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/authhandoff"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/signingkeys"
)

func appSignInFixture(client string) (string, string) {
	verifier := strings.Repeat("v", deviceVerifierMinLength)
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])

	return verifier, appSignInPath + "?client=" + client + "&challenge=" + challenge
}

// startAppSignIn drives a real provider callback started by an app and returns
// the run, the service that answers for it and the challenge's verifier.
func startAppSignIn(t *testing.T, client string) (callbackRun, *Service, string) {
	t.Helper()

	verifier, returnTo := appSignInFixture(client)
	run := runGoogleCallback(t, callbackOpts{redirectURI: returnTo, viaLogin: true})

	authCfg := config.AuthConfig{
		Keys:              signingkeys.Static([]byte("app-sign-in-test")),
		AccessTokenExpiry: time.Hour, RefreshTokenExpiry: 24 * time.Hour,
	}

	return run, NewService(run.db, authCfg, &config.Config{Auth: authCfg}, nil, nil), verifier
}

// pendingAppSignIn is what the callback handed the browser: the cookie and the
// request ID in the confirmation page's address.
func pendingAppSignIn(t *testing.T, rec *httptest.ResponseRecorder) (*http.Cookie, string) {
	t.Helper()

	r := require.New(t)
	res := rec.Result()

	defer func() { _ = res.Body.Close() }()

	r.Equal(http.StatusFound, res.StatusCode, rec.Body.String())

	location, err := url.Parse(res.Header.Get("Location"))
	r.NoError(err)
	r.Equal(appSignInConfirmPath, location.Path)

	cookies := res.Cookies()
	r.Len(cookies, 1, "the pending sign-in cookie and nothing else, no session in particular")
	r.Equal(appSignInCookie, cookies[0].Name)

	return cookies[0], location.Query().Get(appSignInRequestParam)
}

// callAppSignIn calls one of the confirmation endpoints with cookie (or none).
func callAppSignIn(
	t *testing.T, handle func(http.ResponseWriter, *http.Request) error, cookie *http.Cookie, requestID string,
) *httptest.ResponseRecorder {
	t.Helper()

	body, err := json.Marshal(AppSignInDecisionRequest{RequestID: requestID})
	require.NoError(t, err)

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost,
		appSignInCookiePath+"?"+appSignInRequestParam+"="+requestID, bytes.NewReader(body))
	if cookie != nil {
		req.AddCookie(cookie)
	}

	rec := httptest.NewRecorder()
	require.NoError(t, handle(rec, req))

	return rec
}

// decidedRedirect is the app address a decision answered with.
func decidedRedirect(t *testing.T, rec *httptest.ResponseRecorder) *url.URL {
	t.Helper()

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, "no-store", rec.Header().Get("Cache-Control"))

	var resp AppSignInDecisionResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))

	target, err := url.Parse(resp.RedirectURL)
	require.NoError(t, err)

	return target
}

// userRefreshTokens lists the live refresh tokens of the run's only user.
func userRefreshTokens(t *testing.T, run callbackRun) []*models.UserToken {
	t.Helper()

	user, err := run.db.GetUserByEmail(t.Context(), "member@acme.com")
	require.NoError(t, err)

	tokens, err := run.db.ListUserTokensByType(t.Context(), user.UID, models.TokenTypeRefresh)
	require.NoError(t, err)

	return tokens
}

// TestAppSignInCallbackAsksFirst is the regression of spec 2026-12-22-01: any
// app can start this login with a challenge of its own, so the callback must
// never answer with the app redirect or a code, whatever the client.
func TestAppSignInCallbackAsksFirst(t *testing.T) {
	t.Parallel()

	for client := range appSignInRedirects {
		t.Run(client, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			run, _, _ := startAppSignIn(t, client)

			location := run.rec.Header().Get("Location")
			r.True(strings.HasPrefix(location, appSignInConfirmPath+"?"), location)
			r.NotContains(location, "code=")

			cookie, requestID := pendingAppSignIn(t, run.rec)
			r.NotContains(location, cookie.Value, "the secret is never in the URL")
			r.Equal(authhandoff.PendingID(cookie.Value), requestID)
			r.True(cookie.HttpOnly)
			r.Equal(http.SameSiteLaxMode, cookie.SameSite)
			r.Equal(appSignInCookiePath, cookie.Path)
			r.Equal(int(authhandoff.PendingTTL.Seconds()), cookie.MaxAge)

			// Abandoned, the session dies with the entry.
			tokens := userRefreshTokens(t, run)
			r.Len(tokens, 1)
			r.WithinDuration(time.Now().Add(authhandoff.PendingTTL), *tokens[0].ExpiresAt, time.Minute)
		})
	}
}

func TestAppSignInCookieIsSecureOverTLS(t *testing.T) {
	t.Parallel()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
	req.Header.Set("X-Forwarded-Proto", "https")

	rec := httptest.NewRecorder()
	setAppSignInCookie(rec, req, "secret", 60)

	require.True(t, rec.Result().Cookies()[0].Secure)
}

// TestAppSignInConfirmed is the whole way: callback, Continue with the cookie,
// exchange with the verifier.
func TestAppSignInConfirmed(t *testing.T) {
	t.Parallel()

	for client, target := range appSignInRedirects {
		t.Run(client, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			run, svc, verifier := startAppSignIn(t, client)
			handler := NewHandler(svc, &config.Config{})
			cookie, requestID := pendingAppSignIn(t, run.rec)

			shown := callAppSignIn(t, handler.GetAppSignIn, cookie, requestID)
			r.Equal(http.StatusOK, shown.Code, shown.Body.String())
			r.Equal("no-store", shown.Header().Get("Cache-Control"))

			var info AppSignInResponse
			r.NoError(json.Unmarshal(shown.Body.Bytes(), &info))
			r.Equal(AppSignInResponse{Email: "member@acme.com", Name: "Member"}, info)

			confirmed := callAppSignIn(t, handler.ConfirmAppSignIn, cookie, requestID)
			redirect := decidedRedirect(t, confirmed)
			r.True(strings.HasPrefix(redirect.String(), target+"?"), redirect)

			cleared := confirmed.Result().Cookies()
			r.Len(cleared, 1, "the browser must not get the app's session")
			r.Equal(appSignInCookie, cleared[0].Name)
			r.Negative(cleared[0].MaxAge)

			resp, err := svc.ExchangeHandoffCode(t.Context(), redirect.Query().Get("code"), verifier)
			r.NoError(err)
			r.NotEmpty(resp.RefreshToken)
			r.Equal(run.defaultTo, resp.ReturnTo, "the app path is not a page to land on")

			// The refresh token got its real lifetime back.
			tokens := userRefreshTokens(t, run)
			r.Len(tokens, 1)
			r.Greater(time.Until(*tokens[0].ExpiresAt), time.Hour)

			_, err = svc.Refresh(t.Context(), resp.RefreshToken)
			r.NoError(err)

			// Single use, for every endpoint.
			for _, handle := range []func(http.ResponseWriter, *http.Request) error{
				handler.GetAppSignIn, handler.ConfirmAppSignIn, handler.CancelAppSignIn,
			} {
				r.Equal(http.StatusUnauthorized, callAppSignIn(t, handle, cookie, requestID).Code)
			}
		})
	}
}

func TestAppSignInWrongVerifierBurnsTheCode(t *testing.T) {
	t.Parallel()

	for _, wrong := range []string{"", strings.Repeat("w", deviceVerifierMinLength)} {
		t.Run("verifier "+wrong, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			run, svc, verifier := startAppSignIn(t, "android")
			cookie, requestID := pendingAppSignIn(t, run.rec)

			redirect, err := svc.ConfirmAppSignIn(t.Context(), cookie.Value, requestID)
			r.NoError(err)

			parsed, err := url.Parse(redirect)
			r.NoError(err)

			code := parsed.Query().Get("code")
			r.NotEmpty(code)

			_, err = svc.ExchangeHandoffCode(t.Context(), code, wrong)
			r.ErrorIs(err, authhandoff.ErrInvalidCode)

			_, err = svc.ExchangeHandoffCode(t.Context(), code, verifier)
			r.ErrorIs(err, authhandoff.ErrInvalidCode)
		})
	}
}

// TestAppSignInNeedsItsOwnCookie: without the cookie, or with the one of
// another pending sign-in, nothing is delivered and nothing is consumed.
func TestAppSignInNeedsItsOwnCookie(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	run, svc, _ := startAppSignIn(t, "android")
	handler := NewHandler(svc, &config.Config{})
	cookie, requestID := pendingAppSignIn(t, run.rec)

	// A second pending sign-in on the same server.
	user, err := run.db.GetUserByEmail(t.Context(), "member@acme.com")
	r.NoError(err)

	otherSecret, err := authhandoff.IssuePending(t.Context(), run.db, &authhandoff.Pending{
		Session:     &authhandoff.Session{AccessToken: "other", UserUID: user.UID},
		RedirectURI: appSignInRedirects["android"],
	}, time.Now().Add(time.Minute))
	r.NoError(err)

	other := &http.Cookie{Name: appSignInCookie, Value: otherSecret}

	handlers := map[string]func(http.ResponseWriter, *http.Request) error{
		"show": handler.GetAppSignIn, "confirm": handler.ConfirmAppSignIn, "cancel": handler.CancelAppSignIn,
	}
	for name, handle := range handlers {
		for _, presented := range []*http.Cookie{nil, other} {
			rec := callAppSignIn(t, handle, presented, requestID)
			r.Equal(http.StatusUnauthorized, rec.Code, name)
			r.NotContains(rec.Body.String(), "redirectUrl")
			r.NotContains(rec.Body.String(), "member@acme.com")
		}
	}

	// The cookie's secret is not a handoff code either.
	for _, code := range []string{cookie.Value, "app-sign-in:" + cookie.Value} {
		_, err = svc.ExchangeHandoffCode(t.Context(), code, "")
		r.ErrorIs(err, authhandoff.ErrInvalidCode)
	}

	// Positive control: both are still there for their own browser.
	r.Equal(http.StatusOK, callAppSignIn(t, handler.ConfirmAppSignIn, cookie, requestID).Code)
	r.Equal(http.StatusOK,
		callAppSignIn(t, handler.ConfirmAppSignIn, other, authhandoff.PendingID(otherSecret)).Code)
}

func TestAppSignInExpires(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	run, svc, _ := startAppSignIn(t, "ios")
	cookie, requestID := pendingAppSignIn(t, run.rec)

	row, err := run.db.ConsumeAuthHandoffCode(t.Context(), requestID)
	r.NoError(err)

	row.ExpiresAt = time.Now().Add(-time.Second)
	r.NoError(run.db.CreateAuthHandoffCode(t.Context(), row))

	_, err = svc.AppSignIn(t.Context(), cookie.Value, requestID)
	r.ErrorIs(err, authhandoff.ErrInvalidCode)

	_, err = svc.ConfirmAppSignIn(t.Context(), cookie.Value, requestID)
	r.ErrorIs(err, authhandoff.ErrInvalidCode)
}

func TestAppSignInCancelled(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	run, svc, _ := startAppSignIn(t, "android")
	handler := NewHandler(svc, &config.Config{})
	cookie, requestID := pendingAppSignIn(t, run.rec)

	pending, err := authhandoff.PeekPending(t.Context(), run.db, cookie.Value)
	r.NoError(err)

	redirect := decidedRedirect(t, callAppSignIn(t, handler.CancelAppSignIn, cookie, requestID))
	r.Equal(appSignInRedirects["android"]+"?error=access_denied", redirect.String())

	r.Empty(userRefreshTokens(t, run))
	_, err = svc.Refresh(t.Context(), pending.Session.RefreshToken)
	r.ErrorIs(err, ErrInvalidToken, "a canceled sign-in leaves no usable refresh token")

	r.Equal(http.StatusUnauthorized, callAppSignIn(t, handler.ConfirmAppSignIn, cookie, requestID).Code)
}

// TestAppSignInSignedOutMeanwhile: signing out everywhere before Continue also
// ends the parked session.
func TestAppSignInSignedOutMeanwhile(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	run, svc, _ := startAppSignIn(t, "android")
	cookie, requestID := pendingAppSignIn(t, run.rec)

	for _, token := range userRefreshTokens(t, run) {
		_, err := run.db.DeleteUserToken(t.Context(), token.UID)
		r.NoError(err)
	}

	_, err := svc.ConfirmAppSignIn(t.Context(), cookie.Value, requestID)
	r.ErrorIs(err, authhandoff.ErrInvalidCode)
}

// parkOutcome runs the shared callback tail for an app sign-in on outcome.
func parkOutcome(t *testing.T, dbSvc db.Service, outcome *ProviderOutcome) (*httptest.ResponseRecorder, error) {
	t.Helper()

	_, returnTo := appSignInFixture("android")
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/callback", nil)
	rec := httptest.NewRecorder()

	return rec, RedirectWithHandoff(rec, req, dbSvc, "", outcome, returnTo)
}

// TestAppSignInTwoFactorAccount: Continue hands over the challenge only.
func TestAppSignInTwoFactorAccount(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	svc, dbSvc, _ := setupAuthTestService(t)
	user, org := exchangeFixture(t.Context(), t, dbSvc)
	user.TOTPEnabled = true

	login, err := svc.CompleteOrgLogin(t.Context(), org, user, WithLoginMethod("google"))
	r.NoError(err)

	rec, err := parkOutcome(t, dbSvc, login.Outcome(org.Slug, user.UID))
	r.NoError(err)

	cookie, requestID := pendingAppSignIn(t, rec)
	redirect, err := svc.ConfirmAppSignIn(t.Context(), cookie.Value, requestID)
	r.NoError(err)

	parsed, err := url.Parse(redirect)
	r.NoError(err)

	verifier, _ := appSignInFixture("android")
	resp, err := svc.ExchangeHandoffCode(t.Context(), parsed.Query().Get("code"), verifier)
	r.NoError(err)
	r.True(resp.Requires2FA)
	r.Equal(login.TempToken, resp.TempToken)
	r.Empty(resp.AccessToken)
	r.Empty(resp.RefreshToken)
}

// TestAppSignInOrgLess: a user the org did not admit has no refresh token; the
// redirect names the pending org, and Cancel has nothing to revoke.
func TestAppSignInOrgLess(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	svc, dbSvc, _ := setupAuthTestService(t)
	user, _ := exchangeFixture(t.Context(), t, dbSvc)
	outcome := &ProviderOutcome{
		AccessToken: "org-less", UserUID: user.UID, OrgSlug: "acme", Pending: true, PendingOrgSlug: "acme",
	}

	rec, err := parkOutcome(t, dbSvc, outcome)
	r.NoError(err)

	cookie, requestID := pendingAppSignIn(t, rec)
	redirect, err := svc.ConfirmAppSignIn(t.Context(), cookie.Value, requestID)
	r.NoError(err)
	r.Contains(redirect, "membershipPending=acme")

	rec, err = parkOutcome(t, dbSvc, outcome)
	r.NoError(err)

	cookie, requestID = pendingAppSignIn(t, rec)
	redirect, err = svc.CancelAppSignIn(t.Context(), cookie.Value, requestID)
	r.NoError(err)
	r.Contains(redirect, "error=access_denied")
}

// failingDB fails the calls named in fail, and forwards the others.
type failingDB struct {
	db.Service

	fail map[string]bool
}

var errAppSignInStorage = errors.New("storage down")

func (f *failingDB) check(call string) error {
	if f.fail[call] {
		return errAppSignInStorage
	}

	return nil
}

func (f *failingDB) GetUserTokenByToken(ctx context.Context, token string) (*models.UserToken, error) {
	if err := f.check("getToken"); err != nil {
		return nil, err
	}

	return f.Service.GetUserTokenByToken(ctx, token)
}

func (f *failingDB) UpdateUserToken(ctx context.Context, uid string, update models.UserTokenUpdate) error {
	if err := f.check("updateToken"); err != nil {
		return err
	}

	return f.Service.UpdateUserToken(ctx, uid, update)
}

func (f *failingDB) CreateAuthHandoffCode(ctx context.Context, code *models.AuthHandoffCode) error {
	if err := f.check("createCode"); err != nil {
		return err
	}

	return f.Service.CreateAuthHandoffCode(ctx, code)
}

func (f *failingDB) GetUser(ctx context.Context, uid string) (*models.User, error) {
	if err := f.check("getUser"); err != nil {
		return nil, err
	}

	return f.Service.GetUser(ctx, uid)
}

// TestAppSignInStorageFailures: a storage failure delivers no code and never
// leaves a refresh token that outlives the pending entry.
func TestAppSignInStorageFailures(t *testing.T) {
	t.Parallel()

	setup := func(t *testing.T) (*Service, *failingDB, *ProviderOutcome) {
		t.Helper()

		svc, dbSvc, _ := setupAuthTestService(t)
		user, org := exchangeFixture(t.Context(), t, dbSvc)
		login, err := svc.CompleteOrgLogin(t.Context(), org, user, WithLoginMethod("google"))
		require.NoError(t, err)

		failing := &failingDB{Service: dbSvc, fail: map[string]bool{}}
		svc.db = failing

		return svc, failing, login.Outcome(org.Slug, user.UID)
	}

	for _, call := range []string{"getToken", "updateToken", "createCode"} {
		t.Run("callback "+call, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			_, failing, outcome := setup(t)
			failing.fail[call] = true

			rec, err := parkOutcome(t, failing, outcome)
			r.ErrorIs(err, errAppSignInStorage)
			r.Empty(rec.Header(), "nothing was written: the caller reports the failure")
		})
	}

	for call, decide := range map[string]string{
		"getToken": "confirm", "updateToken": "confirm", "createCode": "confirm",
		"getUser": "show", "getToken ": "cancel",
	} {
		t.Run(decide+" "+call, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			svc, failing, outcome := setup(t)
			handler := NewHandler(svc, &config.Config{})

			parked, err := parkOutcome(t, failing, outcome)
			r.NoError(err)

			cookie, requestID := pendingAppSignIn(t, parked)
			failing.fail[strings.TrimSpace(call)] = true

			handle := map[string]func(http.ResponseWriter, *http.Request) error{
				"show": handler.GetAppSignIn, "confirm": handler.ConfirmAppSignIn, "cancel": handler.CancelAppSignIn,
			}[decide]

			rec := callAppSignIn(t, handle, cookie, requestID)
			r.Equal(http.StatusInternalServerError, rec.Code)
			r.NotContains(rec.Body.String(), "code=")

			token, err := failing.Service.GetUserTokenByToken(t.Context(), outcome.RefreshToken)
			r.NoError(err)
			r.LessOrEqual(time.Until(*token.ExpiresAt), authhandoff.PendingTTL)
		})
	}

	t.Run("account deleted meanwhile", func(t *testing.T) {
		t.Parallel()

		r := require.New(t)
		svc, dbSvc, _ := setupAuthTestService(t)
		user, _ := exchangeFixture(t.Context(), t, dbSvc)
		rec, err := parkOutcome(t, dbSvc, &ProviderOutcome{AccessToken: "at", UserUID: user.UID, Pending: true})
		r.NoError(err)
		r.NoError(dbSvc.DeleteUser(t.Context(), user.UID))

		cookie, requestID := pendingAppSignIn(t, rec)
		_, err = svc.AppSignIn(t.Context(), cookie.Value, requestID)
		r.ErrorIs(err, authhandoff.ErrInvalidCode)
	})
}

func TestAppSignInMalformedBody(t *testing.T) {
	t.Parallel()

	svc, _, _ := setupAuthTestService(t)
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, appSignInCookiePath+"/confirm",
		strings.NewReader("{"))
	rec := httptest.NewRecorder()

	require.NoError(t, NewHandler(svc, &config.Config{}).ConfirmAppSignIn(rec, req))
	require.Equal(t, http.StatusUnprocessableEntity, rec.Code)
}

// TestDashboardLoginSkipsTheConfirmation is the positive control: an ordinary
// login still goes straight to the handoff route.
func TestDashboardLoginSkipsTheConfirmation(t *testing.T) {
	t.Parallel()

	run := runGoogleCallback(t, callbackOpts{viaLogin: true})
	location := run.rec.Header().Get("Location")
	require.True(t, strings.HasPrefix(location, handoffCompletePath+"?code="), location)
}

func TestAppSignInFailureReturnsToTheApp(t *testing.T) {
	t.Parallel()

	_, returnTo := appSignInFixture("android")
	run := runGoogleCallback(t, callbackOpts{redirectURI: returnTo, viaLogin: true, failExchange: true})

	location := run.rec.Header().Get("Location")
	require.True(t, strings.HasPrefix(location, appSignInRedirects["android"]+"?"), location)
	require.Contains(t, location, "error=")
	require.NotContains(t, location, "challenge")
}

func TestParseAppSignInRefusals(t *testing.T) {
	t.Parallel()

	_, valid := appSignInFixture("android")
	_, ok := parseAppSignIn(valid)
	require.True(t, ok, "positive control")

	_, unknown := appSignInFixture("windows")

	for _, returnTo := range []string{
		"/d/orgs/acme",
		"/d/auth/app",
		"/d/auth/app?client=android",
		"/d/auth/app?client=android&challenge=short",
		"/d/auth/app?client=android&challenge=" + strings.Repeat("*", deviceCodeChallengeLength),
		"%zz",
		unknown,
	} {
		_, ok := parseAppSignIn(returnTo)
		require.False(t, ok, returnTo)
	}
}
