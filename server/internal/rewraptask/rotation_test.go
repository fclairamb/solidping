package rewraptask_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/rewraptask"
)

// Re-wrap after an agent's sealing key rotation (issue #1177 part B).

// rotated is an agent after a rotation: its new identity, and the old one it
// keeps until its blobs are re-wrapped.
type rotated struct {
	agent       *models.Agent
	newIdentity string
	newKey      string
	oldIdentity string
	oldKey      string
}

// rotate registers a new sealing key for the agent, as the agentws handler
// does once the agent proved it holds both keys.
func (h *harness) rotate(e enrolled) rotated {
	h.t.Helper()

	r := require.New(h.t)
	ctx := h.t.Context()

	identity, recipient, err := credentials.GenerateSealingKeypair()
	r.NoError(err)

	ok, err := db.RotateAgentSealingKey(ctx, h.db.DB(), e.agent.UID, e.keys.X25519Recipient, recipient, time.Now())
	r.NoError(err)
	r.True(ok)

	agent, err := h.db.GetAgent(ctx, e.agent.UID)
	r.NoError(err)
	r.Equal(recipient, agent.SealingPublicKey)
	r.NotNil(agent.PreviousSealingPublicKey)

	return rotated{
		agent: agent, newIdentity: identity, newKey: recipient,
		oldIdentity: e.keys.X25519Identity, oldKey: e.keys.X25519Recipient,
	}
}

func (h *harness) previousKey(agentUID string) *string {
	h.t.Helper()

	agent, err := h.db.GetAgent(h.t.Context(), agentUID)
	require.NoError(h.t, err)

	return agent.PreviousSealingPublicKey
}

// TestRotation_SingleAgentRegion: the only agent of the region re-wraps its
// blob from its old key to its new one; the blob is stored without the
// unconfirmed mark (it is sealed to that agent alone), and its previous key is
// cleared.
func TestRotation_SingleAgentRegion(t *testing.T) {
	t.Parallel()

	runSingleAgentRotation(t, newHarness(t))
}

func runSingleAgentRotation(t *testing.T, h *harness) {
	t.Helper()

	r := require.New(t)
	ctx := t.Context()

	only := h.enroll("only", true)
	check := h.sealedCheck("acme-api", map[string]any{"password": "s3cret"}, only.keys.X25519Recipient)
	rot := h.rotate(only)

	r.NoError(h.srv.RewrapAfterRotation(ctx, h.org.UID, only.agent.UID,
		credentials.RecipientFingerprint(rot.oldKey)))

	claim := h.claim(rot.agent)
	r.NotNil(claim, "the rotating agent gets the re-wrap")
	r.NotEmpty(answer(t, claim, rot.oldIdentity), "the challenge is sealed to the old key it still holds")

	h.run(claim, rot.agent, rot.newIdentity, rot.oldIdentity)
	r.Equal(models.WorkerTaskStatusDone, h.task(claim.UID).Status)

	stored := h.reload(check)
	r.False(credentials.IsSealedUnconfirmed(*stored.ConfigSealed), "no second agent is needed")
	r.False(needsReseal(t, h, check, rot.newKey))
	r.Equal(*stored.ConfigSealed, h.jobSealed(check))

	secrets, err := credentials.UnsealWithIdentity(rot.newIdentity, *stored.ConfigSealed)
	r.NoError(err)
	r.Equal("s3cret", secrets["password"])

	_, err = credentials.UnsealWithIdentity(rot.oldIdentity, *stored.ConfigSealed)
	r.Error(err, "the old key no longer opens it")

	final := status(t, h, check)
	r.Equal("done", final.Status)
	r.Empty(final.ErrorCode)

	r.Nil(h.previousKey(only.agent.UID), "no blob lists the old key: previous cleared")
}

// TestRotation_TwoAgentRegion: the blob lists the rotating agent's old key
// and another agent's key. The re-wrap goes to the rotating agent (not the
// other holder) and is confirmed by the other agent, then previous clears.
func TestRotation_TwoAgentRegion(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	h := newHarness(t)
	ctx := t.Context()

	rotating := h.enroll("rotating", true)
	peer := h.enroll("peer", true)
	check := h.sealedCheck("acme-api", map[string]any{"password": "s3cret"},
		rotating.keys.X25519Recipient, peer.keys.X25519Recipient)

	// The peer was seen last: Start alone would pick it.
	later := time.Now().UTC().Add(time.Second)
	r.NoError(h.db.UpdateAgentLastSeen(ctx, peer.agent.UID, later))

	rot := h.rotate(rotating)

	r.NoError(h.srv.RewrapAfterRotation(ctx, h.org.UID, rotating.agent.UID,
		credentials.RecipientFingerprint(rot.oldKey)))

	r.Nil(h.claim(peer.agent), "the re-wrap of a rotation targets the rotating agent")

	claim := h.claim(rot.agent)
	r.NotNil(claim)
	h.run(claim, rot.agent, rot.newIdentity, rot.oldIdentity)

	r.NotNil(h.previousKey(rotating.agent.UID), "nothing stored before the confirmation")

	_, body := h.confirm(peer.agent, peer.keys.X25519Identity)
	r.NotContains(string(body), "errorCode")

	stored := h.reload(check)
	r.False(credentials.IsSealedUnconfirmed(*stored.ConfigSealed))
	r.False(needsReseal(t, h, check, rot.newKey, peer.keys.X25519Recipient))
	r.Nil(h.previousKey(rotating.agent.UID), "previous cleared once the blob is re-wrapped")
}

// TestRotation_StartForAgentOnlyThatAgent: a check the targeted agent cannot
// open is refused, never sent to another holder.
func TestRotation_StartForAgentOnlyThatAgent(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	h := newHarness(t)

	first := h.enroll("first", true)
	second := h.enroll("second", true)
	check := h.sealedCheck("acme-api", map[string]any{"password": "s3cret"}, second.keys.X25519Recipient)

	outcomes, err := h.srv.StartForAgent(t.Context(), h.org.UID, first.agent.UID, []*models.Check{check})
	r.NoError(err)
	r.Len(outcomes, 1)
	r.Equal(rewraptask.CodeNoOnlineRecipient, outcomes[0].ErrorCode)
	r.Nil(h.claim(second.agent))
}

// TestRotation_ClearUnusedPreviousKeys is the hourly sweep: a previous key
// no blob lists is cleared, one still listed is kept.
func TestRotation_ClearUnusedPreviousKeys(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	h := newHarness(t)
	ctx := t.Context()

	listed := h.enroll("listed", true)
	h.sealedCheck("acme-api", map[string]any{"password": "s3cret"}, listed.keys.X25519Recipient)
	unlisted := h.enroll("unlisted", true)

	h.rotate(listed)
	h.rotate(unlisted)

	cleared, err := db.ClearUnusedPreviousSealingKeys(ctx, h.db.DB(), "")
	r.NoError(err)
	r.Equal([]string{unlisted.agent.UID}, cleared)
	r.NotNil(h.previousKey(listed.agent.UID))
	r.Nil(h.previousKey(unlisted.agent.UID))

	used, err := db.AgentSealingKeyUsed(ctx, h.db.DB(), listed.agent.UID,
		credentials.RecipientFingerprint(listed.keys.X25519Recipient))
	r.NoError(err)
	r.True(used, "the history keeps the replaced key")
}
