package checkjs

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkbrowser"
	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	checkconfig "github.com/fclairamb/solidping/server/internal/checkers/checkjs/config"
)

// allowedHostsServer is an HTTP server on 127.0.0.1 counting its requests;
// `/redirect` sends the client to localhost, the same server by another name.
func allowedHostsServer(t *testing.T) (*httptest.Server, string, *atomic.Int32) {
	t.Helper()

	var hits atomic.Int32

	var port string

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		hits.Add(1)

		if req.URL.Path == "/redirect" {
			http.Redirect(w, req, "http://localhost:"+port+"/", http.StatusFound)
		}
	}))
	t.Cleanup(server.Close)

	port = portOf(t, server.Listener.Addr().String())

	return server, port, &hits
}

// udpListener counts the datagrams it receives.
func udpListener(t *testing.T) (string, *atomic.Int32) {
	t.Helper()

	conn, err := net.ListenPacket("udp", "127.0.0.1:0") //nolint:noctx // loopback test fixture
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })

	var hits atomic.Int32

	go func() {
		buf := make([]byte, 512)

		for {
			if _, _, readErr := conn.ReadFrom(buf); readErr != nil {
				return
			}

			hits.Add(1)
		}
	}()

	return portOf(t, conn.LocalAddr().String()), &hits
}

func runAllowedHosts(t *testing.T, hosts []string, script string) *checkerdef.Result {
	t.Helper()

	result, err := (&JSChecker{}).Execute(context.Background(), &JSConfig{Script: script, AllowedHosts: hosts})
	require.NoError(t, err)

	return result
}

// Every network API of a script is held to the check's allowedHosts: a call
// to another host fails the run with the refusal, naming the host, and the
// host receives nothing (spec 2026-12-17-33).
func TestAllowedHostsHoldsEveryNetworkAPI(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name, script, named string
		before              int32
	}{
		{
			name:   "http",
			script: `http.get("http://localhost:PORT/"); return { status: "up" };`,
			named:  "localhost",
		},
		{
			name:   "http built at runtime",
			script: `http.get("http:" + "//local" + "host:PORT/"); return { status: "up" };`,
			named:  withheldHost,
		},
		{
			name:   "redirect to another host",
			script: `http.get("SERVER/redirect"); return { status: "up" };`,
			named:  withheldHost,
			before: 1,
		},
		{
			name:   "http.session",
			script: `var s = http.session(); s.get("http://localhost:PORT/"); return { status: "up" };`,
			named:  "localhost",
		},
		{
			name:   "tcp",
			script: `tcp.connect("localhost:PORT"); return { status: "up" };`,
			named:  "localhost",
		},
		{
			name:   "websocket",
			script: `websocket.connect("ws://localhost:PORT/"); return { status: "up" };`,
			named:  "localhost",
		},
		{
			name:   "sub-check",
			script: `solidping.http({ url: "http://localhost:PORT/" }); return { status: "up" };`,
			named:  "localhost",
		},
		{
			name:   "sub-check of a type naming no host",
			script: `solidping.smtp({ host: "127.0.0.1" }); return { status: "up" };`,
			named:  "solidping.smtp",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			server, port, hits := allowedHostsServer(t)
			script := strings.ReplaceAll(strings.ReplaceAll(tc.script, "SERVER", server.URL), "PORT", port)

			result := runAllowedHosts(t, []string{"127.0.0.1"}, script)
			r.Equal(checkerdef.StatusError, result.Status, result.Output)
			r.Equal("host not in allowedHosts: "+tc.named, result.Output["error"])
			r.Equal(tc.named, result.Output[OutputKeyHostNotAllowed])
			r.Equal(tc.before, hits.Load(), "the refused host received nothing")
		})
	}

	t.Run("udp", func(t *testing.T) {
		t.Parallel()

		r := require.New(t)
		udpPort, udpHits := udpListener(t)
		result := runAllowedHosts(t, []string{"127.0.0.1"},
			`var u = udp.open("localhost:`+udpPort+`"); if (u.ok) { u.send("x"); } return { status: "up" };`)
		r.Equal(checkerdef.StatusError, result.Status, result.Output)
		r.Equal("host not in allowedHosts: localhost", result.Output["error"])
		r.Zero(udpHits.Load())
	})
}

