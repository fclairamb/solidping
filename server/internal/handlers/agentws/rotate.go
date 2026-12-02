package agentws

import (
	"context"
	"fmt"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/uptrace/bun"

	agentcrypto "github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/audit"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/sealing"
)

// Sealing key rotation, server side (issue #1177 part B).
//
// The agent sends rotate-key with its new public key. The server checks it
// (kind, not weaker, not in use anywhere, no rotation still re-wrapping), then
// answers with two challenges: one sealed to the current key, one to the new
// key. A rotate-key-proof opening both within RotationChallengeTTL proves the
// agent holds both keys; the server then swaps the keys in one transaction
// (current -> previous, history row, event) and starts the re-wrap of every
// blob that lists the old key, on that agent.

// RotationRewrapper re-wraps the blobs an agent's rotation left on its old
// key. Implemented by rewraptask.Server.
type RotationRewrapper interface {
	RewrapAfterRotation(ctx context.Context, orgUID, agentUID, oldFingerprint string) error
}

// SetRotationRewrapper installs the re-wrap started after a rotation. Nil
// (tests, embeddings without worker tasks) skips it: the region's normal
// re-wrap picks the blobs up.
func (h *Handler) SetRotationRewrapper(rewrapper RotationRewrapper) {
	h.rotationRewrap = rewrapper
}

// pendingRotation is a rotate-key the server answered with a challenge.
type pendingRotation struct {
	oldKey     string
	newKey     string
	currentSum string
	newSum     string
	expires    time.Time
}

// rotateErr answers a refused rotation frame.
func rotateErr(ctx context.Context, conn *websocket.Conn, frameID, code, title string) {
	_ = wsjson.Write(ctx, conn, agentcrypto.ServerFrame{
		Type: agentcrypto.MsgTypeError, ID: frameID, Code: code, Title: title,
	})
}

// handleRotateKey checks a rotate-key frame and answers with the challenges,
// an ack (already the current key), or an error. It changes nothing.
func (h *Handler) handleRotateKey(
	ctx context.Context, conn *websocket.Conn, state *connState, frame *agentcrypto.ClientFrame,
) {
	state.rotation = nil

	agent, err := h.dbService.GetAgent(ctx, state.agent.UID)
	if err != nil {
		rotateErr(ctx, conn, frame.ID, "INTERNAL_ERROR", "could not load the agent")

		return
	}

	code, title, err := h.checkRotation(ctx, agent, frame.NewSealingPublicKey)
	if err != nil {
		h.logger.ErrorContext(ctx, "Sealing key rotation check failed", "agent", agent.UID, "error", err)
		rotateErr(ctx, conn, frame.ID, "INTERNAL_ERROR", "could not check the new sealing key")

		return
	}

	switch code {
	case "":
	case rotationAlreadyCurrent:
		_ = wsjson.Write(ctx, conn, agentcrypto.ServerFrame{Type: agentcrypto.MsgTypeAck, ID: frame.ID})

		return
	default:
		h.logger.WarnContext(ctx, "Sealing key rotation refused", "agent", agent.UID, "code", code)
		rotateErr(ctx, conn, frame.ID, code, title)

		return
	}

	currentChallenge, currentSum, err := credentials.NewSealedChallenge(agent.SealingPublicKey)
	if err != nil {
		rotateErr(ctx, conn, frame.ID, "INTERNAL_ERROR", "could not seal the challenge")

		return
	}

	newChallenge, newSum, err := credentials.NewSealedChallenge(frame.NewSealingPublicKey)
	if err != nil {
		rotateErr(ctx, conn, frame.ID, "INTERNAL_ERROR", "could not seal the challenge")

		return
	}

	state.rotation = &pendingRotation{
		oldKey:     agent.SealingPublicKey,
		newKey:     frame.NewSealingPublicKey,
		currentSum: currentSum,
		newSum:     newSum,
		expires:    time.Now().Add(agentcrypto.RotationChallengeTTL),
	}

	_ = wsjson.Write(ctx, conn, agentcrypto.ServerFrame{
		Type: agentcrypto.MsgTypeRotateKeyChallenge, ID: frame.ID,
		CurrentChallenge: currentChallenge, NewChallenge: newChallenge,
	})
}

// rotationAlreadyCurrent is checkRotation's answer for the current key.
const rotationAlreadyCurrent = "current"

