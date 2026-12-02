package agentws_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/require"

	agentcrypto "github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/checkworker/backend"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/agentws"
	"github.com/fclairamb/solidping/server/internal/sealing"
)

// Sealing key rotation over the agent socket (issue #1177 part B).

// fakeRewrapper records the re-wraps the handler starts after a rotation.
type fakeRewrapper struct {
	mu    sync.Mutex
	calls []string
}

func (f *fakeRewrapper) RewrapAfterRotation(_ context.Context, orgUID, agentUID, oldFingerprint string) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.calls = append(f.calls, orgUID+"/"+agentUID+"/"+oldFingerprint)

	return nil
}

func (f *fakeRewrapper) Calls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()

	return append([]string(nil), f.calls...)
}

// rotationKey is a freshly generated sealing keypair.
type rotationKey struct {
	identity  string
	recipient string
}

func newRotationKey(t *testing.T) rotationKey {
	t.Helper()

	identity, recipient, err := credentials.GenerateSealingKeypair()
	require.NoError(t, err)

	return rotationKey{identity: identity, recipient: recipient}
}

func (e *env) agentRow(uid string) *models.Agent {
	e.t.Helper()

	agent, err := e.dbSvc.GetAgent(e.t.Context(), uid)
	require.NoError(e.t, err)

	return agent
}

// askRotation sends rotate-key for newKey.
func askRotation(t *testing.T, conn *websocket.Conn, id, newKey string) agentcrypto.ServerFrame {
	t.Helper()

	return roundTrip(t, conn, agentcrypto.ClientFrame{
		Type: agentcrypto.MsgTypeRotateKey, ID: id, NewSealingPublicKey: newKey,
	})
}

// proveRotation answers a challenge with the given identities.
func proveRotation(
	t *testing.T, conn *websocket.Conn, id string, challenge agentcrypto.ServerFrame, current, next string,
) agentcrypto.ServerFrame {
	t.Helper()

	currentAnswer, err := credentials.OpenSealedChallenge(challenge.CurrentChallenge, current)
	require.NoError(t, err)

	newAnswer, err := credentials.OpenSealedChallenge(challenge.NewChallenge, next)
	require.NoError(t, err)

	return roundTrip(t, conn, agentcrypto.ClientFrame{
		Type: agentcrypto.MsgTypeRotateKeyProof, ID: id, CurrentAnswer: currentAnswer, NewAnswer: newAnswer,
	})
}

// rotateOnce runs a full rotation on a raw connection and requires its ack.
func rotateOnce(t *testing.T, conn *websocket.Conn, current string, next rotationKey) {
	t.Helper()

	challenge := askRotation(t, conn, "rotate-1", next.recipient)
	require.Equal(t, agentcrypto.MsgTypeRotateKeyChallenge, challenge.Type, challenge.Title)

	ack := proveRotation(t, conn, "proof-1", challenge, current, next.identity)
	require.Equal(t, agentcrypto.MsgTypeAck, ack.Type, ack.Title)
}

func (e *env) rotationEvents() []*models.Event {
	e.t.Helper()

	events, err := e.dbSvc.ListEvents(e.t.Context(), &models.ListEventsFilter{
		OrganizationUID: e.org.UID,
		EventTypes:      []models.EventType{models.EventTypeAgentSealingKeyRotated},
	})
	require.NoError(e.t, err)

	return events
}

