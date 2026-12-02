package agentws_test

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"

	agentcrypto "github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/agentws"
	"github.com/fclairamb/solidping/server/internal/regions"
	"github.com/fclairamb/solidping/server/internal/sealing"
)

// Failure paths of the sealing key rotation and of the hybrid key handling
// (issue #1177 parts B and C).

// rotationFaultDB fails the reads the rotation makes, one switch each, so a
// test turns a failure on once the agent is connected.
type rotationFaultDB struct {
	db.Service

	// failGetAgent fails the second GetAgent once armed: the first is the
	// frame's revocation check, the second the rotation's own lookup.
	failGetAgent atomic.Bool
	getAgentSeen atomic.Int32
	failListAll  atomic.Bool
	failParams   atomic.Bool
}

func (f *rotationFaultDB) GetAgent(ctx context.Context, uid string) (*models.Agent, error) {
	if f.failGetAgent.Load() && f.getAgentSeen.Add(1) == 2 {
		return nil, errInjected
	}

	return f.Service.GetAgent(ctx, uid)
}

func (f *rotationFaultDB) ListAllAgents(ctx context.Context) ([]*models.Agent, error) {
	if f.failListAll.Load() {
		return nil, errInjected
	}

	return f.Service.ListAllAgents(ctx)
}

func (f *rotationFaultDB) GetOrgParameter(ctx context.Context, orgUID, key string) (*models.Parameter, error) {
	if f.failParams.Load() {
		return nil, errInjected
	}

	return f.Service.GetOrgParameter(ctx, orgUID, key)
}

func newFaultEnv(t *testing.T, configure func(*agentws.Handler)) (*env, *rotationFaultDB) {
	t.Helper()

	fault := &rotationFaultDB{}
	e := newEnvWrapped(t, nil, configure, func(inner db.Service) db.Service {
		fault.Service = inner

		return fault
	})

	return e, fault
}

// failingSwitch is a region switcher whose every call fails.
type failingSwitch struct {
	evaluations atomic.Int32
	rewraps     atomic.Int32
}

func (f *failingSwitch) EvaluateRegion(context.Context, string, string) error {
	f.evaluations.Add(1)

	return errInjected
}

func (f *failingSwitch) RewrapRegion(context.Context, string, string) error {
	f.rewraps.Add(1)

	return errInjected
}

// failingRewrapper is a rotation re-wrapper that always fails.
type failingRewrapper struct {
	calls atomic.Int32
}

func (f *failingRewrapper) RewrapAfterRotation(context.Context, string, string, string) error {
	f.calls.Add(1)

	return errInjected
}

// setAgentColumn writes one column of an agent row, behind the handler's back.
func (e *env) setAgentColumn(uid, column string, value any) {
	e.t.Helper()

	_, err := e.dbSvc.DB().NewUpdate().Model((*models.Agent)(nil)).
		Set("? = ?", bun.Ident(column), value).Where("uid = ?", uid).Exec(e.t.Context())
	require.NoError(e.t, err)
}

// exec runs raw SQL on the test database (triggers, renames).
func (e *env) exec(query string) {
	e.t.Helper()

	_, err := e.dbSvc.DB().ExecContext(e.t.Context(), query)
	require.NoError(e.t, err)
}

// classicKey is a classic (X25519) sealing keypair.
func classicKey(t *testing.T) rotationKey {
	t.Helper()

	identity, recipient, err := credentials.GenerateClassicKeypairForLegacyServer()
	require.NoError(t, err)

	return rotationKey{identity: identity, recipient: recipient}
}

// requireRotateError asks a rotation and requires the error code.
func requireRotateError(t *testing.T, conn *websocket.Conn, newKey, code string) {
	t.Helper()

	answer := askRotation(t, conn, "rotate-fail", newKey)
	require.Equal(t, agentcrypto.MsgTypeError, answer.Type)
	require.Equal(t, code, answer.Code, answer.Title)
}

