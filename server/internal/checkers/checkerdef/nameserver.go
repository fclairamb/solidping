package checkerdef

import (
	"net"
	"net/netip"
	"strconv"
	"strings"
)

// defaultDNSPort is the port of a DNS server given without one.
const defaultDNSPort = "53"

// WithDefaultDNSPort adds port 53 to a DNS server address that has no port:
// "1.1.1.1" becomes "1.1.1.1:53" and "2001:db8::1", bracketed or not, becomes
// "[2001:db8::1]:53". Any other value is returned trimmed, for
// ValidateNameserver to judge. It is idempotent.
func WithDefaultDNSPort(nameserver string) string {
	nameserver = strings.TrimSpace(nameserver)
	if nameserver == "" {
		return ""
	}

	unbracketed := strings.TrimSuffix(strings.TrimPrefix(nameserver, "["), "]")
	if _, err := netip.ParseAddr(unbracketed); err == nil {
		return net.JoinHostPort(unbracketed, defaultDNSPort)
	}

	if !strings.Contains(nameserver, ":") {
		return net.JoinHostPort(nameserver, defaultDNSPort)
	}

	return nameserver
}

// ValidateNameserver refuses a `nameserver` value that is not a server address
// once WithDefaultDNSPort has been applied. Empty means the default resolver.
func ValidateNameserver(nameserver string) error {
	if nameserver == "" {
		return nil
	}

	host, portStr, err := net.SplitHostPort(WithDefaultDNSPort(nameserver))
	if err == nil && host != "" && !strings.ContainsAny(host, "/ \t") {
		if port, portErr := strconv.Atoi(portStr); portErr == nil && port >= 1 && port <= 65535 {
			return nil
		}
	}

	return NewConfigErrorf(
		"nameserver", "must be a server address with an optional port, like 192.0.2.1 or 192.0.2.1:53, got %s", nameserver,
	)
}
