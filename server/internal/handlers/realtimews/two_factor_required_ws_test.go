package realtimews_test

import (
	"net/http"
	"strconv"
	"testing"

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

	_, err = fx.dialOrg(t, "test", resp.AccessToken)
	r.Error(err, "a member without 2FA must not reach the live socket")
	r.Contains(err.Error(), strconv.Itoa(http.StatusForbidden))
}
