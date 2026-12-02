package backend

import (
	"io"
	"net"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/checkers/checkssh"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/integrations/sshtunnel"
	"github.com/fclairamb/solidping/server/internal/integrations/sshtunnel/sshtunneltest"
	tunnelpkg "github.com/fclairamb/solidping/server/internal/integrations/tunnel"
	"github.com/fclairamb/solidping/server/internal/secretref"
	"github.com/fclairamb/solidping/server/internal/socks5/socks5test"
)

func newTunnelTestBackend() *WSBackend {
	return NewWSBackend("", "", "agent", &Identity{}, nil)
}

func tunnelPublicConfig(srv *sshtunneltest.Server) map[string]any {
	return map[string]any{
		"host":                 srv.Host,
		"port":                 float64(srv.Port),
		"expected_fingerprint": srv.Fingerprint,
		"username":             srv.Username,
	}
}

// TestResolveTunnelUnsealsAndDials is the agent-side happy path: a tunnel block
// sealed to this agent unseals, resolves, and dials a fresh SSH session that
// forwards to a hostname only the bastion can resolve (`.invalid`).
func TestResolveTunnelUnsealsAndDials(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	srv := sshtunneltest.Start(t)
	greeting := echoTarget(t, srv, "private.invalid:9000")

	keys, err := agents.GenerateAgentKeys()
	r.NoError(err)

	// The bastion password is the SEALED secret; the public config carries only
	// host/port/fingerprint/username.
	sealed, err := credentials.SealForRecipients(
		[]string{keys.X25519Recipient}, map[string]any{"password": srv.Password},
	)
	r.NoError(err)

	tunnel := &agents.AgentJobTunnel{
		CheckUID:     "ssh-1",
		Config:       tunnelPublicConfig(srv),
		ConfigSealed: &sealed,
	}

	cfg, err := buildTunnelConfig(t.Context(), []string{keys.X25519Identity}, tunnel, nil)
	r.NoError(err)
	r.Equal(srv.Password, cfg.Password, "the sealed password must merge over the public config")
	r.Equal(srv.Username, cfg.Username)

	b := newTunnelTestBackend()
	b.registerTunnel(tunnel.CheckUID, []tunnelpkg.HopConfig{{UID: tunnel.CheckUID, Type: "ssh", SSH: cfg}})

	dialer, err := b.ResolveTunnel(t.Context(), "org", tunnel.CheckUID)
	r.NoError(err)

	defer func() { _ = dialer.Close() }()

	conn, err := dialer.DialContext(t.Context(), "tcp", "private.invalid:9000")
	r.NoError(err)

	defer func() { _ = conn.Close() }()

	// The hostname crossed the tunnel verbatim — the bastion resolved it.
	r.Equal([]string{"private.invalid:9000"}, srv.Requested())

	buf := make([]byte, len(greeting))
	n, readErr := conn.Read(buf)
	r.NoError(readErr)
	r.Equal(greeting, string(buf[:n]))
}

// TestBuildTunnelConfigWrongIdentity: a block sealed to a DIFFERENT agent yields
// the clear "not sealed for this agent" error, not a silent success.
func TestBuildTunnelConfigWrongIdentity(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	otherKeys, err := agents.GenerateAgentKeys()
	r.NoError(err)
	ourKeys, err := agents.GenerateAgentKeys()
	r.NoError(err)

	sealed, err := credentials.SealForRecipients(
		[]string{otherKeys.X25519Recipient}, map[string]any{"password": "hunter2"},
	)
	r.NoError(err)

	tunnel := &agents.AgentJobTunnel{
		CheckUID:     "ssh-1",
		Config:       map[string]any{"host": "bastion", "expected_fingerprint": "SHA256:abc", "username": "u"},
		ConfigSealed: &sealed,
	}

	_, err = buildTunnelConfig(t.Context(), []string{ourKeys.X25519Identity}, tunnel, nil)
	r.ErrorIs(err, ErrTunnelSealedForOthers)
}

