package config

import (
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strings"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
)

// The allowed hosts of a js check (spec 2026-12-17-33): when the config sets
// `allowedHosts`, every run of the script may only contact these hosts.
//
// An entry is a host name (or an IP literal), a `*.acme.com` wildcard for one
// suffix, or `env:KEY`: the host of the URL stored in `env.KEY` (or the value
// itself when it is a bare host). No port, no scheme, no IP range, no bare
// `*`.
const (
	// FieldAllowedHosts is the config key.
	FieldAllowedHosts = "allowedHosts"
	// MaxAllowedHosts bounds the list.
	MaxAllowedHosts = 50
	// AllowedHostsEnvPrefix opens an entry naming an env key.
	AllowedHostsEnvPrefix = "env:"
	// allowedHostsWildcard opens a single-suffix wildcard entry.
	allowedHostsWildcard = "*."
	// referenceOpener starts an unresolved `${param:…}` or `${env:…}`
	// reference: a value holding one has no host yet.
	referenceOpener = "${"
)

var (
	// hostLabelsRE is a host name: dot-separated labels of letters, digits,
	// hyphens and underscores, a label never starting or ending with a hyphen.
	hostLabelsRE = regexp.MustCompile(
		`^(?:[a-z0-9_](?:[a-z0-9_-]{0,61}[a-z0-9_])?\.)*[a-z0-9_](?:[a-z0-9_-]{0,61}[a-z0-9_])?$`)
	// envKeyRE is an env key an `env:KEY` entry may name.
	envKeyRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

// validHost reports a host name or an IP literal (an IPv6 one with or
// without brackets), lowercase or not.
func validHost(host string) bool {
	if host == "" {
		return false
	}

	trimmed := strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	if net.ParseIP(trimmed) != nil {
		return true
	}

	return len(host) <= 253 && hostLabelsRE.MatchString(strings.ToLower(strings.TrimSuffix(host, ".")))
}

// ValidateAllowedHostEntry returns why an entry is refused, or "".
func ValidateAllowedHostEntry(entry string) string {
	switch {
	case entry == "":
		return "an entry is empty"
	case entry != strings.TrimSpace(entry):
		return fmt.Sprintf("%q has surrounding spaces", entry)
	case strings.HasPrefix(entry, AllowedHostsEnvPrefix):
		if !envKeyRE.MatchString(strings.TrimPrefix(entry, AllowedHostsEnvPrefix)) {
			return fmt.Sprintf("%q does not name an env key", entry)
		}

		return ""
	case entry == "*":
		return "a bare * would allow every host"
	case strings.HasPrefix(entry, allowedHostsWildcard):
		return validateWildcardEntry(entry)
	default:
		return validateHostEntry(entry)
	}
}

// validateWildcardEntry checks a `*.acme.com` entry.
func validateWildcardEntry(entry string) string {
	suffix := strings.TrimPrefix(entry, allowedHostsWildcard)
	if !strings.Contains(strings.TrimSuffix(suffix, "."), ".") || net.ParseIP(suffix) != nil || !validHost(suffix) {
		return fmt.Sprintf("%q must be *. followed by a domain with at least two labels", entry)
	}

	return ""
}

// validateHostEntry checks a host name or IP literal entry.
func validateHostEntry(entry string) string {
	switch {
	case isCIDR(entry):
		return fmt.Sprintf("%q: IP ranges are not allowed", entry)
	case strings.Contains(entry, "://"), strings.ContainsAny(entry, "/?#@"):
		return fmt.Sprintf("%q must be a host name, without a scheme or a path", entry)
	case strings.Contains(entry, "*"):
		return fmt.Sprintf("%q: a wildcard is only allowed as a leading *.", entry)
	case validHost(entry):
		return ""
	}

	if _, _, err := net.SplitHostPort(entry); err == nil {
		return fmt.Sprintf("%q must not carry a port", entry)
	}

	return fmt.Sprintf("%q is not a host name", entry)
}

func isCIDR(entry string) bool {
	_, _, err := net.ParseCIDR(entry)

	return err == nil
}

func configErrorf(field, format string, args ...any) error {
	return checkerdef.NewConfigErrorf(field, format, args...)
}

// validateAllowedHosts checks the list.
func validateAllowedHosts(entries []string) error {
	if len(entries) > MaxAllowedHosts {
		return configErrorf(FieldAllowedHosts, "must have at most %d entries, got %d", MaxAllowedHosts, len(entries))
	}

	for _, entry := range entries {
		if problem := ValidateAllowedHostEntry(entry); problem != "" {
			return configErrorf(FieldAllowedHosts, "%s", problem)
		}
	}

	return nil
}

// allowedHostsFromConfig reads the optional list. Absent or null is nil.
func allowedHostsFromConfig(configMap map[string]any) ([]string, error) {
	raw, present := configMap[FieldAllowedHosts]
	if !present || raw == nil {
		return nil, nil
	}

	if typed, ok := raw.([]string); ok {
		return typed, nil
	}

	list, ok := raw.([]any)
	if !ok {
		return nil, configErrorf(FieldAllowedHosts, "must be a list of strings")
	}

	out := make([]string, 0, len(list))

	for _, item := range list {
		str, isString := item.(string)
		if !isString {
			return nil, configErrorf(FieldAllowedHosts, "must be a list of strings")
		}

		out = append(out, str)
	}

	return out, nil
}

// EnvValueHost is the host an `env:KEY` entry stands for: the host of a URL
// value, or the value itself when it is a bare host (a port is dropped). ""
// when the value holds no host, an unresolved reference included.
func EnvValueHost(value string) string {
	value = strings.TrimSpace(value)
	if value == "" || strings.Contains(value, referenceOpener) {
		return ""
	}

	host := value

	if strings.Contains(value, "://") {
		parsed, err := url.Parse(value)
		if err != nil {
			return ""
		}

		host = parsed.Hostname()
	} else if split, _, err := net.SplitHostPort(value); err == nil {
		host = split
	}

	if !validHost(host) {
		return ""
	}

	return strings.ToLower(strings.TrimSuffix(strings.TrimSuffix(strings.TrimPrefix(host, "["), "]"), "."))
}

// AllowedHostsHold is the allowed-hosts decision of one config: whether runs
// are held, to which hosts (`*.` wildcards kept), and the entries that
// contribute no host.
type AllowedHostsHold struct {
	Held  bool
	Hosts []string
	// Problems name every entry that contributes no host:
	// `allowedHosts: env:KEY has no host`.
	Problems []string
}

// ResolveAllowedHosts resolves entries against env. A missing `env:KEY`, or
// one holding no host, contributes no host (fail closed) and is reported.
func ResolveAllowedHosts(entries []string, env map[string]string) AllowedHostsHold {
	hold := AllowedHostsHold{Held: len(entries) > 0, Hosts: []string{}}

	for _, entry := range entries {
		key, isEnv := strings.CutPrefix(entry, AllowedHostsEnvPrefix)
		if !isEnv {
			hold.Hosts = append(hold.Hosts, strings.ToLower(entry))

			continue
		}

		if host := EnvValueHost(env[key]); host != "" {
			hold.Hosts = append(hold.Hosts, host)

			continue
		}

		hold.Problems = append(hold.Problems, FieldAllowedHosts+": "+entry+" has no host")
	}

	return hold
}

// AllowedHostsHold is the decision on this config.
func (c *JSConfig) AllowedHostsHold() AllowedHostsHold {
	return ResolveAllowedHosts(c.AllowedHosts, c.Env)
}

// StoredAllowedHostsHold decides on the STORED config map, before its `${…}`
// references are resolved: an `env:KEY` holding one has no host yet, and a
// resolved value must not be able to widen the list. A map whose list does
// not parse is held to no host.
func StoredAllowedHostsHold(stored map[string]any) AllowedHostsHold {
	entries, err := allowedHostsFromConfig(stored)
	if err != nil {
		return AllowedHostsHold{
			Held: true, Hosts: []string{}, Problems: []string{FieldAllowedHosts + ": must be a list of strings"},
		}
	}

	env, err := stringMapFromConfig(stored, fieldEnv)
	if err != nil {
		env = map[string]string{}
	}

	return ResolveAllowedHosts(entries, env)
}

// HasAllowedHosts reports a config map declaring a non-empty list, whether it
// parses or not: what a worker must know to run it.
func HasAllowedHosts(configMap map[string]any) bool {
	switch typed := configMap[FieldAllowedHosts].(type) {
	case nil:
		return false
	case []any:
		return len(typed) > 0
	case []string:
		return len(typed) > 0
	default:
		return true
	}
}
