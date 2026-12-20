package checksocks5_test

import (
	"bufio"
	"context"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkers/checksocks5"
	"github.com/fclairamb/solidping/server/internal/integrations/sshtunnel/sshtunneltest"
	"github.com/fclairamb/solidping/server/internal/socks5"
	"github.com/fclairamb/solidping/server/internal/socks5/socks5test"
)

func execute(t *testing.T, ctx context.Context, cfgMap map[string]any) *checkerdef.Result { //nolint:revive
	t.Helper()

	cfg := &checksocks5.SOCKS5Config{}
	require.NoError(t, cfg.FromMap(cfgMap))
	require.NoError(t, cfg.Validate())

	result, err := (&checksocks5.SOCKS5Checker{}).Execute(ctx, cfg)
	require.NoError(t, err)

	return result
}

func listener(t *testing.T) string {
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

			_ = conn.Close()
		}
	}()

	return ln.Addr().String()
}

func TestHandshakeOnly(t *testing.T) {
	t.Parallel()

	srv := socks5test.Start(t)
	result := execute(t, t.Context(), srv.CheckConfig())

	require.Equal(t, checkerdef.StatusUp, result.Status, result.Output)
	require.Equal(t, "username", result.Output["auth"])
	require.Contains(t, result.Metrics, "connection_time_ms")
	require.Contains(t, result.Metrics, "handshake_time_ms")
	require.NotContains(t, result.Metrics, "connect_request_time_ms")
}

func TestConnectToTestTarget(t *testing.T) {
	t.Parallel()

	srv := socks5test.Start(t)
	srv.Forward("intranet.invalid:443", listener(t))

	cfg := srv.CheckConfig()
	cfg["testTarget"] = "intranet.invalid:443"

	result := execute(t, t.Context(), cfg)
	require.Equal(t, checkerdef.StatusUp, result.Status, result.Output)
	require.Contains(t, result.Metrics, "connect_request_time_ms")
	// The hostname reached the proxy unresolved.
	require.Equal(t, []string{"intranet.invalid:443"}, srv.Requested())
}

func TestWrongPasswordIsDownAtHandshake(t *testing.T) {
	t.Parallel()

	srv := socks5test.Start(t)
	cfg := srv.CheckConfig()
	cfg["password"] = "wrong"

	result := execute(t, t.Context(), cfg)
	require.Equal(t, checkerdef.StatusDown, result.Status)
	require.Equal(t, "handshake", result.Output["step"])
	require.Contains(t, result.Output[checkerdef.OutputKeyError], "authentication failed")
}

func TestMissingCredentialsIsDown(t *testing.T) {
	t.Parallel()

	srv := socks5test.Start(t)
	result := execute(t, t.Context(), map[string]any{"host": srv.Host, "port": float64(srv.Port)})

	require.Equal(t, checkerdef.StatusDown, result.Status)
	require.Contains(t, result.Output[checkerdef.OutputKeyError], "none of the offered authentication methods")
}

func TestConnectRefusedNamesTheReplyCode(t *testing.T) {
	t.Parallel()

	srv := socks5test.Start(t)
	srv.Reject("blocked.invalid:25", socks5.ReplyNotAllowed)

	cfg := srv.CheckConfig()
	cfg["testTarget"] = "blocked.invalid:25"

	result := execute(t, t.Context(), cfg)
	require.Equal(t, checkerdef.StatusDown, result.Status)
	require.Equal(t, "connect_request", result.Output["step"])
	require.Equal(t, int(socks5.ReplyNotAllowed), result.Output["reply_code"])
	require.Contains(t, result.Output[checkerdef.OutputKeyError], "connection not allowed by ruleset (reply code 2)")
}