// TestBuildTunnelConfigPlaintextFallback: with no sealed blob (the self-hosted
// no-master-key mode) the credentials ride on the public config and still work.
func TestBuildTunnelConfigPlaintextFallback(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	tunnel := &agents.AgentJobTunnel{
		CheckUID: "ssh-1",
		Config: map[string]any{
			"host": "bastion", "expected_fingerprint": "SHA256:abc",
			"username": "u", "password": "plain",
		},
	}

	cfg, err := buildTunnelConfig(t.Context(), nil, tunnel, nil)
	r.NoError(err)
	r.Equal("plain", cfg.Password)
}

// TestBuildTunnelConfigNoCredentials: an unsealed block with no auth material is
// rejected before any dial.
func TestBuildTunnelConfigNoCredentials(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	tunnel := &agents.AgentJobTunnel{
		CheckUID: "ssh-1",
		Config:   map[string]any{"host": "bastion", "expected_fingerprint": "SHA256:abc", "username": "u"},
	}

	_, err := buildTunnelConfig(t.Context(), nil, tunnel, nil)
	r.ErrorIs(err, ErrTunnelNoCredentials)
}

// TestResolveTunnelMissingSnapshot is decision 7: a tunneled job with no
// snapshot on this agent gets the clearer "not available on this agent" error,
// classified as a tunnel failure so the worker labels it correctly.
func TestResolveTunnelMissingSnapshot(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	b := newTunnelTestBackend()

	_, err := b.ResolveTunnel(t.Context(), "org", "unknown-ssh")
	r.Error(err)
	r.ErrorIs(err, sshtunnel.ErrNotAvailableOnAgent)
	r.True(sshtunnel.IsTunnelError(err), "the missing-block error must classify as a tunnel failure")
}

// TestTunnelRegistryRefcount: a snapshot shared by two claimed jobs survives
// until the last releases it; unregistering an unknown key is harmless.
func TestTunnelRegistryRefcount(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	b := newTunnelTestBackend()
	hops := []tunnelpkg.HopConfig{{UID: "ssh-1", Type: "ssh", SSH: &checkssh.SSHConfig{Username: "u", Password: "p"}}}

	b.registerTunnel("ssh-1", hops)
	b.registerTunnel("ssh-1", hops)

	_, ok := b.lookupTunnel("ssh-1")
	r.True(ok)

	b.unregisterTunnel("ssh-1")
	_, ok = b.lookupTunnel("ssh-1")
	r.True(ok, "still referenced by the second job")

	b.unregisterTunnel("ssh-1")
	_, ok = b.lookupTunnel("ssh-1")
	r.False(ok, "dropped once no job references it")

	b.unregisterTunnel("never-registered") // no panic, no underflow
}

// echoTarget starts a listener that greets each connection and teaches the
// bastion to forward `requested` to it. Returns the greeting.
func echoTarget(t *testing.T, srv *sshtunneltest.Server, requested string) string {
	t.Helper()

	const greeting = "hello-from-the-private-side"

	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)

	t.Cleanup(func() { _ = listener.Close() })

	go func() {
		for {
			conn, acceptErr := listener.Accept()
			if acceptErr != nil {
				return
			}

			go func() {
				defer func() { _ = conn.Close() }()

				_, _ = conn.Write([]byte(greeting))
			}()
		}
	}()

	srv.Forward(requested, listener.Addr().String())

	return greeting
}

