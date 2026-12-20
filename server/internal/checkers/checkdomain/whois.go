package checkdomain

import (
	"context"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/likexian/whois"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
)

// defaultWHOISTimeout bounds a WHOIS query when the context carries no
// deadline (the library's own default).
const defaultWHOISTimeout = 30 * time.Second

// whoisReferralServer is IANA's WHOIS server, which names the WHOIS server of
// each TLD.
const whoisReferralServer = "whois.iana.org"

// whoisPort is the WHOIS port (RFC 3912).
const whoisPort = "43"

// maxReferralReplyBytes bounds IANA's answer for a TLD (a few KB in practice).
const maxReferralReplyBytes = 64 << 10

// whoisServerCacheTTL is how long the WHOIS server of a TLD is remembered.
const whoisServerCacheTTL = 24 * time.Hour

// whoisServerCache remembers which WHOIS server answers for a TLD, so a WHOIS
// check asks IANA once a day per TLD rather than on every run: IANA resets
// connections when it is asked too often.
type whoisServerCache struct {
	ttl time.Duration
	// referral is the server asked for a TLD's WHOIS server ("host" or
	// "host:port"); empty means whoisReferralServer.
	referral string

	mu      sync.Mutex
	servers map[string]cachedWHOISServer
}

type cachedWHOISServer struct {
	server string
	at     time.Time
}

//nolint:gochecknoglobals // deliberate process-lifetime cache, like defaultRDAPClient
var defaultWHOISServers = &whoisServerCache{ttl: whoisServerCacheTTL}

func (c *whoisServerCache) get(tld string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	entry, ok := c.servers[tld]
	if !ok || time.Since(entry.at) >= c.ttl {
		return "", false
	}

	return entry.server, true
}

func (c *whoisServerCache) put(tld, server string) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.servers == nil {
		c.servers = make(map[string]cachedWHOISServer)
	}

	c.servers[tld] = cachedWHOISServer{server: server, at: time.Now()}
}

// referralAddr is the "host:port" of the referral server.
func (c *whoisServerCache) referralAddr() string {
	addr := c.referral
	if addr == "" {
		addr = whoisReferralServer
	}

	if _, _, err := net.SplitHostPort(addr); err != nil {
		addr = net.JoinHostPort(addr, whoisPort)
	}

	return addr
}

// serverFor returns the WHOIS server of tld, from the cache or else from
// IANA's answer, read by query.
func (c *whoisServerCache) serverFor(tld string, query func(tld string) (string, error)) (string, error) {
	if server, ok := c.get(tld); ok {
		return server, nil
	}

	raw, err := query(tld)
	if err != nil {
		return "", fmt.Errorf("query for whois server failed: %w", err)
	}

	server := referralServer(raw)
	if server == "" {
		return "", fmt.Errorf("%w: .%s", whois.ErrWhoisServerNotFound, tld)
	}

	c.put(tld, server)

	return server, nil
}

// referralServer reads the "whois:" (or "refer:") line of IANA's answer for a
// TLD.
func referralServer(raw string) string {
	for _, key := range []string{"whois:", "refer:"} {
		for line := range strings.Lines(raw) {
			if value, ok := strings.CutPrefix(strings.TrimSpace(line), key); ok {
				if server := strings.TrimSpace(value); server != "" {
					return server
				}
			}
		}
	}

	return ""
}

// queryWHOIS runs a WHOIS lookup that honors ctx: every port-43 connection
// is dialed with ctx, its read/write deadlines are clamped to ctx's deadline,
// and it is closed as soon as ctx is done. The likexian client only knows its
// own fixed timeout, so without this a stalled WHOIS server held the checker
// past the check timeout. server is "host:port" or empty for the default
// IANA referral.
func queryWHOIS(ctx context.Context, domain, server string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}

	timeout := defaultWHOISTimeout
	if deadline, ok := ctx.Deadline(); ok {
		timeout = time.Until(deadline)
	}

	querier := &whoisQuerier{dialer: &contextDialer{ctx: ctx}, timeout: timeout, cache: defaultWHOISServers}

	raw, err := querier.query(domain, server)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return "", ctxErr
		}

		// The clamped read deadline can fire a hair before ctx's own timer.
		if deadline, ok := ctx.Deadline(); ok && !time.Now().Before(deadline) {
			return "", context.DeadlineExceeded
		}
	}

	return raw, err
}

