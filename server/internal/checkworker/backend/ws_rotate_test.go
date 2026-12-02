package backend_test

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/checkworker/backend"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
)

// Sealing key rotation, agent side (issue #1177 parts B and C).

var errSaveRefused = errors.New("read-only volume")

func fingerprint(recipient string) string {
	return credentials.RecipientFingerprint(recipient)
}

// rotationFake is a fakeAgentServer that answers rotate-key and
// rotate-key-proof like the agentws handler: it seals one challenge to the key
// it seals to and one to the new key, checks both answers, then seals to the
// new key. A test overrides either answer to inject a failure.
type rotationFake struct {
	*fakeAgentServer

	// rotateKeyAnswer / proofAnswer replace the honest answers (nil: honest).
	rotateKeyAnswer func(f *rotationFake, frame agents.ClientFrame) agents.ServerFrame
	proofAnswer     func(f *rotationFake, frame agents.ClientFrame) agents.ServerFrame
	// ackFingerprints makes the proof's ack carry the sealing fingerprints
	// (a newer server).
	ackFingerprints bool
	// rotateRequest sends a rotate-key-request right after the handshake.
	rotateRequest bool

	rmu        sync.Mutex
	sealsTo    string
	newKey     string
	hashes     [2]string
	rotateKeys []string
	claimCaps  [][]string
}

func newRotationFake(
	t *testing.T, sealsTo string, hello *agents.SealingFingerprints, setup func(*rotationFake),
) *rotationFake {
	t.Helper()

	fake := &rotationFake{
		fakeAgentServer: &fakeAgentServer{region: "@home", sealingFingerprints: hello},
		sealsTo:         sealsTo,
	}

	if setup != nil {
		setup(fake)
	}

	fake.handle(func(_ int, conn *websocket.Conn) { fake.serveRotation(conn) })
	fake.server = httptest.NewServer(http.HandlerFunc(fake.serve))
	t.Cleanup(fake.server.Close)

	return fake
}

func (f *rotationFake) serveRotation(conn *websocket.Conn) {
	ctx := context.Background()

	if f.rotateRequest {
		_ = wsjson.Write(ctx, conn, agents.ServerFrame{Type: agents.MsgTypeRotateKeyRequest})
	}

	for {
		var frame agents.ClientFrame
		if err := wsjson.Read(ctx, conn, &frame); err != nil {
			return
		}

		var resp agents.ServerFrame

		switch frame.Type {
		case agents.MsgTypeClaim:
			f.rmu.Lock()
			f.claimCaps = append(f.claimCaps, frame.Capabilities)
			f.rmu.Unlock()

			resp = agents.ServerFrame{Type: agents.MsgTypeJobs}
		case agents.MsgTypeRotateKey:
			f.rmu.Lock()
			f.rotateKeys = append(f.rotateKeys, frame.NewSealingPublicKey)
			f.rmu.Unlock()

			if f.rotateKeyAnswer != nil {
				resp = f.rotateKeyAnswer(f, frame)
			} else {
				resp = f.honestRotateKey(frame)
			}
		case agents.MsgTypeRotateKeyProof:
			if f.proofAnswer != nil {
				resp = f.proofAnswer(f, frame)
			} else {
				resp = f.honestProof(frame)
			}
		default:
			continue
		}

		resp.ID = frame.ID
		_ = wsjson.Write(ctx, conn, resp)
	}
}

func (f *rotationFake) honestRotateKey(frame agents.ClientFrame) agents.ServerFrame {
	f.rmu.Lock()
	defer f.rmu.Unlock()

	if fingerprint(frame.NewSealingPublicKey) == fingerprint(f.sealsTo) {
		return agents.ServerFrame{Type: agents.MsgTypeAck}
	}

	current, currentHash, err := credentials.NewSealedChallenge(f.sealsTo)
	if err != nil {
		return refusal("seal")
	}

	next, nextHash, err := credentials.NewSealedChallenge(frame.NewSealingPublicKey)
	if err != nil {
		return refusal("seal")
	}

	f.newKey = frame.NewSealingPublicKey
	f.hashes = [2]string{currentHash, nextHash}

	return agents.ServerFrame{
		Type: agents.MsgTypeRotateKeyChallenge, CurrentChallenge: current, NewChallenge: next,
	}
}