func TestProxyNotListeningIsDown(t *testing.T) {
	t.Parallel()

	// The port is free once its listener is closed, but a parallel test (or
	// package) can bind it again before the check dials: the dial then
	// succeeds and the step is "handshake". Try a few fresh ports.
	var result *checkerdef.Result
	for range 5 {
		ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
		require.NoError(t, err)

		addr, _ := ln.Addr().(*net.TCPAddr)
		require.NoError(t, ln.Close())

		result = execute(t, t.Context(), map[string]any{"host": "127.0.0.1", "port": float64(addr.Port)})
		if result.Output["step"] == "connect" {
			break
		}
	}
	require.Equal(t, checkerdef.StatusDown, result.Status)
	require.Equal(t, "connect", result.Output["step"])
}

func TestNotASocksServerIsDown(t *testing.T) {
	t.Parallel()

	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })

	go func() {
		conn, acceptErr := ln.Accept()
		if acceptErr != nil {
			return
		}

		defer func() { _ = conn.Close() }()

		_, _ = bufio.NewReader(conn).ReadByte()
		_, _ = conn.Write([]byte("HTTP/1.1 400 Bad Request\r\n\r\n"))
	}()

	addr, _ := ln.Addr().(*net.TCPAddr)
	result := execute(t, t.Context(), map[string]any{
		"host": "127.0.0.1", "port": float64(addr.Port), "timeout": (2 * time.Second).String(),
	})
	require.Equal(t, checkerdef.StatusDown, result.Status)
	require.Contains(t, result.Output[checkerdef.OutputKeyError], "did not answer as a SOCKS5 proxy")
}

// A socks5 check that is itself tunneled reaches its proxy through the SSH
// bastion, by hostname, resolved on the far side.
func TestSocks5CheckThroughSSHTunnel(t *testing.T) {
	t.Parallel()

	proxy := socks5test.Start(t)
	bastion := sshtunneltest.Start(t)
	bastion.Forward("proxy.invalid:1080", proxy.Addr())

	ctx := checkerdef.WithTunnelDialer(t.Context(), bastion.Dialer(t))
	result := execute(t, ctx, map[string]any{
		"host": "proxy.invalid", "port": float64(1080), "username": proxy.Username, "password": proxy.Password,
	})

	require.Equal(t, checkerdef.StatusUp, result.Status, result.Output)
	require.Equal(t, []string{"proxy.invalid:1080"}, bastion.Requested())
}

func TestValidate(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		cfg   map[string]any
		field string
	}{
		{"missing host", map[string]any{}, "host"},
		{"bad port", map[string]any{"host": "h", "port": float64(70000)}, "port"},
		{"password without username", map[string]any{"host": "h", "password": "p"}, "username"},
		{"bad test target", map[string]any{"host": "h", "testTarget": "nope"}, "testTarget"},
		{"test target port", map[string]any{"host": "h", "testTarget": "a:0"}, "testTarget"},
		{"timeout too long", map[string]any{"host": "h", "timeout": "2m"}, "timeout"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			spec := &checkerdef.CheckSpec{Config: tc.cfg}
			err := (&checksocks5.SOCKS5Checker{}).Validate(spec)
			require.Error(t, err)
			require.Contains(t, err.Error(), tc.field)
		})
	}

	spec := &checkerdef.CheckSpec{Config: map[string]any{"host": "proxy.acme.test"}}
	require.NoError(t, (&checksocks5.SOCKS5Checker{}).Validate(spec))
	require.Equal(t, "SOCKS5: proxy.acme.test:1080", spec.Name)
	require.Equal(t, "socks5-proxy-acme-test", spec.Slug)
}

func TestConfigRoundTripAndSecrets(t *testing.T) {
	t.Parallel()

	cfg := &checksocks5.SOCKS5Config{}
	in := map[string]any{
		"host": "p", "port": 1081, "username": "u", "password": "s", "timeout": "5s", "testTarget": "a:1",
	}
	require.NoError(t, cfg.FromMap(in))
	require.Equal(t, in, cfg.GetConfig())
	require.Equal(t, []string{"password"}, cfg.SecretFields())
}
