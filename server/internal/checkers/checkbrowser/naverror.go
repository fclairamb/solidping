package checkbrowser

import (
	"context"
	"errors"
	"fmt"
	neturl "net/url"
	"strings"
)

// ErrProxyAuthRejected is the environment proxy refusing its credentials:
// every allowed answer to its 407 got another challenge.
var ErrProxyAuthRejected = errors.New("the HTTP proxy refused its credentials")

// ErrNavigationNotConnected is a navigation that failed before the page got
// any response: the browser never connected to the target, or to the proxy
// in front of it (spec 2026-12-01-01).
var ErrNavigationNotConnected = errors.New("the navigation never connected")

// proxyNetErrors are Chrome's net errors that mean the proxy, not the target,
// failed.
//
//nolint:gochecknoglobals // constant table
var proxyNetErrors = map[string]string{
	"net::ERR_PROXY_CONNECTION_FAILED":              "could not connect to the HTTP proxy",
	"net::ERR_TUNNEL_CONNECTION_FAILED":             "the HTTP proxy could not open a connection to the target",
	"net::ERR_PROXY_AUTH_UNSUPPORTED":               "the HTTP proxy asked for an authentication scheme the browser does not support",
	"net::ERR_PROXY_AUTH_REQUESTED":                 "the HTTP proxy refused its credentials",
	"net::ERR_UNEXPECTED_PROXY_AUTH":                "the HTTP proxy refused its credentials",
	"net::ERR_PROXY_CERTIFICATE_INVALID":            "the HTTP proxy's TLS certificate is invalid",
	"net::ERR_MANDATORY_PROXY_CONFIGURATION_FAILED": "the HTTP proxy configuration failed",
}

// connectNetErrors are Chrome's net errors that mean nothing answered.
//
//nolint:gochecknoglobals // constant table
var connectNetErrors = []string{
	"net::ERR_NAME_NOT_RESOLVED",
	"net::ERR_NAME_RESOLUTION_FAILED",
	"net::ERR_CONNECTION_REFUSED",
	"net::ERR_CONNECTION_TIMED_OUT",
	"net::ERR_CONNECTION_RESET",
	"net::ERR_CONNECTION_CLOSED",
	"net::ERR_CONNECTION_FAILED",
	"net::ERR_ADDRESS_UNREACHABLE",
	"net::ERR_TIMED_OUT",
}

// navigationError turns a failed navigation into a message that names what
// failed when the page never got a response: the proxy (unreachable, or
// refusing its credentials) or the connection to the target. Anything else is
// returned unchanged. noResponse is whether the page got no main-document
// response during the navigation; it is what tells a navigation that timed
// out before connecting from a slow page.
//
// The original error stays wrapped (errors.Is keeps matching the context's
// deadline), and no message carries the proxy's userinfo.
func (s *Session) navigationError(rawURL string, err error, noResponse bool) error {
	host := rawURL
	if parsed, parseErr := neturl.Parse(rawURL); parseErr == nil && parsed.Host != "" {
		host = parsed.Host
	}

	via := ""
	if s.envProxy != nil {
		via = " through the HTTP proxy " + s.envProxy.display
	}

	if errors.Is(err, ErrProxyAuthRejected) {
		return fmt.Errorf("%w (%s) while navigating to %s", ErrProxyAuthRejected, s.envProxy.displayOrUnknown(), host)
	}

	msg := err.Error()

	for code, meaning := range proxyNetErrors {
		if strings.Contains(msg, code) {
			proxy := ""
			if s.envProxy != nil {
				proxy = " (" + s.envProxy.display + ")"
			}

			return fmt.Errorf("%w: %s%s while navigating to %s: %w", ErrNavigationNotConnected, meaning, proxy, host, err)
		}
	}

	for _, code := range connectNetErrors {
		if strings.Contains(msg, code) {
			return fmt.Errorf("%w: could not connect to %s%s: %w", ErrNavigationNotConnected, host, via, err)
		}
	}

	if noResponse && errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("%w: no response from %s%s before the timeout, the connection was never established: %w",
			ErrNavigationNotConnected, host, via, err)
	}

	return err
}

func (p *envProxy) displayOrUnknown() string {
	if p == nil || p.display == "" {
		return "proxy"
	}

	return "proxy " + p.display
}
