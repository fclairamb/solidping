package checkbrowser

import (
	"net"
	neturl "net/url"
	"strings"
	"sync"

	"github.com/chromedp/cdproto/fetch"
	"golang.org/x/net/http/httpproxy"
)

// maxProxyAuthAttempts is how many proxy challenges one session answers with
// the proxy credentials. Chrome caches proxy credentials once they worked, so
// a healthy session answers one (a few with connections racing the first
// answer); a proxy that keeps challenging has refused them, and canceling
// ends the navigation instead of looping on a 407.
const maxProxyAuthAttempts = 3

// schemeSOCKS5 is the one non-HTTP proxy scheme Chrome and net/http both take.
const schemeSOCKS5 = "socks5"

// envProxy is the environment's outbound HTTP proxy (HTTP_PROXY, HTTPS_PROXY,
// NO_PROXY, spec 2026-12-01-01) translated for Chrome, which can take neither
// the environment nor credentials in --proxy-server: the rules and bypass
// list carry no userinfo, and the credentials are kept here to answer the
// proxy's 407 through Fetch.authRequired.
type envProxy struct {
	// rules is Chrome's proxy rules, scheme by scheme:
	// "http=http://proxy:3128,https=http://proxy:3128".
	rules string
	// bypass is Chrome's bypass list built from NO_PROXY.
	bypass string
	// creds is the credentials of each proxy, keyed by its origin
	// (scheme://host:port, see originOf).
	creds map[string]proxyCreds
	// display is the proxies' host:port, for error messages. Never userinfo.
	display string
}

type proxyCreds struct {
	username string
	password string
}

// proxyAuth is how the session's proxy credentials have been used so far.
type proxyAuth struct {
	mu         sync.Mutex
	attempts   int
	rejections int
}

// envProxyFromEnvironment reads the environment's proxy the way net/http does
// (httpproxy.FromEnvironment) and returns it in Chrome's terms, or nil when
// no proxy applies: none set, or NO_PROXY=*.
//
// It is per scheme rather than per URL because the session's proxy is set
// when its browser context is created, before the URL it navigates to is
// known (a script navigates wherever it likes): Chrome then picks, for each
// request, the proxy of its scheme, and NO_PROXY becomes its bypass list.
func envProxyFromEnvironment() *envProxy {
	cfg := httpproxy.FromEnvironment()

	if strings.TrimSpace(cfg.NoProxy) == "*" {
		return nil
	}

	proxy := &envProxy{creds: map[string]proxyCreds{}}

	var rules, display []string

	schemes := [][2]string{{schemeHTTP, cfg.HTTPProxy}, {schemeHTTPS, cfg.HTTPSProxy}}

	for i := range schemes {
		scheme, raw := schemes[i][0], schemes[i][1]

		parsed := parseProxyURL(raw)
		if parsed == nil {
			continue
		}

		server := parsed.Scheme + "://" + parsed.Host
		rules = append(rules, scheme+"="+server)
		display = appendUnique(display, parsed.Host)

		if parsed.User != nil && parsed.Scheme != schemeSOCKS5 {
			password, _ := parsed.User.Password()
			if origin, ok := originOf(server); ok {
				proxy.creds[origin] = proxyCreds{username: parsed.User.Username(), password: password}
			}
		}
	}

	if len(rules) == 0 {
		return nil
	}

	proxy.rules = strings.Join(rules, ";")
	proxy.bypass = chromeBypassList(cfg.NoProxy)
	proxy.display = strings.Join(display, ", ")

	return proxy
}

// parseProxyURL parses one proxy variable like httpproxy does: a value with
// no scheme is an http proxy. It returns nil for an empty or unusable value,
// and a URL whose port is always explicit.
func parseProxyURL(raw string) *neturl.URL {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}

	parsed, err := neturl.Parse(raw)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		parsed, err = neturl.Parse("http://" + raw)
		if err != nil {
			return nil
		}
	}

	parsed.Scheme = strings.ToLower(parsed.Scheme)

	switch parsed.Scheme {
	case schemeHTTP, schemeHTTPS, schemeSOCKS5:
	default:
		return nil
	}

	if parsed.Hostname() == "" {
		return nil
	}

	if parsed.Port() == "" {
		port := "80"

		switch parsed.Scheme {
		case schemeHTTPS:
			port = "443"
		case schemeSOCKS5:
			port = "1080"
		}

		parsed.Host = net.JoinHostPort(parsed.Hostname(), port)
	}

	return parsed
}

// chromeBypassList maps NO_PROXY to Chrome's bypass list. Go's rules: a
// domain matches itself and its subdomains, a leading dot only the
// subdomains, and an IP or CIDR is taken as is; Chrome needs the subdomain
// half spelled out as a wildcard. Loopback and localhost are bypassed by both
// without being listed.
func chromeBypassList(noProxy string) string {
	var out []string

	for _, entry := range strings.Split(noProxy, ",") {
		entry = strings.ToLower(strings.TrimSpace(entry))
		if entry == "" {
			continue
		}

		if _, _, err := net.ParseCIDR(entry); err == nil {
			out = append(out, entry)

			continue
		}

		host, port := entry, ""
		if h, p, err := net.SplitHostPort(entry); err == nil {
			host, port = h, p
		}

		if ip := net.ParseIP(host); ip != nil {
			out = append(out, entry)

			continue
		}

		suffix := ""
		if port != "" {
			suffix = ":" + port
		}

		if sub, ok := strings.CutPrefix(host, "."); ok {
			out = append(out, "*."+sub+suffix)

			continue
		}

		host = strings.TrimPrefix(host, "*.")
		out = append(out, host+suffix, "*."+host+suffix)
	}

	return strings.Join(out, ",")
}

func appendUnique(list []string, value string) []string {
	for _, existing := range list {
		if existing == value {
			return list
		}
	}

	return append(list, value)
}

// hasCredentials reports whether a proxy of p needs answering a 407.
func (p *envProxy) hasCredentials() bool {
	return p != nil && len(p.creds) > 0
}

// answerProxyChallenge answers a challenge whose source is a proxy: with the
// proxy credentials, only when the challenger is the configured proxy, and
// at most maxProxyAuthAttempts times per session. Basic credentials armed by
// a script never answer a proxy; proxy credentials never answer a server
// (answerChallenge only calls this for Source == Proxy).
func (s *Session) answerProxyChallenge(challenge *fetch.AuthChallenge) *fetch.AuthChallengeResponse {
	cancel := &fetch.AuthChallengeResponse{Response: fetch.AuthChallengeResponseResponseCancelAuth}

	if !s.envProxy.hasCredentials() {
		return cancel
	}

	origin, ok := originOf(challenge.Origin)
	if !ok {
		origin, ok = originOf("http://" + challenge.Origin)
	}

	if !ok {
		return cancel
	}

	creds, known := s.envProxy.creds[origin]
	if !known {
		return cancel
	}

	s.proxyAuth.mu.Lock()
	defer s.proxyAuth.mu.Unlock()

	if s.proxyAuth.attempts >= maxProxyAuthAttempts {
		s.proxyAuth.rejections++

		return cancel
	}

	s.proxyAuth.attempts++

	return &fetch.AuthChallengeResponse{
		Response: fetch.AuthChallengeResponseResponseProvideCredentials,
		Username: creds.username,
		Password: creds.password,
	}
}

// proxyRejections is the count of proxy challenges canceled because the
// attempts ran out.
func (s *Session) proxyRejections() int {
	s.proxyAuth.mu.Lock()
	defer s.proxyAuth.mu.Unlock()

	return s.proxyAuth.rejections
}
