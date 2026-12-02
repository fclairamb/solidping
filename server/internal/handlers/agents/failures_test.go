package agents_test

import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	agentcrypto "github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/agents"
	"github.com/fclairamb/solidping/server/internal/regions"
)

// Failure paths of the hybrid sealing key admin actions (issue #1177).

var errInjected = errors.New("injected database failure")

// faultDB fails the reads the region key distribution check makes.
type faultDB struct {
	db.Service

	failActive  atomic.Bool
	failWorkers atomic.Bool
}

func (f *faultDB) ListActiveAgentsByRegion(ctx context.Context, orgUID, region string) ([]*models.Agent, error) {
	if f.failActive.Load() {
		return nil, errInjected
	}

	return f.Service.ListActiveAgentsByRegion(ctx, orgUID, region)
}

func (f *faultDB) ListWorkers(ctx context.Context) ([]*models.Worker, error) {
	if f.failWorkers.Load() {
		return nil, errInjected
	}

	return f.Service.ListWorkers(ctx)
}

// newFaultSetup is newSetup with the service reading through a faultDB.
func newFaultSetup(t *testing.T) (*setup, *faultDB) {
	t.Helper()

	base := newSetup(t)

	creds, err := credentials.NewService(nil, credentials.ParamStore{})
	require.NoError(t, err)

	fault := &faultDB{Service: base.dbSvc}
	base.svc = agents.NewService(fault, creds, nil)

	return base, fault
}

// failingSwitch is a region switch evaluation that always fails.
type failingSwitch struct {
	calls atomic.Int32
}

func (f *failingSwitch) EvaluateRegion(context.Context, string, string) error {
	f.calls.Add(1)

	return errInjected
}

func TestRegionKeyNotDistributedErrorMessage(t *testing.T) {
	t.Parallel()

	err := &agents.RegionKeyNotDistributedError{Fingerprint: "abc"}
	require.Equal(t, agents.ErrRegionKeyNotDistributed.Error(), err.Error())
	require.ErrorIs(t, err, agents.ErrRegionKeyNotDistributed)
}

// TestSetRegionKeyDistributionCheck covers the check's other outcomes: a
// region without active agents takes the key at once, and a failing read
// refuses it.
func TestSetRegionKeyDistributionCheck(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		agent   bool
		inject  func(f *faultDB)
		wantErr error
	}{
		{name: "no active agent", inject: func(*faultDB) {}},
		{
			name: "agent list fails", agent: true, wantErr: errInjected,
			inject: func(f *faultDB) { f.failActive.Store(true) },
		},
		{
			name: "worker list fails", agent: true, wantErr: errInjected,
			inject: func(f *faultDB) { f.failWorkers.Store(true) },
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			s, fault := newFaultSetup(t)

			_, err := s.svc.CreatePrivateRegion(t.Context(), "acme",
				&agents.CreatePrivateRegionRequest{Slug: "dc1", Name: "DC1"})
			r.NoError(err)

			if tc.agent {
				_, agentKey, keyErr := credentials.GenerateSealingKeypair()
				r.NoError(keyErr)
				addRegionAgent(t, s, "holder", agentKey)
			}

			tc.inject(fault)

			_, recipient, err := credentials.GenerateSealingKeypair()
			r.NoError(err)

			key, err := s.svc.SetRegionKey(t.Context(), "acme", "dc1", &agents.SetRegionKeyRequest{Recipient: recipient})
			if tc.wantErr != nil {
				r.ErrorIs(err, tc.wantErr)

				return
			}

			r.NoError(err)
			r.Equal(credentials.RecipientFingerprint(recipient), key.Fingerprint)
		})
	}
}

// TestRotateSealingKeyFailures: an agent without a worker row is offline, and
// a failing in-use check of its previous key is a 500.
func TestRotateSealingKeyFailures(t *testing.T) {
	t.Parallel()

	now := time.Now()

	t.Run("409 AGENT_OFFLINE without a worker row", func(t *testing.T) {
		t.Parallel()

		env := newSetup(t)
		env.svc.SetRotationRequester(&fakeRequester{connected: true})

		_, recipient, err := credentials.GenerateSealingKeypair()
		require.NoError(t, err)

		agent := models.NewAgent(env.org.UID, regions.PrivateRegionSlug("hq"), "no-worker", "ed", recipient, "fp")
		agent.LastSeenAt = &now
		_, err = env.dbSvc.DB().NewInsert().Model(agent).Exec(t.Context())
		require.NoError(t, err)

		code, reason := postRotate(t, env, agent.UID)
		require.Equal(t, http.StatusConflict, code)
		require.Equal(t, "AGENT_OFFLINE", reason)
	})

	t.Run("500 when the previous key's use cannot be read", func(t *testing.T) {
		t.Parallel()

		env := newSetup(t)
		requester := &fakeRequester{connected: true}
		env.svc.SetRotationRequester(requester)
		agent := seedRotationAgent(t, env, &now, agentcrypto.RotateKeyCapability)
		ctx := t.Context()

		_, newKey, err := credentials.GenerateSealingKeypair()
		require.NoError(t, err)

		ok, err := db.RotateAgentSealingKey(ctx, env.dbSvc.DB(), agent.UID, agent.SealingPublicKey, newKey, now)
		require.NoError(t, err)
		require.True(t, ok)

		_, err = env.dbSvc.DB().ExecContext(ctx, "ALTER TABLE checks RENAME TO checks_gone")
		require.NoError(t, err)

		code, _ := postRotate(t, env, agent.UID)
		require.Equal(t, http.StatusInternalServerError, code)
		require.Empty(t, requester.sent)
	})
}

// TestListAgentsShowsThePreviousKey: after a rotation the list carries the
// previous key's fingerprint.
func TestListAgentsShowsThePreviousKey(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	env := newSetup(t)
	ctx := t.Context()
	now := time.Now()
	agent := seedRotationAgent(t, env, &now)
	oldKey := agent.SealingPublicKey

	_, newKey, err := credentials.GenerateSealingKeypair()
	r.NoError(err)

	ok, err := db.RotateAgentSealingKey(ctx, env.dbSvc.DB(), agent.UID, oldKey, newKey, now)
	r.NoError(err)
	r.True(ok)

	list, err := env.svc.ListAgents(ctx, env.org.Slug)
	r.NoError(err)
	r.Len(list.Data, 1)
	r.Equal(credentials.RecipientFingerprint(oldKey), list.Data[0].PreviousRecipientFingerprint)
}

// TestRevokeAgentEvaluatesTheRegionSwitch: revoking an agent evaluates its
// region's switch; a failing evaluation does not fail the revocation.
func TestRevokeAgentEvaluatesTheRegionSwitch(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	env := newSetup(t)
	switcher := &failingSwitch{}
	env.svc.SetRegionSwitcher(switcher)

	now := time.Now()
	agent := seedRotationAgent(t, env, &now)

	r.NoError(env.svc.RevokeAgent(t.Context(), env.org.Slug, agent.UID))
	r.Equal(int32(1), switcher.calls.Load())

	row, err := env.dbSvc.GetAgent(t.Context(), agent.UID)
	r.NoError(err)
	r.Equal(models.AgentStatusRevoked, row.Status)
}
