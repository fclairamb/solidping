package oauth

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"
)

// refreshTokenFor redeems a fresh authorization code for clientID through the
// service layer and returns the resulting refresh token.
func (f oauthFixture) refreshTokenFor(t *testing.T, clientID string) string {
	t.Helper()

	code := f.issueCodeFor(t, clientID)
	res, err := f.svc.ExchangeAuthCode(f.ctx, code, clientID, testRedirectURI, testVerifier)
	require.NoError(t, err)
	require.NotEmpty(t, res.RefreshToken)

	return res.RefreshToken
}

func refreshForm(refreshToken, clientID, clientSecret string) url.Values {
	form := url.Values{}
	form.Set("grant_type", GrantRefreshToken)
	form.Set("refresh_token", refreshToken)

	if clientID != "" {
		form.Set("client_id", clientID)
	}

	if clientSecret != "" {
		form.Set("client_secret", clientSecret)
	}

	return form
}

// requireRotated asserts a successful refresh and returns the new refresh token.
func requireRotated(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()

	require.Equal(t, http.StatusOK, rec.Code, "body: %s", rec.Body.String())

	var tok tokenResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &tok))
	require.NotEmpty(t, tok.AccessToken)
	require.NotEmpty(t, tok.RefreshToken)

	return tok.RefreshToken
}

// TestRefreshConfidentialClientWithoutClientIDIsRefused is the regression for
// NF4: a confidential client's refresh token, redeemed with neither client_id
// nor secret, must be refused, and the refused attempt must not burn the grant.
func TestRefreshConfidentialClientWithoutClientIDIsRefused(t *testing.T) {
	t.Parallel()

	f, confClient, secret := setupClientSecretFixture(t, true)
	h := f.tokenHandler()
	refresh := f.refreshTokenFor(t, confClient.ClientID)

	rec := postToken(t, h, refreshForm(refresh, "", ""), "", "", false)
	require.Equal(t, http.StatusUnauthorized, rec.Code, "body: %s", rec.Body.String())
	require.Contains(t, rec.Body.String(), ErrInvalidClient)

	// A wrong secret, still without client_id, is refused the same way.
	rec = postToken(t, h, refreshForm(refresh, "", "wrong-secret"), "", "", false)
	require.Equal(t, http.StatusUnauthorized, rec.Code, "body: %s", rec.Body.String())

	// The refresh token is still valid: its owner can rotate it.
	rec = postToken(t, h, refreshForm(refresh, confClient.ClientID, secret), "", "", false)
	requireRotated(t, rec)
}

// TestRefreshConfidentialClientServiceLayer pins the same rule directly on
// Service.ExchangeRefreshToken.
func TestRefreshConfidentialClientServiceLayer(t *testing.T) {
	t.Parallel()

	f, confClient, secret := setupClientSecretFixture(t, true)
	refresh := f.refreshTokenFor(t, confClient.ClientID)

	_, err := f.svc.ExchangeRefreshToken(f.ctx, refresh, "", "")
	require.ErrorIs(t, err, errClientAuthFailed)

	res, err := f.svc.ExchangeRefreshToken(f.ctx, refresh, "", secret)
	require.NoError(t, err)
	require.NotEmpty(t, res.RefreshToken)
}

// TestRefreshConfidentialClientSecretPostAndBasic: the confidential client
// rotates with its secret sent by form, then by HTTP Basic with no form
// client_id.
func TestRefreshConfidentialClientSecretPostAndBasic(t *testing.T) {
	t.Parallel()

	f, confClient, secret := setupClientSecretFixture(t, true)
	h := f.tokenHandler()
	refresh := f.refreshTokenFor(t, confClient.ClientID)

	rec := postToken(t, h, refreshForm(refresh, confClient.ClientID, secret), "", "", false)
	refresh = requireRotated(t, rec)

	rec = postToken(t, h, refreshForm(refresh, "", ""), confClient.ClientID, secret, true)
	requireRotated(t, rec)
}

// TestRefreshPublicClientWithoutClientID: a public client's refresh token
// stays a bearer credential and rotates with no client_id at all.
func TestRefreshPublicClientWithoutClientID(t *testing.T) {
	t.Parallel()

	f, _, _ := setupClientSecretFixture(t, true)
	h := f.tokenHandler()
	refresh := f.refreshTokenFor(t, f.client.ClientID)

	rec := postToken(t, h, refreshForm(refresh, "", ""), "", "", false)
	requireRotated(t, rec)
}

// TestRefreshClientIDMismatchIsInvalidGrant: a presented client_id that is
// not the grant's client is refused, and the grant is kept.
func TestRefreshClientIDMismatchIsInvalidGrant(t *testing.T) {
	t.Parallel()

	f, confClient, secret := setupClientSecretFixture(t, true)
	h := f.tokenHandler()
	refresh := f.refreshTokenFor(t, confClient.ClientID)

	rec := postToken(t, h, refreshForm(refresh, f.client.ClientID, ""), "", "", false)
	require.Equal(t, http.StatusBadRequest, rec.Code, "body: %s", rec.Body.String())
	require.Contains(t, rec.Body.String(), ErrInvalidGrant)

	rec = postToken(t, h, refreshForm(refresh, "", secret), "", "", false)
	requireRotated(t, rec)
}

// TestRefreshConfidentialClientEnforceOffIsLogOnly: with
// oauth.enforce_client_secret off, the missing secret is only logged and the
// rotation goes through, like the authorization_code grant.
func TestRefreshConfidentialClientEnforceOffIsLogOnly(t *testing.T) {
	t.Parallel()

	f, confClient, _ := setupClientSecretFixture(t, false)
	h := f.tokenHandler()
	refresh := f.refreshTokenFor(t, confClient.ClientID)

	rec := postToken(t, h, refreshForm(refresh, "", ""), "", "", false)
	requireRotated(t, rec)
}
