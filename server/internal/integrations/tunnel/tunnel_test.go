package tunnel_test

import (
	"context"
	"errors"
	"io"
	"net"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/integrations/socks5tunnel"
	"github.com/fclairamb/solidping/server/internal/integrations/sshtunnel"
	"github.com/fclairamb/solidping/server/internal/integrations/sshtunnel/sshtunneltest"
	"github.com/fclairamb/solidping/server/internal/integrations/tunnel"
	"github.com/fclairamb/solidping/server/internal/socks5"
	"github.com/fclairamb/solidping/server/internal/socks5/socks5test"
)

const orgUID = "org-1"

var errNoSuchCheck = errors.New("no such check")

// rowLoader serves tunnel check rows by uid.
type rowLoader map[string]*models.Check

func (l rowLoader) GetCheck(_ context.Context, _, uid string) (*models.Check, error) {
	if check, ok := l[uid]; ok {
		return check, nil
	}

	return nil, errNoSuchCheck
}

func (l rowLoader) add(uid string, checkType checkerdef.CheckType, config map[string]any, parent string) {
	if parent != "" {
		config[checkerdef.TunnelCheckUIDConfigKey] = parent
	}

	l[uid] = &models.Check{
		UID: uid, OrganizationUID: orgUID, Type: string(checkType), Config: config, Enabled: true,
	}
}

func resolve(t *testing.T, loader rowLoader, uid string) (*tunnel.Chain, error) {
	t.Helper()

	return tunnel.NewResolver(loader, nil, nil)(t.Context(), orgUID, uid)
}

// greeter listens locally and greets every connection.
func greeter(t *testing.T, greeting string) string {
	t.Helper()

	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })

	go func() {
		for {
			conn, acceptErr := ln.Accept()
			if acceptErr != nil {
				return
			}

			_, _ = conn.Write([]byte(greeting))
			_ = conn.Close()
		}
	}()

	return ln.Addr().String()
}

func readGreeting(t *testing.T, chain *tunnel.Chain, addr, want string) {
	t.Helper()

	conn, err := chain.DialContext(t.Context(), "tcp", addr)
	require.NoError(t, err)

	defer func() { _ = conn.Close() }()

	buf := make([]byte, len(want))
	_, err = io.ReadFull(conn, buf)
	require.NoError(t, err)
	require.Equal(t, want, string(buf))
}

// ssh → socks5: the proxy is only reachable through the bastion (by a
// `.invalid` name only the bastion knows), the target only through the proxy.
func TestChainSSHThenSOCKS5(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	proxy := socks5test.Start(t)
	bastion := sshtunneltest.Start(t)
	bastion.Forward("proxy.invalid:1080", proxy.Addr())
	proxy.Forward("db.invalid:5432", greeter(t, "hello"))

	loader := rowLoader{}
	loader.add("bastion", checkerdef.CheckTypeSSH, bastion.CheckConfig(), "")
	loader.add("proxy", checkerdef.CheckTypeSOCKS5, map[string]any{
		"host": "proxy.invalid", "port": float64(1080), "username": proxy.Username, "password": proxy.Password,
	}, "bastion")

	chain, err := resolve(t, loader, "proxy")
	r.NoError(err)

	defer func() { _ = chain.Close() }()

	r.Equal(2, chain.Len())
	readGreeting(t, chain, "db.invalid:5432", "hello")

	r.Equal([]string{"proxy.invalid:1080", "proxy.invalid:1080"}, bastion.Requested(),
		"the proxy was reached through the bastion (setup check, then the probe)")
	r.Equal([]string{"db.invalid:5432"}, proxy.Requested())
	r.NoError(chain.TunnelFailure())
}