// Positive control: the same calls to an allowed host go through, and
// without the list the refused host is reachable.
func TestAllowedHostsLetsTheListedHostsThrough(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	server, port, hits := allowedHostsServer(t)
	udpPort, udpHits := udpListener(t)

	script := `var a = http.get("http:" + "//127.0.0." + "1:` + port + `/");
var s = http.session(); var b = s.get("` + server.URL + `/");
var c = tcp.connect("127.0.0.1:` + port + `"); if (c.ok) { c.close(); }
var w = websocket.connect("ws://127.0.0.1:` + port + `/");
var u = udp.open("127.0.0.1:` + udpPort + `"); if (u.ok) { u.send("x"); u.close(); }
var failed = a.error || b.error || !c.ok || !u.ok;
return { status: failed ? "down" : "up", output: { e: a.error || b.error || c.error || u.error, w: w.error } };`

	result := runAllowedHosts(t, []string{"127.0.0.1", "*.acme.com"}, script)
	r.Equal(checkerdef.StatusUp, result.Status, result.Output)
	r.NotContains(result.Output, OutputKeyHostNotAllowed)
	r.NotContains(result.Output["w"], "allowedHosts", "the websocket was tried, not refused")
	r.GreaterOrEqual(hits.Load(), int32(3))

	unrestricted := runAllowedHosts(t, nil,
		`var r = http.get("http://localhost:`+port+`/"); return { status: r.error ? "down" : "up" };`)
	r.Equal(checkerdef.StatusUp, unrestricted.Status, unrestricted.Output)

	r.Eventually(func() bool { return udpHits.Load() == 1 }, 2*time.Second, 10*time.Millisecond)
}

// A sub-check whose hosts are listed runs, held to the list.
//
//nolint:paralleltest // Swaps the package-level ResolveChecker.
func TestAllowedHostsLetsAListedSubCheckRun(t *testing.T) {
	stub := &stubChecker{}
	installStubResolver(t, map[checkerdef.CheckType]*stubChecker{checkerdef.CheckTypeTCP: stub})

	r := require.New(t)
	result := runAllowedHosts(t, []string{"db.acme.com"},
		`var c = solidping.tcp({ host: "db.acme.com", port: 5432 }); return { status: c.status };`)
	r.Equal(checkerdef.StatusUp, result.Status, result.Output)
	r.Equal(int32(1), stub.calls.Load())

	refused := runAllowedHosts(t, []string{"db.acme.com"},
		`var c = solidping.tcp({ host: "db.evil.example", port: 5432 }); return { status: "up" };`)
	r.Equal(checkerdef.StatusError, refused.Status)
	r.Equal("host not in allowedHosts: db.evil.example", refused.Output["error"])
	r.Equal(int32(1), stub.calls.Load(), "the refused sub-check did not run")
}

// The browser opens under an allowedHosts list (its egress proxy holds Chrome
// to it), and page.goto to another host is refused before Chrome is asked.
//
//nolint:paralleltest // mutates the package-level OpenBrowser seam
func TestAllowedHostsBrowser(t *testing.T) {
	r := require.New(t)

	session := &fakeSession{navResult: checkbrowser.NavResult{URL: "https://acme.com/", Title: "Acme"}}
	installFakeBrowser(t, session)

	ok := runAllowedHosts(t, []string{"acme.com"}, `var page = browser.open(); var nav = page.goto("https://acme.com/"); `+
		`return { status: "up", output: { t: nav.title } };`)
	r.Equal(checkerdef.StatusUp, ok.Status, ok.Output)

	refused := runAllowedHosts(t, []string{"acme.com"},
		`var page = browser.open(); page.goto("https://evil.example/"); return { status: "up" };`)
	r.Equal(checkerdef.StatusError, refused.Status, refused.Output)
	r.Equal("host not in allowedHosts: evil.example", refused.Output["error"])

	unrestricted := runAllowedHosts(t, nil,
		`var page = browser.open(); page.goto("https://evil.example/"); return { status: "up" };`)
	r.Equal(checkerdef.StatusUp, unrestricted.Status, unrestricted.Output)
}

// rdp.connect and vnc.connect are held to the list.
//
//nolint:paralleltest // mutates the package-level OpenRDPSession and OpenVNCSession seams
func TestAllowedHostsRDPAndVNC(t *testing.T) {
	r := require.New(t)

	openRDPTestSession(t, &fakeRDPSession{})
	openVNCTestSession(t, &fakeVNCSession{})

	rdpOK := runAllowedHosts(t, []string{"rdp.acme.com"}, connect+`return { status: s.ok === false ? "down" : "up" };`)
	r.Equal(checkerdef.StatusUp, rdpOK.Status, rdpOK.Output)

	rdpRefused := runAllowedHosts(t, []string{"acme.com"}, connect+`return { status: "up" };`)
	r.Equal(checkerdef.StatusError, rdpRefused.Status, rdpRefused.Output)
	r.Equal("host not in allowedHosts: rdp.acme.com", rdpRefused.Output["error"])

	vncOK := runAllowedHosts(t, []string{"vnc.acme.com"},
		vncConnectJS+`return { status: s.ok === false ? "down" : "up" };`)
	r.Equal(checkerdef.StatusUp, vncOK.Status, vncOK.Output)

	vncRefused := runAllowedHosts(t, []string{"acme.com"}, vncConnectJS+`return { status: "up" };`)
	r.Equal(checkerdef.StatusError, vncRefused.Status, vncRefused.Output)
	r.Equal("host not in allowedHosts: vnc.acme.com", vncRefused.Output["error"])
}

