package realtimews_test

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/auth"
)

// TestServe_OrgTwoFactorRequirementDenied: the live socket refuses a member
// without a second factor once the org requires one (spec 2026-12-13-10),
// pre-upgrade, with a readable 403.
func TestServe_OrgTwoFactorRequirementDenied(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := t.Context()

	fx := newWSFixture(t, wsFixtureOpts{})
	org := fx.seedOrgAndUser(t)

	resp, err := fx.authService.Login(ctx, "test", "member@example.com", "pw", auth.Context{})
	r.NoError(err)

	conn, err := fx.dialOrg(t, "test", resp.AccessToken)
	r.NoError(err, "precondition: the socket opens while the org does not require 2FA")
	_ = conn.CloseNow()

	r.NoError(fx.dbSvc.SetOrgParameter(ctx, org.UID, models.ParamKeyAuthRequireTwoFactor, true, false))

	url := "ws" + strings.TrimPrefix(fx.server.URL, "http") + "/api/v1/orgs/test/events/ws"
	denied, httpResp, err := websocket.Dial(ctx, url, &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": []string{"Bearer " + resp.AccessToken}},
	})
	if denied != nil {
		_ = denied.CloseNow()
	}
	r.Error(err, "a member without 2FA must not reach the live socket")
	r.NotNil(httpResp)
	defer func() { _ = httpResp.Body.Close() }()
	r.Equal(http.StatusForbidden, httpResp.StatusCode)
	body, readErr := io.ReadAll(httpResp.Body)
	r.NoError(readErr)
	r.Contains(string(body), "TWO_FACTOR_REQUIRED")
}
