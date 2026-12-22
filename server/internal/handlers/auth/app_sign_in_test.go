package auth

import (
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/authhandoff"
)

func appSignInFixture(client string) (string, string) {
	verifier := strings.Repeat("v", deviceVerifierMinLength)
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])

	return verifier, appSignInPath + "?client=" + client + "&challenge=" + challenge
}

// TestAppSignInCallback drives a real provider callback started by each app:
// the code goes to the app's registered redirect, the browser gets no session,
// and only the verifier redeems the code.
func TestAppSignInCallback(t *testing.T) {
	t.Parallel()

	for client, target := range appSignInRedirects {
		t.Run(client, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			verifier, returnTo := appSignInFixture(client)
			run := runGoogleCallback(t, callbackOpts{redirectURI: returnTo, viaLogin: true})

			location := run.rec.Header().Get("Location")
			r.Equal(http.StatusFound, run.rec.Code)
			r.True(strings.HasPrefix(location, target+"?"), location)
			r.Empty(run.rec.Result().Cookies(), "the browser must not get the app's session")

			parsed, err := url.Parse(location)
			r.NoError(err)

			svc := &Service{db: run.db}
			code := parsed.Query().Get("code")

			resp, err := svc.ExchangeHandoffCode(t.Context(), code, verifier)
			r.NoError(err)
			r.NotEmpty(resp.RefreshToken)
			r.Equal(run.defaultTo, resp.ReturnTo, "the app path is not a page to land on")
		})
	}
}

func TestAppSignInWrongVerifierBurnsTheCode(t *testing.T) {
	t.Parallel()

	for _, wrong := range []string{"", strings.Repeat("w", deviceVerifierMinLength)} {
		t.Run("verifier "+wrong, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			verifier, returnTo := appSignInFixture("android")
			run := runGoogleCallback(t, callbackOpts{redirectURI: returnTo, viaLogin: true})

			parsed, err := url.Parse(run.rec.Header().Get("Location"))
			r.NoError(err)

			svc := &Service{db: run.db}
			code := parsed.Query().Get("code")

			_, err = svc.ExchangeHandoffCode(t.Context(), code, wrong)
			r.ErrorIs(err, authhandoff.ErrInvalidCode)

			_, err = svc.ExchangeHandoffCode(t.Context(), code, verifier)
			r.ErrorIs(err, authhandoff.ErrInvalidCode)
		})
	}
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
