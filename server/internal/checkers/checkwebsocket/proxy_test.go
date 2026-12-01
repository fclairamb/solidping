package checkwebsocket

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef/proxytest"
	"github.com/fclairamb/solidping/server/internal/egress"
)

// proxiedWSHost resolves nowhere: only the test proxy can reach it.
const proxiedWSHost = "ws.example"

// newProxiedWSS starts a wss target reachable only through an authenticated
// proxy set in the environment (spec 2026-12-01-01).
func newProxiedWSS(t *testing.T) *proxytest.Proxy {
	t.Helper()

	backend := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		conn, err := websocket.Accept(w, req, nil)
		if err != nil {
			return
		}

		defer func() { _ = conn.CloseNow() }()

		_, _, _ = conn.Read(req.Context())
	}))
	t.Cleanup(backend.Close)

	proxy := proxytest.New(t, "acme", "s3cret")
	proxy.Route(proxiedWSHost+":443", backend.Listener.Addr().String())

	t.Setenv("HTTPS_PROXY", proxy.URL("acme", "s3cret"))
	t.Setenv("https_proxy", "")
	t.Setenv("NO_PROXY", "")
	t.Setenv("no_proxy", "")

	return proxy
}

func TestWebSocketChecker_TLSSkipVerifyGoesThroughTheProxy(t *testing.T) { //nolint:paralleltest // t.Setenv
	r := require.New(t)
	proxy := newProxiedWSS(t)

	result, err := (&WebSocketChecker{}).Execute(context.Background(),
		&WebSocketConfig{URL: "wss://" + proxiedWSHost + "/", TLSSkipVerify: true})
	r.NoError(err)
	r.Equal(checkerdef.StatusUp, result.Status, result.Output)
	r.Equal([]string{proxiedWSHost + ":443"}, proxy.Hits())
}

func TestWebSocketChecker_ProxyIgnoredUnderAnEnforcingPolicy(t *testing.T) { //nolint:paralleltest // t.Setenv
	r := require.New(t)
	proxy := newProxiedWSS(t)

	ctx := egress.WithGuard(context.Background(), egress.New(false))

	for _, skip := range []bool{false, true} {
		result, err := (&WebSocketChecker{}).Execute(ctx,
			&WebSocketConfig{URL: "wss://" + proxiedWSHost + "/", TLSSkipVerify: skip})
		r.NoError(err)
		r.NotEqual(checkerdef.StatusUp, result.Status)
	}

	r.Empty(proxy.Hits())
}

func TestWebSocketChecker_NoProxyIsHonored(t *testing.T) {
	r := require.New(t)
	proxy := newProxiedWSS(t)
	t.Setenv("NO_PROXY", proxiedWSHost)

	result, err := (&WebSocketChecker{}).Execute(context.Background(),
		&WebSocketConfig{URL: "wss://" + proxiedWSHost + "/", TLSSkipVerify: true})
	r.NoError(err)
	r.NotEqual(checkerdef.StatusUp, result.Status)
	r.Empty(proxy.Hits())
}
