package auth

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/utils/passwords"
)

// TestPasswordRotationRequired pins the predicate every surface consults.
//
// The negative case that matters most is the SSO-only account: it has no
// password at all, so if the column's mere existence — or a nil-user path —
// ever flipped this to true, those users would be locked out of a rotation
// they cannot perform.
func TestPasswordRotationRequired(t *testing.T) {
	t.Parallel()

	hash := "irrelevant"

	cases := []struct {
		name string
		user *models.User
		want bool
	}{
		{"nil user", nil, false},
		{"ordinary user", &models.User{PasswordHash: &hash}, false},
		{"sso user with no password", &models.User{PasswordHash: nil}, false},
		{"flagged user", &models.User{PasswordHash: &hash, MustChangePassword: true}, true},
		{"flagged sso user", &models.User{PasswordHash: nil, MustChangePassword: true}, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, PasswordRotationRequired(tc.user))
		})
	}
}

// TestIsPasswordRotationExempt pins the allowlist exactly. The denied entries
// are the point of the test: a near-miss on method or path must NOT slip
// through, because the allowlist is the whole width of the hole a flagged
// session can reach through.
func TestIsPasswordRotationExempt(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		method string
		path   string
		want   bool
	}{
		{"rotation endpoint", http.MethodPost, "/api/v1/auth/change-password", true},
		{"me", http.MethodGet, "/api/v1/auth/me", true},
		{"me with trailing slash", http.MethodGet, "/api/v1/auth/me/", true},
		{"logout", http.MethodPost, "/api/v1/auth/logout", true},
		{"cors preflight", http.MethodOptions, "/api/v1/orgs/acme/checks", true},

		{"me with wrong method", http.MethodPatch, "/api/v1/auth/me", false},
		{"rotation with wrong method", http.MethodGet, "/api/v1/auth/change-password", false},
		{"prefix lookalike", http.MethodGet, "/api/v1/auth/me/tokens", false},
		{"suffix lookalike", http.MethodPost, "/api/v1/auth/change-password-now", false},
		{"pat creation", http.MethodPost, "/api/v1/orgs/acme/tokens", false},
		{"checks", http.MethodGet, "/api/v1/orgs/acme/checks", false},
		{"mcp", http.MethodPost, "/api/v1/mcp", false},
		{"root", http.MethodGet, "/", false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, IsPasswordRotationExempt(tc.method, tc.path))
		})
	}
}

// TestChangePasswordClearsRotationFlag is the "clearing the flag restores
// normal access" half of the feature, at the service layer: the one action a
// flagged session can take must actually un-flag the account.
func TestChangePasswordClearsRotationFlag(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	svc, dbSvc, ctx := setupAuthTestService(t)
	user := passwordResetUser(t, ctx, dbSvc, "forced-rotation@example.com")

	flagged := true
	r.NoError(dbSvc.UpdateUser(ctx, user.UID, &models.UserUpdate{MustChangePassword: &flagged}))

	before, err := dbSvc.GetUser(ctx, user.UID)
	r.NoError(err)
	r.True(before.MustChangePassword, "precondition: the account is flagged")

	_, err = svc.ChangePassword(ctx, user.UID, "", ChangePasswordRequest{
		CurrentPassword: "oldpassword",
		NewPassword:     "brandnewpassword",
	})
	r.NoError(err)

	after, err := dbSvc.GetUser(ctx, user.UID)
	r.NoError(err)
	r.False(after.MustChangePassword, "a completed rotation must clear the flag")
	r.True(passwords.Verify("brandnewpassword", *after.PasswordHash))
}

// TestChangePasswordRejectionKeepsRotationFlag is the positive control for the
// test above: a rotation that FAILS must leave the block in place. Without
// this, "the flag is cleared" would also pass if ChangePassword cleared it
// unconditionally, which would turn a wrong-password attempt into an escape.
func TestChangePasswordRejectionKeepsRotationFlag(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	svc, dbSvc, ctx := setupAuthTestService(t)
	user := passwordResetUser(t, ctx, dbSvc, "forced-rotation-fail@example.com")

	flagged := true
	r.NoError(dbSvc.UpdateUser(ctx, user.UID, &models.UserUpdate{MustChangePassword: &flagged}))

	_, err := svc.ChangePassword(ctx, user.UID, "", ChangePasswordRequest{
		CurrentPassword: "wrong-password",
		NewPassword:     "brandnewpassword",
	})
	r.ErrorIs(err, ErrInvalidCurrentPassword)

	after, err := dbSvc.GetUser(ctx, user.UID)
	r.NoError(err)
	r.True(after.MustChangePassword, "a rejected rotation must not lift the block")
}

// TestUpdateUserLeavesRotationFlagAloneWhenNil pins the nil-means-untouched
// contract on UserUpdate: an unrelated profile write must never silently
// un-force a pending rotation.
func TestUpdateUserLeavesRotationFlagAloneWhenNil(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	_, dbSvc, ctx := setupAuthTestService(t)
	user := passwordResetUser(t, ctx, dbSvc, "untouched-flag@example.com")

	flagged := true
	r.NoError(dbSvc.UpdateUser(ctx, user.UID, &models.UserUpdate{MustChangePassword: &flagged}))

	newName := "Renamed"
	r.NoError(dbSvc.UpdateUser(ctx, user.UID, &models.UserUpdate{Name: &newName}))

	after, err := dbSvc.GetUser(ctx, user.UID)
	r.NoError(err)
	r.Equal("Renamed", after.Name)
	r.True(after.MustChangePassword, "an unrelated update must not clear the rotation flag")
}

