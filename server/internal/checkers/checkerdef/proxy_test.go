package checkerdef

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef/proxytest"
	"github.com/fclairamb/solidping/server/internal/egress"
)

// proxiedHost resolves nowhere: the target is only reachable through the
// test proxy, which is the positive control that a request went through it.
const proxiedHost = "target.example"

const (
	proxyUser     = "acme"
	proxyPassword = "s3cret"
)

// proxyFixture is an HTTP and an HTTPS target reachable only through an
// authenticated proxy set in the environment.
type proxyFixture struct {
	proxy    *proxytest.Proxy
	httpURL  string
	httpsURL string
}

func newProxyFixture(t *testing.T) *proxyFixture {
	t.Helper()

	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "through the proxy")
	})

	plain := httptest.NewServer(handler)
	t.Cleanup(plain.Close)

	secure := httptest.NewTLSServer(handler)
	t.Cleanup(secure.Close)

	proxy := proxytest.New(t, proxyUser, proxyPassword)
	proxy.Route(proxiedHost+":80", plain.Listener.Addr().String())
	proxy.Route(proxiedHost+":443", secure.Listener.Addr().String())

	proxyURL := proxy.URL(proxyUser, proxyPassword)
	t.Setenv("HTTP_PROXY", proxyURL)
	t.Setenv("HTTPS_PROXY", proxyURL)
	t.Setenv("NO_PROXY", "")
	t.Setenv("http_proxy", "")
	t.Setenv("https_proxy", "")
	t.Setenv("no_proxy", "")

	return &proxyFixture{
		proxy:    proxy,
		httpURL:  "http://" + proxiedHost + "/",
		httpsURL: "https://" + proxiedHost + "/",
	}
}

func doGet(ctx context.Context, transport http.RoundTripper, url string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}

	resp, err := (&http.Client{Transport: transport}).Do(req)
	if err != nil {
		return "", err
	}

	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(resp.Body)

	return string(body), err
}

func TestHTTPTransportFor_GoesThroughTheEnvironmentProxy(t *testing.T) { //nolint:paralleltest // t.Setenv
	fixture := newProxyFixture(t)

	cases := []struct {
		name     string
		ctx      context.Context //nolint:containedctx // table input
		skipTLS  bool
		url      string
		wantHost string
	}{
		{"shared transport, plain http", context.Background(), false, fixture.httpURL, proxiedHost + ":80"},
		{"verifySsl false", context.Background(), true, fixture.httpsURL, proxiedHost + ":443"},
		{
			"pinned ipVersion", WithIPVersion(context.Background(), IPVersionIPv4), false,
			fixture.httpURL, proxiedHost + ":80",
		},
		{
			"permissive guard", egress.WithGuard(context.Background(), egress.New(true)), false,
			fixture.httpURL, proxiedHost + ":80",
		},
	}

	for _, tc := range cases { //nolint:paralleltest // the subtests share the fixture's t.Setenv
		t.Run(tc.name, func(t *testing.T) {
			r := require.New(t)
			before := len(fixture.proxy.Hits())

			body, err := doGet(tc.ctx, HTTPTransportFor(tc.ctx, tc.skipTLS), tc.url)
			r.NoError(err)
			r.Equal("through the proxy", body)
			r.Equal([]string{tc.wantHost}, fixture.proxy.Hits()[before:])
		})
	}
}

func TestHTTPProbeTransportFor_HTTP2GoesThroughTheEnvironmentProxy(t *testing.T) { //nolint:paralleltest // t.Setenv
	r := require.New(t)
	fixture := newProxyFixture(t)

	transport, release := HTTPProbeTransportFor(context.Background(), true, HTTPVersion2)
	defer release()

	// The target speaks HTTP/1.1 only, so the probe fails AFTER the proxy
	// tunneled it: what matters here is that it was tunneled at all.
	_, _ = doGet(context.Background(), transport, fixture.httpsURL)
	r.Equal([]string{proxiedHost + ":443"}, fixture.proxy.Hits())
}

