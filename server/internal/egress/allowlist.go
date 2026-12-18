package egress

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"
)

// ErrHostNotAllowed is the sentinel a HostAllowlist refusal matches with
// errors.Is.
var ErrHostNotAllowed = errors.New("host not allowed while secrets are loaded")

// HostNotAllowedError is a connection the execution's HostAllowlist refused.
// Target is the host, or the API, that was refused.
type HostNotAllowedError struct {
	Target string
	// Reason replaces the sentinel's text in Error, for a list that is not
	// about loaded secrets (a check's own allowedHosts).
	Reason string
}

func (e *HostNotAllowedError) Error() string {
	if e.Reason != "" {
		return e.Reason + ": " + e.Target
	}

	return ErrHostNotAllowed.Error() + ": " + e.Target
}

// Is makes errors.Is(err, ErrHostNotAllowed) match.
func (e *HostNotAllowedError) Is(target error) bool {
	return target == ErrHostNotAllowed
}

// HostAllowlist holds one execution to a fixed set of hosts. The AI authoring
// loops put one on the context of every run that gets real secret values, so
// a script built at runtime (concatenated URLs, hosts read from a response,
// dynamic env keys) still cannot send those values to a host nobody vetted.
//
// It is checked on the host NAME, before any resolution, so a refused name
// does not even leave as a DNS query. A nil *HostAllowlist allows everything.
//
// Lists chain (Within): a host must then pass every list of the chain, and a
// refusal is recorded on the list that refused it, so each owner reports its
// own refusals.
type HostAllowlist struct {
	hosts map[string]struct{}
	// suffixes are the `*.acme.com` entries, kept as ".acme.com".
	suffixes []string
	// indirect lets a browser or a sub-check run, held to the list through
	// the browser's egress proxy and the sub-check's target hosts.
	indirect bool
	// reason is the refusal text of this list (Reason of its errors).
	reason string
	// within is the list this one is chained to.
	within *HostAllowlist

	mu      sync.Mutex
	refused *HostNotAllowedError
}

// wildcardPrefix opens a single-suffix wildcard entry (`*.acme.com`).
const wildcardPrefix = "*."

// NewHostAllowlist builds an allowlist of hosts (names or IP literals, case
// and a trailing dot ignored). An entry `*.acme.com` allows every name under
// acme.com, not acme.com itself. An empty list allows nothing.
func NewHostAllowlist(hosts []string) *HostAllowlist {
	list := &HostAllowlist{hosts: make(map[string]struct{}, len(hosts))}

	for _, host := range hosts {
		if suffix, ok := strings.CutPrefix(strings.TrimSpace(host), wildcardPrefix); ok {
			if normalized := normalizeHost(suffix); normalized != "" && normalized != "*" {
				list.suffixes = append(list.suffixes, "."+normalized)
			}

			continue
		}

		if normalized := normalizeHost(host); normalized != "" {
			list.hosts[normalized] = struct{}{}
		}
	}

	return list
}

// AllowIndirect lets a run held to this list open a browser (through the
// egress proxy, which checks every connection against the list) and run
// sub-checks whose target hosts are in the list. Returns the list.
func (a *HostAllowlist) AllowIndirect() *HostAllowlist {
	a.indirect = true

	return a
}

// WithReason sets the text of this list's refusals. Returns the list.
func (a *HostAllowlist) WithReason(reason string) *HostAllowlist {
	a.reason = reason

	return a
}

// Within chains this list to other (nil allowed): a host must pass both.
// Returns the list.
func (a *HostAllowlist) Within(other *HostAllowlist) *HostAllowlist {
	a.within = other

	return a
}

// Check refuses a host (or host:port) outside the list, or outside a list it
// is chained to, recording the first refusal on the list that refused it.
// Nil for a nil list.
func (a *HostAllowlist) Check(host string) error {
	if a == nil {
		return nil
	}

	if split, _, err := net.SplitHostPort(host); err == nil {
		host = split
	}

	if !a.allows(normalizeHost(host)) {
		return a.refuse(host)
	}

	return a.within.Check(host)
}

func (a *HostAllowlist) allows(normalized string) bool {
	if normalized == "" {
		return false
	}

	if _, ok := a.hosts[normalized]; ok {
		return true
	}

	for _, suffix := range a.suffixes {
		if strings.HasSuffix(normalized, suffix) {
			return true
		}
	}

	return false
}

// Refuse records and returns a refusal of something the list cannot vouch
// for (a browser, a sub-check), named by what.
func (a *HostAllowlist) Refuse(what string) error {
	if a == nil {
		return nil
	}

	return a.refuse(what)
}

// Indirect judges a browser or a sub-check, named by what, that will contact
// hosts (empty for a browser, whose connections are checked one by one
// through its egress proxy). A list that does not allow indirect access
// refuses it; one that does checks every host, and a sub-check naming no host
// is refused. Nil for a nil list.
func (a *HostAllowlist) Indirect(what string, hosts []string, browser bool) error {
	if a == nil {
		return nil
	}

	if !a.indirect || (!browser && len(hosts) == 0) {
		return a.refuse(what)
	}

	for _, host := range hosts {
		if !a.allows(normalizeHost(host)) {
			return a.refuse(host)
		}
	}

	return a.within.Indirect(what, hosts, browser)
}

func (a *HostAllowlist) refuse(target string) error {
	err := &HostNotAllowedError{Target: target, Reason: a.reason}

	a.mu.Lock()
	defer a.mu.Unlock()

	if a.refused == nil {
		a.refused = err
	}

	return err
}

// Refused returns the first refusal, or nil.
func (a *HostAllowlist) Refused() *HostNotAllowedError {
	if a == nil {
		return nil
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	return a.refused
}

// RoundTripper wraps next so every request, redirects included, is checked
// against the list before it is sent. It returns next for a nil list.
func (a *HostAllowlist) RoundTripper(next http.RoundTripper) http.RoundTripper {
	if a == nil {
		return next
	}

	if next == nil {
		next = http.DefaultTransport
	}

	return allowlistTransport{list: a, next: next}
}

type allowlistTransport struct {
	list *HostAllowlist
	next http.RoundTripper
}

func (t allowlistTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if err := t.list.Check(req.URL.Hostname()); err != nil {
		if req.Body != nil {
			_ = req.Body.Close()
		}

		return nil, err
	}

	return t.next.RoundTrip(req)
}

func normalizeHost(host string) string {
	host = strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(host), "["), "]")

	return strings.TrimSuffix(strings.ToLower(host), ".")
}

type allowlistCtxKey struct{}

// WithHostAllowlist returns a context whose execution may only connect to
// the hosts of list.
func WithHostAllowlist(ctx context.Context, list *HostAllowlist) context.Context {
	return context.WithValue(ctx, allowlistCtxKey{}, list)
}

// HostAllowlistFrom returns the allowlist carried by ctx, or nil (allow
// everything).
func HostAllowlistFrom(ctx context.Context) *HostAllowlist {
	if ctx == nil {
		return nil
	}

	list, _ := ctx.Value(allowlistCtxKey{}).(*HostAllowlist)

	return list
}