func (f *rotationFake) honestProof(frame agents.ClientFrame) agents.ServerFrame {
	f.rmu.Lock()
	defer f.rmu.Unlock()

	if !credentials.ChallengeAnswered(frame.CurrentAnswer, f.hashes[0]) ||
		!credentials.ChallengeAnswered(frame.NewAnswer, f.hashes[1]) {
		return refusal("wrong answer")
	}

	previous := f.sealsTo
	f.sealsTo = f.newKey

	ack := agents.ServerFrame{Type: agents.MsgTypeAck}
	if f.ackFingerprints {
		ack.SealingFingerprints = &agents.SealingFingerprints{
			Current: fingerprint(f.newKey), Previous: fingerprint(previous),
		}
	}

	return ack
}

func (f *rotationFake) sealingTo() string {
	f.rmu.Lock()
	defer f.rmu.Unlock()

	return f.sealsTo
}

func (f *rotationFake) seenRotateKeys() []string {
	f.rmu.Lock()
	defer f.rmu.Unlock()

	return slices.Clone(f.rotateKeys)
}

func (f *rotationFake) seenClaimCaps() [][]string {
	f.rmu.Lock()
	defer f.rmu.Unlock()

	return slices.Clone(f.claimCaps)
}

func refusal(title string) agents.ServerFrame {
	return agents.ServerFrame{Type: agents.MsgTypeError, Code: "VALIDATION_ERROR", Title: title}
}

// keysSaver records every save; err makes each save fail.
type keysSaver struct {
	mu    sync.Mutex
	saves []backend.Identity
	err   error
}

func (s *keysSaver) save(identity *backend.Identity) error {
	if s.err != nil {
		return s.err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	saved := *identity
	saved.SealingIdentities = slices.Clone(identity.SealingIdentities)
	s.saves = append(s.saves, saved)

	return nil
}

func (s *keysSaver) all() []backend.Identity {
	s.mu.Lock()
	defer s.mu.Unlock()

	return slices.Clone(s.saves)
}

// enrolledIdentity is an agent already enrolled, holding one hybrid key.
func enrolledIdentity(t *testing.T) *backend.Identity {
	t.Helper()

	keys, err := agents.GenerateAgentKeys()
	require.NoError(t, err)

	return &backend.Identity{AgentKeys: *keys, AgentUID: "agent-1", Region: "@home"}
}

// connectedBackend reconnects a WSBackend to fake and waits for the
// connection.
func connectedBackend(
	t *testing.T, fake *rotationFake, identity *backend.Identity, opts ...backend.Option,
) *backend.WSBackend {
	t.Helper()

	ws := backend.NewWSBackend(fake.server.URL, "", "agent", identity, nil, opts...)
	t.Cleanup(ws.Close)

	_, err := ws.Register(t.Context(), nil)
	require.NoError(t, err)

	return ws
}

// TestWSBackendRotatesItsSealingKey: the agent saves the new identity before
// it registers it, proves it holds both keys, then points its classic fields
// at the new key, whether the ack names the key (newer server) or not.
func TestWSBackendRotatesItsSealingKey(t *testing.T) {
	t.Parallel()

	for _, ackFingerprints := range []bool{false, true} {
		name := "ack without fingerprints"
		if ackFingerprints {
			name = "ack with fingerprints"
		}

		t.Run(name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			identity := enrolledIdentity(t)
			oldRecipient := identity.X25519Recipient
			saver := &keysSaver{}

			fake := newRotationFake(t, oldRecipient,
				&agents.SealingFingerprints{Current: fingerprint(oldRecipient)},
				func(f *rotationFake) { f.ackFingerprints = ackFingerprints })
			ws := connectedBackend(t, fake, identity, backend.WithKeysSaver(saver.save))
			r.True(ws.CanRotateKey())

			r.NoError(ws.RotateSealingKey(t.Context()))

			got := ws.Identity()
			r.Len(got.SealingIdentities, 2)
			newRecipient, err := got.NewestSealingRecipient()
			r.NoError(err)
			r.NotEqual(oldRecipient, newRecipient)
			r.Equal(newRecipient, got.X25519Recipient, "the classic fields follow the server")
			r.Equal(newRecipient, fake.sealingTo())
			r.Equal([]string{newRecipient}, fake.seenRotateKeys())

			saves := saver.all()
			r.Len(saves, 2)
			r.Len(saves[0].SealingIdentities, 2, "the new key is on disk before it is registered")
			r.Equal(oldRecipient, saves[0].X25519Recipient)
			r.Equal(newRecipient, saves[1].X25519Recipient)

			// The next rotation starts from the new key. (The connect-time
			// sync may run after it and drop the oldest key, so the count of
			// identities is not asserted.)
			r.NoError(ws.RotateSealingKey(t.Context()))
			r.Len(fake.seenRotateKeys(), 2)

			third := ws.Identity()
			r.NotEqual(newRecipient, third.X25519Recipient)
			r.Equal(fake.sealingTo(), third.X25519Recipient)
			r.Contains(third.SealingIdentities, got.SealingIdentities[0], "the previous key is kept")
		})
	}
}