// TestRotateKeyFailsWhenTheDatabaseDoes: a database failure while checking a
// rotate-key answers INTERNAL_ERROR and changes nothing.
func TestRotateKeyFailsWhenTheDatabaseDoes(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		inject func(e *env, fault *rotationFaultDB, agentUID string)
	}{
		{
			name:   "agent lookup",
			inject: func(_ *env, fault *rotationFaultDB, _ string) { fault.failGetAgent.Store(true) },
		},
		{
			name:   "agent list",
			inject: func(_ *env, fault *rotationFaultDB, _ string) { fault.failListAll.Store(true) },
		},
		{
			name:   "region keys",
			inject: func(_ *env, fault *rotationFaultDB, _ string) { fault.failParams.Store(true) },
		},
		{
			name: "previous key still in use",
			inject: func(e *env, _ *rotationFaultDB, agentUID string) {
				e.setAgentColumn(agentUID, "previous_sealing_public_key", newRotationKey(e.t).recipient)
				e.exec("ALTER TABLE checks RENAME TO checks_gone")
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			e, fault := newFaultEnv(t, nil)
			conn, keys, enrolled := e.enroll(e.mintToken(), "failing")

			tc.inject(e, fault, enrolled.AgentUID)
			requireRotateError(t, conn, newRotationKey(t).recipient, "INTERNAL_ERROR")

			fault.failGetAgent.Store(false)
			require.Equal(t, keys.X25519Recipient, e.agentRow(enrolled.AgentUID).SealingPublicKey)
		})
	}
}

// TestRotateKeyRefusesAClassicKey: only a hybrid key may be registered.
func TestRotateKeyRefusesAClassicKey(t *testing.T) {
	t.Parallel()

	e := newEnv(t)
	conn, keys, enrolled := e.enroll(e.mintToken(), "classic-rotation")

	requireRotateError(t, conn, classicKey(t).recipient, agentcrypto.RotationWeakerKey)
	require.Equal(t, keys.X25519Recipient, e.agentRow(enrolled.AgentUID).SealingPublicKey)
}

// TestRotateKeyWithAnUnusableCurrentKey: a stored current key that is not an
// age recipient cannot carry a challenge: INTERNAL_ERROR, no challenge.
func TestRotateKeyWithAnUnusableCurrentKey(t *testing.T) {
	t.Parallel()

	e := newEnv(t)
	conn, _, enrolled := e.enroll(e.mintToken(), "garbled")
	e.setAgentColumn(enrolled.AgentUID, "sealing_public_key", "not-an-age-recipient")

	requireRotateError(t, conn, newRotationKey(t).recipient, "INTERNAL_ERROR")
	require.Equal(t, "not-an-age-recipient", e.agentRow(enrolled.AgentUID).SealingPublicKey)
}

// convertToClassic turns an enrolled agent into one holding a classic key.
func (e *env) convertToClassic(agentUID string) rotationKey {
	e.t.Helper()

	key := classicKey(e.t)
	e.setAgentColumn(agentUID, "sealing_public_key", key.recipient)

	return key
}

// TestRotateKeyProofFailsWhenTheDatabaseDoes: a failure once the proof is
// checked answers INTERNAL_ERROR and leaves the keys as they were.
func TestRotateKeyProofFailsWhenTheDatabaseDoes(t *testing.T) {
	t.Parallel()

	t.Run("region kind lookup", func(t *testing.T) {
		t.Parallel()

		r := require.New(t)
		e, fault := newFaultEnv(t, nil)
		conn, _, enrolled := e.enroll(e.mintToken(), "converting")
		old := e.convertToClassic(enrolled.AgentUID)
		next := newRotationKey(t)

		challenge := askRotation(t, conn, "rotate-1", next.recipient)
		r.Equal(agentcrypto.MsgTypeRotateKeyChallenge, challenge.Type, challenge.Title)

		fault.failParams.Store(true)

		answer := proveRotation(t, conn, "proof-1", challenge, old.identity, next.identity)
		r.Equal(agentcrypto.MsgTypeError, answer.Type)
		r.Equal("INTERNAL_ERROR", answer.Code)
		r.Equal(old.recipient, e.agentRow(enrolled.AgentUID).SealingPublicKey)
	})

	t.Run("event write", func(t *testing.T) {
		t.Parallel()

		r := require.New(t)
		e := newEnv(t)
		conn, keys, enrolled := e.enroll(e.mintToken(), "unrecorded")
		next := newRotationKey(t)

		challenge := askRotation(t, conn, "rotate-1", next.recipient)
		r.Equal(agentcrypto.MsgTypeRotateKeyChallenge, challenge.Type, challenge.Title)

		e.exec(fmt.Sprintf("CREATE TRIGGER fail_rotation_event BEFORE INSERT ON events "+
			"WHEN NEW.event_type = '%s' BEGIN SELECT RAISE(ABORT, 'injected'); END",
			models.EventTypeAgentSealingKeyRotated))

		answer := proveRotation(t, conn, "proof-1", challenge, keys.X25519Identity, next.identity)
		r.Equal(agentcrypto.MsgTypeError, answer.Type)
		r.Equal("INTERNAL_ERROR", answer.Code)

		row := e.agentRow(enrolled.AgentUID)
		r.Equal(keys.X25519Recipient, row.SealingPublicKey, "the transaction rolled the swap back")
		r.Nil(row.PreviousSealingPublicKey)
	})
}

