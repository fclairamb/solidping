package backend

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
)

// Sealing key rotation, agent side (issue #1177 part B).
//
// A rotation generates a new sealing identity, SAVES the keys file holding
// both identities, and only then sends rotate-key: an agent that crashes at
// any point restarts with the new identity on disk, sees on the identity hello
// that the server still seals to the old one, and sends rotate-key again. The
// server answers with two challenges (one sealed to each key); the agent
// answers both and waits for the ack. The old identity stays: the re-wrap of
// the blobs that list it opens them with it. It is dropped at a later connect,
// once the hello no longer names it.

var (
	// ErrRotationUnsupported is a rotation the agent cannot run: its identity
	// comes from SP_AGENT_KEYS (no keys file to save the new identity to), or
	// its server does not know rotations.
	ErrRotationUnsupported = errors.New("this agent cannot rotate its sealing key: " +
		"its identity is not saved to a writable keys file, use `solidping agent keys rotate`")
	// ErrRotationUnexpectedFrame is an answer to rotate-key that is neither an
	// ack nor a challenge.
	ErrRotationUnexpectedFrame = errors.New("unexpected answer to a sealing key rotation")
)

// rotation is the WSBackend's rotation state.
type rotation struct {
	// saver writes the keys file (nil: the agent cannot rotate on its own).
	saver func(*Identity) error
	// mu runs one rotation (or post-connect sync) at a time.
	mu sync.Mutex
}

// WithKeysSaver gives the backend the function that saves the identity to the
// keys file. With it, the agent reports agents.RotateKeyCapability and runs a
// rotation when the server asks for one.
func WithKeysSaver(saver func(*Identity) error) Option {
	return func(b *WSBackend) { b.rotation.saver = saver }
}

// CanRotateKey reports whether the agent can rotate its sealing key itself.
func (b *WSBackend) CanRotateKey() bool {
	return b.rotation.saver != nil
}

// serverSealing returns the sealing fingerprints the server announced on the
// connection's identity hello (nil from an older server).
func (b *WSBackend) serverSealing() *agents.SealingFingerprints {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.sealingFingerprints == nil {
		return nil
	}

	fps := *b.sealingFingerprints

	return &fps
}

// RotateSealingKey generates a new sealing identity, saves it next to the
// current one, and registers it with the server. A rotation already pending
// (the newest identity is not the server's current key) is completed instead
// of starting another.
func (b *WSBackend) RotateSealingKey(ctx context.Context) error {
	if b.rotation.saver == nil {
		return ErrRotationUnsupported
	}

	b.rotation.mu.Lock()
	defer b.rotation.mu.Unlock()

	fps := b.serverSealing()
	if fps == nil {
		return ErrRotationUnsupported
	}

	b.mu.Lock()
	newest, err := b.identity.NewestSealingRecipient()
	b.mu.Unlock()

	if err != nil {
		return err
	}

	if credentials.RecipientFingerprint(newest) == fps.Current {
		if err := b.addSealingIdentity(); err != nil {
			return err
		}
	}

	return b.registerNewestKey(ctx)
}

// addSealingIdentity generates a new sealing identity and saves the keys file.
// A failed save drops it again: never register a key that is not on disk.
func (b *WSBackend) addSealingIdentity() error {
	b.mu.Lock()

	if _, err := b.identity.AddSealingIdentity(); err != nil {
		b.mu.Unlock()

		return err
	}

	saved := *b.identity
	b.mu.Unlock()

	if err := b.rotation.saver(&saved); err != nil {
		b.mu.Lock()
		b.identity.SealingIdentities = b.identity.SealingIdentities[1:]
		b.mu.Unlock()

		return fmt.Errorf("save the new sealing identity: %w", err)
	}

	return nil
}