// TestWSBackendRotationFailures: a rotation the server refuses or answers
// with something unexpected fails, the new identity stays saved (a later
// connect completes it), and the classic fields keep the server's key.
func TestWSBackendRotationFailures(t *testing.T) {
	t.Parallel()

	sealedTo := func(recipient func(f *rotationFake, frame agents.ClientFrame) string) func(
		*rotationFake, agents.ClientFrame,
	) agents.ServerFrame {
		return func(f *rotationFake, frame agents.ClientFrame) agents.ServerFrame {
			current, _, err := credentials.NewSealedChallenge(f.sealingTo())
			if err != nil {
				return refusal("seal")
			}

			next, _, err := credentials.NewSealedChallenge(recipient(f, frame))
			if err != nil {
				return refusal("seal")
			}

			return agents.ServerFrame{
				Type: agents.MsgTypeRotateKeyChallenge, CurrentChallenge: current, NewChallenge: next,
			}
		}
	}

	for _, tc := range []struct {
		name       string
		rotateKey  func(*rotationFake, agents.ClientFrame) agents.ServerFrame
		proof      func(*rotationFake, agents.ClientFrame) agents.ServerFrame
		wantIs     error
		wantSubstr string
	}{
		{
			name:       "rotate-key refused",
			rotateKey:  func(*rotationFake, agents.ClientFrame) agents.ServerFrame { return refusal("nope") },
			wantIs:     backend.ErrServerError,
			wantSubstr: "rotate-key:",
		},
		{
			name: "rotate-key answered with jobs",
			rotateKey: func(*rotationFake, agents.ClientFrame) agents.ServerFrame {
				return agents.ServerFrame{Type: agents.MsgTypeJobs}
			},
			wantIs: backend.ErrRotationUnexpectedFrame,
		},
		{
			name: "unreadable challenge of the current key",
			rotateKey: func(*rotationFake, agents.ClientFrame) agents.ServerFrame {
				return agents.ServerFrame{Type: agents.MsgTypeRotateKeyChallenge, CurrentChallenge: "garbage"}
			},
			wantSubstr: "open the challenge of the current key",
		},
		{
			name: "challenge of the new key sealed to the old one",
			rotateKey: sealedTo(func(f *rotationFake, _ agents.ClientFrame) string {
				return f.sealingTo()
			}),
			wantSubstr: "open the challenge of the new key",
		},
		{
			name:       "proof refused",
			proof:      func(*rotationFake, agents.ClientFrame) agents.ServerFrame { return refusal("wrong") },
			wantIs:     backend.ErrServerError,
			wantSubstr: "rotate-key-proof:",
		},
		{
			name: "proof answered with a challenge",
			proof: func(*rotationFake, agents.ClientFrame) agents.ServerFrame {
				return agents.ServerFrame{Type: agents.MsgTypeRotateKeyChallenge}
			},
			wantIs: backend.ErrRotationUnexpectedFrame,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			identity := enrolledIdentity(t)
			oldRecipient := identity.X25519Recipient
			saver := &keysSaver{}

			fake := newRotationFake(t, oldRecipient,
				&agents.SealingFingerprints{Current: fingerprint(oldRecipient)},
				func(f *rotationFake) {
					f.rotateKeyAnswer = tc.rotateKey
					f.proofAnswer = tc.proof
				})
			ws := connectedBackend(t, fake, identity, backend.WithKeysSaver(saver.save))

			err := ws.RotateSealingKey(t.Context())
			r.Error(err)

			if tc.wantIs != nil {
				r.ErrorIs(err, tc.wantIs)
			}

			if tc.wantSubstr != "" {
				r.ErrorContains(err, tc.wantSubstr)
			}

			got := ws.Identity()
			r.Len(got.SealingIdentities, 2, "the new key stays saved")
			r.Equal(oldRecipient, got.X25519Recipient)
			r.Equal(oldRecipient, fake.sealingTo())
			r.Len(saver.all(), 1)
		})
	}
}