// checkRotation returns the refusal code of a new key ("" to go on,
// rotationAlreadyCurrent when it already is the current key), in the order of
// the spec.
func (h *Handler) checkRotation(
	ctx context.Context, agent *models.Agent, newKey string,
) (string, string, error) {
	newStrength, keyErr := credentials.SealingKeyStrength(newKey)
	if keyErr != nil {
		//nolint:nilerr // an invalid key is a refusal answered to the agent, not an error
		return agentcrypto.RotationInvalidKey, "newSealingPublicKey is not an age recipient of a supported kind", nil
	}

	if newKey == agent.SealingPublicKey {
		return rotationAlreadyCurrent, "", nil
	}

	if agent.PreviousSealingPublicKey != nil {
		inUse, inUseErr := db.SealingKeyInUse(ctx, h.dbService.DB(), agent.OrgUID(),
			credentials.RecipientFingerprint(*agent.PreviousSealingPublicKey))
		if inUseErr != nil {
			return "", "", inUseErr
		}

		if inUse {
			return agentcrypto.RotationInProgress,
				"the previous rotation is still re-wrapping sealed secrets: retry once it is done", nil
		}
	}

	if currentStrength, strengthErr := credentials.SealingKeyStrength(agent.SealingPublicKey); strengthErr == nil &&
		newStrength < currentStrength {
		return agentcrypto.RotationWeakerKey, "the new sealing key is weaker than the current one", nil
	}

	duplicate, err := h.rotationKeyTaken(ctx, agent, newKey)
	if err != nil {
		return "", "", err
	}

	if duplicate {
		return agentcrypto.RotationDuplicateKey,
			"the new sealing key is already used by another agent, a region key, or was used by this agent", nil
	}

	return "", "", nil
}

// rotationKeyTaken reports whether a new key is another live agent's key, a
// region key of the org (current or retired), or a key this agent used.
func (h *Handler) rotationKeyTaken(ctx context.Context, agent *models.Agent, newKey string) (bool, error) {
	all, err := h.dbService.ListAllAgents(ctx)
	if err != nil {
		return false, fmt.Errorf("list agents: %w", err)
	}

	for _, other := range all {
		if other.UID == agent.UID || other.Status != models.AgentStatusActive {
			continue
		}

		if other.SealingPublicKey == newKey ||
			(other.PreviousSealingPublicKey != nil && *other.PreviousSealingPublicKey == newKey) {
			return true, nil
		}
	}

	if !agent.IsSystem() {
		known, err := sealing.KnownRegionRecipients(ctx, h.dbService, agent.OrgUID())
		if err != nil {
			return false, err
		}

		for _, key := range known {
			if key == newKey {
				return true, nil
			}
		}
	}

	return db.AgentSealingKeyUsed(ctx, h.dbService.DB(), agent.UID, credentials.RecipientFingerprint(newKey))
}

// handleRotateKeyProof checks the answers to the pending challenge and swaps
// the keys. A wrong or late proof, or a rotation another one overtook,
// answers an error and changes nothing.
func (h *Handler) handleRotateKeyProof(
	ctx context.Context, conn *websocket.Conn, state *connState, frame *agentcrypto.ClientFrame,
) {
	pending := state.rotation
	state.rotation = nil

	if pending == nil || time.Now().After(pending.expires) {
		rotateErr(ctx, conn, frame.ID, agentcrypto.RotationNoChallenge,
			"no pending sealing key challenge (expired or never sent): send rotate-key again")

		return
	}

	// Both checked, whatever the first one's outcome (constant time each).
	currentOK := credentials.ChallengeAnswered(frame.CurrentAnswer, pending.currentSum)
	newOK := credentials.ChallengeAnswered(frame.NewAnswer, pending.newSum)

	if !currentOK || !newOK {
		h.logger.WarnContext(ctx, "Sealing key rotation refused: wrong proof",
			"agent", state.agent.UID, "current_ok", currentOK, "new_ok", newOK)
		rotateErr(ctx, conn, frame.ID, agentcrypto.RotationInvalidProof,
			"the proof does not open both sealing key challenges")

		return
	}

	trigger := models.AgentRotationTriggerAgent
	if state.rotationRequested {
		trigger = models.AgentRotationTriggerAdmin
	}

	rotated, err := h.commitRotation(ctx, state.agent, pending, trigger)
	if err != nil {
		h.logger.ErrorContext(ctx, "Sealing key rotation failed", "agent", state.agent.UID, "error", err)
		rotateErr(ctx, conn, frame.ID, "INTERNAL_ERROR", "could not store the new sealing key")

		return
	}

	if !rotated {
		rotateErr(ctx, conn, frame.ID, agentcrypto.RotationConflict,
			"the sealing key changed meanwhile: send rotate-key again")

		return
	}

	state.rotationRequested = false
	state.agent.SealingPublicKey = pending.newKey
	oldKey := pending.oldKey
	state.agent.PreviousSealingPublicKey = &oldKey

	_ = wsjson.Write(ctx, conn, agentcrypto.ServerFrame{Type: agentcrypto.MsgTypeAck, ID: frame.ID})

	h.logger.InfoContext(ctx, "Agent sealing key rotated", "agent", state.agent.UID, "trigger", trigger,
		"old_fingerprint", credentials.RecipientFingerprint(pending.oldKey),
		"new_fingerprint", credentials.RecipientFingerprint(pending.newKey))

	h.startRotationRewrap(ctx, state.agent, credentials.RecipientFingerprint(pending.oldKey))
}