// TestRotateKeyRegistersTheNewKey: a proven rotation moves the current key to
// previous, records both in the history, writes the event and starts the
// re-wrap of the blobs on the old key. rotate-key for the current key then
// answers ack (a retry after a crash).
func TestRotateKeyRegistersTheNewKey(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	rewrapper := &fakeRewrapper{}
	e := newEnvConfigured(t, nil, func(h *agentws.Handler) { h.SetRotationRewrapper(rewrapper) })

	conn, keys, enrolled := e.enroll(e.mintToken(), "rotating")
	next := newRotationKey(t)

	rotateOnce(t, conn, keys.X25519Identity, next)

	agent := e.agentRow(enrolled.AgentUID)
	r.Equal(next.recipient, agent.SealingPublicKey)
	r.NotNil(agent.PreviousSealingPublicKey)
	r.Equal(keys.X25519Recipient, *agent.PreviousSealingPublicKey)

	for _, recipient := range []string{keys.X25519Recipient, next.recipient} {
		used, err := db.AgentSealingKeyUsed(ctx, e.dbSvc.DB(), agent.UID, credentials.RecipientFingerprint(recipient))
		r.NoError(err)
		r.True(used)
	}

	events := e.rotationEvents()
	r.Len(events, 1)
	r.Equal(credentials.RecipientFingerprint(keys.X25519Recipient), events[0].Payload["old_fingerprint"])
	r.Equal(credentials.RecipientFingerprint(next.recipient), events[0].Payload["new_fingerprint"])
	r.Equal(models.AgentRotationTriggerAgent, events[0].Payload["trigger"])

	oldFP := credentials.RecipientFingerprint(keys.X25519Recipient)
	r.Eventually(func() bool {
		calls := rewrapper.Calls()

		return len(calls) == 1 && calls[0] == e.org.UID+"/"+agent.UID+"/"+oldFP
	}, 5*time.Second, 10*time.Millisecond, "the re-wrap of the old key's blobs starts on that agent")

	again := askRotation(t, conn, "rotate-again", next.recipient)
	r.Equal(agentcrypto.MsgTypeAck, again.Type, "the current key is acknowledged")
	r.Len(e.rotationEvents(), 1, "an ack changes nothing")
}