// TestWSBackendRotationUnsupported: an agent without a keys file, a server
// that does not announce sealing fingerprints, or an identity without a
// sealing key cannot rotate.
func TestWSBackendRotationUnsupported(t *testing.T) {
	t.Parallel()

	noSealingKey := func(t *testing.T) *backend.Identity {
		t.Helper()

		identity := enrolledIdentity(t)
		identity.X25519Identity, identity.X25519Recipient, identity.SealingIdentities = "", "", nil

		return identity
	}

	for _, tc := range []struct {
		name     string
		identity func(*testing.T) *backend.Identity
		saver    bool
		hello    bool
		wantErr  error
	}{
		{"no keys file", enrolledIdentity, false, true, backend.ErrRotationUnsupported},
		{"server without fingerprints", enrolledIdentity, true, false, backend.ErrRotationUnsupported},
		{"no sealing key", noSealingKey, true, true, credentials.ErrInvalidIdentity},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			identity := tc.identity(t)

			var hello *agents.SealingFingerprints
			if tc.hello {
				// The agent's own key: the connect-time sync has nothing to do.
				hello = &agents.SealingFingerprints{Current: fingerprint(identity.X25519Recipient)}
			}

			saver := &keysSaver{}

			var opts []backend.Option
			if tc.saver {
				opts = append(opts, backend.WithKeysSaver(saver.save))
			}

			fake := newRotationFake(t, identity.X25519Recipient, hello, nil)
			ws := connectedBackend(t, fake, identity, opts...)
			r.Equal(tc.saver, ws.CanRotateKey())

			r.ErrorIs(ws.RotateSealingKey(t.Context()), tc.wantErr)
			r.Empty(fake.seenRotateKeys())
			r.Empty(saver.all())
		})
	}
}

