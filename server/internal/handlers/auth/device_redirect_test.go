package auth

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
)

const (
	testChromeRedirect        = "https://hcnhhaakdkjagfnbaogeeghgfkibiphn.chromiumapp.org/"
	testHomeAssistantRedirect = "https://my.home-assistant.io/redirect/oauth"
	testVerifier              = "a-verifier-of-at-least-forty-three-characters-0123456789"
)

func testChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))

	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func chromeRedirect() *DeviceRedirectRequest {
	return &DeviceRedirectRequest{
		ClientID:      ChromeExtensionClientID,
		RedirectURI:   testChromeRedirect,
		CodeChallenge: testChallenge(testVerifier),
	}
}

// codeFrom extracts the one-time code and state of a redirect target.
func codeFrom(t *testing.T, redirectTo string) (string, string) {
	t.Helper()

	parsed, err := url.Parse(redirectTo)
	require.NoError(t, err)
	require.Equal(t, testChromeRedirect, parsed.Scheme+"://"+parsed.Host+parsed.Path)

	return parsed.Query().Get("code"), parsed.Query().Get("state")
}

func TestDeviceRedirectValidation(t *testing.T) {
	t.Parallel()

	svc, _, ctx := setupAuthTestServiceWithConfig(t, "https://ping.example.com")
	svc.fullCfg.Auth.AppRedirectURIs = []string{ChromeExtensionClientID + "=https://devbuild.chromiumapp.org/"}

	const otherExtension = "abcdefghijklmnopabcdefghijklmnop"

	tests := []struct {
		name        string
		mutate      func(*DeviceRedirectRequest)
		ok          bool
		clientName  string
		verified    bool
		extensionID string
	}{
		{
			name: "store extension", mutate: func(*DeviceRedirectRequest) {}, ok: true,
			clientName: "SolidPing for Chrome", verified: true,
		},
		{name: "configured dev build", mutate: func(r *DeviceRedirectRequest) {
			r.RedirectURI = "https://devbuild.chromiumapp.org/"
		}, ok: true, clientName: "SolidPing for Chrome", verified: true},
		{name: "store redirect under another client id", mutate: func(r *DeviceRedirectRequest) {
			r.ClientID = "acme"
		}, ok: true, clientName: "SolidPing for Chrome", verified: true},
		{name: "any other extension", mutate: func(r *DeviceRedirectRequest) {
			r.ClientID = "acme"
			r.RedirectURI = "https://" + otherExtension + ".chromiumapp.org/"
		}, ok: true, clientName: "Acme app", extensionID: otherExtension},
		{name: "firefox add-on", mutate: func(r *DeviceRedirectRequest) {
			r.RedirectURI = "https://1acbdf4695d52f355c2df10d81e184283e8f8184.extensions.allizom.org/"
		}, ok: true, clientName: "SolidPing for Firefox", verified: true},
		{name: "any other firefox add-on", mutate: func(r *DeviceRedirectRequest) {
			r.RedirectURI = "https://" + strings.Repeat("ab", 20) + ".extensions.allizom.org/"
		}, ok: true, clientName: "Acme app", extensionID: strings.Repeat("ab", 20)},
		{name: "firefox redirect with an uppercase hash", mutate: func(r *DeviceRedirectRequest) {
			r.RedirectURI = "https://" + strings.Repeat("AB", 20) + ".extensions.allizom.org/"
		}},
		{name: "home assistant", mutate: func(r *DeviceRedirectRequest) {
			r.RedirectURI = testHomeAssistantRedirect
			r.State = "a.signed.state"
		}, ok: true, clientName: "Home Assistant", verified: true},
		{name: "extension with a state", mutate: func(r *DeviceRedirectRequest) {
			r.RedirectURI = "https://" + otherExtension + ".chromiumapp.org/"
			r.State = "a&b"
		}, ok: true, clientName: "Acme app", extensionID: otherExtension},
		{name: "another page of my home assistant", mutate: func(r *DeviceRedirectRequest) {
			r.RedirectURI = "https://my.home-assistant.io/redirect/config"
		}},
		{name: "registered redirect with a query", mutate: func(r *DeviceRedirectRequest) {
			r.RedirectURI = testHomeAssistantRedirect + "?state=x"
		}},
		{name: "oversized state", mutate: func(r *DeviceRedirectRequest) {
			r.State = strings.Repeat("x", deviceStateMaxLength+1)
		}},
		{name: "website redirect", mutate: func(r *DeviceRedirectRequest) {
			r.RedirectURI = "https://acme.com/callback"
		}},
		{name: "extension redirect with a path", mutate: func(r *DeviceRedirectRequest) {
			r.RedirectURI = "https://" + otherExtension + ".chromiumapp.org/cb"
		}},
		{name: "malformed extension id", mutate: func(r *DeviceRedirectRequest) {
			r.RedirectURI = "https://acme.chromiumapp.org/"
		}},
		{name: "missing challenge", mutate: func(r *DeviceRedirectRequest) { r.CodeChallenge = "" }},
		{name: "malformed challenge", mutate: func(r *DeviceRedirectRequest) {
			r.CodeChallenge = strings.Repeat("!", deviceCodeChallengeLength)
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			redirect := chromeRedirect()
			tt.mutate(redirect)

			start, err := svc.StartDeviceAuthorizationWithRedirect(ctx, "Acme app", DeviceRequester{}, redirect)
			if !tt.ok {
				require.ErrorIs(t, err, ErrDeviceInvalidRedirect)

				return
			}

			require.NoError(t, err)
			require.Equal(t, redirect.RedirectURI, start.RedirectURI)

			info, err := svc.GetDeviceConsent(ctx, start.UserCode)
			require.NoError(t, err)
			require.True(t, info.RedirectMode)
			require.Equal(t, tt.clientName, info.ClientName)
			require.Equal(t, tt.verified, info.RedirectVerified)
			require.Equal(t, tt.extensionID, info.ExtensionID)
		})
	}
}

