package agents_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	agentcrypto "github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/agents"
	"github.com/fclairamb/solidping/server/internal/httpx"
	"github.com/fclairamb/solidping/server/internal/sealing"
)

// Hybrid (post-quantum) sealing keys on the admin API (issue #1177 part C).

// addRegionAgent inserts an active agent of @dc1 whose worker reports caps.
func addRegionAgent(t *testing.T, s *setup, name, key string, caps ...string) *models.Agent {
	t.Helper()

	agent := models.NewAgent(s.org.UID, "@dc1", name, "ed-"+name, key, "fp-"+name)
	_, err := s.dbSvc.DB().NewInsert().Model(agent).Exec(t.Context())
	require.NoError(t, err)

	worker := models.NewWorker(agentcrypto.WorkerSlug(agent.UID), name)
	worker.Capabilities = caps
	_, err = s.dbSvc.DB().NewInsert().Model(worker).Exec(t.Context())
	require.NoError(t, err)

	return agent
}

// putRegionKey calls PUT /private-regions/dc1/region-key.
func putRegionKey(t *testing.T, s *setup, body map[string]any) (int, map[string]any) {
	t.Helper()

	router := httpx.New()
	router.PUT("/api/v1/orgs/:org/private-regions/:slug/region-key",
		agents.NewHandler(s.svc, &config.Config{}).SetRegionKey)

	raw, err := json.Marshal(body)
	require.NoError(t, err)

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPut,
		"/api/v1/orgs/"+s.org.Slug+"/private-regions/dc1/region-key", bytes.NewReader(raw))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	out := map[string]any{}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)

	return rec.Code, out
}

// TestRegionKeyDistributionCheck: a new region key every active agent of the
// region does not report is refused with 409 REGION_KEY_NOT_DISTRIBUTED
// listing those agents, unless force is set; a classic key is refused.
func TestRegionKeyDistributionCheck(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	s := newSetup(t)
	ctx := t.Context()

	_, err := s.svc.CreatePrivateRegion(ctx, "acme", &agents.CreatePrivateRegionRequest{Slug: "dc1", Name: "DC1"})
	r.NoError(err)

	_, recipient, err := credentials.GenerateSealingKeypair()
	r.NoError(err)

	capability := sealing.RegionKeyCapability(credentials.RecipientFingerprint(recipient))

	_, agentKey, err := credentials.GenerateSealingKeypair()
	r.NoError(err)

	addRegionAgent(t, s, "holder", agentKey, capability)
	missing := addRegionAgent(t, s, "missing", agentKey+"x")

	status, body := putRegionKey(t, s, map[string]any{"recipient": recipient})
	r.Equal(http.StatusConflict, status)
	r.Equal(agents.RegionKeyNotDistributedCode, body["code"])

	listed, ok := body["agents"].([]any)
	r.True(ok)
	r.Len(listed, 1)

	first, ok := listed[0].(map[string]any)
	r.True(ok)
	r.Equal(missing.UID, first["uid"])

	keys, err := sealing.RegionKeys(ctx, s.dbSvc, s.org.UID)
	r.NoError(err)
	r.Empty(keys, "nothing was set")

	// Force sets it anyway.
	status, _ = putRegionKey(t, s, map[string]any{"recipient": recipient, "force": true})
	r.Equal(http.StatusOK, status)

	// Every active agent reporting the key: no force needed.
	_, rotated, err := credentials.GenerateSealingKeypair()
	r.NoError(err)

	rotatedCap := sealing.RegionKeyCapability(credentials.RecipientFingerprint(rotated))
	_, err = s.dbSvc.DB().NewUpdate().Model((*models.Worker)(nil)).
		Set("capabilities = ?", []string{rotatedCap}).Where("slug = ?", agentcrypto.WorkerSlug(missing.UID)).Exec(ctx)
	r.NoError(err)

	r.NoError(s.dbSvc.RevokeAgent(ctx, s.org.UID, missing.UID))

	_, err = s.svc.SetRegionKey(ctx, "acme", "dc1", &agents.SetRegionKeyRequest{Recipient: rotated})
	var notDistributed *agents.RegionKeyNotDistributedError
	r.ErrorAs(err, &notDistributed, "the holder does not report the rotated key")

	holderCaps := []string{capability, rotatedCap}
	_, err = s.dbSvc.DB().NewUpdate().Model((*models.Worker)(nil)).
		Set("capabilities = ?", holderCaps).Where("name = ?", "holder").Exec(ctx)
	r.NoError(err)

	_, err = s.svc.SetRegionKey(ctx, "acme", "dc1", &agents.SetRegionKeyRequest{Recipient: rotated})
	r.NoError(err)

	// A classic key is refused, force or not.
	_, classic, err := credentials.GenerateClassicKeypairForLegacyServer()
	r.NoError(err)

	status, body = putRegionKey(t, s, map[string]any{"recipient": classic, "force": true})
	r.Equal(http.StatusBadRequest, status)
	r.Contains(body["title"], "classic")
}

// TestPrivateRegionAndAgentHybridState: the lists expose the region's
// sealing kind and window, a classic region key, the agents waiting with a
// next key and the ones that need `solidping agent keys rotate`.
func TestPrivateRegionAndAgentHybridState(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	s := newSetup(t)
	ctx := t.Context()

	_, err := s.svc.CreatePrivateRegion(ctx, "acme", &agents.CreatePrivateRegionRequest{Slug: "dc1", Name: "DC1"})
	r.NoError(err)

	_, classic, err := credentials.GenerateClassicKeypairForLegacyServer()
	r.NoError(err)

	_, hybrid, err := credentials.GenerateSealingKeypair()
	r.NoError(err)

	readOnly := addRegionAgent(t, s, "read-only", classic)
	waiting := addRegionAgent(t, s, "waiting", "")
	_, err = s.dbSvc.DB().NewUpdate().Model((*models.Agent)(nil)).
		Set("next_sealing_public_key = ?", hybrid).Where("uid = ?", waiting.UID).Exec(ctx)
	r.NoError(err)

	started := time.Now().UTC().Add(-time.Hour)
	r.NoError(sealing.SetRegionWindows(ctx, s.dbSvc, s.org.UID,
		map[string]sealing.RegionWindow{"@dc1": {StartedAt: started}}))

	regionsList, err := s.svc.ListPrivateRegions(ctx, "acme")
	r.NoError(err)
	r.Equal(string(credentials.KindClassic), regionsList.Data[0].SealingKind)
	r.NotNil(regionsList.Data[0].SwitchAt)

	list, err := s.svc.ListAgents(ctx, "acme")
	r.NoError(err)

	byUID := map[string]agents.AgentResponse{}
	for _, row := range list.Data {
		byUID[row.UID] = row
	}

	r.True(byUID[readOnly.UID].SealingKeyUpdateNeeded)
	r.False(byUID[waiting.UID].SealingKeyUpdateNeeded)
	r.Equal(credentials.RecipientFingerprint(hybrid), byUID[waiting.UID].NextRecipientFingerprint)
	r.NotNil(byUID[waiting.UID].SealingSwitchAt)

	// A classic shared region key is flagged.
	r.NoError(sealing.SetRegionKeys(ctx, s.dbSvc, s.org.UID, map[string]sealing.RegionKey{
		"@dc1": {Recipient: classic, Fingerprint: credentials.RecipientFingerprint(classic), CreatedAt: started},
	}))

	regionsList, err = s.svc.ListPrivateRegions(ctx, "acme")
	r.NoError(err)
	r.True(regionsList.Data[0].RegionKeyClassic)
}