// TestWSBackendCompletesAPendingRotationOnConnect: an agent that crashed
// after saving a new key, whose server still names the old one, sends
// rotate-key again on connect. The server already seals to the new key and
// acks: the agent points its classic fields at it and saves them when it can.
func TestWSBackendCompletesAPendingRotationOnConnect(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name      string
		saver     *keysSaver
		ackFPs    bool
		refuse    bool
		wantWarn  string
		wantSaves int
		wantMoved bool
	}{
		{name: "saved", saver: &keysSaver{}, wantSaves: 1, wantMoved: true},
		{name: "ack with fingerprints", saver: &keysSaver{}, ackFPs: true, wantSaves: 1, wantMoved: true},
		{name: "no keys file", wantMoved: true},
		{
			name: "save fails", saver: &keysSaver{err: errSaveRefused}, wantMoved: true,
			wantWarn: "Could not save the agent keys file",
		},
		{
			name: "server refuses", saver: &keysSaver{}, refuse: true,
			wantWarn: "Could not register the agent's new sealing key",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			identity := enrolledIdentity(t)
			oldRecipient := identity.X25519Recipient
			newRecipient, err := identity.AddSealingIdentity()
			r.NoError(err)

			fake := newRotationFake(t, newRecipient,
				&agents.SealingFingerprints{Current: fingerprint(oldRecipient)},
				func(f *rotationFake) {
					f.rotateKeyAnswer = func(_ *rotationFake, _ agents.ClientFrame) agents.ServerFrame {
						switch {
						case tc.refuse:
							return refusal("nope")
						case tc.ackFPs:
							return agents.ServerFrame{Type: agents.MsgTypeAck, SealingFingerprints: &agents.SealingFingerprints{
								Current: fingerprint(newRecipient), Previous: fingerprint(oldRecipient),
							}}
						default:
							return agents.ServerFrame{Type: agents.MsgTypeAck}
						}
					}
				})

			handler := newCapturingHandler()
			opts := []backend.Option{backend.WithLogger(slog.New(handler))}

			if tc.saver != nil {
				opts = append(opts, backend.WithKeysSaver(tc.saver.save))
			}

			ws := connectedBackend(t, fake, identity, opts...)

			r.Eventually(func() bool { return len(fake.seenRotateKeys()) == 1 }, 5*time.Second, 10*time.Millisecond)
			r.Equal([]string{newRecipient}, fake.seenRotateKeys())

			if tc.wantMoved {
				r.Eventually(func() bool { return ws.Identity().X25519Recipient == newRecipient },
					5*time.Second, 10*time.Millisecond)
			}

			if tc.wantWarn != "" {
				r.Eventually(func() bool { return handler.hasWarn(tc.wantWarn) }, 5*time.Second, 10*time.Millisecond)
			}

			if tc.saver != nil {
				r.Eventually(func() bool { return len(tc.saver.all()) == tc.wantSaves }, 5*time.Second, 10*time.Millisecond)
			}

			if !tc.wantMoved {
				r.Equal(oldRecipient, ws.Identity().X25519Recipient)
			}
		})
	}
}

// TestWSBackendConvertsAClassicKey: an agent holding a classic key only,
// connected to a server sealing to hybrid keys, rotates to a hybrid key on
// connect. A failed save or a refused registration is logged and leaves the
// classic key in use.
func TestWSBackendConvertsAClassicKey(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name     string
		saveErr  error
		refuse   bool
		wantWarn string
	}{
		{name: "converted"},
		{name: "save fails", saveErr: errSaveRefused, wantWarn: "Could not generate the agent's hybrid sealing key"},
		{name: "server refuses", refuse: true, wantWarn: "Could not register the agent's hybrid sealing key"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			identity := enrolledIdentity(t)
			r.NoError(identity.UseClassicSealingKey())
			classic := identity.X25519Recipient

			fake := newRotationFake(t, classic, &agents.SealingFingerprints{Current: fingerprint(classic)},
				func(f *rotationFake) {
					if tc.refuse {
						f.rotateKeyAnswer = func(*rotationFake, agents.ClientFrame) agents.ServerFrame {
							return refusal("nope")
						}
					}
				})

			handler := newCapturingHandler()
			saver := &keysSaver{err: tc.saveErr}
			ws := connectedBackend(t, fake, identity,
				backend.WithLogger(slog.New(handler)), backend.WithKeysSaver(saver.save))

			if tc.wantWarn != "" {
				r.Eventually(func() bool { return handler.hasWarn(tc.wantWarn) }, 5*time.Second, 10*time.Millisecond)
				r.Equal(classic, ws.Identity().X25519Recipient)
				r.Equal(classic, fake.sealingTo())

				return
			}

			r.Eventually(func() bool { return fake.sealingTo() != classic }, 5*time.Second, 10*time.Millisecond)
			r.Eventually(func() bool { return ws.Identity().X25519Recipient == fake.sealingTo() },
				5*time.Second, 10*time.Millisecond)

			kind, err := credentials.IdentityKind(ws.Identity().X25519Identity)
			r.NoError(err)
			r.Equal(credentials.KindHybrid, kind)
		})
	}
}