func TestDeviceRedirectLifecycle(t *testing.T) {
	t.Parallel()

	svc, dbSvc, ctx := setupAuthTestServiceWithConfig(t, "https://ping.example.com")
	r := require.New(t)

	org, user, claims := deviceTestUser(ctx, t, dbSvc, "redirect-life", "redirect-life@example.com")

	start, err := svc.StartDeviceAuthorizationWithRedirect(ctx, "", DeviceRequester{}, chromeRedirect())
	r.NoError(err)

	// Polling never delivers a redirect-mode request, before or after approval.
	_, err = svc.PollDeviceToken(ctx, start.DeviceCode)
	r.ErrorIs(err, ErrDeviceInvalidGrant)

	// Exchanging before approval is refused without burning the request.
	_, err = svc.ExchangeDeviceCode(ctx, start.DeviceCode, "nope", testVerifier)
	r.ErrorIs(err, ErrDeviceInvalidGrant)

	redirectTo, err := svc.RespondToDeviceConsentWithRedirect(ctx, claims, start.UserCode, org.Slug, true)
	r.NoError(err)

	code, state := codeFrom(t, redirectTo)
	r.NotEmpty(code)
	r.Equal(start.UserCode, state)

	_, err = svc.PollDeviceToken(ctx, start.DeviceCode)
	r.ErrorIs(err, ErrDeviceInvalidGrant)

	token, err := svc.ExchangeDeviceCode(ctx, start.DeviceCode, code, testVerifier)
	r.NoError(err)

	patClaims, err := svc.ValidatePATToken(ctx, token)
	r.NoError(err)
	r.Equal(user.UID, patClaims.UserUID)
	r.Equal(org.Slug, patClaims.OrgSlug)

	// Exactly once.
	_, err = svc.ExchangeDeviceCode(ctx, start.DeviceCode, code, testVerifier)
	r.ErrorIs(err, ErrDeviceInvalidGrant)
}

// TestDeviceRedirectState: the state of the app comes back as is, with the
// code or with the denial, and the code is exchanged as usual.
func TestDeviceRedirectState(t *testing.T) {
	t.Parallel()

	svc, dbSvc, ctx := setupAuthTestServiceWithConfig(t, "https://ping.example.com")
	org, _, claims := deviceTestUser(ctx, t, dbSvc, "redirect-state", "redirect-state@example.com")

	for _, approve := range []bool{true, false} {
		r := require.New(t)

		redirect := chromeRedirect()
		redirect.RedirectURI = testHomeAssistantRedirect
		redirect.State = "header.pay+load/&=.signature"

		start, err := svc.StartDeviceAuthorizationWithRedirect(ctx, "", DeviceRequester{}, redirect)
		r.NoError(err)

		redirectTo, err := svc.RespondToDeviceConsentWithRedirect(ctx, claims, start.UserCode, org.Slug, approve)
		r.NoError(err)

		parsed, err := url.Parse(redirectTo)
		r.NoError(err)
		r.Equal(testHomeAssistantRedirect, parsed.Scheme+"://"+parsed.Host+parsed.Path)
		r.Equal([]string{redirect.State}, parsed.Query()["state"])

		if !approve {
			r.Equal("access_denied", parsed.Query().Get("error"))

			continue
		}

		token, err := svc.ExchangeDeviceCode(ctx, start.DeviceCode, parsed.Query().Get("code"), testVerifier)
		r.NoError(err)
		r.NotEmpty(token)
	}
}