// socks5 → ssh: the bastion is only reachable through the proxy.
func TestChainSOCKS5ThenSSH(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	proxy := socks5test.Start(t)
	bastion := sshtunneltest.Start(t)
	proxy.Forward("bastion.invalid:22", bastion.Addr())
	bastion.Forward("app.invalid:80", greeter(t, "hi"))

	bastionConfig := bastion.CheckConfig()
	bastionConfig["host"] = "bastion.invalid"
	bastionConfig["port"] = float64(22)

	loader := rowLoader{}
	loader.add("proxy", checkerdef.CheckTypeSOCKS5, proxy.CheckConfig(), "")
	loader.add("bastion", checkerdef.CheckTypeSSH, bastionConfig, "proxy")

	chain, err := resolve(t, loader, "bastion")
	r.NoError(err)

	defer func() { _ = chain.Close() }()

	readGreeting(t, chain, "app.invalid:80", "hi")
	r.Equal([]string{"bastion.invalid:22"}, proxy.Requested())
	r.Equal([]string{"app.invalid:80"}, bastion.Requested())
}

// A disabled socks5 check still works as a tunnel: the dependency is on its
// config, not on its own scheduled runs.
func TestDisabledSOCKS5CheckStillWorksAsATunnel(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	proxy := socks5test.Start(t)
	proxy.Forward("app.invalid:80", greeter(t, "ok"))

	loader := rowLoader{}
	loader.add("proxy", checkerdef.CheckTypeSOCKS5, proxy.CheckConfig(), "")
	loader["proxy"].Enabled = false

	chain, err := resolve(t, loader, "proxy")
	r.NoError(err)

	defer func() { _ = chain.Close() }()

	readGreeting(t, chain, "app.invalid:80", "ok")
}

func TestCycleIsRefusedAtRunTime(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	loader := rowLoader{}
	loader.add("a", checkerdef.CheckTypeSOCKS5, map[string]any{"host": "a"}, "b")
	loader.add("b", checkerdef.CheckTypeSOCKS5, map[string]any{"host": "b"}, "a")

	_, err := resolve(t, loader, "a")
	r.ErrorIs(err, tunnel.ErrTunnelCycle)
	r.Contains(err.Error(), "a → b → a")
	r.True(tunnel.IsTunnelError(err))
}

func TestFiveHopsAreRefusedAtRunTime(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	loader := rowLoader{}
	loader.add("h1", checkerdef.CheckTypeSOCKS5, map[string]any{"host": "h"}, "")

	for i, uid := range []string{"h2", "h3", "h4", "h5"} {
		loader.add(uid, checkerdef.CheckTypeSOCKS5, map[string]any{"host": "h"}, []string{"h1", "h2", "h3", "h4"}[i])
	}

	_, err := resolve(t, loader, "h5")
	r.ErrorIs(err, tunnel.ErrTunnelTooDeep)
	r.True(tunnel.IsTunnelError(err))

	// Four is the limit, not an error (the hops themselves are unreachable,
	// so resolution fails later, at dialing).
	_, err = resolve(t, loader, "h4")
	r.NotErrorIs(err, tunnel.ErrTunnelTooDeep)
}

func TestNonTunnelCheckIsRefused(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	loader := rowLoader{}
	loader.add("web", checkerdef.CheckTypeHTTP, map[string]any{"url": "https://acme.test"}, "")

	_, err := resolve(t, loader, "web")
	r.ErrorIs(err, tunnel.ErrNotTunnelCheck)
	r.Contains(err.Error(), "not a tunnel (ssh or socks5)")
}

// A broken middle hop fails the setup with an error naming that hop.
func TestBrokenMiddleHopIsNamed(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	bastion := sshtunneltest.Start(t)
	proxy := socks5test.Start(t)
	bastion.Forward("proxy.invalid:1080", proxy.Addr())

	loader := rowLoader{}
	loader.add("bastion", checkerdef.CheckTypeSSH, bastion.CheckConfig(), "")
	loader.add("proxy", checkerdef.CheckTypeSOCKS5, map[string]any{
		"host": "proxy.invalid", "port": float64(1080), "username": proxy.Username, "password": "wrong",
	}, "bastion")
	loader.add("inner", checkerdef.CheckTypeSSH, bastion.CheckConfig(), "proxy")

	_, err := resolve(t, loader, "inner")
	r.Error(err)

	var hopErr *tunnel.HopError
	r.ErrorAs(err, &hopErr)
	r.Equal(2, hopErr.Position)
	r.Equal(3, hopErr.Total)
	r.Equal("proxy", hopErr.UID)
	r.Equal("socks5", hopErr.Type)
	r.ErrorIs(err, socks5.ErrAuthFailed)
	r.Contains(err.Error(), "hop 2 of 3 (socks5 check proxy)")
	r.True(tunnel.IsTunnelError(err))
}

