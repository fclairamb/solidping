package checkjs

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef/proxytest"
	"github.com/fclairamb/solidping/server/internal/egress"
)

// proxiedJSWSHost resolves nowhere: only the test proxy can reach it.
const proxiedJSWSHost = "ws.example"

const proxiedWSScript = `
var ws = websocket.connect("wss://` + proxiedJSWSHost + `/feed", { tlsVerify: false });
if (!ws.ok) return { status: "down", output: { error: ws.error } };
ws.send("ping");
var frame = ws.receive({ timeout: "5s" });
ws.close();
return { status: frame.data === "ping" ? "up" : "down" };
`

// newProxiedJSWSS starts a wss echo target reachable only through an
// authenticated proxy set in the environment (spec 2026-12-01-01).
func newProxiedJSWSS(t *testing.T) *proxytest.Proxy {
	t.Helper()

	backend := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		conn, err := websocket.Accept(w, req, nil)
		if err != nil {
			return
		}

		defer func() { _ = conn.CloseNow() }()

		echoWSFrames(conn, req)
	}))
	t.Cleanup(backend.Close)

	proxy := proxytest.New(t, "acme", "s3cret")
	proxy.Route(proxiedJSWSHost+":443", backend.Listener.Addr().String())

	t.Setenv("HTTPS_PROXY", proxy.URL("acme", "s3cret"))
	t.Setenv("https_proxy", "")
	t.Setenv("NO_PROXY", "")
	t.Setenv("no_proxy", "")

	return proxy
}

func TestWebSocketGoesThroughTheEnvironmentProxy(t *testing.T) { //nolint:paralleltest // t.Setenv
	r := require.New(t)
	proxy := newProxiedJSWSS(t)

	result := runScriptWithContext(t.Context(), t, proxiedWSScript, 15*time.Second)

	r.Equal("up", result.Status.String(), "output: %#v", result.Output)
	r.Equal([]string{proxiedJSWSHost + ":443"}, proxy.Hits())
}

func TestWebSocketIgnoresTheProxyUnderAnEnforcingPolicy(t *testing.T) { //nolint:paralleltest // t.Setenv
	r := require.New(t)
	proxy := newProxiedJSWSS(t)

	ctx := egress.WithGuard(t.Context(), egress.New(false))
	result := runScriptWithContext(ctx, t, proxiedWSScript, 15*time.Second)

	r.Equal("down", result.Status.String(), "output: %#v", result.Output)
	r.Empty(proxy.Hits())
}