// TestClassicAgentInASharedKeyRegionSwaps: converting a classic key in a
// region sealed to a shared region key swaps at once (no next key to wait in).
func TestClassicAgentInASharedKeyRegionSwaps(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	e := newEnv(t)

	r.NoError(regions.NewService(e.dbSvc).SetOrgCustomRegions(ctx, e.org.UID, []regions.RegionDefinition{
		{Slug: "dc1", Name: "DC1"},
	}))

	regionKey, err := sealing.NewRegionKey(newRotationKey(t).recipient, time.Now())
	r.NoError(err)
	r.NoError(sealing.SetRegionKeys(ctx, e.dbSvc, e.org.UID, map[string]sealing.RegionKey{testRegion: regionKey}))

	conn, _, enrolled := e.enroll(e.mintToken(), "shared")
	old := e.convertToClassic(enrolled.AgentUID)
	next := newRotationKey(t)

	rotateOnce(t, conn, old.identity, next)

	row := e.agentRow(enrolled.AgentUID)
	r.Equal(next.recipient, row.SealingPublicKey)
	r.Nil(row.NextSealingPublicKey)
	r.NotNil(row.PreviousSealingPublicKey)
	r.Equal(old.recipient, *row.PreviousSealingPublicKey)

	events := e.rotationEvents()
	r.Len(events, 1)
	r.Equal(models.AgentRotationTriggerConversion, events[0].Payload[models.AgentEventPayloadTrigger])
}

// TestSystemAgentRotatesWithoutAnOrgEvent: a platform agent rotates its key;
// no org records the event and no org re-wrap starts.
func TestSystemAgentRotatesWithoutAnOrgEvent(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	e := newSysEnv(t)

	conn, keys, enrolled := e.enroll(e.mintSystemToken(systemRegion), "fly-rotating")
	next := newRotationKey(t)

	rotateOnce(t, conn, keys.X25519Identity, next)

	row := e.agentRow(enrolled.AgentUID)
	r.True(row.IsSystem())
	r.Equal(next.recipient, row.SealingPublicKey)
	r.NotNil(row.PreviousSealingPublicKey)
	r.Empty(e.rotationEvents())
}

// TestRotationRewrapFailureIsLogged: a re-wrap that cannot start is logged;
// the rotation itself stands.
func TestRotationRewrapFailureIsLogged(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	logs := &lockedBuffer{}
	rewrapper := &failingRewrapper{}
	e := newEnvConfigured(t, nil, func(h *agentws.Handler) {
		h.SetRotationRewrapper(rewrapper)
		h.SetLogger(slog.New(slog.NewTextHandler(logs, nil)))
	})

	conn, keys, enrolled := e.enroll(e.mintToken(), "rewrap-fails")
	next := newRotationKey(t)

	rotateOnce(t, conn, keys.X25519Identity, next)
	r.Equal(next.recipient, e.agentRow(enrolled.AgentUID).SealingPublicKey)

	r.Eventually(func() bool {
		return rewrapper.calls.Load() == 1 &&
			containsLog(logs, "Could not start the re-wrap after a sealing key rotation")
	}, 5*time.Second, 10*time.Millisecond)
}

func containsLog(logs *lockedBuffer, message string) bool {
	return strings.Contains(logs.String(), message)
}

// TestRequestRotationWithoutAConnection: no live socket for the worker, no
// request.
func TestRequestRotationWithoutAConnection(t *testing.T) {
	t.Parallel()

	e := newEnv(t)
	require.False(t, e.handler.RequestSealingKeyRotation(t.Context(), "00000000-0000-0000-0000-000000000000"))
}