// TestWSBackendRotatesOnServerRequest: a rotate-key-request from the server
// runs a rotation; an agent that cannot rotate logs the failure.
func TestWSBackendRotatesOnServerRequest(t *testing.T) {
	t.Parallel()

	for _, withSaver := range []bool{true, false} {
		name := "rotates"
		if !withSaver {
			name = "cannot rotate"
		}

		t.Run(name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			identity := enrolledIdentity(t)
			oldRecipient := identity.X25519Recipient

			fake := newRotationFake(t, oldRecipient,
				&agents.SealingFingerprints{Current: fingerprint(oldRecipient)},
				func(f *rotationFake) { f.rotateRequest = true })

			handler := newCapturingHandler()
			opts := []backend.Option{backend.WithLogger(slog.New(handler))}

			if withSaver {
				opts = append(opts, backend.WithKeysSaver((&keysSaver{}).save))
			}

			ws := connectedBackend(t, fake, identity, opts...)

			if !withSaver {
				r.Eventually(func() bool {
					return handler.hasWarn("Sealing key rotation requested by the server failed")
				}, 5*time.Second, 10*time.Millisecond)
				r.Empty(fake.seenRotateKeys())

				return
			}

			r.Eventually(func() bool { return fake.sealingTo() != oldRecipient }, 5*time.Second, 10*time.Millisecond)
			r.Eventually(func() bool { return ws.Identity().X25519Recipient == fake.sealingTo() },
				5*time.Second, 10*time.Millisecond)
		})
	}
}

// TestWSBackendReportsRotateKeyCapability: only an agent with a writable keys
// file reports rotate-key on its claims.
func TestWSBackendReportsRotateKeyCapability(t *testing.T) {
	t.Parallel()

	for _, withSaver := range []bool{true, false} {
		name := "writable keys file"
		if !withSaver {
			name = "read-only identity"
		}

		t.Run(name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			identity := enrolledIdentity(t)
			fake := newRotationFake(t, identity.X25519Recipient, nil, nil)

			var opts []backend.Option
			if withSaver {
				opts = append(opts, backend.WithKeysSaver((&keysSaver{}).save))
			}

			ws := connectedBackend(t, fake, identity, opts...)

			_, _, err := ws.ClaimJobs(t.Context(), "", nil, 1, 0, 0)
			r.NoError(err)

			caps := fake.seenClaimCaps()
			r.Len(caps, 1)
			r.Equal(withSaver, slices.Contains(caps[0], agents.RotateKeyCapability))
		})
	}
}

// TestWSBackendEnrollFailsWithoutHello: a server that closes the enrollment
// connection before its hello fails the enrollment.
func TestWSBackendEnrollFailsWithoutHello(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		conn, err := websocket.Accept(w, req, nil)
		if err != nil {
			return
		}

		_ = conn.Close(websocket.StatusNormalClosure, "bye")
	}))
	t.Cleanup(server.Close)

	keys, err := agents.GenerateAgentKeys()
	require.NoError(t, err)

	ws := backend.NewWSBackend(server.URL, "spe_token", "agent", &backend.Identity{AgentKeys: *keys}, nil)
	t.Cleanup(ws.Close)

	_, err = ws.Register(t.Context(), nil)
	require.ErrorContains(t, err, "read hello")
}

// TestWSBackendEnrollsTheClassicRecipient: an identity holding a recipient
// but no sealing identity enrolls with that recipient.
func TestWSBackendEnrollsTheClassicRecipient(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	fake := newFakeAgentServer(t, "@home")
	fake.handle(func(_ int, conn *websocket.Conn) { fake.serveReads(conn) })

	keys, err := agents.GenerateAgentKeys()
	r.NoError(err)

	recipient := keys.X25519Recipient
	keys.X25519Identity, keys.SealingIdentities = "", nil

	ws := backend.NewWSBackend(fake.server.URL, "spe_token", "agent", &backend.Identity{AgentKeys: *keys}, nil)
	t.Cleanup(ws.Close)

	_, err = ws.Register(t.Context(), nil)
	r.NoError(err)
	r.Equal([]string{recipient}, fake.seenEnrolledKeys())
}
