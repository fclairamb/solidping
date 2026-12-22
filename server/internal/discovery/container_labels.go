package discovery

import (
	"net"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Labels a container carries for discovery (spec 2026-12-22-01). They are
// untrusted input: what they ask for is read here, on the server, and anything
// malformed is reported and ignored.
const (
	// ContainerLabelPrefix starts every label discovery reads.
	ContainerLabelPrefix = "solidping."

	labelEnable      = ContainerLabelPrefix + "enable"
	labelAuto        = ContainerLabelPrefix + "auto"
	labelName        = ContainerLabelPrefix + "name"
	labelPeriod      = ContainerLabelPrefix + "period"
	labelCheckPrefix = ContainerLabelPrefix + "check."
)

// Codes of a label error, translated by the dashboard.
const (
	LabelErrorUnknown   = "unknown_label"
	LabelErrorKey       = "invalid_key"
	LabelErrorURL       = "invalid_url"
	LabelErrorScheme    = "unsupported_scheme"
	LabelErrorBool      = "invalid_boolean"
	LabelErrorName      = "invalid_name"
	LabelErrorPeriod    = "invalid_period"
	LabelErrorTruncated = "truncated"
)

const (
	// maxLabelErrors is how many label errors a row keeps.
	maxLabelErrors = 10
	// maxLabelErrorName is the longest label name kept in an error.
	maxLabelErrorName = 100
	// maxLabelCheckName is the longest solidping.name, in characters.
	maxLabelCheckName = 100
	// configRefMarker starts a reference the config resolver replaces
	// (${env:..}, ${param:..}, ${var:..}). A label must never reach one: it
	// would send a secret of the organization to a URL the container chose.
	configRefMarker = "${"
)

// labelCheckKeyRe is the <key> of solidping.check.<key>.
var labelCheckKeyRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,30}$`)

// LabelError is a label of a container that was ignored, and why.
type LabelError struct {
	Label string `json:"label,omitempty"`
	Code  string `json:"code"`
}

// labelCheck is one solidping.check.<key> label.
type labelCheck struct {
	Key  string
	URL  string // http and https
	Host string // tcp
	Port int    // tcp
}

// containerLabels is what the labels of a container ask for.
type containerLabels struct {
	// Disabled is solidping.enable=false.
	Disabled bool
	// Auto is solidping.auto=true.
	Auto   bool
	Name   string
	Period string
	Checks []labelCheck
	Errors []LabelError
}

// parseContainerLabels reads the solidping.* labels of a container.
func parseContainerLabels(labels map[string]string, truncated bool) containerLabels {
	var out containerLabels

	if truncated {
		out.fail("", LabelErrorTruncated)
	}

	keys := make([]string, 0, len(labels))
	for key := range labels {
		keys = append(keys, key)
	}

	sort.Strings(keys)

	for _, key := range keys {
		out.read(key, strings.TrimSpace(labels[key]))
	}

	return out
}

func (c *containerLabels) read(key, value string) {
	switch key {
	case labelEnable:
		if enabled, ok := c.boolean(key, value); ok {
			c.Disabled = !enabled
		}
	case labelAuto:
		if auto, ok := c.boolean(key, value); ok {
			c.Auto = auto
		}
	case labelName:
		if !validLabelName(value) {
			c.fail(key, LabelErrorName)

			return
		}

		c.Name = value
	case labelPeriod:
		if period, err := time.ParseDuration(value); err != nil || period <= 0 {
			c.fail(key, LabelErrorPeriod)

			return
		}

		c.Period = value
	default:
		checkKey, isCheck := strings.CutPrefix(key, labelCheckPrefix)
		if !isCheck {
			if strings.HasPrefix(key, ContainerLabelPrefix) {
				c.fail(key, LabelErrorUnknown)
			}

			return
		}

		c.readCheck(key, checkKey, value)
	}
}

func (c *containerLabels) readCheck(label, key, value string) {
	if !labelCheckKeyRe.MatchString(key) {
		c.fail(label, LabelErrorKey)

		return
	}

	check, code := parseLabelURL(value)
	if code != "" {
		c.fail(label, code)

		return
	}

	check.Key = key
	c.Checks = append(c.Checks, check)
}

func (c *containerLabels) boolean(key, value string) (bool, bool) {
	parsed, err := strconv.ParseBool(strings.ToLower(value))
	if err != nil {
		c.fail(key, LabelErrorBool)

		return false, false
	}

	return parsed, true
}

func (c *containerLabels) fail(label, code string) {
	if len(c.Errors) >= maxLabelErrors {
		return
	}

	if len(label) > maxLabelErrorName {
		label = strings.ToValidUTF8(label[:maxLabelErrorName], "") + "…"
	}

	c.Errors = append(c.Errors, LabelError{Label: label, Code: code})
}

func validLabelName(name string) bool {
	return name != "" && utf8.ValidString(name) && utf8.RuneCountInString(name) <= maxLabelCheckName &&
		!strings.ContainsFunc(name, unicode.IsControl)
}

// parseLabelURL reads the URL of an explicit check: http, https or
// tcp://host:port. It returns the code of the error, "" for none. A URL with
// credentials or with a config reference is refused.
func parseLabelURL(raw string) (labelCheck, string) {
	if strings.Contains(raw, configRefMarker) || strings.ContainsFunc(raw, unicode.IsSpace) {
		return labelCheck{}, LabelErrorURL
	}

	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme == "" {
		return labelCheck{}, LabelErrorURL
	}

	if parsed.Scheme != schemeHTTPLower && parsed.Scheme != schemeHTTPSLower && parsed.Scheme != schemeTCPLower {
		return labelCheck{}, LabelErrorScheme
	}

	if parsed.Hostname() == "" || parsed.User != nil {
		return labelCheck{}, LabelErrorURL
	}

	port, valid := labelURLPort(parsed)
	if !valid {
		return labelCheck{}, LabelErrorURL
	}

	if parsed.Scheme != schemeTCPLower {
		return labelCheck{URL: raw}, ""
	}

	if port == 0 || !onlyHostPort(parsed) {
		return labelCheck{}, LabelErrorURL
	}

	return labelCheck{Host: parsed.Hostname(), Port: port}, ""
}

// labelURLPort returns the port of a URL, 0 when it names none, and whether it
// is a valid one.
func labelURLPort(parsed *url.URL) (int, bool) {
	text := parsed.Port()
	if text == "" {
		return 0, true
	}

	port, err := strconv.Atoi(text)

	return port, err == nil && port >= 1 && port <= maxPort
}

// onlyHostPort reports whether a URL holds nothing after its host and port.
func onlyHostPort(parsed *url.URL) bool {
	return (parsed.Path == "" || parsed.Path == "/") && parsed.RawQuery == "" && parsed.Fragment == ""
}

// isLoopbackHost reports whether host is the loopback of the machine that
// uses it.
func isLoopbackHost(host string) bool {
	if strings.EqualFold(strings.TrimSuffix(host, "."), "localhost") {
		return true
	}

	ip := net.ParseIP(host)

	return ip != nil && ip.IsLoopback()
}
