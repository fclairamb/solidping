package checkerdef

import (
	"context"
	"net/http"
	"net/url"
	"os"

	"golang.org/x/net/http/httpproxy"

	"github.com/fclairamb/solidping/server/internal/egress"
)

// ProxyEnvSet reports whether HTTP_PROXY or HTTPS_PROXY (either case) is
// set, i.e. whether checks would go through a proxy at all (spec
// 2026-12-01-01: there is no SolidPing setting of its own, only these and
// NO_PROXY, read the way net/http reads them).
func ProxyEnvSet() bool {
	for _, name := range []string{"HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy"} {
		if os.Getenv(name) != "" {
			return true
		}
	}

	return false
}

// EnvProxy is http.ProxyFromEnvironment, except that it reads the environment
// on every call instead of once per process. The cost is a handful of
// os.Getenv per request; what it buys is that a test's t.Setenv is honored,
// and that the policy rules below can be tested at all.
//
// Like net/http, it never proxies a request to localhost or a loopback
// address, and HTTPS_PROXY does not fall back to HTTP_PROXY.
func EnvProxy(req *http.Request) (*url.URL, error) {
	return httpproxy.FromEnvironment().ProxyFunc()(req.URL)
}

// checkProxyFunc is the Proxy of a check transport: the environment's proxy
// when the check is neither tunneled (the tunnel is its route) nor running
// under an enforcing egress policy (the guard must see, and refuse, the
// destination address, which a proxy would hide from it), nil otherwise.
func checkProxyFunc(dialer ContextDialer, guard *egress.Guard) func(*http.Request) (*url.URL, error) {
	if dialer != nil || guard.Enforcing() {
		return nil
	}

	return EnvProxy
}

// ProxyFor is checkProxyFunc for one execution: it reads the tunnel dialer
// and the egress guard off ctx. Every HTTP-speaking checker that builds its
// own transport (websocket, the JS websocket) sets it as the Proxy.
func ProxyFor(ctx context.Context) func(*http.Request) (*url.URL, error) {
	return checkProxyFunc(TunnelDialerFrom(ctx), egress.FromContext(ctx))
}

// requestProxy is the Proxy of the shared checkTransport. That transport is
// handed out both by HTTPTransportFor (never tunneled, never under an
// enforcing guard) and by CheckHTTPTransport to callers that have no
// execution context when they build their client (the domain check's RDAP
// client): the request's own context is what says whether this execution
// runs under an enforcing policy, so it is read here, per request.
func requestProxy(req *http.Request) (*url.URL, error) {
	ctx := req.Context()

	proxy := checkProxyFunc(TunnelDialerFrom(ctx), egress.FromContext(ctx))
	if proxy == nil {
		return nil, nil //nolint:nilnil // net/http's contract: nil URL, nil error means "no proxy"
	}

	return proxy(req)
}