// registerNewestKey sends rotate-key for the newest sealing identity, answers
// the challenge and records the ack. The caller holds rotation.mu.
func (b *WSBackend) registerNewestKey(ctx context.Context) error {
	b.mu.Lock()
	identities := b.identity.SealingIdentityList()
	newest, err := b.identity.NewestSealingRecipient()
	b.mu.Unlock()

	if err != nil {
		return err
	}

	resp, err := b.request(ctx, &agents.ClientFrame{Type: agents.MsgTypeRotateKey, NewSealingPublicKey: newest})
	if err != nil {
		return fmt.Errorf("rotate-key: %w", err)
	}

	previous := ""
	if fps := b.serverSealing(); fps != nil {
		previous = fps.Current
	}

	switch resp.Type {
	case agents.MsgTypeAck:
		// Already the current (or next) key: a retry after a crash.
		if resp.SealingFingerprints != nil {
			b.adoptServerSealing(ctx, resp.SealingFingerprints)
		} else {
			b.confirmSealingKey(ctx, credentials.RecipientFingerprint(newest), "")
		}

		return nil
	case agents.MsgTypeRotateKeyChallenge:
	default:
		return fmt.Errorf("%w: %q", ErrRotationUnexpectedFrame, resp.Type)
	}

	currentAnswer, err := credentials.OpenSealedChallenge(resp.CurrentChallenge, identities...)
	if err != nil {
		return fmt.Errorf("open the challenge of the current key: %w", err)
	}

	newAnswer, err := credentials.OpenSealedChallenge(resp.NewChallenge, identities[0])
	if err != nil {
		return fmt.Errorf("open the challenge of the new key: %w", err)
	}

	ack, err := b.request(ctx, &agents.ClientFrame{
		Type: agents.MsgTypeRotateKeyProof, CurrentAnswer: currentAnswer, NewAnswer: newAnswer,
	})
	if err != nil {
		return fmt.Errorf("rotate-key-proof: %w", err)
	}

	if ack.Type != agents.MsgTypeAck {
		return fmt.Errorf("%w: %q", ErrRotationUnexpectedFrame, ack.Type)
	}

	// A newer server says where the key went: current, or next while the
	// agent's region still seals to classic keys (issue #1177 part C).
	if ack.SealingFingerprints != nil {
		b.adoptServerSealing(ctx, ack.SealingFingerprints)
	} else {
		b.confirmSealingKey(ctx, credentials.RecipientFingerprint(newest), previous)
	}

	b.logger.InfoContext(ctx, "Agent sealing key rotated",
		"recipientFingerprint", credentials.RecipientFingerprint(newest), "previousFingerprint", previous)

	return nil
}

// confirmSealingKey records that the server now seals to the key of
// fingerprint current, points the classic fields at it and saves the keys
// file. previous, when set, is the server's previous key.
func (b *WSBackend) confirmSealingKey(ctx context.Context, current, previous string) {
	b.mu.Lock()

	fps := agents.SealingFingerprints{Current: current, Previous: previous}
	if previous == "" && b.sealingFingerprints != nil && b.sealingFingerprints.Current != current {
		fps.Previous = b.sealingFingerprints.Current
	} else if previous == "" && b.sealingFingerprints != nil {
		fps.Previous = b.sealingFingerprints.Previous
	}

	b.sealingFingerprints = &fps
	changed := b.identity.SetServerSealingKey(current)
	saved := *b.identity
	b.mu.Unlock()

	if changed {
		b.saveKeys(ctx, &saved)
	}
}

// saveKeys saves the keys file when the agent has one (best effort: the next
// connect applies the same change again).
func (b *WSBackend) saveKeys(ctx context.Context, identity *Identity) {
	if b.rotation.saver == nil {
		return
	}

	if err := b.rotation.saver(identity); err != nil {
		b.logger.WarnContext(ctx, "Could not save the agent keys file", "error", err)
	}
}