// TestDeviceConsentExpiry: the PAT lives as long as the user chose.
func TestDeviceConsentExpiry(t *testing.T) {
	t.Parallel()

	svc, dbSvc, ctx := setupAuthTestServiceWithConfig(t, "https://ping.example.com")
	org, user, claims := deviceTestUser(ctx, t, dbSvc, "device-expiry", "device-expiry@example.com")

	days := func(n int) *int { return &n }

	for name, test := range map[string]struct {
		days *int
		want time.Duration
		err  error
	}{
		"default":       {want: DevicePATExpiry},
		"one-year":      {days: days(365), want: 365 * 24 * time.Hour},
		"no-expiration": {days: days(0)},
		"negative":      {days: days(-1), err: ErrDeviceInvalidExpiry},
		"too-long":      {days: days(deviceMaxExpiryDays + 1), err: ErrDeviceInvalidExpiry},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)

			start, err := svc.StartDeviceAuthorization(ctx, name, DeviceRequester{})
			r.NoError(err)

			_, err = svc.DecideDeviceConsent(ctx, claims, &DeviceConsentRequest{
				UserCode: start.UserCode, Org: org.Slug, Approve: true, ExpiresInDays: test.days,
			})
			if test.err != nil {
				r.ErrorIs(err, test.err)

				// Refused before anything was decided.
				info, infoErr := svc.GetDeviceConsent(ctx, start.UserCode)
				r.NoError(infoErr)
				r.Equal(models.DeviceAuthStatusPending, info.Status)

				return
			}

			r.NoError(err)

			tokens, err := dbSvc.ListUserTokens(ctx, user.UID)
			r.NoError(err)

			for _, token := range tokens {
				if token.Properties["name"] != name {
					continue
				}

				if test.want == 0 {
					r.Nil(token.ExpiresAt)
				} else {
					r.NotNil(token.ExpiresAt)
					r.WithinDuration(time.Now().Add(test.want), *token.ExpiresAt, 2*time.Hour)
				}

				return
			}

			r.Fail("the approved token must exist")
		})
	}
}

func TestDeviceRedirectBadExchangeBurnsTheRequest(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		code     func(string) string
		verifier string
		age      time.Duration
	}{
		{name: "wrong verifier", code: func(c string) string { return c }, verifier: testVerifier + "x"},
		{name: "wrong code", code: func(c string) string { return c + "0" }, verifier: testVerifier},
		{name: "expired code", code: func(c string) string { return c }, verifier: testVerifier, age: 2 * time.Minute},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, dbSvc, ctx := setupAuthTestServiceWithConfig(t, "https://ping.example.com")
			r := require.New(t)

			org, _, claims := deviceTestUser(ctx, t, dbSvc, "redirect-burn", "redirect-burn@example.com")

			start, err := svc.StartDeviceAuthorizationWithRedirect(ctx, "", DeviceRequester{}, chromeRedirect())
			r.NoError(err)

			redirectTo, err := svc.RespondToDeviceConsentWithRedirect(ctx, claims, start.UserCode, org.Slug, true)
			r.NoError(err)

			code, _ := codeFrom(t, redirectTo)

			req, err := dbSvc.GetDeviceAuthRequestByDeviceCode(ctx, start.DeviceCode)
			r.NoError(err)
			r.NotNil(req.TokenUID)

			if tt.age > 0 {
				_, err = dbSvc.DB().NewUpdate().Model((*models.DeviceAuthRequest)(nil)).
					Set("updated_at = ?", time.Now().Add(-tt.age)).
					Where("uid = ?", req.UID).
					Exec(ctx)
				r.NoError(err)
			}

			_, err = svc.ExchangeDeviceCode(ctx, start.DeviceCode, tt.code(code), tt.verifier)
			r.ErrorIs(err, ErrDeviceInvalidGrant)

			// Burnt: the right code no longer works, and the PAT is revoked.
			_, err = svc.ExchangeDeviceCode(ctx, start.DeviceCode, code, testVerifier)
			r.ErrorIs(err, ErrDeviceInvalidGrant)

			_, err = dbSvc.GetUserToken(ctx, *req.TokenUID)
			r.Error(err, "the PAT nobody can receive is revoked")
		})
	}
}