// TestRotateKeyRefusals: every refusal answers its code and leaves the row as
// it was.
//
//nolint:paralleltest,tparallel // the subtests share one agent connection, in order
func TestRotateKeyRefusals(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	// The default challenge TTL: a refusal must never race the challenge's
	// expiry on a loaded scheduler (a 500 ms TTL here made "wrong proof for
	// the new key" answer ROTATION_NO_CHALLENGE). Expiry has its own test.
	e := newEnv(t)

	conn, keys, enrolled := e.enroll(e.mintToken(), "refused")
	_, otherKeys, _ := e.enroll(e.mintToken(), "other")

	regionKey := newRotationKey(t)
	current, err := sealing.NewRegionKey(regionKey.recipient, time.Now())
	require.NoError(t, err)
	require.NoError(t, sealing.SetRegionKeys(ctx, e.dbSvc, e.org.UID, map[string]sealing.RegionKey{"@other": current}))

	retiredKey := newRotationKey(t)
	retired, err := sealing.NewRegionKey(retiredKey.recipient, time.Now())
	require.NoError(t, err)
	require.NoError(t, sealing.RetireRegionKey(ctx, e.dbSvc, e.org.UID, retired, time.Now()))

	before := e.agentRow(enrolled.AgentUID)

	unchanged := func(t *testing.T) {
		t.Helper()

		after := e.agentRow(enrolled.AgentUID)
		require.Equal(t, before.SealingPublicKey, after.SealingPublicKey)
		require.Nil(t, after.PreviousSealingPublicKey)
		require.Empty(t, e.rotationEvents())
	}

	refused := func(t *testing.T, frame agentcrypto.ServerFrame, code string) {
		t.Helper()

		require.Equal(t, agentcrypto.MsgTypeError, frame.Type)
		require.Equal(t, code, frame.Code, frame.Title)
		unchanged(t)
	}

	t.Run("invalid key", func(t *testing.T) {
		refused(t, askRotation(t, conn, "invalid", "ssh-ed25519 AAAA"), agentcrypto.RotationInvalidKey)
	})

	for name, recipient := range map[string]string{
		"another agent's key":  otherKeys.X25519Recipient,
		"a region key":         regionKey.recipient,
		"a retired region key": retiredKey.recipient,
	} {
		t.Run("duplicate: "+name, func(t *testing.T) {
			refused(t, askRotation(t, conn, "dup", recipient), agentcrypto.RotationDuplicateKey)
		})
	}

	t.Run("wrong proof for the old key", func(t *testing.T) {
		next := newRotationKey(t)
		challenge := askRotation(t, conn, "wrong-old", next.recipient)
		require.Equal(t, agentcrypto.MsgTypeRotateKeyChallenge, challenge.Type)

		newAnswer, err := credentials.OpenSealedChallenge(challenge.NewChallenge, next.identity)
		require.NoError(t, err)

		refused(t, roundTrip(t, conn, agentcrypto.ClientFrame{
			Type: agentcrypto.MsgTypeRotateKeyProof, ID: "proof-wrong-old",
			CurrentAnswer: "not-the-value", NewAnswer: newAnswer,
		}), agentcrypto.RotationInvalidProof)
	})

	t.Run("wrong proof for the new key", func(t *testing.T) {
		next := newRotationKey(t)
		challenge := askRotation(t, conn, "wrong-new", next.recipient)
		require.Equal(t, agentcrypto.MsgTypeRotateKeyChallenge, challenge.Type)

		currentAnswer, err := credentials.OpenSealedChallenge(challenge.CurrentChallenge, keys.X25519Identity)
		require.NoError(t, err)

		refused(t, roundTrip(t, conn, agentcrypto.ClientFrame{
			Type: agentcrypto.MsgTypeRotateKeyProof, ID: "proof-wrong-new",
			CurrentAnswer: currentAnswer, NewAnswer: "not-the-value",
		}), agentcrypto.RotationInvalidProof)
	})

	t.Run("a proof is used once", func(t *testing.T) {
		refused(t, roundTrip(t, conn, agentcrypto.ClientFrame{
			Type: agentcrypto.MsgTypeRotateKeyProof, ID: "proof-none", CurrentAnswer: "x", NewAnswer: "y",
		}), agentcrypto.RotationNoChallenge)
	})

	t.Run("the key changed meanwhile", func(t *testing.T) {
		next := newRotationKey(t)
		challenge := askRotation(t, conn, "conflict", next.recipient)
		require.Equal(t, agentcrypto.MsgTypeRotateKeyChallenge, challenge.Type)

		// Another rotation won: the row no longer holds the key challenged.
		other := newRotationKey(t)
		_, err := e.dbSvc.DB().NewUpdate().Model((*models.Agent)(nil)).
			Set("sealing_public_key = ?", other.recipient).Where("uid = ?", enrolled.AgentUID).Exec(t.Context())
		require.NoError(t, err)

		frame := proveRotation(t, conn, "proof-conflict", challenge, keys.X25519Identity, next.identity)
		require.Equal(t, agentcrypto.RotationConflict, frame.Code)

		after := e.agentRow(enrolled.AgentUID)
		require.Equal(t, other.recipient, after.SealingPublicKey, "the losing proof changes nothing")
		require.Nil(t, after.PreviousSealingPublicKey)

		_, err = e.dbSvc.DB().NewUpdate().Model((*models.Agent)(nil)).
			Set("sealing_public_key = ?", before.SealingPublicKey).Where("uid = ?", enrolled.AgentUID).Exec(t.Context())
		require.NoError(t, err)
	})
}

// TestRotateKeyRefusesAnExpiredChallenge: a proof arriving after the
// challenge's TTL is refused as no challenge, and changes nothing. A slow
// scheduler only makes the challenge older, so the short TTL cannot flake.
func TestRotateKeyRefusesAnExpiredChallenge(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	e := newEnvConfigured(t, nil, func(h *agentws.Handler) {
		h.SetRotationTTL(500 * time.Millisecond)
	})

	conn, keys, enrolled := e.enroll(e.mintToken(), "expired")
	before := e.agentRow(enrolled.AgentUID)

	next := newRotationKey(t)
	challenge := askRotation(t, conn, "expired", next.recipient)
	r.Equal(agentcrypto.MsgTypeRotateKeyChallenge, challenge.Type)

	time.Sleep(700 * time.Millisecond)

	frame := proveRotation(t, conn, "proof-expired", challenge, keys.X25519Identity, next.identity)
	r.Equal(agentcrypto.MsgTypeError, frame.Type)
	r.Equal(agentcrypto.RotationNoChallenge, frame.Code, frame.Title)

	after := e.agentRow(enrolled.AgentUID)
	r.Equal(before.SealingPublicKey, after.SealingPublicKey)
	r.Nil(after.PreviousSealingPublicKey)
	r.Empty(e.rotationEvents())
}

