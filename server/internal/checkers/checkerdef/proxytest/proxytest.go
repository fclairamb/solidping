// Package proxytest is an authenticated HTTP forward proxy for tests (spec
// 2026-12-01-01): CONNECT tunnels and absolute-URI requests, Basic
// Proxy-Authorization, and a route table so a target is only reachable
// THROUGH the proxy (its name resolves nowhere else), which is what makes "the
// check went through the proxy" provable.
package proxytest

import (
	"context"
	"encoding/base64"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

// Proxy is a running test proxy.
type Proxy struct {
	server   *httptest.Server
	user     string
	password string

	mu       sync.Mutex
	routes   map[string]string
	hits     []string
	rejected int
}

// New starts a proxy requiring user:password (no auth when user is empty).
// It is closed when the test ends.
func New(t *testing.T, user, password string) *Proxy {
	t.Helper()

	proxy := &Proxy{user: user, password: password, routes: map[string]string{}}
	proxy.server = httptest.NewServer(http.HandlerFunc(proxy.serve))
	t.Cleanup(proxy.server.Close)

	return proxy
}

// NewOnListener is New serving on ln, e.g. on every interface so a browser in
// a container can reach it.
func NewOnListener(t *testing.T, ln net.Listener, user, password string) *Proxy {
	t.Helper()

	proxy := &Proxy{user: user, password: password, routes: map[string]string{}}
	proxy.server = httptest.NewUnstartedServer(http.HandlerFunc(proxy.serve))
	proxy.server.Listener = ln
	proxy.server.Start()
	t.Cleanup(proxy.server.Close)

	return proxy
}

// URL is the proxy's URL with the given credentials in its userinfo (none
// when user is empty), the way an operator writes HTTPS_PROXY.
func (p *Proxy) URL(user, password string) string {
	parsed, _ := url.Parse(p.server.URL)
	if user != "" {
		parsed.User = url.UserPassword(user, password)
	}

	return parsed.String()
}

// Addr is the proxy's host:port.
func (p *Proxy) Addr() string {
	return p.server.Listener.Addr().String()
}

// Route makes hostport (e.g. "target.example:443") reachable through the
// proxy, forwarded to addr.
func (p *Proxy) Route(hostport, addr string) {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.routes[strings.ToLower(hostport)] = addr
}

// Hits is every host:port the proxy was asked for, authenticated or not.
func (p *Proxy) Hits() []string {
	p.mu.Lock()
	defer p.mu.Unlock()

	return append([]string(nil), p.hits...)
}

// Rejected is how many requests were answered 407.
func (p *Proxy) Rejected() int {
	p.mu.Lock()
	defer p.mu.Unlock()

	return p.rejected
}

func (p *Proxy) serve(w http.ResponseWriter, r *http.Request) {
	target := r.Host
	if r.Method != http.MethodConnect && r.URL.Host != "" {
		target = r.URL.Host
		if r.URL.Port() == "" {
			target = net.JoinHostPort(r.URL.Hostname(), "80")
		}
	}

	p.mu.Lock()
	p.hits = append(p.hits, target)
	addr, routed := p.routes[strings.ToLower(target)]
	p.mu.Unlock()

	if !p.authorized(r) {
		p.mu.Lock()
		p.rejected++
		p.mu.Unlock()

		w.Header().Set("Proxy-Authenticate", `Basic realm="proxytest"`)
		w.WriteHeader(http.StatusProxyAuthRequired)

		return
	}

	if !routed {
		http.Error(w, "no route to "+target, http.StatusBadGateway)

		return
	}

	if r.Method == http.MethodConnect {
		p.tunnel(w, addr)

		return
	}

	p.forward(w, r, addr)
}

func (p *Proxy) authorized(r *http.Request) bool {
	if p.user == "" {
		return true
	}

	header := r.Header.Get("Proxy-Authorization")

	encoded, ok := strings.CutPrefix(header, "Basic ")
	if !ok {
		return false
	}

	decoded, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return false
	}

	return string(decoded) == p.user+":"+p.password
}

func (p *Proxy) tunnel(w http.ResponseWriter, addr string) {
	upstream, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)

		return
	}

	hijacker, ok := w.(http.Hijacker)
	if !ok {
		_ = upstream.Close()

		http.Error(w, "no hijack", http.StatusInternalServerError)

		return
	}

	client, buffered, err := hijacker.Hijack()
	if err != nil {
		_ = upstream.Close()

		return
	}

	_, _ = client.Write([]byte("HTTP/1.1 200 Connection established\r\n\r\n"))

	go func() {
		if buffered.Reader.Buffered() > 0 {
			pending, _ := buffered.Peek(buffered.Reader.Buffered())
			_, _ = upstream.Write(pending)
		}

		_, _ = io.Copy(upstream, client)
		_ = upstream.Close()
	}()

	go func() {
		_, _ = io.Copy(client, upstream)
		_ = client.Close()
	}()
}

func (p *Proxy) forward(w http.ResponseWriter, r *http.Request, addr string) {
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, addr)
		},
	}
	defer transport.CloseIdleConnections()

	out := r.Clone(r.Context())
	out.RequestURI = ""
	out.Header.Del("Proxy-Authorization")
	out.Header.Del("Proxy-Connection")

	resp, err := transport.RoundTrip(out)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)

		return
	}

	defer func() { _ = resp.Body.Close() }()

	for key, values := range resp.Header {
		for _, value := range values {
			w.Header().Add(key, value)
		}
	}

	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}
