package app

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/handlers/entitlements"
)

// staleRoleEnv holds one member whose token was minted before their role
// changes, plus an owner who changes it through the members API
// (GHSA-99px-gffg-hq45).
type staleRoleEnv struct {
	*teamEnv

	ownerToken string
	staleToken string
	memberUID  string
}

func newStaleRoleEnv(t *testing.T, mintedRole models.MemberRole) *staleRoleEnv {
	t.Helper()
	r := require.New(t)
	ctx := t.Context()

	env := &staleRoleEnv{teamEnv: &teamEnv{viewerEnv: newViewerEnv(t)}}
	env.ownerToken = env.memberToken(t, "owner@viewerguard.example", models.MemberRoleOwner)

	now := time.Now()
	user := models.NewUser("stale@viewerguard.example")
	user.EmailVerifiedAt = &now
	r.NoError(env.server.dbService.CreateUser(ctx, user))

	member := models.NewOrganizationMember(env.org.UID, user.UID, mintedRole)
	member.JoinedAt = &now
	r.NoError(env.server.dbService.CreateOrganizationMember(ctx, member))

	env.memberUID = member.UID
	env.staleToken = mintTestToken(t, env.server, user.UID, env.org.Slug, string(mintedRole), false)

	return env
}

func (e *staleRoleEnv) setRole(role models.MemberRole) {
	e.t.Helper()

	status, out := e.call(http.MethodPatch, "/members/"+e.memberUID, e.ownerToken, `{"role":"`+string(role)+`"}`)
	require.Equalf(e.t, http.StatusOK, status, "%v", out)
}

// expect issues one request with the stale token and checks its status.
func (e *staleRoleEnv) expect(want int, method, suffix, body string) map[string]any {
	e.t.Helper()

	status, out := e.call(method, suffix, e.staleToken, body)
	require.Equalf(e.t, want, status, "%s %s: %v", method, suffix, out)

	if want == http.StatusForbidden {
		require.Equal(e.t, string(base.ErrorCodeForbidden), out["code"])
	}

	return out
}

func (e *staleRoleEnv) invitationCount() int {
	e.t.Helper()

	resp, err := e.server.authService.ListInvitations(e.t.Context(), e.org.Slug)
	require.NoError(e.t, err)

	return len(resp.Data)
}

func (e *staleRoleEnv) reminderInterval() any {
	e.t.Helper()

	status, out := e.call(http.MethodGet, "/settings", e.ownerToken, ``)
	require.Equalf(e.t, http.StatusOK, status, "%v", out)

	return out["reminderIntervalSeconds"]
}

func (e *staleRoleEnv) membershipRequest(email string) *models.MembershipRequest {
	e.t.Helper()

	user := models.NewUser(email)
	require.NoError(e.t, e.server.dbService.CreateUser(e.t.Context(), user))

	request := models.NewMembershipRequest(e.org.UID, user.UID, nil)
	require.NoError(e.t, e.server.dbService.CreateMembershipRequest(e.t.Context(), request))

	return request
}

func (e *staleRoleEnv) requestStatus(uid string) models.MembershipRequestStatus {
	e.t.Helper()

	request, err := e.server.dbService.GetMembershipRequest(e.t.Context(), uid)
	require.NoError(e.t, err)

	return request.Status
}

// TestStaleAdminTokenAfterDemotionToUser walks the gates written in handlers
// with a token that still says admin, before and after the demotion.
func TestStaleAdminTokenAfterDemotionToUser(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	env := newStaleRoleEnv(t, models.MemberRoleAdmin)
	r.NoError(env.server.dbService.SetSystemParameter(t.Context(),
		entitlements.ParamUpgradeURLTemplate, "https://billing.acme.com/{org}", false))

	approved := env.membershipRequest("first@acme.com")
	pending := env.membershipRequest("second@acme.com")

	// Positive controls: every request passes while the member is an admin.
	env.expect(http.StatusCreated, http.MethodPost, "/invitations", `{"email":"one@acme.com","role":"admin"}`)
	r.Equal(1, env.invitationCount())

	env.expect(http.StatusOK, http.MethodPost, "/membership-requests/"+approved.UID+"/approve", `{"role":"admin"}`)
	r.Equal(models.MembershipRequestStatusApproved, env.requestStatus(approved.UID))

	env.expect(http.StatusOK, http.MethodPatch, "/settings", `{"reminderIntervalSeconds":900}`)
	r.InEpsilon(900.0, env.reminderInterval(), 0)

	env.expect(http.StatusCreated, http.MethodPost, "/knowledge",
		`{"scopeType":"org","kind":"note","title":"Before","body":"x"}`)

	out := env.expect(http.StatusOK, http.MethodGet, "/entitlements", ``)
	r.Contains(out["upgradeUrl"], "https://billing.acme.com/")
	env.expect(http.StatusOK, http.MethodPatch, "/entitlements", `{"limits":{"maxChecks":50}}`)

	env.setRole(models.MemberRoleUser)

	env.expect(http.StatusForbidden, http.MethodPost, "/invitations", `{"email":"two@acme.com","role":"admin"}`)
	r.Equal(1, env.invitationCount(), "no invitation is stored")

	env.expect(http.StatusForbidden, http.MethodPost,
		"/membership-requests/"+pending.UID+"/approve", `{"role":"admin"}`)
	r.Equal(models.MembershipRequestStatusPending, env.requestStatus(pending.UID))

	env.expect(http.StatusForbidden, http.MethodPatch, "/settings", `{"reminderIntervalSeconds":1800}`)
	r.InEpsilon(900.0, env.reminderInterval(), 0, "nothing changed")

	env.expect(http.StatusForbidden, http.MethodPost, "/knowledge",
		`{"scopeType":"org","kind":"note","title":"After","body":"x"}`)

	out = env.expect(http.StatusOK, http.MethodGet, "/entitlements", ``)
	r.NotContains(out, "upgradeUrl")
	env.expect(http.StatusForbidden, http.MethodPatch, "/entitlements", `{"limits":{"maxChecks":60}}`)
}

// TestStaleAdminTokenAfterDemotionToViewer covers the admin-only reads, which
// the read-only floor of RequireOrgWrite never stopped.
func TestStaleAdminTokenAfterDemotionToViewer(t *testing.T) {
	t.Parallel()

	env := newStaleRoleEnv(t, models.MemberRoleAdmin)
	reads := []string{"/settings", "/invitations", "/membership-requests"}

	for _, suffix := range reads {
		env.expect(http.StatusOK, http.MethodGet, suffix, ``)
	}

	env.setRole(models.MemberRoleViewer)

	for _, suffix := range reads {
		env.expect(http.StatusForbidden, http.MethodGet, suffix, ``)
	}
}

// TestStaleOwnerTokenAfterDemotionToAdmin: the audit retention is the one
// owner-only setting; the rest of the settings stay open to an admin.
func TestStaleOwnerTokenAfterDemotionToAdmin(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	env := newStaleRoleEnv(t, models.MemberRoleOwner)

	env.expect(http.StatusOK, http.MethodPatch, "/settings",
		`{"reminderIntervalSeconds":900,"auditRetentionDays":0}`)

	env.setRole(models.MemberRoleAdmin)

	env.expect(http.StatusOK, http.MethodPatch, "/settings", `{"reminderIntervalSeconds":1800}`)
	r.InEpsilon(1800.0, env.reminderInterval(), 0)

	env.expect(http.StatusForbidden, http.MethodPatch, "/settings",
		`{"reminderIntervalSeconds":3600,"auditRetentionDays":0}`)
	r.InEpsilon(1800.0, env.reminderInterval(), 0, "nothing changed")
}
