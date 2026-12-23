package auth

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

func TestOperatorResetPassword(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	f, ctx := newEmailChangeFixture(t, "alice@acme.com")

	pat := models.NewUserToken(f.user.UID, nil, "pat_operator_reset_test", models.TokenTypePAT)
	r.NoError(f.db.CreateUserToken(ctx, pat))

	refresh, err := f.db.ListUserTokensByType(ctx, f.user.UID, models.TokenTypeRefresh)
	r.NoError(err)
	r.NotEmpty(refresh)

	reset, err := f.svc.OperatorResetPassword(ctx, " Alice@acme.com ")
	r.NoError(err)
	r.Equal("alice@acme.com", reset.User.Email)
	r.True(reset.HadPassword())

	// The old password is dead, the new one signs in and has to be changed.
	_, err = f.svc.Login(ctx, emailChangeOrg, "alice@acme.com", emailChangePassword, Context{})
	r.ErrorIs(err, ErrInvalidCredentials)

	login, err := f.svc.Login(ctx, emailChangeOrg, "alice@acme.com", reset.Password, Context{})
	r.NoError(err)
	r.True(login.User.MustChangePassword)

	// The sessions opened before are gone, the API token is not.
	_, err = f.svc.Refresh(ctx, f.sessionA.RefreshToken)
	r.Error(err)

	pats, err := f.db.ListUserTokensByType(ctx, f.user.UID, models.TokenTypePAT)
	r.NoError(err)
	r.Len(pats, 1)

	events := listOrgEvents(t, ctx, f.db, f.org.UID, models.EventTypeAuthPasswordReset)
	r.Len(events, 1)
	r.Equal(models.ActorTypeSystem, events[0].ActorType)
	r.Equal("alice@acme.com", events[0].Payload["email"])
	r.Equal("cli", events[0].Payload["trigger"])
	r.NotContains(events[0].Payload, "password")
}

func TestOperatorResetPasswordByUsername(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	svc, dbSvc, ctx := setupAuthTestService(t)
	user := passwordResetUser(t, ctx, dbSvc, "alice@acme.com")

	name := "alice"
	r.NoError(dbSvc.UpdateUser(ctx, user.UID, &models.UserUpdate{Username: &name}))

	reset, err := svc.OperatorResetPassword(ctx, "Alice")
	r.NoError(err)
	r.Equal(user.UID, reset.User.UID)
}

func TestOperatorResetPasswordDefaultTarget(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	svc, dbSvc, ctx := setupAuthTestService(t)
	passwordResetUser(t, ctx, dbSvc, "carol@acme.com")

	_, err := svc.OperatorResetPassword(ctx, "")
	r.ErrorIs(err, ErrNoSuperAdmin)

	// An SSO-only super admin: the way back in when the IdP is down.
	bob := models.NewUser("bob@acme.com")
	bob.SuperAdmin = true
	r.NoError(dbSvc.CreateUser(ctx, bob))

	reset, err := svc.OperatorResetPassword(ctx, "")
	r.NoError(err)
	r.Equal(bob.UID, reset.User.UID)
	r.False(reset.HadPassword())

	alice := models.NewUser("alice@acme.com")
	alice.SuperAdmin = true
	r.NoError(dbSvc.CreateUser(ctx, alice))

	before, err := dbSvc.GetUser(ctx, bob.UID)
	r.NoError(err)

	_, err = svc.OperatorResetPassword(ctx, "")

	var several *SeveralSuperAdminsError

	r.ErrorAs(err, &several)
	r.Equal([]string{"alice@acme.com", "bob@acme.com"}, several.Emails)

	after, err := dbSvc.GetUser(ctx, bob.UID)
	r.NoError(err)
	r.Equal(before.PasswordHash, after.PasswordHash)
}

func TestOperatorResetPasswordRefused(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	svc, dbSvc, ctx := setupAuthTestService(t)

	demo := passwordResetUser(t, ctx, dbSvc, "demo@acme.com")
	isDemo := true
	r.NoError(dbSvc.UpdateUser(ctx, demo.UID, &models.UserUpdate{Demo: &isDemo}))

	_, err := svc.OperatorResetPassword(ctx, "demo@acme.com")
	r.ErrorIs(err, ErrDemoAccountNotResettable)

	_, err = svc.OperatorResetPassword(ctx, "nobody@acme.com")
	r.ErrorIs(err, ErrUserNotFound)

	_, err = svc.OperatorResetPassword(ctx, "nobody")
	r.ErrorIs(err, ErrUserNotFound)
}