func TestHTTPTransportFor_ProxyIgnoredUnderAnEnforcingGuard(t *testing.T) { //nolint:paralleltest // t.Setenv
	fixture := newProxyFixture(t)

	guard := egress.New(false)
	ctx := egress.WithGuard(context.Background(), guard)

	for _, skipTLS := range []bool{false, true} {
		_, err := doGet(ctx, HTTPTransportFor(ctx, skipTLS), fixture.httpsURL)
		require.Error(t, err, "the target resolves nowhere: only the proxy could have reached it")
	}

	pinned := WithIPVersion(ctx, IPVersionIPv4)
	_, err := doGet(pinned, HTTPTransportFor(pinned, false), fixture.httpURL)
	require.Error(t, err)

	transport, release := HTTPProbeTransportFor(ctx, true, HTTPVersion2)
	defer release()

	_, err = doGet(ctx, transport, fixture.httpsURL)
	require.Error(t, err)

	require.Empty(t, fixture.proxy.Hits(), "an enforcing policy must never send a check through the proxy")
}

func TestHTTPTransportFor_TunneledCheckIgnoresTheProxy(t *testing.T) { //nolint:paralleltest // t.Setenv
	r := require.New(t)
	fixture := newProxyFixture(t)

	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "through the tunnel")
	}))
	defer backend.Close()

	tunnel := DialerFunc(func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, backend.Listener.Addr().String())
	})
	ctx := WithTunnelDialer(context.Background(), tunnel)

	body, err := doGet(ctx, HTTPTransportFor(ctx, false), fixture.httpURL)
	r.NoError(err)
	r.Equal("through the tunnel", body)
	r.Empty(fixture.proxy.Hits())
}

func TestHTTPTransportFor_NoProxyIsHonored(t *testing.T) {
	fixture := newProxyFixture(t)
	t.Setenv("NO_PROXY", "example")

	_, err := doGet(context.Background(), HTTPTransportFor(context.Background(), false), fixture.httpURL)
	require.Error(t, err)
	require.Empty(t, fixture.proxy.Hits())
}

func TestHTTPTransportFor_WrongProxyPasswordIsRefused(t *testing.T) {
	r := require.New(t)
	fixture := newProxyFixture(t)
	t.Setenv("HTTP_PROXY", fixture.proxy.URL(proxyUser, "wrong"))

	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, fixture.httpURL, nil)
	r.NoError(err)

	resp, err := (&http.Client{Transport: HTTPTransportFor(context.Background(), false)}).Do(req)
	r.NoError(err)

	defer func() { _ = resp.Body.Close() }()

	r.Equal(http.StatusProxyAuthRequired, resp.StatusCode)
	r.Equal(1, fixture.proxy.Rejected())
}

func TestCheckHTTPTransport_FollowsTheRequestContextPolicy(t *testing.T) { //nolint:paralleltest // t.Setenv
	r := require.New(t)
	fixture := newProxyFixture(t)

	body, err := doGet(context.Background(), CheckHTTPTransport(), fixture.httpURL)
	r.NoError(err)
	r.Equal("through the proxy", body)
	r.Len(fixture.proxy.Hits(), 1)

	enforcing := egress.WithGuard(context.Background(), egress.New(false))
	_, err = doGet(enforcing, CheckHTTPTransport(), fixture.httpURL)
	r.Error(err)
	r.Len(fixture.proxy.Hits(), 1, "no proxy for a request of an execution under an enforcing policy")
}

func TestProxyFor(t *testing.T) { //nolint:paralleltest // t.Setenv
	r := require.New(t)

	r.NotNil(ProxyFor(context.Background()))
	r.NotNil(ProxyFor(egress.WithGuard(context.Background(), egress.New(true))))
	r.Nil(ProxyFor(egress.WithGuard(context.Background(), egress.New(false))))
	r.Nil(ProxyFor(WithTunnelDialer(context.Background(), &net.Dialer{})))
}

func TestProxyEnvSet(t *testing.T) {
	for _, name := range []string{"HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy"} {
		t.Setenv(name, "")
	}

	require.False(t, ProxyEnvSet())

	t.Setenv("https_proxy", "http://proxy.acme.com:3128")
	require.True(t, ProxyEnvSet())
}
