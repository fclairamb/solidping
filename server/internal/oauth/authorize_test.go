package oauth

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// The consent screen names the client with its sanitized, self-declared
// client_name (spec 2026-12-13-05).

func TestSanitizeClientName(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name, in, want string
	}{
		{"plain", "Claude Desktop", "Claude Desktop"},
		{"trimmed", "  Claude  ", "Claude"},
		{"control characters", "Cla\x00ude\x1b[31m\nDesktop\t", "Claude[31m Desktop"},
		{"bidi override", "evil‮gnp.exe", "evilgnp.exe"},
		{"empty", " \n\t ", ""},
		{"capped", strings.Repeat("a", 500), strings.Repeat("a", MaxClientNameLength)},
		{"capped in runes", strings.Repeat("é", 200), strings.Repeat("é", MaxClientNameLength)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, SanitizeClientName(tc.in))
		})
	}
}

// consentLocation runs GET /authorize with a dashboard session for clientID and
// returns the parsed consent redirect.
func consentLocation(t *testing.T, f *consentFixture, clientID string) *url.URL {
	t.Helper()

	params := f.params()
	params.Set(paramClientID, clientID)

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet,
		PathAuthorize+"?"+params.Encode(), http.NoBody)
	req.Header.Set("Authorization", "Bearer "+f.tokens["session"])

	rec := httptest.NewRecorder()
	require.NoError(t, f.handler.Authorize(rec, req))
	require.Equal(t, http.StatusFound, rec.Code, rec.Body.String())

	location, err := url.Parse(rec.Header().Get("Location"))
	require.NoError(t, err)
	require.Contains(t, location.Path, "/oauth/consent")

	return location
}

func TestConsentRedirectCarriesSanitizedClientName(t *testing.T) {
	t.Parallel()

	f := setupConsentFixture(t)

	// Positive control: the fixture's clean name passes through as is.
	location := consentLocation(t, f, f.client.ClientID)
	require.Equal(t, "Third party", location.Query().Get("client_name"))

	// A row stored before registration sanitized names (or written directly)
	// is still cleaned on the way to the consent screen.
	for _, tc := range []struct {
		name, stored, want string
	}{
		{"control characters", "Acme\r\nApproved by\x07 SolidPing", "Acme Approved by SolidPing"},
		{"500 characters", strings.Repeat("x", 500), strings.Repeat("x", MaxClientNameLength)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			client, _, err := f.handler.svc.RegisterClient(t.Context(), tc.stored, []string{testRedirectURI},
				[]string{GrantAuthorizationCode}, []string{ScopeMCP}, true)
			require.NoError(t, err)

			got := consentLocation(t, f, client.ClientID).Query().Get("client_name")
			require.Equal(t, tc.want, got)
		})
	}

	// A nameless client sends no client_name at all.
	nameless, _, err := f.handler.svc.RegisterClient(t.Context(), "", []string{testRedirectURI},
		[]string{GrantAuthorizationCode}, []string{ScopeMCP}, true)
	require.NoError(t, err)
	require.False(t, consentLocation(t, f, nameless.ClientID).Query().Has("client_name"))
}

func TestConsentClientNameIsNotTakenFromTheRequest(t *testing.T) {
	t.Parallel()

	f := setupConsentFixture(t)

	params := f.params()
	params.Set("client_name", "SolidPing official")

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet,
		PathAuthorize+"?"+params.Encode(), http.NoBody)
	req.Header.Set("Authorization", "Bearer "+f.tokens["session"])

	rec := httptest.NewRecorder()
	require.NoError(t, f.handler.Authorize(rec, req))

	location, err := url.Parse(rec.Header().Get("Location"))
	require.NoError(t, err)
	require.Equal(t, "Third party", location.Query().Get("client_name"))
}

func TestRegisterEndpointSanitizesClientName(t *testing.T) {
	t.Parallel()

	h := setupOAuthHandler(t)

	payload, err := json.Marshal(map[string]any{
		"redirect_uris":              []string{testRedirectURI},
		"client_name":                "  Evil\n\x1bClient " + strings.Repeat("z", 200),
		"token_endpoint_auth_method": "none",
	})
	require.NoError(t, err)

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, PathRegister,
		strings.NewReader(string(payload)))
	rec := httptest.NewRecorder()
	require.NoError(t, h.Register(rec, req))
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())

	var resp registrationResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	require.Equal(t, MaxClientNameLength, len([]rune(resp.ClientName)))
	require.True(t, strings.HasPrefix(resp.ClientName, "Evil Client zzz"), resp.ClientName)

	stored, err := h.svc.GetClient(t.Context(), resp.ClientID)
	require.NoError(t, err)
	require.Equal(t, resp.ClientName, stored.ClientName)
}
