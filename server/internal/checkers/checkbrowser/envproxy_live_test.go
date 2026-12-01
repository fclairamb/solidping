package checkbrowser

import (
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef/proxytest"
)

// proxiedPageHost resolves nowhere: only the test proxy reaches it, so a page
// that loads proves the browser went through the proxy.
const proxiedPageHost = "target.example"

// liveProxy starts an authenticated proxy the browser can reach (every
// interface, addressed like browserReachableURL), routing proxiedPageHost to
// a page titled "proxied", and sets HTTP_PROXY with the given password.
func liveProxy(t *testing.T, password string) *proxytest.Proxy {
	t.Helper()

	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<!doctype html><html><head><title>proxied</title></head><body>ok</body></html>`))
	}))
	t.Cleanup(page.Close)

	var lc net.ListenConfig

	ln, err := lc.Listen(t.Context(), "tcp", ":0")
	require.NoError(t, err)

	proxy := proxytest.NewOnListener(t, ln, "acme", "s3cret")
	proxy.Route(proxiedPageHost+":80", page.Listener.Addr().String())

	reachable, err := url.Parse(browserReachableURL(t, "http://127.0.0.1:"+portOf(t, ln.Addr().String())))
	require.NoError(t, err)

	reachable.User = url.UserPassword("acme", password)
	setProxyEnv(t, reachable.String(), "", "")

	return proxy
}

func portOf(t *testing.T, addr string) string {
	t.Helper()

	_, port, err := net.SplitHostPort(addr)
	require.NoError(t, err)

	return port
}

// TestBrowserNavigatesThroughAnAuthenticatedProxy is spec 2026-12-01-01's
// live test: with HTTP_PROXY carrying credentials and a permissive policy,
// the browser reaches a host only the proxy can reach, answering its 407.
func TestBrowserNavigatesThroughAnAuthenticatedProxy(t *testing.T) { //nolint:paralleltest // t.Setenv
	settings, ok := liveBrowserSettings()
	if !ok {
		t.Skip(liveBrowserSkipReason)
	}

	r := require.New(t)

	withSettings(t, settings)
	widenChromeStart(t)

	proxy := liveProxy(t, "s3cret")

	ctx, cancel := contextWithTimeout(t, 60*time.Second)
	defer cancel()

	session, err := Open(ctx)
	r.NoError(err)

	defer session.Close()

	nav, err := session.Navigate(ctx, "http://"+proxiedPageHost+"/")
	r.NoError(err)
	r.Equal("proxied", nav.Title)
	r.Contains(proxy.Hits(), proxiedPageHost+":80")
	r.GreaterOrEqual(proxy.Rejected(), 1, "the proxy challenged, and the session answered")
}

func TestBrowserReportsAProxyRefusingItsCredentials(t *testing.T) { //nolint:paralleltest // t.Setenv
	settings, ok := liveBrowserSettings()
	if !ok {
		t.Skip(liveBrowserSkipReason)
	}

	r := require.New(t)

	withSettings(t, settings)
	widenChromeStart(t)

	liveProxy(t, "wrong")

	ctx, cancel := contextWithTimeout(t, 60*time.Second)
	defer cancel()

	session, err := Open(ctx)
	r.NoError(err)

	defer session.Close()

	_, err = session.Navigate(ctx, "http://"+proxiedPageHost+"/")
	r.Error(err)
	r.ErrorIs(err, ErrProxyAuthRejected)
	r.Contains(err.Error(), "proxy")
	r.NotContains(err.Error(), "wrong", "the error never carries the proxy password")
}
