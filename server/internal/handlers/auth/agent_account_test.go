package auth

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// TestAgentAccountRefusedAtEveryLoginPath: the user of an AI agent (spec
// 2026-12-11-12) never gets a session, whatever path a person signs in by.
func TestAgentAccountRefusedAtEveryLoginPath(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	svc, dbSvc, ctx := setupAuthTestServiceWithConfig(t, "http://127.0.0.1:4000")

	org := models.NewOrganization("acme", "Acme")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	integration := models.NewIntegration(org.UID, models.ConnectionTypeA2A, "Triage bot")
	r.NoError(dbSvc.CreateChannel(ctx, integration))

	agent := models.NewUser("agent-x@agents.solidping.invalid")
	agent.AgentIntegrationUID = &integration.UID
	r.NoError(dbSvc.CreateUser(ctx, agent))
	r.NoError(dbSvc.CreateOrganizationMember(ctx,
		models.NewOrganizationMember(org.UID, agent.UID, models.MemberRoleViewer)))

	// Positive control: a person with the same membership signs in.
	person := models.NewUser("person@acme.test")
	r.NoError(dbSvc.CreateUser(ctx, person))
	r.NoError(dbSvc.CreateOrganizationMember(ctx,
		models.NewOrganizationMember(org.UID, person.UID, models.MemberRoleAdmin)))

	_, err := svc.GenerateTokensForOAuth(ctx, person, org, string(models.MemberRoleAdmin), "", Context{})
	r.NoError(err)

	// Password.
	_, err = svc.Login(ctx, org.Slug, agent.Email, "anything-at-all", Context{})
	r.ErrorIs(err, ErrInvalidCredentials)

	// SSO and OAuth providers.
	_, err = svc.GenerateTokensForOAuth(ctx, agent, org, string(models.MemberRoleViewer), "", Context{})
	r.ErrorIs(err, ErrAgentAccount)

	// Password, passkey and registration logins share completeLogin.
	_, err = svc.completeLogin(ctx, agent, org, string(models.MemberRoleViewer), LoginActionNoOrg, nil,
		AuthMethodPassword, Context{})
	r.ErrorIs(err, ErrAgentAccount)

	// The second factor and a pending join.
	_, err = svc.completeLoginAfter2FA(ctx, agent, org.Slug, string(models.MemberRoleViewer),
		AuthMethodPassword, Context{})
	r.ErrorIs(err, ErrAgentAccount)
	_, err = svc.completePendingLogin(ctx, org, agent, AuthMethodOAuth)
	r.ErrorIs(err, ErrAgentAccount)

	// Switching organization mints a session too.
	_, err = svc.SwitchOrg(ctx, agent.UID, org.Slug, Context{})
	r.ErrorIs(err, ErrAgentAccount)

	// Invitation.
	invite, err := svc.CreateInvitation(ctx, org.Slug, person.UID, InviteRequest{
		Email: agent.Email, Role: string(models.MemberRoleUser), ExpiresIn: "24h", App: "dash0",
	})
	r.NoError(err)
	_, err = svc.AcceptInvite(ctx, AcceptInviteRequest{Token: invite.Token}, agent.UID)
	r.ErrorIs(err, ErrAgentAccount)

	// Password reset: answered as for an unknown address, nothing sent.
	resp, err := svc.RequestPasswordReset(ctx, RequestPasswordResetRequest{Email: agent.Email}, "")
	r.NoError(err)
	r.NotEmpty(resp.Message)
	entries, err := dbSvc.ListStateEntries(ctx, nil, "password_reset:")
	r.NoError(err)
	r.Empty(entries)

	// A knowledge:write token goes with mcp:read only.
	r.NoError(ValidatePATScopes([]string{"mcp:read", ScopeKnowledgeWrite}))
	r.ErrorIs(ValidatePATScopes([]string{ScopeKnowledgeWrite}), ErrInvalidScope)
	r.ErrorIs(ValidatePATScopes([]string{"mcp", "mcp:read", ScopeKnowledgeWrite}), ErrInvalidScope)
}