// syncSealingKey runs after every connection whose identity hello carries the
// server's sealing fingerprints: it completes a pending rotation (the newest
// identity is not the server's current key), or drops the identities the
// server no longer names.
func (b *WSBackend) syncSealingKey(ctx context.Context) {
	b.rotation.mu.Lock()
	defer b.rotation.mu.Unlock()

	fps := b.serverSealing()
	if fps == nil || (fps.Current == "" && fps.Next == "") {
		return
	}

	b.mu.Lock()
	newest, err := b.identity.NewestSealingRecipient()
	b.mu.Unlock()

	if err != nil {
		return
	}

	newestFP := credentials.RecipientFingerprint(newest)

	// A key the server keeps as next waits for the region's switch: never
	// send rotate-key for it again (issue #1177 part C).
	if newestFP != fps.Current && newestFP != fps.Next {
		if err := b.registerNewestKey(ctx); err != nil {
			b.logger.WarnContext(ctx, "Could not register the agent's new sealing key", "error", err)
		}

		return
	}

	b.mu.Lock()
	dropped := b.identity.KeepSealingIdentities(fps.Current, fps.Previous, fps.Next)
	pointed := fps.Current != "" && b.identity.SetServerSealingKey(fps.Current)
	saved := *b.identity
	b.mu.Unlock()

	if dropped {
		b.logger.InfoContext(ctx, "Agent dropped a sealing identity its server no longer uses")
	}

	if dropped || pointed {
		b.saveKeys(ctx, &saved)
	}

	b.convertClassicKey(ctx)
}

// adoptServerSealing records the sealing fingerprints the server answered a
// rotation with, points the classic fields at the current key and saves the
// keys file.
func (b *WSBackend) adoptServerSealing(ctx context.Context, fps *agents.SealingFingerprints) {
	b.mu.Lock()

	copied := *fps
	b.sealingFingerprints = &copied

	changed := false
	if fps.Current != "" {
		changed = b.identity.SetServerSealingKey(fps.Current)
	}

	saved := *b.identity
	b.mu.Unlock()

	if changed {
		b.saveKeys(ctx, &saved)
	}
}

// convertClassicKey is the conversion to a hybrid key (issue #1177 part C):
// an agent holding classic keys only, whose server seals to hybrid keys,
// rotates to a hybrid key. The only automatic rotation. An agent that cannot
// rotate (read-only identity) logs an ERROR once per process. The caller
// holds rotation.mu.
func (b *WSBackend) convertClassicKey(ctx context.Context) {
	b.mu.Lock()
	classicOnly := b.identity.HasOnlyClassicSealingKey()
	hybridServer := b.serverSealsHybrid
	warned := b.classicKeyWarned
	b.mu.Unlock()

	if !classicOnly || !hybridServer {
		return
	}

	if b.rotation.saver == nil {
		if !warned {
			b.mu.Lock()
			b.classicKeyWarned = true
			b.mu.Unlock()

			b.logger.ErrorContext(ctx, "This agent's sealing key is classic (X25519), which is not post-quantum, "+
				"and its identity is read-only: run `solidping agent keys rotate`, deploy the new keys, "+
				"and restart the agent")
		}

		return
	}

	if err := b.addSealingIdentity(); err != nil {
		b.logger.WarnContext(ctx, "Could not generate the agent's hybrid sealing key", "error", err)

		return
	}

	if err := b.registerNewestKey(ctx); err != nil {
		b.logger.WarnContext(ctx, "Could not register the agent's hybrid sealing key", "error", err)

		return
	}

	b.logger.InfoContext(ctx, "Agent converted its sealing key to a hybrid (post-quantum) key")
}

// useClassicKeyForLegacyServer gives a new agent, never enrolled, a classic
// sealing key: its server does not announce hybrid keys.
func (b *WSBackend) useClassicKeyForLegacyServer(ctx context.Context) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.identity.AgentUID != "" || len(b.identity.SealingIdentityList()) != 1 ||
		b.identity.HasOnlyClassicSealingKey() {
		return nil
	}

	if err := b.identity.UseClassicSealingKey(); err != nil {
		return err
	}

	b.logger.InfoContext(ctx, "The server does not announce hybrid sealing keys: enrolling with a classic key")

	return nil
}

// handleRotateKeyRequest runs the rotation an admin asked for.
func (b *WSBackend) handleRotateKeyRequest(ctx context.Context) {
	if err := b.RotateSealingKey(ctx); err != nil {
		b.logger.WarnContext(ctx, "Sealing key rotation requested by the server failed", "error", err)
	}
}
