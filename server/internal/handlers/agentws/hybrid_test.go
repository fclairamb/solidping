package agentws_test

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket/wsjson"
	"github.com/stretchr/testify/require"

	agentcrypto "github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/checkworker/backend"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/agentws"
	"github.com/fclairamb/solidping/server/internal/sealingswitch"
)

// Hybrid (post-quantum) sealing keys over the agent socket (issue #1177
// part C).

// lazySwitch is the region switcher installed before the env's database
// exists: the switch service is set once newEnv returned.
type lazySwitch struct {
	svc     atomic.Pointer[sealingswitch.Service]
	mu      sync.Mutex
	rewraps []string
}

func (l *lazySwitch) EvaluateRegion(ctx context.Context, orgUID, region string) error {
	if svc := l.svc.Load(); svc != nil {
		return svc.EvaluateRegion(ctx, orgUID, region)
	}

	return nil
}

func (l *lazySwitch) RewrapRegion(_ context.Context, _, region string) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.rewraps = append(l.rewraps, region)

	return nil
}

func (l *lazySwitch) regionRewraps() []string {
	l.mu.Lock()
	defer l.mu.Unlock()

	return append([]string(nil), l.rewraps...)
}

func newHybridEnv(t *testing.T) (*env, *lazySwitch) {
	t.Helper()

	switcher := &lazySwitch{}
	e := newEnvConfigured(t, nil, func(h *agentws.Handler) { h.SetRegionSwitcher(switcher) })
	switcher.svc.Store(sealingswitch.New(e.dbSvc, nil, nil, ""))

	return e, switcher
}

// addClassicAgent inserts an active agent of the test region holding a
// classic key, enrolled before hybrid keys existed.
func (e *env) addClassicAgent(name string) (*models.Agent, string) {
	e.t.Helper()

	identity, recipient, err := credentials.GenerateClassicKeypairForLegacyServer()
	require.NoError(e.t, err)

	agent := models.NewAgent(e.org.UID, testRegion, name, "ed-"+name, recipient, "fp-"+name)
	_, err = e.dbSvc.DB().NewInsert().Model(agent).Exec(e.t.Context())
	require.NoError(e.t, err)

	return agent, identity
}

// TestEnrollRefusesAClassicKey: an old binary sending a classic key is
// refused with SEALING_KEY_CLASSIC naming the version to install; a
// malformed key is refused too.
func TestEnrollRefusesAClassicKey(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	e := newEnv(t)

	_, classic, err := credentials.GenerateClassicKeypairForLegacyServer()
	r.NoError(err)

	answer := e.sendEnroll(e.mintToken(), classic)
	r.Equal(agentcrypto.MsgTypeError, answer.Type)
	r.Equal(agentcrypto.SealingKeyClassicCode, answer.Code)
	r.Contains(answer.Title, agentcrypto.MinAgentVersion)

	agents, err := e.dbSvc.ListAgents(t.Context(), e.org.UID)
	r.NoError(err)
	r.Empty(agents, "nothing was enrolled")

	_, hybrid, err := credentials.GenerateSealingKeypair()
	r.NoError(err)
	r.Equal(agentcrypto.MsgTypeEnrolled, e.sendEnroll(e.mintToken(), hybrid).Type)
}

// TestHelloCarriesSealingKinds: the enrollment hello lists both kinds.
func TestHelloCarriesSealingKinds(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	e := newEnv(t)

	headers := http.Header{}
	headers.Set("Authorization", "Bearer "+e.mintToken())

	conn, _, err := e.dial(headers)
	r.NoError(err)

	t.Cleanup(func() { _ = conn.CloseNow() })

	var hello agentcrypto.ServerFrame
	r.NoError(wsjson.Read(t.Context(), conn, &hello))
	r.Equal([]string{"x25519", agentcrypto.SealingKindHybrid}, hello.SealingKinds)
}

// TestNewAgentInAClassicRegionWaits: a new agent enrolls with a hybrid key
// in a region still sealed to classic keys: the key waits as next, the
// window opens, the hello reports it as next and the agent does not send
// rotate-key for it again.
func TestNewAgentInAClassicRegionWaits(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	e, _ := newHybridEnv(t)

	e.addClassicAgent("old")

	keys, err := agentcrypto.GenerateAgentKeys()
	r.NoError(err)

	store := &keysStore{}
	agent, _ := e.startAgent(e.mintToken(), &backend.Identity{AgentKeys: *keys}, store)
	uid := agent.Identity().AgentUID

	row := e.agentRow(uid)
	r.Empty(row.SealingPublicKey)
	r.NotNil(row.NextSealingPublicKey)
	r.Equal(keys.X25519Recipient, *row.NextSealingPublicKey)

	agent.Close()

	saved := agent.Identity()
	again, _ := e.startAgent("", &saved, store)

	// No rotate-key loop: the key stays next, nothing is recorded.
	time.Sleep(200 * time.Millisecond)
	r.Empty(e.rotationEvents())
	r.Equal(keys.X25519Recipient, *e.agentRow(uid).NextSealingPublicKey)
	r.Len(again.UnsealIdentities(), 1)
}

