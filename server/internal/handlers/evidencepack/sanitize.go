package evidencepack

import (
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// redactedValue replaces every query parameter value of a target.
const redactedValue = "REDACTED"

var (
	userinfoPattern = regexp.MustCompile(`//[^/@?#]*@`)
	bareUserinfo    = regexp.MustCompile(`^[^/@?#]*@`)
)

// targetKeys are the public config keys that name what a check probes, in
// reading order. Nothing else of the config is ever read.
//
//nolint:gochecknoglobals // Effectively a constant table; Go has no const slices.
var targetKeys = []string{"url", "uri", "dsn", "connection_string", "host", "target", "address"}

// SanitizeTarget removes what a target could carry that is a secret: the
// userinfo of a URL ("https://user:pass@host" becomes "https://host"), the
// fragment, and every query parameter value (names are kept). It reads URLs,
// connection strings ("postgres://...", "redis://...") and bare
// "user:pass@host:port" forms.
func SanitizeTarget(raw string) string {
	target := strings.TrimSpace(raw)
	if target == "" {
		return ""
	}

	if strings.Contains(target, "://") {
		if parsed, err := url.Parse(target); err == nil {
			parsed.User = nil
			parsed.Fragment = ""
			parsed.RawFragment = ""
			parsed.RawQuery = redactQuery(parsed.RawQuery)

			return parsed.String()
		}

		return sanitizeUnparsable(target)
	}

	target = bareUserinfo.ReplaceAllString(target, "")

	if before, query, found := strings.Cut(target, "?"); found {
		target = before + "?" + redactQuery(query)
	}

	if before, _, found := strings.Cut(target, "#"); found {
		target = before
	}

	return target
}

// sanitizeUnparsable handles a URL the parser refuses (a bad escape in the
// password, say): drop the userinfo and the fragment by hand, then the values.
func sanitizeUnparsable(target string) string {
	target = userinfoPattern.ReplaceAllString(target, "//")
	target, _, _ = strings.Cut(target, "#")

	if before, query, found := strings.Cut(target, "?"); found {
		return before + "?" + redactQuery(query)
	}

	return target
}

// redactQuery keeps the parameter names and replaces their values.
func redactQuery(rawQuery string) string {
	if rawQuery == "" {
		return ""
	}

	names := make([]string, 0)
	seen := map[string]bool{}

	for _, pair := range strings.Split(rawQuery, "&") {
		name, _, _ := strings.Cut(pair, "=")
		if name == "" || seen[name] {
			continue
		}

		seen[name] = true

		names = append(names, name)
	}

	sort.Strings(names)

	parts := make([]string, 0, len(names))
	for _, name := range names {
		parts = append(parts, name+"="+redactedValue)
	}

	return strings.Join(parts, "&")
}

// targetOf reads the target of a check from its public config: the first of
// targetKeys that holds a string, with the port appended to a bare host.
func targetOf(config map[string]any) string {
	for _, key := range targetKeys {
		value, ok := config[key].(string)
		if !ok || strings.TrimSpace(value) == "" {
			continue
		}

		if key == "host" {
			if port := portOf(config["port"]); port != "" && !strings.Contains(value, "://") {
				value += ":" + port
			}
		}

		return SanitizeTarget(value)
	}

	return ""
}

func portOf(value any) string {
	switch port := value.(type) {
	case float64:
		return strconv.FormatFloat(port, 'f', -1, 64)
	case int:
		return strconv.Itoa(port)
	case int64:
		return strconv.FormatInt(port, 10)
	case string:
		return port
	default:
		return ""
	}
}