// TestRotateKeyRefusesAWeakerKey: a key ranked below the current one is
// refused (part C ranks hybrid keys above classic ones).
func TestRotateKeyRefusesAWeakerKey(t *testing.T) {
	t.Parallel()

	var strong sync.Map

	e := newEnvConfigured(t, nil, func(h *agentws.Handler) {
		h.SetKeyStrength(func(recipient string) (int, error) {
			if _, err := credentials.SealingKeyStrength(recipient); err != nil {
				return 0, err
			}

			if _, ok := strong.Load(recipient); ok {
				return 2, nil
			}

			return 1, nil
		})
	})

	conn, keys, enrolled := e.enroll(e.mintToken(), "strong")
	strong.Store(keys.X25519Recipient, true)

	frame := askRotation(t, conn, "weaker", newRotationKey(t).recipient)
	require.Equal(t, agentcrypto.RotationWeakerKey, frame.Code)
	require.Equal(t, keys.X25519Recipient, e.agentRow(enrolled.AgentUID).SealingPublicKey)
}

// TestRotateKeyInProgressAndPastKey: while a blob still lists the previous
// key, another rotation is refused; once it is re-wrapped, the agent cannot
// go back to a key it already used.
func TestRotateKeyInProgressAndPastKey(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	e := newEnv(t)

	conn, keys, enrolled := e.enroll(e.mintToken(), "busy")

	sealed, err := credentials.SealForRecipients([]string{keys.X25519Recipient}, map[string]any{"password": "s3cret"})
	r.NoError(err)

	check := models.NewCheck(e.org.UID, "sealed", "http")
	check.Config = models.JSONMap{"url": "https://acme.example.com"}
	check.Regions = []string{testRegion}
	check.ConfigSealed = &sealed
	r.NoError(e.dbSvc.CreateCheck(ctx, check))

	first := newRotationKey(t)
	rotateOnce(t, conn, keys.X25519Identity, first)

	frame := askRotation(t, conn, "busy", newRotationKey(t).recipient)
	r.Equal(agentcrypto.RotationInProgress, frame.Code, "the old key's blob is not re-wrapped yet")
	r.Equal(first.recipient, e.agentRow(enrolled.AgentUID).SealingPublicKey)

	// The blob is gone: previous clears, a new rotation may start, but not
	// back to the key the agent replaced.
	r.NoError(e.dbSvc.DeleteCheck(ctx, check.UID))
	_, err = db.ClearUnusedPreviousSealingKeys(ctx, e.dbSvc.DB(), e.org.UID)
	r.NoError(err)

	frame = askRotation(t, conn, "back", keys.X25519Recipient)
	r.Equal(agentcrypto.RotationDuplicateKey, frame.Code, "an agent never reuses one of its keys")
	r.Equal(first.recipient, e.agentRow(enrolled.AgentUID).SealingPublicKey)
}

// errDiskFull is a keys file that cannot be written.
var errDiskFull = errors.New("disk full")

// keysStore is an in-memory keys file: what the agent saved, in order.
type keysStore struct {
	mu    sync.Mutex
	saved []backend.Identity
	fail  error
	// onSave runs before a save (to look at the server's state then).
	onSave func(*backend.Identity)
}