// TestAdoptWithoutARegionSwitcher: an out-of-sync agent adopts its new key
// even when no region switcher is installed (the re-wrap is skipped).
func TestAdoptWithoutARegionSwitcher(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	e := newEnv(t)
	conn, _, enrolled := e.enroll(e.mintToken(), "late")

	e.setAgentColumn(enrolled.AgentUID, "sealing_public_key", "")

	next := newRotationKey(t)
	rotateOnce(t, conn, next.identity, next)

	r.Equal(next.recipient, e.agentRow(enrolled.AgentUID).SealingPublicKey)
}

// TestRegionSwitchFailuresAreLogged: a failing switch evaluation (a new agent
// deferred in a classic region) and a failing re-wrap (an agent adopting its
// key) are logged, and neither undoes what the agent registered.
func TestRegionSwitchFailuresAreLogged(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	logs := &lockedBuffer{}
	switcher := &failingSwitch{}
	e := newEnvConfigured(t, nil, func(h *agentws.Handler) {
		h.SetRegionSwitcher(switcher)
		h.SetLogger(slog.New(slog.NewTextHandler(logs, nil)))
	})

	e.addClassicAgent("old")

	conn, keys, enrolled := e.enroll(e.mintToken(), "waiting")

	row := e.agentRow(enrolled.AgentUID)
	r.Empty(row.SealingPublicKey)
	r.NotNil(row.NextSealingPublicKey)
	r.Equal(keys.X25519Recipient, *row.NextSealingPublicKey)

	r.Eventually(func() bool {
		return containsLog(logs, "Could not evaluate the region's switch to hybrid sealing keys")
	}, 5*time.Second, 10*time.Millisecond)

	// The agent's claims cover the jobs sealed to its next key.
	jobs := roundTrip(t, conn, agentcrypto.ClientFrame{Type: agentcrypto.MsgTypeClaim, ID: "claim-next", MaxJobs: 1})
	r.Equal(agentcrypto.MsgTypeJobs, jobs.Type)

	// A late agent adopting its key: the region's re-wrap fails, logged.
	late, _, lateEnrolled := e.enroll(e.mintToken(), "late")
	e.setAgentColumn(lateEnrolled.AgentUID, "sealing_public_key", "")
	e.setAgentColumn(lateEnrolled.AgentUID, "next_sealing_public_key", nil)

	next := newRotationKey(t)
	rotateOnce(t, late, next.identity, next)
	r.Equal(next.recipient, e.agentRow(lateEnrolled.AgentUID).SealingPublicKey)

	r.Eventually(func() bool {
		return switcher.rewraps.Load() == 1 &&
			containsLog(logs, "Could not start the re-wrap for an agent's new sealing key")
	}, 5*time.Second, 10*time.Millisecond)
}

// TestEnrollFailsWhenDeferringTheKeyFails: a hybrid key enrolled in a classic
// region that cannot be moved to next ends the enrollment.
func TestEnrollFailsWhenDeferringTheKeyFails(t *testing.T) {
	t.Parallel()

	e := newEnv(t)
	e.addClassicAgent("old")
	e.exec("CREATE TRIGGER fail_defer BEFORE UPDATE OF sealing_public_key ON agents " +
		"WHEN NEW.sealing_public_key = '' BEGIN SELECT RAISE(ABORT, 'injected'); END")

	keys, err := agentcrypto.GenerateAgentKeys()
	require.NoError(t, err)

	conn := dialEnrollment(t, e, e.mintToken(), agentcrypto.ClientFrame{
		Type: agentcrypto.MsgTypeEnroll, ID: "x", Name: "deferred",
		Ed25519PublicKey: keys.Ed25519PublicKey, X25519PublicKey: keys.X25519Recipient,
	})

	var frame agentcrypto.ServerFrame

	err = wsjson.Read(t.Context(), conn, &frame)
	require.Error(t, err)
	require.Equal(t, agentws.CloseAuthFailed, websocket.CloseStatus(err), "got frame %+v", frame)
}

// TestEnrollIgnoresRevokedAgentsKeys: a revoked agent's key does not count
// as a duplicate.
func TestEnrollIgnoresRevokedAgentsKeys(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	e := newEnv(t)

	_, _, first := e.enroll(e.mintToken(), "gone")
	r.NoError(e.dbSvc.RevokeAgent(t.Context(), e.org.UID, first.AgentUID))

	_, recipient, err := credentials.GenerateSealingKeypair()
	r.NoError(err)
	r.Equal(agentcrypto.MsgTypeEnrolled, e.sendEnroll(e.mintToken(), recipient).Type)
}