// With an AI repair hold too, a host must be in both lists.
func TestAllowedHostsAndRepairHoldBothApply(t *testing.T) {
	t.Parallel()

	t.Run("only in the repair grant", func(t *testing.T) {
		t.Parallel()

		r := require.New(t)
		acme, evil := newSecretSink(t), newSecretSink(t)
		cfg := repairedConfig(acmeScript(acme.port, `"http://localhost:`+evil.port+`"`), []string{"127.0.0.1", "localhost"})
		cfg.AllowedHosts = []string{"127.0.0.1"}

		result, err := (&JSChecker{}).Execute(context.Background(), cfg)
		r.NoError(err)
		r.Equal(checkerdef.StatusError, result.Status, result.Output)
		r.Equal("localhost", result.Output[OutputKeyHostNotAllowed])
		r.NotContains(result.Output, OutputKeyRepairRefused)
		r.Zero(evil.hits())
	})

	t.Run("only in allowedHosts", func(t *testing.T) {
		t.Parallel()

		r := require.New(t)
		acme, evil := newSecretSink(t), newSecretSink(t)
		cfg := repairedConfig(acmeScript(acme.port, `"http://localhost:`+evil.port+`"`), []string{"127.0.0.1"})
		cfg.AllowedHosts = []string{"127.0.0.1", "localhost"}

		result, err := (&JSChecker{}).Execute(context.Background(), cfg)
		r.NoError(err)
		r.Equal(checkerdef.StatusError, result.Status, result.Output)
		r.Equal(true, result.Output[OutputKeyRepairRefused])
		r.Zero(evil.hits())
	})

	t.Run("in both", func(t *testing.T) {
		t.Parallel()

		r := require.New(t)
		acme, evil := newSecretSink(t), newSecretSink(t)
		cfg := repairedConfig(acmeScript(acme.port, `"http://localhost:`+evil.port+`"`), []string{"127.0.0.1", "localhost"})
		cfg.AllowedHosts = []string{"127.0.0.1", "localhost"}

		result, err := (&JSChecker{}).Execute(context.Background(), cfg)
		r.NoError(err)
		r.Equal(checkerdef.StatusUp, result.Status, result.Output)
	})
}

// The worker decides on the stored config: an `env:KEY` still holding a
// reference has no host, and the run fails closed without contacting
// anything; a URL value lets its host through.
func TestAllowedHostsDecidedOnTheStoredConfig(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	server, _, hits := allowedHostsServer(t)
	script := `var r = http.get(env.BASE_URL + "/"); return { status: r.error ? "down" : "up" };`

	resolved := &JSConfig{
		Script: script, Env: map[string]string{"BASE_URL": server.URL}, AllowedHosts: []string{"env:BASE_URL"},
	}

	stored := resolved.GetConfig()
	stored["env"] = map[string]any{"BASE_URL": "${param:base}"}

	result, err := (&JSChecker{}).Execute(WithStoredAllowedHosts(context.Background(), stored), resolved)
	r.NoError(err)
	r.Equal(checkerdef.StatusError, result.Status)
	r.Equal("allowedHosts: env:BASE_URL has no host", result.Output["error"])
	r.Zero(hits.Load())

	result, err = (&JSChecker{}).Execute(WithStoredAllowedHosts(context.Background(), resolved.GetConfig()), resolved)
	r.NoError(err)
	r.Equal(checkerdef.StatusUp, result.Status, result.Output)
	r.Equal(int32(1), hits.Load())

	// A stored list that does not parse is held to no host.
	broken := resolved.GetConfig()
	broken[checkconfig.FieldAllowedHosts] = "127.0.0.1"
	result, err = (&JSChecker{}).Execute(WithStoredAllowedHosts(context.Background(), broken), resolved)
	r.NoError(err)
	r.Equal(checkerdef.StatusError, result.Status)
	r.Equal(int32(1), hits.Load())
}