// whoisQuerier runs WHOIS queries over one dialer and timeout.
type whoisQuerier struct {
	dialer  *contextDialer
	timeout time.Duration
	cache   *whoisServerCache
}

// query asks the WHOIS server of domain's TLD, found through the cache when
// server is empty.
func (q *whoisQuerier) query(domain, server string) (string, error) {
	if server == "" {
		var err error

		server, err = q.cache.serverFor(extractTLD(domain), q.askReferral)
		if err != nil {
			return "", err
		}
	}

	return whois.NewClient().SetDialer(q.dialer).SetTimeout(q.timeout).Whois(domain, server)
}

// askReferral sends a bare TLD to the referral server. The whois library
// cannot do it: it sends every dotless query to whois.iana.org, whatever
// server it is given.
func (q *whoisQuerier) askReferral(tld string) (string, error) {
	addr := q.cache.referralAddr()

	conn, err := q.dialer.Dial("tcp", addr)
	if err != nil {
		return "", fmt.Errorf("connect to %s failed: %w", addr, err)
	}

	defer func() { _ = conn.Close() }()

	if err = conn.SetDeadline(time.Now().Add(q.timeout)); err != nil {
		return "", fmt.Errorf("set deadline on %s: %w", addr, err)
	}

	if _, err = io.WriteString(conn, tld+"\r\n"); err != nil {
		return "", fmt.Errorf("send to %s failed: %w", addr, err)
	}

	raw, err := io.ReadAll(io.LimitReader(conn, maxReferralReplyBytes))
	if err != nil {
		return "", fmt.Errorf("read from %s failed: %w", addr, err)
	}

	return string(raw), nil
}

// contextDialer is a proxy.Dialer whose connections are bound to ctx.
type contextDialer struct {
	ctx context.Context //nolint:containedctx // the whois library's Dial has no ctx argument
}

// Dial opens a connection that ctx can cut, through the egress guard when
// the execution's policy is enforcing (issue 1640): WHOIS referral servers
// come from IANA's answer for the TLD, so an uncovered dial could reach a
// private address if that answer were ever malicious or DNS-controlled.
func (d *contextDialer) Dial(network, addr string) (net.Conn, error) {
	dialer := checkerdef.GuardDialerOr(d.ctx, &net.Dialer{})

	conn, err := dialer.DialContext(d.ctx, network, addr)
	if err != nil {
		return nil, err
	}

	return newContextConn(d.ctx, conn), nil
}

// contextConn closes the underlying connection when ctx is done and never
// lets a deadline extend past ctx's own.
type contextConn struct {
	net.Conn

	ctx  context.Context //nolint:containedctx // bound to the connection's lifetime
	stop func() bool
}

func newContextConn(ctx context.Context, conn net.Conn) *contextConn {
	return &contextConn{
		Conn: conn,
		ctx:  ctx,
		stop: context.AfterFunc(ctx, func() { _ = conn.Close() }),
	}
}

func (c *contextConn) clamp(t time.Time) time.Time {
	if deadline, ok := c.ctx.Deadline(); ok && (t.IsZero() || deadline.Before(t)) {
		return deadline
	}

	return t
}

// SetDeadline clamps t to ctx's deadline.
func (c *contextConn) SetDeadline(t time.Time) error { return c.Conn.SetDeadline(c.clamp(t)) }

// SetReadDeadline clamps t to ctx's deadline.
func (c *contextConn) SetReadDeadline(t time.Time) error {
	return c.Conn.SetReadDeadline(c.clamp(t))
}

// SetWriteDeadline clamps t to ctx's deadline.
func (c *contextConn) SetWriteDeadline(t time.Time) error {
	return c.Conn.SetWriteDeadline(c.clamp(t))
}

// Close releases the ctx watcher, then the connection.
func (c *contextConn) Close() error {
	c.stop()

	return c.Conn.Close()
}