func TestDeviceRedirectDeny(t *testing.T) {
	t.Parallel()

	svc, dbSvc, ctx := setupAuthTestServiceWithConfig(t, "https://ping.example.com")
	r := require.New(t)

	org, _, claims := deviceTestUser(ctx, t, dbSvc, "redirect-deny", "redirect-deny@example.com")

	start, err := svc.StartDeviceAuthorizationWithRedirect(ctx, "", DeviceRequester{}, chromeRedirect())
	r.NoError(err)

	redirectTo, err := svc.RespondToDeviceConsentWithRedirect(ctx, claims, start.UserCode, org.Slug, false)
	r.NoError(err)

	parsed, err := url.Parse(redirectTo)
	r.NoError(err)
	r.Equal("access_denied", parsed.Query().Get("error"))
	r.Empty(parsed.Query().Get("code"))

	_, err = svc.ExchangeDeviceCode(ctx, start.DeviceCode, "anything", testVerifier)
	r.ErrorIs(err, ErrDeviceAccessDenied)
}

func TestDeviceClassicConsentHasNoRedirect(t *testing.T) {
	t.Parallel()

	svc, dbSvc, ctx := setupAuthTestServiceWithConfig(t, "https://ping.example.com")
	r := require.New(t)

	org, _, claims := deviceTestUser(ctx, t, dbSvc, "classic-noredirect", "classic-noredirect@example.com")

	start, err := svc.StartDeviceAuthorization(ctx, "sp CLI", DeviceRequester{})
	r.NoError(err)

	info, err := svc.GetDeviceConsent(ctx, start.UserCode)
	r.NoError(err)
	r.False(info.RedirectMode)

	redirectTo, err := svc.RespondToDeviceConsentWithRedirect(ctx, claims, start.UserCode, org.Slug, true)
	r.NoError(err)
	r.Empty(redirectTo)

	// And a classic request cannot be taken through the code exchange.
	_, err = svc.ExchangeDeviceCode(ctx, start.DeviceCode, "anything", testVerifier)
	r.ErrorIs(err, ErrDeviceInvalidGrant)
}

// TestDeviceRedirectWireFormat drives the redirect mode through the HTTP
// handlers, as the browser extension does.
func TestDeviceRedirectWireFormat(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	svc, dbSvc, ctx := setupAuthTestServiceWithConfig(t, "https://ping.example.com")
	handler := NewHandler(svc, &config.Config{})

	org, _, claims := deviceTestUser(ctx, t, dbSvc, "redirect-wire", "redirect-wire@example.com")
	authCtx := context.WithValue(ctx, base.ContextKeyClaims, claims)

	// An unregistered redirect is an RFC 6749 invalid_request.
	rec, body := postDevice(ctx, t, handler.StartDeviceAuthorization, "/api/v1/auth/device",
		`{"clientId":"solidping-chrome","redirectUri":"https://acme.com/","codeChallenge":"`+
			testChallenge(testVerifier)+`"}`)
	r.Equal(http.StatusBadRequest, rec.Code)
	r.Equal("invalid_request", body["error"])

	rec, body = postDevice(ctx, t, handler.StartDeviceAuthorization, "/api/v1/auth/device",
		`{"clientId":"solidping-chrome","redirectUri":"`+testChromeRedirect+`","codeChallenge":"`+
			testChallenge(testVerifier)+`"}`)
	r.Equal(http.StatusOK, rec.Code)

	deviceCode, _ := body["device_code"].(string)
	userCode, _ := body["user_code"].(string)
	r.Equal(testChromeRedirect, body["redirect_uri"], "the server says it took the redirect mode")

	// Polling is refused.
	_, body = postDevice(ctx, t, handler.PollDeviceToken, "/api/v1/auth/device/token", tokenRequestBody(deviceCode))
	r.Equal("invalid_grant", body["error"])

	// The consent answer carries the redirect.
	rec = postDeviceAuthed(authCtx, t, handler, `{"userCode":"`+userCode+`","org":"`+org.Slug+`","approve":true}`)
	r.Equal(http.StatusOK, rec.Code)

	consent := map[string]any{}
	r.NoError(json.Unmarshal(rec.Body.Bytes(), &consent))
	redirectTo, _ := consent["redirectTo"].(string)
	code, _ := codeFrom(t, redirectTo)

	_, body = postDevice(ctx, t, handler.PollDeviceToken, "/api/v1/auth/device/token",
		`{"grant_type":"authorization_code","device_code":"`+deviceCode+`","code":"`+code+
			`","code_verifier":"`+testVerifier+`"}`)
	r.NotEmpty(body["access_token"])
	r.Equal("Bearer", body["token_type"])
}