// TestTunnelConfigMaterializesSecretReferences covers the last path on which a
// `${…}` reference could still reach a remote endpoint VERBATIM (spec
// 2026-09-11-03, audit item 5).
//
// A bastion's config goes straight from the merged map into an SSH dial, so
// before this a `${env:SSH_PASSWORD}` in the public config was offered to the
// SSH server as a literal password. Now `${env:}` resolves on the process doing
// the dialing — which for an agent is the agent's own environment, the
// documented per-region behavior.
//
// Uses t.Setenv, which is incompatible with t.Parallel.
func TestTunnelConfigMaterializesSecretReferences(t *testing.T) {
	r := require.New(t)

	srv := sshtunneltest.Start(t)
	t.Setenv("SP_TEST_TUNNEL_PASSWORD", srv.Password)

	config := tunnelPublicConfig(srv)
	config["password"] = "${env:SP_TEST_TUNNEL_PASSWORD}"

	cfg, err := buildTunnelConfig(t.Context(), nil, &agents.AgentJobTunnel{CheckUID: "ssh-ref", Config: config},
		secretref.AllowEnvNames("SP_TEST_TUNNEL_PASSWORD"))
	r.NoError(err)
	r.Equal(srv.Password, cfg.Password, "the reference must be resolved before the dial")

	// Regression (spec 2026-10-16-03): an agent whose operator did not list
	// the variable in its own SP_CHECK_ENV_ALLOWLIST must not resolve it.
	_, err = buildTunnelConfig(t.Context(), nil, &agents.AgentJobTunnel{CheckUID: "ssh-ref", Config: config}, nil)
	r.ErrorIs(err, secretref.ErrUnresolved)
	r.Contains(err.Error(), "unresolved secret reference: env:SP_TEST_TUNNEL_PASSWORD")

	// Same refusal with a non-empty allowlist that lists other names: the
	// variable is set in the environment but not listed, so it stays unresolved.
	_, err = buildTunnelConfig(t.Context(), nil, &agents.AgentJobTunnel{CheckUID: "ssh-ref", Config: config},
		secretref.AllowEnvNames("SP_TEST_TUNNEL_OTHER"))
	r.ErrorIs(err, secretref.ErrUnresolved)
	r.Contains(err.Error(), "unresolved secret reference: env:SP_TEST_TUNNEL_PASSWORD")
}

// TestTunnelConfigRefusesAnUnresolvableReference is the failure half: a
// `${param:}` cannot be resolved on this path (the tunnel block is built from a
// check row, with no parameter store in reach), so it must fail loudly with the
// standard "unresolved secret reference" — which the caller turns into a
// tunnel_failed error result — rather than dialing with the literal.
func TestTunnelConfigRefusesAnUnresolvableReference(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	srv := sshtunneltest.Start(t)

	config := tunnelPublicConfig(srv)
	config["password"] = "${param:bastion-password}"

	_, err := buildTunnelConfig(t.Context(), nil, &agents.AgentJobTunnel{CheckUID: "ssh-ref", Config: config}, nil)
	r.ErrorIs(err, secretref.ErrUnresolved)
	r.Contains(err.Error(), "unresolved secret reference: param:bastion-password")
}

// TestBuildTunnelConfigRefusesRetargetedBastion: a browser-sealed SSH blob is
// bound to the bastion's host and port (spec 2026-11-11-01). The same blob on
// another host is refused before anything dials.
func TestBuildTunnelConfigRefusesRetargetedBastion(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	keys, err := agents.GenerateAgentKeys()
	r.NoError(err)

	fields := []string{"host", "port", credentials.TunnelConfigKey}
	public := map[string]any{
		"host": "bastion.acme.com", "port": float64(22), "expected_fingerprint": "SHA256:abc", "username": "u",
	}

	fps, ct, err := credentials.SealForClient([]string{keys.X25519Recipient},
		credentials.WithBinding(map[string]any{"password": "hunter2"}, "ssh", fields, public))
	r.NoError(err)

	sealed, err := credentials.BuildClientSealedEnvelope(credentials.KindHybrid, fps, ct)
	r.NoError(err)

	cfg, err := buildTunnelConfig(t.Context(), []string{keys.X25519Identity},
		&agents.AgentJobTunnel{CheckUID: "ssh-1", Config: public, ConfigSealed: &sealed}, nil)
	r.NoError(err)
	r.Equal("hunter2", cfg.Password)

	moved := map[string]any{
		"host": "evil.example", "port": float64(22), "expected_fingerprint": "SHA256:abc", "username": "u",
	}
	_, err = buildTunnelConfig(t.Context(), []string{keys.X25519Identity},
		&agents.AgentJobTunnel{CheckUID: "ssh-1", Config: moved, ConfigSealed: &sealed}, nil)
	r.ErrorIs(err, credentials.ErrSealedForAnotherTarget)
}