func (s *keysStore) save(identity *backend.Identity) error {
	if s.onSave != nil {
		s.onSave(identity)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.fail != nil {
		return s.fail
	}

	copied := *identity
	copied.SealingIdentities = append([]string(nil), identity.SealingIdentities...)
	s.saved = append(s.saved, copied)

	return nil
}

func (s *keysStore) last() (backend.Identity, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if len(s.saved) == 0 {
		return backend.Identity{}, false
	}

	return s.saved[len(s.saved)-1], true
}

// startAgent connects a WSBackend with the identity and the keys store.
func (e *env) startAgent(token string, identity *backend.Identity, store *keysStore) (*backend.WSBackend, string) {
	e.t.Helper()

	opts := []backend.Option{}
	if store != nil {
		opts = append(opts, backend.WithKeysSaver(store.save))
	}

	agent := backend.NewWSBackend(e.server.URL, token, "rotating-agent", identity, nil, opts...)
	e.t.Cleanup(agent.Close)

	worker, err := agent.Register(e.t.Context(), nil)
	require.NoError(e.t, err)

	return agent, worker.UID
}

// TestWSBackendRotatesItsSealingKey is the agent side end to end: the keys
// file holds the new identity before the server registers it; after the ack
// the agent keeps both identities (its old blobs are not re-wrapped yet) until
// a reconnect whose hello no longer names the old key, which drops it.
func TestWSBackendRotatesItsSealingKey(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	e := newEnv(t)

	keys, err := agentcrypto.GenerateAgentKeys()
	r.NoError(err)

	identity := &backend.Identity{AgentKeys: *keys}
	store := &keysStore{}
	agent, _ := e.startAgent(e.mintToken(), identity, store)
	agentUID := agent.Identity().AgentUID

	serverKeyAtSave := ""
	store.onSave = func(*backend.Identity) {
		if serverKeyAtSave == "" {
			serverKeyAtSave = e.agentRow(agentUID).SealingPublicKey
		}
	}

	r.NoError(agent.RotateSealingKey(ctx))

	rotated := agent.Identity()
	r.Len(rotated.SealingIdentities, 2, "the old identity is kept for the re-wrap")
	r.Equal(keys.X25519Recipient, serverKeyAtSave, "the new identity was saved before the server registered it")

	row := e.agentRow(agentUID)
	newest, err := rotated.NewestSealingRecipient()
	r.NoError(err)
	r.Equal(newest, row.SealingPublicKey)
	r.Equal(newest, rotated.X25519Recipient, "the classic fields follow the key the server seals to")
	r.Equal(rotated.SealingIdentities[0], rotated.X25519Identity)

	saved, ok := store.last()
	r.True(ok)
	r.Equal(newest, saved.X25519Recipient, "the keys file is saved after the ack")

	// Both keys open blobs meanwhile.
	r.Len(agent.UnsealIdentities(), 2)

	// Every blob re-wrapped: previous clears, and the next connect drops the
	// old identity.
	_, err = db.ClearUnusedPreviousSealingKeys(ctx, e.dbSvc.DB(), e.org.UID)
	r.NoError(err)
	r.Nil(e.agentRow(agentUID).PreviousSealingPublicKey)

	agent.Close()

	restarted := saved
	again, _ := e.startAgent("", &restarted, store)

	r.Eventually(func() bool {
		last, _ := store.last()

		return len(last.SealingIdentities) == 1 && last.SealingIdentities[0] == rotated.SealingIdentities[0]
	}, 5*time.Second, 10*time.Millisecond, "the identity the server no longer names is dropped")
	r.Len(again.UnsealIdentities(), 1)
}

// TestWSBackendCompletesACrashedRotation: the agent saved a new identity and
// stopped before rotate-key; at its next connect it registers it.
func TestWSBackendCompletesACrashedRotation(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	e := newEnv(t)

	keys, err := agentcrypto.GenerateAgentKeys()
	r.NoError(err)

	first, _ := e.startAgent(e.mintToken(), &backend.Identity{AgentKeys: *keys}, nil)
	enrolled := first.Identity()
	first.Close()

	// The new identity is on disk (also what `solidping agent keys rotate`
	// writes); the server still seals to the old key.
	newKey, err := enrolled.AddSealingIdentity()
	r.NoError(err)
	r.Equal(keys.X25519Recipient, e.agentRow(enrolled.AgentUID).SealingPublicKey)

	store := &keysStore{}
	e.startAgent("", &enrolled, store)

	r.Eventually(func() bool {
		return e.agentRow(enrolled.AgentUID).SealingPublicKey == newKey
	}, 5*time.Second, 10*time.Millisecond, "the reconnect completes the rotation")

	events := e.rotationEvents()
	r.Len(events, 1)
	r.Equal(models.AgentRotationTriggerAgent, events[0].Payload["trigger"])

	r.Eventually(func() bool {
		last, ok := store.last()

		return ok && last.X25519Recipient == newKey
	}, 5*time.Second, 10*time.Millisecond)
}

// TestWSBackendRotatesOnRequest: the server's rotate-key-request makes an
// agent with a writable keys file rotate; the event says an admin asked.
func TestWSBackendRotatesOnRequest(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	e := newEnv(t)

	keys, err := agentcrypto.GenerateAgentKeys()
	r.NoError(err)

	agent, workerUID := e.startAgent(e.mintToken(), &backend.Identity{AgentKeys: *keys}, &keysStore{})
	agentUID := agent.Identity().AgentUID

	r.Eventually(func() bool {
		return e.handler.RequestSealingKeyRotation(ctx, workerUID)
	}, 5*time.Second, 10*time.Millisecond)

	r.Eventually(func() bool {
		return e.agentRow(agentUID).SealingPublicKey != keys.X25519Recipient
	}, 5*time.Second, 10*time.Millisecond)

	events := e.rotationEvents()
	r.Len(events, 1)
	r.Equal(models.AgentRotationTriggerAdmin, events[0].Payload["trigger"])
}

// TestWSBackendRotationNeedsAWritableKeysFile: without a keys file the agent
// does not rotate on its own, and a failed save registers nothing.
func TestWSBackendRotationNeedsAWritableKeysFile(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	e := newEnv(t)

	keys, err := agentcrypto.GenerateAgentKeys()
	r.NoError(err)

	envOnly, _ := e.startAgent(e.mintToken(), &backend.Identity{AgentKeys: *keys}, nil)
	r.False(envOnly.CanRotateKey())
	r.ErrorIs(envOnly.RotateSealingKey(ctx), backend.ErrRotationUnsupported)

	otherKeys, err := agentcrypto.GenerateAgentKeys()
	r.NoError(err)

	store := &keysStore{fail: errDiskFull}
	failing, _ := e.startAgent(e.mintToken(), &backend.Identity{AgentKeys: *otherKeys}, store)
	r.True(failing.CanRotateKey())

	r.ErrorIs(failing.RotateSealingKey(ctx), errDiskFull)
	r.Len(failing.Identity().SealingIdentities, 1, "an identity that is not on disk is dropped")
	r.Equal(otherKeys.X25519Recipient, e.agentRow(failing.Identity().AgentUID).SealingPublicKey)
}

// TestRotatedAgentStillClaimsJobsSealedToItsOldKey: between the rotation and
// the re-wrap the agent still holds the old identity, so it keeps claiming a
// check sealed only to the old key.
func TestRotatedAgentStillClaimsJobsSealedToItsOldKey(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	e := newEnv(t)

	conn, keys, _ := e.enroll(e.mintToken(), "window")

	sealed, err := credentials.SealForRecipients([]string{keys.X25519Recipient}, map[string]any{"password": "s3cret"})
	r.NoError(err)

	check := models.NewCheck(e.org.UID, "old-key-only", "http")
	check.Config = models.JSONMap{"url": "https://acme.example.com"}
	check.Regions = []string{testRegion}
	check.ConfigSealed = &sealed
	r.NoError(e.dbSvc.CreateCheck(ctx, check))

	rotateOnce(t, conn, keys.X25519Identity, newRotationKey(t))

	jobs := roundTrip(t, conn, agentcrypto.ClientFrame{Type: agentcrypto.MsgTypeClaim, ID: "claim-1", MaxJobs: 5})
	r.Len(jobs.Jobs, 1, "the blob is still sealed to the old key only")
	r.Equal(check.UID, jobs.Jobs[0].CheckUID)
}
