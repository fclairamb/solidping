package integration

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestEncryptionStatusSuperAdminOnly checks the master key status endpoint
// (spec 2026-12-20-01): anonymous 401, org admin 403, super admin 200.
func TestEncryptionStatusSuperAdminOnly(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ts := NewTestServer(t)
	ctx := t.Context()

	get := func(token string) int {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, ts.HTTPServer.URL+"/api/mgmt/encryption", http.NoBody)
		r.NoError(err)

		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}

		resp, err := http.DefaultClient.Do(req)
		r.NoError(err)
		r.NoError(resp.Body.Close())

		return resp.StatusCode
	}

	r.Equal(http.StatusUnauthorized, get(""))

	adminResp, err := ts.NewClient().Login(ctx, TestOrgSlug, TestUserEmail, TestUserPassword)
	r.NoError(err)
	r.Equal(http.StatusForbidden, get(*adminResp.AccessToken))

	superClient := cliCovSuperAdminClient(ctx, t, ts)
	superResp, err := superClient.Login(ctx, TestOrgSlug, "cli-cov-superadmin@example.com", TestUserPassword)
	r.NoError(err)
	r.Equal(http.StatusOK, get(*superResp.AccessToken))
}
