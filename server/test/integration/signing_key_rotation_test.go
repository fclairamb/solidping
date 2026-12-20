package integration

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// TestSigningKeyRotationKeepsSessionsAlive is the rotation requirement of the key ring
// (spec 2026-12-20-02): sign in, rotate, refresh, and keep calling the API
// without a new login. Revoking the key the session was signed with is what
// ends it.
func TestSigningKeyRotationKeepsSessionsAlive(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	ts := NewTestServer(t)
	ring := ts.Server.SigningKeyRing()

	apiClient := ts.NewClient()
	login, err := apiClient.Login(ctx, TestOrgSlug, TestUserEmail, TestUserPassword)
	r.NoError(err)

	signedBefore := *login.AccessToken

	_, err = ring.Rotate(ctx, models.SigningKeyTypeSession)
	r.NoError(err)

	// The token signed by the retired key keeps working.
	status, _ := rawRequest(t, ts, http.MethodGet, "/api/v1/auth/me", signedBefore, "", nil)
	r.Equal(http.StatusOK, status)

	// The next refresh returns a token signed by the new key.
	apiClient.SetToken("")

	refreshed, err := apiClient.Refresh(ctx, *login.RefreshToken)
	r.NoError(err)
	r.NotEqual(signedBefore, *refreshed.AccessToken)

	status, _ = rawRequest(t, ts, http.MethodGet, "/api/v1/auth/me", *refreshed.AccessToken, "", nil)
	r.Equal(http.StatusOK, status)

	// Revoking the first key ends the sessions it signed, and only those.
	infos, err := ring.Session.List(ctx)
	r.NoError(err)

	var retired string

	for _, info := range infos {
		if !info.Active {
			retired = info.KID
		}
	}

	r.NotEmpty(retired)
	keyType, err := ring.Revoke(ctx, retired)
	r.NoError(err)
	r.Equal(models.SigningKeyTypeSession, keyType)

	status, _ = rawRequest(t, ts, http.MethodGet, "/api/v1/auth/me", signedBefore, "", nil)
	r.Equal(http.StatusUnauthorized, status)

	status, _ = rawRequest(t, ts, http.MethodGet, "/api/v1/auth/me", *refreshed.AccessToken, "", nil)
	r.Equal(http.StatusOK, status)
}
