package checkerdef

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/quic-go/quic-go"

	"github.com/fclairamb/solidping/server/internal/egress"
)

// Connection reuse between probes (issue 1291).
//
// A check that opts into `reuseConnections` gets a transport of its own, kept
// across executions, instead of the per-probe fresh connection every other
// check uses. Its own, never a shared one, so that:
//   - a probe that did not finish cleanly throws away exactly this check's
//     connections (DiscardKeepAlive): a stream an HTTP/2 timeout stranded
//     (spec 2026-09-28-04) cannot reach the next probe;
//   - the age cap below closes this check's connection, not someone else's.
//
// A transport is kept at most keepAliveMaxAge, then rebuilt, so the DNS
// lookup, the connect and the TLS handshake (certificate included) are still
// exercised at least that often. One not used for keepAliveIdleEviction is
// dropped by the sweep (the check was deleted, paused, or changed transport).
const (
	keepAliveMaxAge       = 10 * time.Minute
	keepAliveIdleTimeout  = 90 * time.Second
	keepAliveIdleEviction = 3 * time.Minute
	keepAliveSweepEvery   = time.Minute

	// HTTP/2 health pings: a connection silent for keepAliveH2ReadIdle gets a
	// PING, and is closed when the PONG does not come back in time.
	keepAliveH2ReadIdle    = 15 * time.Second
	keepAliveH2PingTimeout = 5 * time.Second
)

type checkUIDKey struct{}

// WithCheckUID returns a context carrying the UID of the check being executed.
// The worker sets it; a checker that keeps state per check (the HTTP
// keep-alive pool) reads it with CheckUIDFrom.
func WithCheckUID(ctx context.Context, checkUID string) context.Context {
	return context.WithValue(ctx, checkUIDKey{}, checkUID)
}

// CheckUIDFrom returns the UID WithCheckUID put on ctx, or "".
func CheckUIDFrom(ctx context.Context) string {
	uid, _ := ctx.Value(checkUIDKey{}).(string)

	return uid
}

// KeepAlive is one check's pooled transport, as handed to a probe.
type KeepAlive struct {
	// Transport is the round-tripper the probe runs on.
	Transport http.RoundTripper
	// Existing is true when the transport already served an earlier probe, so
	// the probe may ride a connection opened before it.
	Existing bool

	key   string
	entry *keepAliveEntry
}

// keepAliveEntry is one kept connection of the registry. The registry has two
// classes of entry that share its map, its sweep and its discard, and nothing
// of their policy (spec 2026-12-13-07):
//   - evictable (HTTP `reuseConnections`): a cache. Rebuilt at keepAliveMaxAge,
//     dropped after keepAliveIdleEviction without a probe;
//   - pinned (a broker check, see pinned.go): state. It has no max age, and is
//     closed only when its check stopped running for idleLimit.
type keepAliveEntry struct {
	transport http.RoundTripper
	close     func()
	proxy     func(*http.Request) (*url.URL, error)
	created   time.Time

	// pinned entries only.
	pinned    bool
	idleLimit time.Duration
	conn      PinnedConn
	tag       string

	mu       sync.Mutex
	lastUsed time.Time
	remoteIP string
}

type keepAlivePool struct {
	mu        sync.Mutex
	entries   map[string]*keepAliveEntry
	lastSweep time.Time
	now       func() time.Time

	// sweepStop stops the background sweep of pinned entries. It is nil when
	// no sweep runs, which is whenever the registry holds no pinned entry.
	sweepStop chan struct{}
}

var defaultKeepAlivePool = &keepAlivePool{ //nolint:gochecknoglobals // process-wide pool, like checkTransport
	entries: make(map[string]*keepAliveEntry),
	now:     time.Now,
}

// KeepAliveFor returns the pooled transport of the check executing on ctx,
// building it when there is none, the one there is too old, or the probe's
// transport settings changed. ok is false when the probe cannot reuse a
// connection: no check UID on ctx (the public tools endpoint, tests) or a
// tunneled execution (the tunnel is torn down after every execution). The
// caller then runs the usual fresh-connection probe.
func KeepAliveFor(
	ctx context.Context, skipTLSVerify bool, httpVersion HTTPVersion,
) (*KeepAlive, bool) {
	return defaultKeepAlivePool.get(ctx, skipTLSVerify, httpVersion)
}

func (p *keepAlivePool) get(ctx context.Context, skipTLSVerify bool, httpVersion HTTPVersion) (*KeepAlive, bool) {
	checkUID := CheckUIDFrom(ctx)
	if checkUID == "" || TunnelDialerFrom(ctx) != nil {
		return nil, false
	}

	version := IPVersionFrom(ctx)
	guard := egress.FromContext(ctx)
	// The guard is the worker's, so it only changes with the process; it is
	// part of the key so a test that swaps guards never shares a transport.
	key := fmt.Sprintf("%s|%t|%s|%s|%p", checkUID, skipTLSVerify, httpVersion.Normalized(), version, guard)

	now := p.now()

	p.mu.Lock()
	defer p.mu.Unlock()

	p.sweepLocked(now)

	if entry, exists := p.entries[key]; exists {
		if now.Sub(entry.created) < keepAliveMaxAge {
			entry.mu.Lock()
			entry.lastUsed = now
			entry.mu.Unlock()

			return &KeepAlive{Transport: entry.transport, Existing: true, key: key, entry: entry}, true
		}

		delete(p.entries, key)
		entry.close()
	}

	entry := newKeepAliveEntry(skipTLSVerify, httpVersion, version, guard, now)
	p.entries[key] = entry

	return &KeepAlive{Transport: entry.transport, key: key, entry: entry}, true
}