// TestNewUserInfoCarriesRotationSignal pins the machine-readable signal on the
// payload every login-shaped response and /auth/me share. Without it a client
// can only discover the state by tripping a 403 it would render as a generic
// permission error.
func TestNewUserInfoCarriesRotationSignal(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	user := models.NewUser("signal@example.com")
	r.False(newUserInfo(user, "owner").MustChangePassword)

	user.MustChangePassword = true
	info := newUserInfo(user, "owner")
	r.True(info.MustChangePassword)
	r.Equal("owner", info.Role)

	r.Nil(newUserInfo(nil, "owner"))
}

// flaggedRotationUser seeds a password account under a forced rotation.
//
//nolint:revive // ctx-second matches the existing helpers in this package
func flaggedRotationUser(t *testing.T, ctx context.Context, dbSvc db.Service, email string) *models.User {
	t.Helper()

	user := passwordResetUser(t, ctx, dbSvc, email)
	flagged := true
	require.NoError(t, dbSvc.UpdateUser(ctx, user.UID, &models.UserUpdate{MustChangePassword: &flagged}))

	return user
}

// TestForcedRotationWithoutCurrentPassword covers spec 2026-12-17-01: a forced
// rotation right after the sign-in does not ask for the password again, and
// every other case still does.
func TestForcedRotationWithoutCurrentPassword(t *testing.T) {
	t.Parallel()

	t.Run("forced and fresh sign-in succeeds and clears the flag", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)

		svc, dbSvc, ctx := setupAuthTestService(t)
		user := flaggedRotationUser(t, ctx, dbSvc, "forced-fresh@example.com")

		_, err := svc.ChangePassword(signedInCtxFor(ctx, user.UID), user.UID, "",
			ChangePasswordRequest{NewPassword: "brandnewpassword"})
		r.NoError(err)

		after, err := dbSvc.GetUser(ctx, user.UID)
		r.NoError(err)
		r.False(after.MustChangePassword)
		r.True(passwords.Verify("brandnewpassword", *after.PasswordHash))
	})

	refused := []struct {
		name    string
		flagged bool
		ctxFor  func(ctx context.Context, userUID string) context.Context
		current string
		newPass string
		wantErr error
	}{
		{
			name: "forced and stale sign-in", flagged: true,
			ctxFor: func(ctx context.Context, uid string) context.Context {
				return signedInCtxAt(ctx, uid, time.Now().Add(-reauthSignInWindow-time.Minute))
			},
			newPass: "brandnewpassword", wantErr: ErrReauthenticationRequired,
		},
		{
			name: "forced and unknown sign-in time", flagged: true,
			ctxFor:  func(ctx context.Context, _ string) context.Context { return ctx },
			newPass: "brandnewpassword", wantErr: ErrReauthenticationRequired,
		},
		{
			name: "not forced and fresh sign-in", flagged: false, ctxFor: signedInCtxFor,
			newPass: "brandnewpassword", wantErr: ErrInvalidCurrentPassword,
		},
		{
			name: "forced and fresh with a wrong current password", flagged: true, ctxFor: signedInCtxFor,
			current: "wrong-password", newPass: "brandnewpassword", wantErr: ErrInvalidCurrentPassword,
		},
		{
			name: "forced and impersonation", flagged: true,
			ctxFor: func(ctx context.Context, uid string) context.Context {
				return context.WithValue(ctx, base.ContextKeyClaims, &Claims{
					UserUID: uid, OrgSlug: "acme", ImpersonatedBy: "admin-uid", AuthTime: time.Now().Unix(),
				})
			},
			newPass: "brandnewpassword", wantErr: ErrInvalidCurrentPassword,
		},
		{
			name: "forced and fresh but new password equals the old one", flagged: true, ctxFor: signedInCtxFor,
			newPass: reauthTestPassword, wantErr: ErrInvalidCredentials,
		},
	}

	for _, tc := range refused {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)

			svc, dbSvc, ctx := setupAuthTestService(t)
			user := passwordResetUser(t, ctx, dbSvc, "forced-refused@example.com")
			flagged := tc.flagged
			r.NoError(dbSvc.UpdateUser(ctx, user.UID, &models.UserUpdate{MustChangePassword: &flagged}))

			_, err := svc.ChangePassword(tc.ctxFor(ctx, user.UID), user.UID, "",
				ChangePasswordRequest{CurrentPassword: tc.current, NewPassword: tc.newPass})
			r.ErrorIs(err, tc.wantErr)

			after, err := dbSvc.GetUser(ctx, user.UID)
			r.NoError(err)
			r.Equal(tc.flagged, after.MustChangePassword, "a refused rotation keeps the flag as it was")
			r.True(passwords.Verify(reauthTestPassword, *after.PasswordHash))
		})
	}
}