// commitRotation swaps the keys, records the history and writes the event,
// in one transaction. It reports false when the current key changed meanwhile.
func (h *Handler) commitRotation(
	ctx context.Context, agent *models.Agent, pending *pendingRotation, trigger string,
) (bool, error) {
	rotated := false

	err := h.dbService.DB().RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		now := time.Now().UTC()

		ok, err := db.RotateAgentSealingKey(ctx, tx, agent.UID, pending.oldKey, pending.newKey, now)
		if err != nil || !ok {
			return err
		}

		rotated = true

		if agent.IsSystem() || agent.OrgUID() == "" {
			return nil
		}

		event := audit.NewEvent(ctx, agent.OrgUID(), models.EventTypeAgentSealingKeyRotated,
			audit.Target{Type: auditTargetAgent, UID: agent.UID, Name: agent.Name},
			models.JSONMap{
				models.AgentEventPayloadRegion:         agent.Region,
				models.AgentEventPayloadOldFingerprint: credentials.RecipientFingerprint(pending.oldKey),
				models.AgentEventPayloadNewFingerprint: credentials.RecipientFingerprint(pending.newKey),
				models.AgentEventPayloadTrigger:        trigger,
			})

		if _, err := tx.NewInsert().Model(event).Exec(ctx); err != nil {
			return fmt.Errorf("record sealing key rotation event: %w", err)
		}

		return nil
	})
	if err != nil {
		return false, err
	}

	return rotated, nil
}

// startRotationRewrap starts the re-wrap of the blobs listing the old key, on
// the rotating agent. Detached and best effort: the hourly sweep and the
// region's re-wrap action cover a failure.
func (h *Handler) startRotationRewrap(ctx context.Context, agent *models.Agent, oldFingerprint string) {
	if h.rotationRewrap == nil || agent.IsSystem() || agent.OrgUID() == "" {
		return
	}

	h.eventsWG.Add(1)

	go func() {
		defer h.eventsWG.Done()

		rewrapCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), rotationRewrapTimeout)
		defer cancel()

		if err := h.rotationRewrap.RewrapAfterRotation(rewrapCtx, agent.OrgUID(), agent.UID, oldFingerprint); err != nil {
			h.logger.WarnContext(rewrapCtx, "Could not start the re-wrap after a sealing key rotation",
				"agent", agent.UID, "error", err)
		}
	}()
}

// rotationRewrapTimeout bounds the creation of the re-wrap tasks of a rotation.
const rotationRewrapTimeout = time.Minute

// sealingFingerprintsOf is the sealing key part of the identity hello.
func sealingFingerprintsOf(agent *models.Agent) *agentcrypto.SealingFingerprints {
	if agent.SealingPublicKey == "" {
		return nil
	}

	fps := &agentcrypto.SealingFingerprints{Current: credentials.RecipientFingerprint(agent.SealingPublicKey)}
	if agent.PreviousSealingPublicKey != nil {
		fps.Previous = credentials.RecipientFingerprint(*agent.PreviousSealingPublicKey)
	}

	return fps
}

// RequestSealingKeyRotation asks the agent behind workerUID to rotate its
// sealing key. It reports false when this replica holds no live connection
// for it.
func (h *Handler) RequestSealingKeyRotation(ctx context.Context, workerUID string) bool {
	if h.conns.send(workerUID, &agentcrypto.ServerFrame{Type: agentcrypto.MsgTypeRotateKeyRequest}) {
		return true
	}

	h.logger.DebugContext(ctx, "no live agent connection for a sealing key rotation request", "worker_uid", workerUID)

	return false
}