// sweepLocked closes the transports nobody used for keepAliveIdleEviction.
// It runs at most once per keepAliveSweepEvery, from the probes themselves.
func (p *keepAlivePool) sweepLocked(now time.Time) {
	if now.Sub(p.lastSweep) < keepAliveSweepEvery {
		return
	}

	p.sweepNowLocked(now)
}

// sweepNowLocked closes every entry idle for longer than its class allows:
// keepAliveIdleEviction for an evictable entry, its own idleLimit for a pinned
// one.
func (p *keepAlivePool) sweepNowLocked(now time.Time) {
	p.lastSweep = now

	for key, entry := range p.entries {
		entry.mu.Lock()
		idle := now.Sub(entry.lastUsed)
		entry.mu.Unlock()

		limit := keepAliveIdleEviction
		if entry.pinned {
			limit = entry.idleLimit
		}

		if idle >= limit {
			delete(p.entries, key)
			entry.close()
		}
	}
}

func (p *keepAlivePool) discard(key string, entry *keepAliveEntry) {
	p.mu.Lock()
	if current, exists := p.entries[key]; exists && current == entry {
		delete(p.entries, key)
	}
	p.mu.Unlock()

	entry.close()
}

// Discard closes this check's transport and forgets it, so the next probe
// opens a fresh connection. Called after any probe that did not finish
// cleanly, and when the target's address moved.
func (k *KeepAlive) Discard() {
	if k == nil || k.entry == nil {
		return
	}

	defaultKeepAlivePool.discard(k.key, k.entry)
}

// RemoteIP is the address the pooled connection was opened to, "" when no
// probe recorded one yet.
func (k *KeepAlive) RemoteIP() string {
	k.entry.mu.Lock()
	defer k.entry.mu.Unlock()

	return k.entry.remoteIP
}

// SetRemoteIP records the address the pooled connection was opened to.
func (k *KeepAlive) SetRemoteIP(ip string) {
	k.entry.mu.Lock()
	defer k.entry.mu.Unlock()

	k.entry.remoteIP = ip
}

// Proxied reports whether req goes through an HTTP proxy: the connection's
// address is then the proxy's, and comparing it with the target's DNS answer
// means nothing.
func (k *KeepAlive) Proxied(req *http.Request) bool {
	if k.entry.proxy == nil {
		return false
	}

	proxy, err := k.entry.proxy(req)

	return err == nil && proxy != nil
}

func newKeepAliveEntry(
	skipTLSVerify bool, httpVersion HTTPVersion, version IPVersion, guard *egress.Guard, now time.Time,
) *keepAliveEntry {
	entry := &keepAliveEntry{created: now, lastUsed: now}

	switch httpVersion.Normalized() {
	case HTTPVersion3:
		transport := buildHTTP3Transport(skipTLSVerify, version, guard)
		transport.QUICConfig = &quic.Config{MaxIdleTimeout: keepAliveIdleTimeout}
		entry.transport = transport
		entry.close = func() { _ = transport.Close() }
	case HTTPVersion2:
		transport := buildHTTP2Transport(nil, skipTLSVerify, version, guard)
		transport.DisableKeepAlives = false
		transport.IdleConnTimeout = keepAliveIdleTimeout
		transport.HTTP2 = &http.HTTP2Config{
			SendPingTimeout: keepAliveH2ReadIdle,
			PingTimeout:     keepAliveH2PingTimeout,
		}
		entry.transport = transport
		entry.close = transport.CloseIdleConnections
		entry.proxy = transport.Proxy
	case HTTPVersion11:
		setKeepAliveHTTP1(entry, skipTLSVerify, version, guard)
	default:
		setKeepAliveHTTP1(entry, skipTLSVerify, version, guard)
	}

	return entry
}

// setKeepAliveHTTP1 gives entry a pooled HTTP/1.1 transport: one idle
// connection kept for keepAliveIdleTimeout.
func setKeepAliveHTTP1(entry *keepAliveEntry, skipTLSVerify bool, version IPVersion, guard *egress.Guard) {
	transport := &http.Transport{
		TLSNextProto:        noHTTP2(),
		Proxy:               checkProxyFunc(nil, guard),
		DialContext:         probeDialContext(nil, version, guard),
		TLSClientConfig:     probeTLSConfig(skipTLSVerify),
		TLSHandshakeTimeout: probeTLSHandshakeTimeout,
		MaxIdleConnsPerHost: 1,
		IdleConnTimeout:     keepAliveIdleTimeout,
	}
	entry.transport = transport
	entry.close = transport.CloseIdleConnections
	entry.proxy = transport.Proxy
}

// IPOfAddr returns the IP of an "ip:port" address, "" when it has none.
func IPOfAddr(addr string) string {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return ""
	}

	if ip := net.ParseIP(host); ip != nil {
		return ip.String()
	}

	return ""
}