// A single-hop route renders exactly as the hop's own error: a plain SSH
// tunnel's messages are unchanged.
func TestSingleHopErrorIsUnchanged(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	bastion := sshtunneltest.Start(t)
	config := bastion.CheckConfig()
	config["expected_fingerprint"] = "SHA256:not-the-real-one"

	loader := rowLoader{}
	loader.add("bastion", checkerdef.CheckTypeSSH, config, "")

	_, err := resolve(t, loader, "bastion")
	r.ErrorIs(err, sshtunnel.ErrHostKeyMismatch)
	r.True(sshtunnel.IsTunnelError(err))
	r.True(len(err.Error()) > 0 && err.Error()[:len("handshake:")] == "handshake:", err.Error())
}

// A proxy refusing to forward (ruleset) is a tunnel failure, attributed to the
// innermost hop; an unreachable target is not.
func TestForwardRefusalIsATunnelFailure(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	proxy := socks5test.Start(t)
	proxy.Reject("blocked.invalid:25", socks5.ReplyNotAllowed)

	loader := rowLoader{}
	loader.add("proxy", checkerdef.CheckTypeSOCKS5, proxy.CheckConfig(), "")

	chain, err := resolve(t, loader, "proxy")
	r.NoError(err)

	defer func() { _ = chain.Close() }()

	_, err = chain.DialContext(t.Context(), "tcp", "unreachable.invalid:25")
	r.Error(err)
	r.NoError(chain.TunnelFailure(), "an unreachable target is the target being down")

	_, err = chain.DialContext(t.Context(), "tcp", "blocked.invalid:25")
	r.ErrorIs(err, socks5tunnel.ErrForwardRejected)
	r.ErrorIs(chain.TunnelFailure(), socks5tunnel.ErrForwardRejected)
}

func TestResolveWithoutResolverFails(t *testing.T) {
	t.Parallel()

	ctx := tunnel.WithResolver(t.Context(), nil)
	_, err := tunnel.Resolve(ctx, orgUID, "x")
	// Falls back to the package-level ResolverFunc, nil in tests.
	require.ErrorIs(t, err, tunnel.ErrNotConfigured)
	require.True(t, tunnel.IsTunnelError(err))
}

// A socks5 hop's password may be a `${env:}` reference, resolved on the
// process that dials, through the operator allowlist only. Not parallel:
// t.Setenv.
func TestSOCKS5HopResolvesAllowedEnvReference(t *testing.T) {
	proxy := socks5test.Start(t)
	t.Setenv("SP_TEST_SOCKS5_PASSWORD", proxy.Password)

	config := proxy.CheckConfig()
	config["password"] = "${env:SP_TEST_SOCKS5_PASSWORD}"

	check := &models.Check{UID: "proxy", OrganizationUID: orgUID, Type: "socks5", Config: config}

	allow := func(name string) bool { return name == "SP_TEST_SOCKS5_PASSWORD" }

	hop, err := tunnel.LoadHop(t.Context(), nil, allow, check)
	require.NoError(t, err)
	require.Equal(t, proxy.Password, hop.SOCKS5.Password)

	// Not on the allowlist: refused, never sent to the proxy as a literal.
	_, err = tunnel.LoadHop(t.Context(), nil, nil, check)
	require.Error(t, err)
	require.True(t, tunnel.IsTunnelError(err))
}