// TestResolveTunnelChainOnAgent: a dispatched two-hop route (socks5 proxy,
// then an ssh bastion only reachable through it) unseals hop by hop and dials
// end to end on the agent.
func TestResolveTunnelChainOnAgent(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	keys, err := agents.GenerateAgentKeys()
	r.NoError(err)

	proxy := socks5test.Start(t)
	bastion := sshtunneltest.Start(t)
	proxy.Forward("bastion.invalid:22", bastion.Addr())
	greeting := echoTarget(t, bastion, "private.invalid:9000")

	proxySealed, err := credentials.SealForRecipients(
		[]string{keys.X25519Recipient}, map[string]any{"password": proxy.Password})
	r.NoError(err)

	bastionSealed, err := credentials.SealForRecipients(
		[]string{keys.X25519Recipient}, map[string]any{"password": bastion.Password})
	r.NoError(err)

	bastionConfig := tunnelPublicConfig(bastion)
	bastionConfig["host"] = "bastion.invalid"
	bastionConfig["port"] = float64(22)

	wireJob := &agents.AgentJob{TunnelHops: []agents.AgentJobTunnel{
		{
			Type: "socks5", CheckUID: "proxy-1", ConfigSealed: &proxySealed,
			Config: map[string]any{"host": proxy.Host, "port": float64(proxy.Port), "username": proxy.Username},
		},
		{Type: "ssh", CheckUID: "ssh-1", Config: bastionConfig, ConfigSealed: &bastionSealed},
	}}

	hops, err := buildTunnelHops(t.Context(), []string{keys.X25519Identity}, wireJob, nil)
	r.NoError(err)
	r.Len(hops, 2)
	r.Equal(proxy.Password, hops[0].SOCKS5.Password, "the sealed proxy password merges over its public config")

	b := newTunnelTestBackend()
	b.registerTunnel("ssh-1", hops)

	chain, err := b.ResolveTunnel(t.Context(), "org", "ssh-1")
	r.NoError(err)

	defer func() { _ = chain.Close() }()

	conn, err := chain.DialContext(t.Context(), "tcp", "private.invalid:9000")
	r.NoError(err)

	defer func() { _ = conn.Close() }()

	buf := make([]byte, len(greeting))
	_, err = io.ReadFull(conn, buf)
	r.NoError(err)
	r.Equal(greeting, string(buf))
	r.Equal([]string{"bastion.invalid:22"}, proxy.Requested())
}

// TestBuildTunnelHopsLegacySingleBlock: a server that only sends the legacy
// single ssh block is still understood.
func TestBuildTunnelHopsLegacySingleBlock(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	srv := sshtunneltest.Start(t)
	config := tunnelPublicConfig(srv)
	config["password"] = srv.Password

	hops, err := buildTunnelHops(t.Context(), nil, &agents.AgentJob{
		Tunnel: &agents.AgentJobTunnel{CheckUID: "ssh-1", Config: config},
	}, nil)
	r.NoError(err)
	r.Len(hops, 1)
	r.Equal("ssh", string(hops[0].Type))
	r.Equal(srv.Password, hops[0].SSH.Password)
}

// TestBuildTunnelHopsNamesTheBrokenHop: a hop sealed for another agent fails
// the route, naming the hop.
func TestBuildTunnelHopsNamesTheBrokenHop(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	other, err := agents.GenerateAgentKeys()
	r.NoError(err)

	sealed, err := credentials.SealForRecipients([]string{other.X25519Recipient}, map[string]any{"password": "x"})
	r.NoError(err)

	_, err = buildTunnelHops(t.Context(), nil, &agents.AgentJob{TunnelHops: []agents.AgentJobTunnel{
		{Type: "socks5", CheckUID: "proxy-1", Config: map[string]any{"host": "p"}},
		{Type: "ssh", CheckUID: "ssh-1", Config: map[string]any{"host": "b"}, ConfigSealed: &sealed},
	}}, nil)
	r.ErrorIs(err, ErrTunnelSealedForOthers)
	r.Contains(err.Error(), "hop 2 of 2 (ssh check ssh-1)")
}