// TestClassicAgentConvertsAndTheRegionSwitches: an agent holding only a
// classic key, with a writable keys file, rotates to a hybrid key at
// connect (trigger conversion). The region still has another classic agent,
// so the key waits as next; once that agent is revoked the region switches.
func TestClassicAgentConvertsAndTheRegionSwitches(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	e, switcher := newHybridEnv(t)

	// Enroll, then turn the agent into one enrolled with a classic key.
	keys, err := agentcrypto.GenerateAgentKeys()
	r.NoError(err)

	store := &keysStore{}
	agent, _ := e.startAgent(e.mintToken(), &backend.Identity{AgentKeys: *keys}, store)
	uid := agent.Identity().AgentUID
	agent.Close()

	classicIdentity, classicRecipient, err := credentials.GenerateClassicKeypairForLegacyServer()
	r.NoError(err)

	_, err = e.dbSvc.DB().NewUpdate().Model((*models.Agent)(nil)).
		Set("sealing_public_key = ?", classicRecipient).Where("uid = ?", uid).Exec(ctx)
	r.NoError(err)

	other, _ := e.addClassicAgent("read-only")

	classicKeys := agent.Identity()
	classicKeys.X25519Identity = classicIdentity
	classicKeys.X25519Recipient = classicRecipient
	classicKeys.SealingIdentities = []string{classicIdentity}

	converted, _ := e.startAgent("", &classicKeys, store)

	r.Eventually(func() bool {
		row := e.agentRow(uid)

		return row.NextSealingPublicKey != nil && models.IsHybridSealingKey(*row.NextSealingPublicKey)
	}, 5*time.Second, 10*time.Millisecond, "the agent registered a hybrid key")

	row := e.agentRow(uid)
	r.Equal(classicRecipient, row.SealingPublicKey, "the classic key stays current until the switch")

	events := e.rotationEvents()
	r.Len(events, 1)
	r.Equal(models.AgentRotationTriggerConversion, events[0].Payload[models.AgentEventPayloadTrigger])

	r.Eventually(func() bool {
		last, _ := store.last()

		return len(last.SealingIdentities) == 2 && last.X25519Recipient == classicRecipient
	}, 5*time.Second, 10*time.Millisecond, "the agent keeps its classic identity, saved next to the hybrid one")

	// The other agent leaves: every remaining agent holds a hybrid key.
	r.NoError(e.dbSvc.RevokeAgent(ctx, e.org.UID, other.UID))
	r.NoError(switcher.EvaluateRegion(ctx, e.org.UID, testRegion))

	row = e.agentRow(uid)
	r.True(models.IsHybridSealingKey(row.SealingPublicKey))
	r.NotNil(row.PreviousSealingPublicKey)
	r.Equal(classicRecipient, *row.PreviousSealingPublicKey)
	r.Len(converted.UnsealIdentities(), 2)
}

// TestReadOnlyClassicAgentDoesNotRotate: without a keys file the agent
// cannot convert: nothing is registered.
func TestReadOnlyClassicAgentDoesNotRotate(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	e, _ := newHybridEnv(t)

	keys, err := agentcrypto.GenerateAgentKeys()
	r.NoError(err)

	agent, _ := e.startAgent(e.mintToken(), &backend.Identity{AgentKeys: *keys}, nil)
	uid := agent.Identity().AgentUID
	agent.Close()

	classicIdentity, classicRecipient, err := credentials.GenerateClassicKeypairForLegacyServer()
	r.NoError(err)

	_, err = e.dbSvc.DB().NewUpdate().Model((*models.Agent)(nil)).
		Set("sealing_public_key = ?", classicRecipient).Where("uid = ?", uid).Exec(ctx)
	r.NoError(err)

	readOnly := agent.Identity()
	readOnly.X25519Identity = classicIdentity
	readOnly.X25519Recipient = classicRecipient
	readOnly.SealingIdentities = []string{classicIdentity}

	e.startAgent("", &readOnly, nil)

	time.Sleep(200 * time.Millisecond)
	r.Empty(e.rotationEvents())
	r.True(e.agentRow(uid).SealingKeyUpdateNeeded())
}

// TestOutOfSyncAgentAdoptsItsHybridKey: an agent left without a key by the
// switch registers a hybrid key: it becomes current at once and the region's
// blobs are re-wrapped to include it.
func TestOutOfSyncAgentAdoptsItsHybridKey(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	e, switcher := newHybridEnv(t)

	conn, _, enrolled := e.enroll(e.mintToken(), "late")

	_, err := e.dbSvc.DB().NewUpdate().Model((*models.Agent)(nil)).
		Set("previous_sealing_public_key = sealing_public_key").
		Set("sealing_public_key = ''").
		Where("uid = ?", enrolled.AgentUID).Exec(ctx)
	r.NoError(err)

	next := newRotationKey(t)
	rotateOnce(t, conn, next.identity, next)

	r.Equal(next.recipient, e.agentRow(enrolled.AgentUID).SealingPublicKey)
	r.Eventually(func() bool {
		return len(switcher.regionRewraps()) == 1
	}, 5*time.Second, 10*time.Millisecond, "a re-wrap adds the late agent's key")
	r.True(strings.HasPrefix(switcher.regionRewraps()[0], "@"))
}
