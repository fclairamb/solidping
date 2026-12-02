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
		_ = wsjson.Write(ctx, conn, agentcrypto.ServerFrame{
			Type: agentcrypto.MsgTypeAck, ID: frame.ID, SealingFingerprints: sealingFingerprintsOf(agent),
		})

		return
	default:
		h.logger.WarnContext(ctx, "Sealing key rotation refused", "agent", agent.UID, "code", code)
		rotateErr(ctx, conn, frame.ID, code, title)

		return
	}

	// An agent with no current key (out of sync, or waiting for its
	// region's switch) proves its next key, or the new one only.
	proveKey := agent.SealingPublicKey
	if proveKey == "" {
		proveKey = agent.NextSealingKey()
	}

	if proveKey == "" {
		proveKey = frame.NewSealingPublicKey
	}

	currentChallenge, currentSum, err := credentials.NewSealedChallenge(proveKey)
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
		expires:    time.Now().Add(h.rotationTTL),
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
	newStrength, keyErr := h.keyStrength(newKey)
	if keyErr != nil {
		//nolint:nilerr // an invalid key is a refusal answered to the agent, not an error
		return agentcrypto.RotationInvalidKey, "newSealingPublicKey is not an age recipient of a supported kind", nil
	}

	if newKey == agent.SealingPublicKey || newKey == agent.NextSealingKey() {
		return rotationAlreadyCurrent, "", nil
	}

	// Only a hybrid key may be registered now (issue #1177 part C).
	if credentials.ValidateHybridRecipient(newKey) != nil {
		//nolint:nilerr // a classic key is a refusal answered to the agent, not an error
		return agentcrypto.RotationWeakerKey,
			"the new sealing key must be a hybrid (post-quantum, age1pq1…) key", nil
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

	if currentStrength, strengthErr := h.keyStrength(agent.SealingPublicKey); strengthErr == nil &&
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

		if other.SealingPublicKey == newKey || other.NextSealingKey() == newKey ||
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

	trigger := rotationTrigger(state, pending)

	mode, err := h.rotationMode(ctx, state.agent, pending)
	if err != nil {
		h.logger.ErrorContext(ctx, "Sealing key rotation failed", "agent", state.agent.UID, "error", err)
		rotateErr(ctx, conn, frame.ID, "INTERNAL_ERROR", "could not store the new sealing key")

		return
	}

	rotated, err := h.commitRotation(ctx, state.agent, pending, trigger, mode)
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
	applyRotation(state.agent, pending, mode)

	_ = wsjson.Write(ctx, conn, agentcrypto.ServerFrame{
		Type: agentcrypto.MsgTypeAck, ID: frame.ID, SealingFingerprints: sealingFingerprintsOf(state.agent),
	})

	h.logger.InfoContext(ctx, "Agent sealing key rotated", "agent", state.agent.UID, "trigger", trigger,
		"mode", mode, "old_fingerprint", fingerprintOf(pending.oldKey),
		"new_fingerprint", credentials.RecipientFingerprint(pending.newKey))

	switch mode {
	case rotationToNext:
		// The key waits for the region's switch, which this may trigger.
		h.evaluateRegion(ctx, state.agent)
	case rotationAdopt:
		// A late agent: a re-wrap adds its key to the region's blobs.
		h.rewrapRegion(ctx, state.agent)
	default:
		h.startRotationRewrap(ctx, state.agent, credentials.RecipientFingerprint(pending.oldKey))
		h.evaluateRegion(ctx, state.agent)
	}
}

// rotationTrigger is what started a rotation: the conversion of a classic
// key to a hybrid one (part C), an admin request, or the agent itself.
func rotationTrigger(state *connState, pending *pendingRotation) string {
	if models.IsClassicSealingKey(pending.oldKey) && models.IsHybridSealingKey(pending.newKey) {
		return models.AgentRotationTriggerConversion
	}

	if state.rotationRequested {
		return models.AgentRotationTriggerAdmin
	}

	return models.AgentRotationTriggerAgent
}

// applyRotation mirrors a committed rotation on the connection's agent.
func applyRotation(agent *models.Agent, pending *pendingRotation, mode string) {
	switch mode {
	case rotationToNext:
		newKey := pending.newKey
		agent.NextSealingPublicKey = &newKey
	case rotationAdopt:
		agent.SealingPublicKey = pending.newKey
		agent.NextSealingPublicKey = nil
	default:
		agent.SealingPublicKey = pending.newKey
		oldKey := pending.oldKey
		agent.PreviousSealingPublicKey = &oldKey
	}
}

// Rotation modes (issue #1177 part C).
const (
	// rotationSwap: current -> previous, new -> current (part B).
	rotationSwap = "swap"
	// rotationToNext: the new hybrid key waits in next for a classic
	// per-agent region's switch.
	rotationToNext = "next"
	// rotationAdopt: the agent has no current key (out of sync after a
	// switch): the new key becomes current at once.
	rotationAdopt = "adopt"
)

// rotationMode picks how a rotation stores the new key.
func (h *Handler) rotationMode(ctx context.Context, agent *models.Agent, pending *pendingRotation) (string, error) {
	// pending.oldKey is the current key as the rotation found it in the
	// database: the connection's copy of the agent may predate a switch.
	if pending.oldKey == "" {
		return rotationAdopt, nil
	}

	if agent.IsSystem() || agent.OrgUID() == "" || !models.IsClassicSealingKey(pending.oldKey) ||
		!models.IsHybridSealingKey(pending.newKey) {
		return rotationSwap, nil
	}

	classic, err := sealing.IsClassicPerAgentRegion(ctx, h.dbService, agent.OrgUID(), agent.Region)
	if err != nil {
		return "", err
	}

	if classic {
		return rotationToNext, nil
	}

	return rotationSwap, nil
}

// fingerprintOf is the fingerprint of a key, "" for none.
func fingerprintOf(recipient string) string {
	if recipient == "" {
		return ""
	}

	return credentials.RecipientFingerprint(recipient)
}

// commitRotation swaps the keys, records the history and writes the event,
// in one transaction. It reports false when the current key changed meanwhile.
func (h *Handler) commitRotation(
	ctx context.Context, agent *models.Agent, pending *pendingRotation, trigger, mode string,
) (bool, error) {
	rotated := false

	err := h.dbService.DB().RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		now := time.Now().UTC()

		var (
			ok  bool
			err error
		)

		switch mode {
		case rotationToNext:
			ok, err = db.SetAgentNextSealingKey(ctx, tx, agent.UID, pending.oldKey, pending.newKey, now)
		case rotationAdopt:
			ok, err = db.AdoptAgentSealingKey(ctx, tx, agent.UID, pending.newKey, now)
		default:
			ok, err = db.RotateAgentSealingKey(ctx, tx, agent.UID, pending.oldKey, pending.newKey, now)
		}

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
				models.AgentEventPayloadOldFingerprint: fingerprintOf(pending.oldKey),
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
	if agent.SealingPublicKey == "" && agent.NextSealingKey() == "" && agent.PreviousSealingPublicKey == nil {
		return nil
	}

	fps := &agentcrypto.SealingFingerprints{
		Current: fingerprintOf(agent.SealingPublicKey),
		Next:    fingerprintOf(agent.NextSealingKey()),
	}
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
