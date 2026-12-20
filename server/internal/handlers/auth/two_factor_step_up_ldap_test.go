package auth

// The passkey step-up of the org two-factor requirement (spec 2026-12-20-02)
// on the LDAP sign-in path, and the claim plumbing behind it.

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
)

// TestStepUpLDAPSessionIsRefused: a directory sign-in of a member whose only
// second factor is a passkey proves no second factor, so the org requiring
// 2FA asks for the passkey.
func TestStepUpLDAPSessionIsRefused(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	dir := startFakeLDAPDirectory(t)
	dir.setServiceAccount()
	dir.setEntries(newFakeLDAPEntry(
		"cn=pk,ou=people,dc=example,dc=org", "correct-password",
		map[string][]string{"mail": {"pk-ldap@example.com"}, "cn": {"PK"}},
	))

	svc, dbSvc, ctx := setupLDAPLoginTestService(t, newFakeLDAPConfig(dir, ""), nil)

	org := models.NewOrganization("ldap-strict", "LDAP Strict")
	r.NoError(dbSvc.CreateOrganization(ctx, org))
	r.NoError(dbSvc.SetOrgParameter(ctx, org.UID, models.ParamKeyAuthRequireTwoFactor, true, false))

	user := models.NewUser("pk-ldap@example.com")
	r.NoError(dbSvc.CreateUser(ctx, user))
	r.NoError(dbSvc.CreateOrganizationMember(ctx, models.NewOrganizationMember(org.UID, user.UID, models.MemberRoleUser)))
	r.NoError(dbSvc.CreateUserPasskey(ctx, models.NewUserPasskey(user.UID, "key", []byte("cred-ldap"), []byte("pub"))))

	resp, err := svc.Login(ctx, org.Slug, user.Email, "correct-password", Context{})
	r.NoError(err)
	r.Equal(user.UID, resp.User.UID)
	r.True(resp.User.TwoFactorStepUpRequired)

	claims, err := svc.ValidateToken(ctx, resp.AccessToken)
	r.NoError(err)
	r.False(claims.MFA)

	refusal := svc.TwoFactorGateForSlug(ctx, user, claims, org.Slug)
	r.NotNil(refusal)
	r.Equal(base.ErrorCodeTwoFactorStepUpRequired, refusal.Code)
	r.Equal(TwoFactorStepUpMessage, refusal.Message)
}

// TestTwoFactorGateForSlugEdges: what the gate lets through without looking.
func TestTwoFactorGateForSlugEdges(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	w := newTwoFactorWorld(t, false)
	r.NoError(w.dbSvc.SetOrgParameter(w.ctx, w.org.UID, models.ParamKeyAuthRequireTwoFactor, true, false))
	noFactor := w.member(t, "nofactor-gate@acme.com", models.MemberRoleUser, false)
	withTOTP := w.member(t, "totp-gate@acme.com", models.MemberRoleUser, true)
	passkeyOnly := w.member(t, "pk-gate@acme.com", models.MemberRoleUser, false)
	r.NoError(w.dbSvc.CreateUserPasskey(w.ctx,
		models.NewUserPasskey(passkeyOnly.UID, "k", []byte("cred-gate"), []byte("p"))))

	session := &Claims{}
	r.Nil(w.svc.TwoFactorGateForSlug(w.ctx, nil, session, w.org.Slug))
	r.Nil(w.svc.TwoFactorGateForSlug(w.ctx, noFactor, session, ""))
	r.Nil(w.svc.TwoFactorGateForSlug(w.ctx, noFactor, session, "ghost"))
	r.Nil(w.svc.TwoFactorGateForSlug(w.ctx, withTOTP, session, w.org.Slug), "TOTP users are challenged at sign-in")

	refusal := w.svc.TwoFactorGateForSlug(w.ctx, noFactor, &Claims{MFA: true}, w.org.Slug)
	r.NotNil(refusal)
	r.Equal(base.ErrorCodeTwoFactorRequired, refusal.Code, "no factor at all is the enrollment flow")

	refusal = w.svc.TwoFactorGateForSlug(w.ctx, passkeyOnly, nil, w.org.Slug)
	r.NotNil(refusal, "missing claims fail closed")
	r.Equal(base.ErrorCodeTwoFactorStepUpRequired, refusal.Code)

	r.Nil(w.svc.TwoFactorGateForSlug(w.ctx, passkeyOnly, &Claims{MFA: true}, w.org.Slug))
	r.Nil(w.svc.TwoFactorGateForSlug(w.ctx, passkeyOnly, &Claims{ImpersonatedBy: "admin"}, w.org.Slug),
		"an impersonation token keeps the previous rule")
	r.Nil(w.svc.TwoFactorGateForSlug(w.ctx, passkeyOnly, &Claims{pat: true}, w.org.Slug),
		"a personal access token keeps the previous rule")
	r.Nil(w.svc.TwoFactorGateForSlug(w.ctx, passkeyOnly, &Claims{Scopes: []string{"mcp"}}, w.org.Slug),
		"an MCP token keeps the previous rule")
}

// TestSessionSignInPlumbing: the refresh row round-trips the sign-in, and the
// session-to-session mints carry the caller's.
func TestSessionSignInPlumbing(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	row := &models.UserToken{}
	stampSignIn(row, sessionSignIn{at: 42, mfa: true})
	r.Equal(sessionSignIn{at: 42, mfa: true}, signInOf(row))

	plain := &models.UserToken{}
	stampSignIn(plain, sessionSignIn{at: 7})
	r.Equal(sessionSignIn{at: 7}, signInOf(plain), "no property is written for a sign-in without a factor")
	r.NotContains(plain.Properties, keySignedInMFA)

	unknownTime := &models.UserToken{}
	stampSignIn(unknownTime, sessionSignIn{mfa: true})
	r.Equal(sessionSignIn{mfa: true}, signInOf(unknownTime))

	r.Equal(sessionSignIn{}, signInOf(nil))
	r.Equal(sessionSignIn{}, callerSignIn(context.Background()))
	r.Equal(sessionSignIn{at: 9, mfa: true},
		callerSignIn(context.WithValue(context.Background(), base.ContextKeyClaims, &Claims{AuthTime: 9, MFA: true})))
	r.True(freshSignIn(true).mfa)
	r.Positive(freshSignIn(false).at)

	// An org created from a stepped-up session keeps the claim.
	w := newTwoFactorWorld(t, false)
	user := w.member(t, "mint@acme.com", models.MemberRoleAdmin, false)
	ctx := context.WithValue(w.ctx, base.ContextKeyClaims, &Claims{UserUID: user.UID, AuthTime: 9, MFA: true})
	minted, err := w.svc.mintOrgSession(ctx, user.UID, w.org, string(models.MemberRoleAdmin), Context{})
	r.NoError(err)

	claims, err := w.svc.ValidateToken(w.ctx, minted.AccessToken)
	r.NoError(err)
	r.True(claims.MFA)
	r.Equal(int64(9), claims.AuthTime)
}
