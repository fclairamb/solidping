package agents_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	agentcrypto "github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/agents"
)

func TestApproveDeviceCode(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	s := newSetup(t)
	ctx := t.Context()

	_, err := s.svc.CreatePrivateRegion(ctx, "acme", &agents.CreatePrivateRegionRequest{Slug: "home"})
	r.NoError(err)

	keys, err := agentcrypto.GenerateAgentKeys()
	r.NoError(err)

	code := agentcrypto.DeviceCode(keys.Ed25519PublicKey)
	approve := func(org, code string) (*agents.MintEnrollmentTokenResponse, error) {
		return s.svc.MintEnrollmentToken(
			ctx, org, &agents.MintEnrollmentTokenRequest{RegionSlug: "home", DeviceCode: code}, nil)
	}

	_, err = approve("acme", "nope")
	r.ErrorIs(err, agentcrypto.ErrInvalidDeviceCode)

	first, err := approve("acme", code)
	r.NoError(err)
	r.Empty(first.Token, "a device needs no token")

	// Another organization cannot take a device somebody is adding.
	r.NoError(s.dbSvc.CreateOrganization(ctx, models.NewOrganization("acmetech", "Acmetech")))
	_, err = s.svc.CreatePrivateRegion(ctx, "acmetech", &agents.CreatePrivateRegionRequest{Slug: "home"})
	r.NoError(err)
	_, err = approve("acmetech", code)
	r.ErrorIs(err, agents.ErrDeviceApproved)

	// Typing the code again replaces the approval.
	second, err := approve("acme", code)
	r.NoError(err)

	listed, err := s.svc.ListEnrollmentTokens(ctx, "acme")
	r.NoError(err)
	r.Len(listed.Data, 1)
	r.Equal(second.UID, listed.Data[0].UID)

	agent, err := s.dbSvc.EnrollAgent(
		ctx, agentcrypto.HashDeviceCode(code), "board", keys.Ed25519PublicKey, "",
		agentcrypto.KeyFingerprint(keys.Ed25519PublicKey))
	r.NoError(err)

	_, err = approve("acme", code)
	r.ErrorIs(err, agents.ErrDeviceEnrolled)

	r.Nil(agent.Description, "never described")

	description := &models.AgentDescription{
		Device: "Acme Board", Software: "esp32-agent", CheckTypes: []string{}, Capabilities: []string{},
	}
	r.NoError(db.SetAgentDescription(ctx, s.dbSvc.DB(), agent, description))
	r.NoError(s.dbSvc.UpdateAgentLastSeen(ctx, agent.UID, time.Now()))

	list, err := s.svc.ListAgents(ctx, "acme")
	r.NoError(err)
	r.Len(list.Data, 1)
	r.Equal(description, list.Data[0].Description)
	r.True(list.Data[0].Online)
	r.False(list.Data[0].Outdated, "a firmware version is not a server version")
	r.False(list.Data[0].SealingOutOfSync)

	// Revoked: refused until the row is deleted, then free to be added again.
	r.NoError(s.svc.RevokeAgent(ctx, "acme", agent.UID))
	_, err = approve("acme", code)
	r.ErrorIs(err, agents.ErrDeviceRevoked)

	r.NoError(s.svc.RevokeAgent(ctx, "acme", agent.UID))
	_, err = approve("acme", code)
	r.NoError(err)
}
