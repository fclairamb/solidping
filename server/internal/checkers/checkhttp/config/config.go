// Package config holds the http check's configuration: the struct, its
// map parsing and serialization, its key constants and the whole offline rule
// set (ValidateSpec).
//
// It is deliberately free of the execution client the parent checkhttp package
// links, so `sp checks validate` can run the server's own validators against a
// config-as-code manifest without carrying a protocol driver. The parent keeps a
// type alias, so every existing call site is unaffected.
package config

import (
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkers/urlparse"
)

const (
	// configKeySecretHeaders is the config map key for secret headers.
	configKeySecretHeaders = "secretHeaders"

	// configKeyBasicAuth is the reserved config map key holding a basic-auth
	// credential as a single "user:pass" string. It is a secret field, so both
	// halves of the credential are encrypted at rest.
	configKeyBasicAuth = "basicAuth"

	// configKeyUsername / configKeyPassword are the legacy top-level basic-auth
	// keys. They are still accepted on input (and honored at execution time
	// forever, for rows that predate the fold), but NormalizeConfig folds them
	// into configKeyBasicAuth on every write.
	configKeyUsername = "username"
	configKeyPassword = "password"

	// basicAuthSeparator separates the username from the password in a
	// configKeyBasicAuth value (RFC 7617).
	basicAuthSeparator = ":"

	// RedirectHostPolicyAny is the default `redirectHostPolicy`: every hop is
	// followed regardless of host, exactly today's behavior. It is the
	// implicit value — GetConfig never writes it — kept as a named constant
	// only so a caller can write it explicitly without guessing the spelling.
	RedirectHostPolicyAny = "any"

	// RedirectHostPolicySameHost refuses any redirect hop whose URL host
	// differs from the PREVIOUS hop's (spec 2026-09-25-21). Useful for a check
	// that monitors one specific endpoint and must not silently follow a
	// bounce to a different host — including, on a shared worker, a bounce
	// engineered to land on an internal address the egress guard would
	// otherwise be the only thing refusing.
	RedirectHostPolicySameHost = "same-host"
)

// MatchStatusCode checks if the actual status code matches any of the given patterns.
// Patterns can be exact codes like "200" or wildcards like "2XX" (matches 200-299).
func MatchStatusCode(actual int, patterns []string) bool {
	for _, pattern := range patterns {
		if matchSinglePattern(actual, pattern) {
			return true
		}
	}
	return false
}

// matchSinglePattern checks if the actual status code matches a single pattern.
func matchSinglePattern(actual int, pattern string) bool {
	pattern = strings.ToUpper(pattern)
	if strings.HasSuffix(pattern, "XX") && len(pattern) == 3 {
		// Wildcard match: "2XX" matches 200-299
		prefix := pattern[0]
		if prefix >= '1' && prefix <= '5' {
			return actual/100 == int(prefix-'0')
		}
		return false
	}
	// Exact match
	return strconv.Itoa(actual) == pattern
}

// HTTPConfig holds the configuration for HTTP checks.
type HTTPConfig struct {
	URL string `json:"url"`
	// UnixSocket is the Unix socket the request is sent through, like
	// `curl --unix-socket` (spec 2026-11-24-02). The url keeps its role: its
	// path and query are the request, its host the Host header.
	UnixSocket          string            `json:"unix_socket,omitempty"` //nolint:tagliatelle // API uses snake_case
	Method              string            `json:"method,omitempty"`
	ExpectedStatus      int               `json:"expected_status,omitempty"`       //nolint:tagliatelle
	ExpectedStatusCodes []string          `json:"expected_status_codes,omitempty"` //nolint:tagliatelle
	Headers             map[string]string `json:"headers,omitempty"`
	Body                string            `json:"body,omitempty"`

	// Body pattern matching (simple string)
	BodyExpect string `json:"body_expect,omitempty"` //nolint:tagliatelle // API uses snake_case
	BodyReject string `json:"body_reject,omitempty"` //nolint:tagliatelle // API uses snake_case

	// Body pattern matching (regex)
	BodyPattern       string `json:"body_pattern,omitempty"`        //nolint:tagliatelle // API uses snake_case
	BodyPatternReject string `json:"body_pattern_reject,omitempty"` //nolint:tagliatelle // API uses snake_case

	// Header pattern matching (map of header name -> regex pattern)
	HeadersPattern map[string]string `json:"headers_pattern,omitempty"` //nolint:tagliatelle // API uses snake_case

	// BasicAuth holds a basic-auth credential as a single "user:pass" string.
	// It is the canonical, encrypted-at-rest home for basic auth: both halves
	// live behind one secret key. NormalizeConfig folds Username/Password into
	// it on every write.
	BasicAuth string `json:"basicAuth,omitempty"`

	// Legacy basic auth credentials, kept for rows written before the
	// BasicAuth fold and for manifests that spell the credential out (where
	// ${env:}/${param:} secret refs resolve into `password`). Execution falls
	// back to these when BasicAuth is empty — permanently, since migration is
	// lazy (rows fold on their next write).
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`

	// SecretHeaders holds header values that are encrypted at rest.
	// Use for API keys, Bearer tokens, and other sensitive header values.
	SecretHeaders map[string]string `json:"secretHeaders,omitempty"`

	// JSONPath assertions (AST-based validation of JSON response bodies)
	JSONPathAssertions *AssertionNode `json:"json_path_assertions,omitempty"` //nolint:tagliatelle // API uses snake_case

	// BodyAssertions validates the raw response body as TEXT, using the same
	// AST as JSONPathAssertions with Path ignored. This is what does exact
	// equality (optionally case-insensitive) on a text/plain endpoint, which
	// no `body_*` key can: body_expect is a substring match, so
	// `body_expect: HEALTHY` also matches a body of "UNHEALTHY".
	//
	// camelCase only — it is a new key with no stored snake_case history to
	// carry, unlike the body_* matchers above.
	BodyAssertions *AssertionNode `json:"bodyAssertions,omitempty"`

	// HeaderAssertions validates response headers with the shared assertion
	// tree; a leaf's Path is the header name (case-insensitive). Evaluated
	// after HeadersPattern, before the body assertions.
	HeaderAssertions *AssertionNode `json:"headerAssertions,omitempty"`

	// VerifySsl controls TLS certificate verification. nil (the vast majority
	// of stored configs) means "unset", which behaves like true — today's
	// hardcoded behavior. Only an explicit false disables verification, so
	// this must stay a pointer: a plain bool would make the zero value
	// indistinguishable from an explicit false.
	VerifySsl *bool `json:"verifySsl,omitempty"`

	// FollowRedirects controls whether the client follows HTTP redirects (up
	// to maxRedirects). nil means "unset", which behaves like true — today's
	// hardcoded behavior. Only an explicit false stops at the first
	// redirect response, so this must stay a pointer for the same reason as
	// VerifySsl.
	FollowRedirects *bool `json:"followRedirects,omitempty"`

	// RedirectHostPolicy gates which redirect hops are followed once
	// FollowRedirects has already said yes. "" and RedirectHostPolicyAny both
	// mean "follow anything" (today's behavior); RedirectHostPolicySameHost
	// refuses a hop whose host differs from the previous one. Validated in
	// ValidateSpec — an unknown value is a config error, not a silent
	// fallback to "any".
	RedirectHostPolicy string `json:"redirectHostPolicy,omitempty"`

	// ExpectedFinalURL asserts where the redirect chain ends: the URL of the
	// last request sent must equal it after NormalizeFinalURL on both sides.
	// Empty means no assertion. Requires followRedirects (see ValidateSpec).
	ExpectedFinalURL string `json:"expectedFinalUrl,omitempty"`

	// HTTPVersion is the HTTP version the target must speak (spec
	// 2026-10-03-01): "1.1" (the default, never written back), "2" or "3". A
	// response over any other version fails the check. Validated in
	// ValidateSpec, including the "3 cannot be tunneled" rule.
	HTTPVersion string `json:"httpVersion,omitempty" jsonschema:"enum=1.1,enum=2,enum=3"`

	// CaptureFailureResponse opts this check into capturing what the probe
	// actually received when the check FAILS — status line, redacted response
	// headers and a size-capped body — for persistence as incident
	// diagnostics. Default false: response bodies can carry PII or session
	// material, so the org decides per check.
	//
	// A plain bool, not a pointer: unlike VerifySsl/FollowRedirects there is
	// no legacy "unset behaves like true" to preserve — off is off.
	CaptureFailureResponse bool `json:"capture_failure_response,omitempty"` //nolint:tagliatelle // API uses snake_case

	// ReuseConnections keeps the probe's connection open between executions
	// (issue 1291), so the response time measures the warm request instead of
	// a DNS + TCP + TLS setup on every probe. Default false: a fresh
	// connection per probe, with the full timing breakdown. Only for GET and
	// HEAD, not with unix_socket or an SSH tunnel, and only with a period of at
	// most MaxReuseConnectionsPeriod (see ValidateSpec and MaxPeriodHint).
	ReuseConnections bool `json:"reuseConnections,omitempty"`

	// Compiled regex patterns (not serialized, populated during validation)
	BodyPatternRegex       *regexp.Regexp            `json:"-"`
	BodyPatternRejectRegex *regexp.Regexp            `json:"-"`
	HeadersPatternRegex    map[string]*regexp.Regexp `json:"-"`
}

// configKeyUnixSocket is the config key of the Unix socket path.
const configKeyUnixSocket = "unix_socket"

// addUnixSocket writes the socket path when set.
func (c *HTTPConfig) addUnixSocket(cfg map[string]any) {
	if c.UnixSocket != "" {
		cfg[configKeyUnixSocket] = c.UnixSocket
	}
}

// LocalSocket implements checkerdef.LocalSocketTarget.
func (c *HTTPConfig) LocalSocket() (string, string) {
	return configKeyUnixSocket, c.UnixSocket
}

// SchemaNotes implements checkerdef.SchemaNoter.
func (c *HTTPConfig) SchemaNotes() []string {
	return []string{
		"`unix_socket` (an absolute Unix socket path, also set by an `http+unix:///path.sock:/request` " +
			"URL) sends the request through that socket, like `curl --unix-socket`; the `url` host " +
			"becomes the Host header. It requires an `http://` URL and cannot be combined with " +
			"`ipVersion`, `httpVersion` 2 or 3, or an SSH tunnel. The server only dials paths listed " +
			"in its `checkers.unix_socket_paths` setting.",
	}
}

// expandHTTPUnixURL rewrites an `http+unix://` URL into unix_socket + url.
func (c *HTTPConfig) expandHTTPUnixURL(configMap map[string]any) error {
	scheme, _, _ := strings.Cut(c.URL, "://")
	if scheme != "http+unix" && scheme != "https+unix" {
		return nil
	}

	if socket, _ := configMap[configKeyUnixSocket].(string); socket != "" {
		return checkerdef.NewConfigError(configKeyUnixSocket, "unix_socket and an http+unix url are mutually exclusive")
	}

	parsed, err := urlparse.Parse(c.URL)
	if err != nil {
		return checkerdef.NewConfigError(checkerdef.OutputKeyURL, err.Error())
	}

	c.URL = parsed.HTTPURL()
	c.UnixSocket = parsed.Socket

	return nil
}

// resolveKey returns the value of the first matching key. The frontend writes
// camelCase by convention; the legacy snake_case keys are kept as a read
// fallback so previously stored configs keep working until the data fixer runs.
func resolveKey(configMap map[string]any, keys ...string) (any, string, bool) {
	for _, key := range keys {
		if v, ok := configMap[key]; ok && v != nil {
			return v, key, true
		}
	}

	return nil, "", false
}

// FromMap populates the configuration from a map.
//
//nolint:gocognit,cyclop,funlen // Config parsing requires handling many optional fields
func (c *HTTPConfig) FromMap(configMap map[string]any) error {
	// Extract URL (required)
	if url, ok := configMap[checkerdef.OutputKeyURL].(string); ok {
		c.URL = url
	} else if configMap[checkerdef.OutputKeyURL] != nil {
		return checkerdef.NewConfigError(checkerdef.OutputKeyURL, "must be a string")
	}

	// Extract UnixSocket (optional)
	if socket, ok := configMap[configKeyUnixSocket].(string); ok {
		c.UnixSocket = socket
	} else if configMap[configKeyUnixSocket] != nil {
		return checkerdef.NewConfigError(configKeyUnixSocket, "must be a string")
	}

	// An `http+unix:///path.sock:/request` URL (quick create) stands for a
	// socket plus a plain http:// URL.
	if err := c.expandHTTPUnixURL(configMap); err != nil {
		return err
	}

	// Extract Method (optional)
	if method, ok := configMap["method"].(string); ok {
		c.Method = method
	} else if configMap["method"] != nil {
		return checkerdef.NewConfigError("method", "must be a string")
	}

	// Extract ExpectedStatus (optional). Accept camelCase (canonical) and
	// snake_case (legacy / stored configs).
	if v, key, ok := resolveKey(configMap, "expectedStatus", "expected_status"); ok {
		switch typed := v.(type) {
		case int:
			c.ExpectedStatus = typed
		case float64:
			c.ExpectedStatus = int(typed)
		default:
			return checkerdef.NewConfigError(key, "must be a number")
		}
	}

	// Extract ExpectedStatusCodes (optional). Same camel/snake fallback.
	if v, key, ok := resolveKey(configMap, "expectedStatusCodes", "expected_status_codes"); ok {
		switch typed := v.(type) {
		case []string:
			c.ExpectedStatusCodes = typed
		case []any:
			c.ExpectedStatusCodes = make([]string, 0, len(typed))
			for i, item := range typed {
				if strVal, ok := item.(string); ok {
					c.ExpectedStatusCodes = append(c.ExpectedStatusCodes, strVal)
				} else {
					return checkerdef.NewConfigErrorf(key, "element %d must be a string", i)
				}
			}
		default:
			return checkerdef.NewConfigError(key, "must be a string array")
		}
	}

	// Extract Headers (optional)
	if headers, ok := configMap["headers"].(map[string]string); ok {
		c.Headers = headers
	} else if headersAny, ok := configMap["headers"].(map[string]any); ok {
		// Handle map[string]any and convert to map[string]string
		c.Headers = make(map[string]string, len(headersAny))
		for k, v := range headersAny {
			if strVal, ok := v.(string); ok {
				c.Headers[k] = strVal
			} else {
				return checkerdef.NewConfigErrorf("headers", "%s must be a string", k)
			}
		}
	} else if configMap["headers"] != nil {
		return checkerdef.NewConfigError("headers", "must be a map[string]string")
	}

	// Extract Body (optional)
	if body, ok := configMap["body"].(string); ok {
		c.Body = body
	} else if configMap["body"] != nil {
		return checkerdef.NewConfigError("body", "must be a string")
	}

	// Extract BodyExpect (optional)
	if v, key, ok := resolveKey(configMap, "bodyExpect", "body_expect"); ok {
		if s, ok := v.(string); ok {
			c.BodyExpect = s
		} else {
			return checkerdef.NewConfigError(key, "must be a string")
		}
	}

	// Extract BodyReject (optional)
	if v, key, ok := resolveKey(configMap, "bodyReject", "body_reject"); ok {
		if s, ok := v.(string); ok {
			c.BodyReject = s
		} else {
			return checkerdef.NewConfigError(key, "must be a string")
		}
	}

	// Extract BodyPattern (optional)
	if v, key, ok := resolveKey(configMap, "bodyPattern", "body_pattern"); ok {
		if s, ok := v.(string); ok {
			c.BodyPattern = s
		} else {
			return checkerdef.NewConfigError(key, "must be a string")
		}
	}

	// Extract BodyPatternReject (optional)
	if v, key, ok := resolveKey(configMap, "bodyPatternReject", "body_pattern_reject"); ok {
		if s, ok := v.(string); ok {
			c.BodyPatternReject = s
		} else {
			return checkerdef.NewConfigError(key, "must be a string")
		}
	}

	// Extract HeadersPattern (optional)
	if v, key, ok := resolveKey(configMap, "headersPattern", "headers_pattern"); ok {
		switch typed := v.(type) {
		case map[string]string:
			c.HeadersPattern = typed
		case map[string]any:
			c.HeadersPattern = make(map[string]string, len(typed))
			for k, item := range typed {
				if strVal, ok := item.(string); ok {
					c.HeadersPattern[k] = strVal
				} else {
					return checkerdef.NewConfigErrorf(key, "%s must be a string", k)
				}
			}
		default:
			return checkerdef.NewConfigError(key, "must be a map[string]string")
		}
	}

	// Extract BasicAuth (optional)
	if basicAuth, ok := configMap[configKeyBasicAuth].(string); ok {
		c.BasicAuth = basicAuth
	} else if configMap[configKeyBasicAuth] != nil {
		return checkerdef.NewConfigError(configKeyBasicAuth, "must be a string")
	}

	// Extract Username (optional, legacy)
	if username, ok := configMap[configKeyUsername].(string); ok {
		c.Username = username
	} else if configMap[configKeyUsername] != nil {
		return checkerdef.NewConfigError(configKeyUsername, "must be a string")
	}

	// Extract Password (optional, legacy)
	if password, ok := configMap[configKeyPassword].(string); ok {
		c.Password = password
	} else if configMap[configKeyPassword] != nil {
		return checkerdef.NewConfigError(configKeyPassword, "must be a string")
	}

	// Extract SecretHeaders (optional)
	if secretHeaders, ok := configMap[configKeySecretHeaders].(map[string]string); ok {
		c.SecretHeaders = secretHeaders
	} else if secretHeadersAny, ok := configMap[configKeySecretHeaders].(map[string]any); ok {
		c.SecretHeaders = make(map[string]string, len(secretHeadersAny))
		for k, v := range secretHeadersAny {
			if strVal, ok := v.(string); ok {
				c.SecretHeaders[k] = strVal
			} else {
				return checkerdef.NewConfigErrorf(configKeySecretHeaders, "%s must be a string", k)
			}
		}
	} else if configMap[configKeySecretHeaders] != nil {
		return checkerdef.NewConfigError(configKeySecretHeaders, "must be a map[string]string")
	}

	// Extract JSONPathAssertions (optional)
	if v, key, ok := resolveKey(configMap, "jsonPathAssertions", "json_path_assertions"); ok {
		node, err := parseAssertionNode(v)
		if err != nil {
			return checkerdef.NewConfigError(key, err.Error())
		}
		c.JSONPathAssertions = node
	}

	// Extract BodyAssertions (optional). Canonical spelling is camelCase; the
	// snake_case alias is accepted on read so a config-as-code file written in
	// the repo's older style still parses.
	if v, key, ok := resolveKey(configMap, "bodyAssertions", "body_assertions"); ok {
		node, err := parseAssertionNode(v)
		if err != nil {
			return checkerdef.NewConfigError(key, err.Error())
		}

		c.BodyAssertions = node
	}

	// Extract HeaderAssertions (optional), same spelling rules as bodyAssertions.
	if v, key, ok := resolveKey(configMap, "headerAssertions", "header_assertions"); ok {
		node, err := parseAssertionNode(v)
		if err != nil {
			return checkerdef.NewConfigError(key, err.Error())
		}

		c.HeaderAssertions = node
	}

	// Extract VerifySsl (optional). Presence-aware: only an explicit boolean
	// value overrides the true default, so a value must be parsed into a
	// pointer rather than a plain bool.
	if v, key, ok := resolveKey(configMap, "verifySsl", "verify_ssl"); ok {
		b, ok := v.(bool)
		if !ok {
			return checkerdef.NewConfigError(key, "must be a boolean")
		}
		c.VerifySsl = &b
	}

	// Extract FollowRedirects (optional). Presence-aware, same reasoning as
	// VerifySsl.
	if v, key, ok := resolveKey(configMap, "followRedirects", "follow_redirects"); ok {
		b, ok := v.(bool)
		if !ok {
			return checkerdef.NewConfigError(key, "must be a boolean")
		}
		c.FollowRedirects = &b
	}

	// Extract RedirectHostPolicy (optional). Canonical key is camelCase; the
	// snake_case alias is accepted so a config-as-code manifest written in the
	// repo's older style still parses. Value validity (any/same-host) is
	// checked in ValidateSpec, not here — FromMap only checks shape.
	if v, key, ok := resolveKey(configMap, "redirectHostPolicy", "redirect_host_policy"); ok {
		s, ok := v.(string)
		if !ok {
			return checkerdef.NewConfigError(key, "must be a string")
		}
		c.RedirectHostPolicy = s
	}

	// Extract ExpectedFinalURL (optional). Shape only here; normalisation and
	// the cross-field rules are checked in ValidateSpec.
	if v, key, ok := resolveKey(configMap, "expectedFinalUrl", "expected_final_url"); ok {
		s, ok := v.(string)
		if !ok {
			return checkerdef.NewConfigError(key, "must be a string")
		}
		c.ExpectedFinalURL = s
	}

	// Extract HTTPVersion (optional). A config-as-code manifest naturally
	// writes `httpVersion: 2` (a YAML number), so numbers are accepted and
	// spelled back as their shortest decimal form ("1.1", "2", "3"). Value
	// validity is checked in ValidateSpec.
	if v, ok := configMap[checkerdef.HTTPVersionConfigKey]; ok && v != nil {
		switch typed := v.(type) {
		case string:
			c.HTTPVersion = typed
		case float64:
			c.HTTPVersion = strconv.FormatFloat(typed, 'f', -1, 64)
		case int:
			c.HTTPVersion = strconv.Itoa(typed)
		default:
			return checkerdef.NewConfigError(checkerdef.HTTPVersionConfigKey, "must be a string")
		}
	}

	// Extract CaptureFailureResponse (optional). Canonical key is the
	// snake_case one; the camelCase spelling is accepted so a config written
	// by the frontend's usual convention still parses.
	if v, key, ok := resolveKey(configMap, "capture_failure_response", "captureFailureResponse"); ok {
		b, ok := v.(bool)
		if !ok {
			return checkerdef.NewConfigError(key, "must be a boolean")
		}
		c.CaptureFailureResponse = b
	}

	if v, ok := configMap[ReuseConnectionsConfigKey]; ok && v != nil {
		b, isBool := v.(bool)
		if !isBool {
			return checkerdef.NewConfigError(ReuseConnectionsConfigKey, "must be a boolean")
		}

		c.ReuseConnections = b
	}

	return nil
}

var (
	errAssertionNotObject = errors.New("must be an object")
	errAssertionNoType    = errors.New("type field is required")
)

// parseAssertionNode recursively parses a map into an AssertionNode.
func parseAssertionNode(raw any) (*AssertionNode, error) {
	nodeMap, ok := raw.(map[string]any)
	if !ok {
		return nil, errAssertionNotObject
	}

	node := &AssertionNode{}

	if t, ok := nodeMap["type"].(string); ok {
		node.Type = AssertionNodeType(t)
	} else {
		return nil, errAssertionNoType
	}

	if path, ok := nodeMap["path"].(string); ok {
		node.Path = path
	}

	if operator, ok := nodeMap["operator"].(string); ok {
		node.Operator = operator
	}

	if value, ok := nodeMap["value"].(string); ok {
		node.Value = value
	}

	if v, _, ok := resolveKey(nodeMap, "ignoreCase", "ignore_case"); ok {
		if ignoreCase, ok := v.(bool); ok {
			node.IgnoreCase = ignoreCase
		}
	}

	if children, ok := nodeMap["children"].([]any); ok {
		node.Children = make([]AssertionNode, 0, len(children))
		for _, child := range children {
			childNode, err := parseAssertionNode(child)
			if err != nil {
				return nil, err
			}
			node.Children = append(node.Children, *childNode)
		}
	}

	return node, nil
}

// assertionToMap serializes an assertion tree through JSON so it comes back as
// the plain map[string]any shape FromMap can parse again — the round-trip
// GetConfig -> FromMap depends on.
func assertionToMap(node *AssertionNode) (any, bool) {
	encoded, err := json.Marshal(node)
	if err != nil {
		return nil, false
	}

	var decoded any
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		return nil, false
	}

	return decoded, true
}

// GetConfig implements the GetConfig interface by returning the configuration as a map.
func (c *HTTPConfig) GetConfig() map[string]any {
	cfg := map[string]any{
		checkerdef.OutputKeyURL: c.URL,
	}

	c.addUnixSocket(cfg)

	if c.Method != "" {
		cfg["method"] = c.Method
	}

	if c.ExpectedStatus != 0 {
		cfg["expectedStatus"] = c.ExpectedStatus
	}

	if len(c.ExpectedStatusCodes) > 0 {
		cfg["expectedStatusCodes"] = c.ExpectedStatusCodes
	}

	if len(c.Headers) > 0 {
		cfg["headers"] = c.Headers
	}

	if c.Body != "" {
		cfg["body"] = c.Body
	}

	if c.BodyExpect != "" {
		cfg["bodyExpect"] = c.BodyExpect
	}

	if c.BodyReject != "" {
		cfg["bodyReject"] = c.BodyReject
	}

	if c.BodyPattern != "" {
		cfg["bodyPattern"] = c.BodyPattern
	}

	if c.BodyPatternReject != "" {
		cfg["bodyPatternReject"] = c.BodyPatternReject
	}

	if len(c.HeadersPattern) > 0 {
		cfg["headersPattern"] = c.HeadersPattern
	}

	if c.BasicAuth != "" {
		cfg[configKeyBasicAuth] = c.BasicAuth
	}

	if c.Username != "" {
		cfg[configKeyUsername] = c.Username
	}

	if c.Password != "" {
		cfg[configKeyPassword] = c.Password
	}

	if len(c.SecretHeaders) > 0 {
		cfg[configKeySecretHeaders] = c.SecretHeaders
	}

	c.addAssertionConfig(cfg)

	c.addToggleConfig(cfg)

	return cfg
}

// addAssertionConfig writes the three assertion trees, each only when set.
func (c *HTTPConfig) addAssertionConfig(cfg map[string]any) {
	trees := []struct {
		key  string
		node *AssertionNode
	}{
		{"jsonPathAssertions", c.JSONPathAssertions},
		{"bodyAssertions", c.BodyAssertions},
		{"headerAssertions", c.HeaderAssertions},
	}

	for _, tree := range trees {
		if tree.node == nil {
			continue
		}

		// Serialize via JSON to produce map[string]any so that FromMap can parse it back.
		if m, ok := assertionToMap(tree.node); ok {
			cfg[tree.key] = m
		}
	}
}

// addToggleConfig writes the three boolean toggles, each omitted at its own
// default so an untouched config round-trips without ever gaining a key:
// VerifySsl / FollowRedirects default to ON and are written only at false;
// CaptureFailureResponse defaults to OFF and is written only at true.
func (c *HTTPConfig) addToggleConfig(cfg map[string]any) {
	if c.VerifySsl != nil && !*c.VerifySsl {
		cfg["verifySsl"] = false
	}

	if c.FollowRedirects != nil && !*c.FollowRedirects {
		cfg["followRedirects"] = false
	}

	if c.RedirectHostPolicy != "" && c.RedirectHostPolicy != RedirectHostPolicyAny {
		cfg["redirectHostPolicy"] = c.RedirectHostPolicy
	}

	if c.ExpectedFinalURL != "" {
		cfg["expectedFinalUrl"] = c.ExpectedFinalURL
	}

	if c.CaptureFailureResponse {
		cfg["capture_failure_response"] = true
	}

	if c.ReuseConnections {
		cfg[ReuseConnectionsConfigKey] = true
	}

	if v := c.RequiredHTTPVersion(); v != checkerdef.HTTPVersion11 {
		cfg[checkerdef.HTTPVersionConfigKey] = string(v)
	}
}

// ReuseConnectionsConfigKey is the config key of ReuseConnections.
const ReuseConnectionsConfigKey = "reuseConnections"

// MaxReuseConnectionsPeriod is the longest period a check reusing its
// connection may run at. An idle connection is closed after 90 seconds on our
// side (and often sooner by the target), so a longer period would never find
// one to reuse.
const MaxReuseConnectionsPeriod = 90 * time.Second

// MaxPeriodHint caps the period of a check that reuses its connection.
// Implements checkerdef.MaxPeriodHint.
func (c *HTTPConfig) MaxPeriodHint() time.Duration {
	if c.ReuseConnections {
		return MaxReuseConnectionsPeriod
	}

	return 0
}

// MaxPeriodHintReason explains the cap MaxPeriodHint returned.
func (c *HTTPConfig) MaxPeriodHintReason() string {
	return "an idle connection is closed after 90s, so reuseConnections would have nothing to reuse"
}

// RequiredHTTPVersion is the HTTP version the probe must speak. An unset or
// unknown value reads as the HTTP/1.1 default (ValidateSpec rejects an unknown
// one on every write).
func (c *HTTPConfig) RequiredHTTPVersion() checkerdef.HTTPVersion {
	v, err := checkerdef.ParseHTTPVersion(c.HTTPVersion)
	if err != nil {
		return checkerdef.HTTPVersion11
	}

	return v
}

// SkipTLSVerify reports whether TLS certificate verification should be
// skipped for this check. Defaults to false (verify) when unset.
func (c *HTTPConfig) SkipTLSVerify() bool {
	return c.VerifySsl != nil && !*c.VerifySsl
}

// SkipRedirects reports whether the client should stop at the first redirect
// response instead of following it. Defaults to false (follow) when unset.
func (c *HTTPConfig) SkipRedirects() bool {
	return c.FollowRedirects != nil && !*c.FollowRedirects
}

// SameHostRedirectsOnly reports whether a followed redirect must stay on the
// same host as the previous hop. Defaults to false ("any") when unset.
func (c *HTTPConfig) SameHostRedirectsOnly() bool {
	return c.RedirectHostPolicy == RedirectHostPolicySameHost
}

// SecretFields declares which top-level config keys carry secrets and must
// be encrypted at rest. Implements credentials.SecretFielder.
//
// `password` stays listed even though NormalizeConfig folds it away: legacy
// rows written before the fold still carry one, and it must keep being
// encrypted and preserved across a PATCH that doesn't mention it.
//
// `username` is deliberately NOT listed: it would be stripped from exports and
// swept into the encrypted blob by credmigrate. The fold is what protects it —
// once folded, the username lives inside the encrypted `basicAuth` value.
func (c *HTTPConfig) SecretFields() []string {
	return []string{configKeyBasicAuth, configKeyPassword, configKeySecretHeaders}
}

// stringConfigValue reads a string key from a config map, tolerating an absent
// or nil value and rejecting a wrong type with a *checkerdef.ConfigError.
func stringConfigValue(configMap map[string]any, key string) (string, error) {
	raw, ok := configMap[key]
	if !ok || raw == nil {
		return "", nil
	}

	str, ok := raw.(string)
	if !ok {
		return "", checkerdef.NewConfigError(key, "must be a string")
	}

	return str, nil
}

// NormalizeConfig folds the legacy top-level `username`/`password` pair into the
// single reserved, encrypted `basicAuth` key. Implements
// checkerdef.ConfigNormalizer; it runs on the EFFECTIVE (post-merge) config,
// never on a raw PATCH body.
//
// Rules:
//   - `username`/`password` are always removed, so no stray plaintext half is
//     left behind on the public config and clearing actually clears.
//   - a non-empty `username` overwrites any preserved `basicAuth` — that is what
//     keeps re-applying the same manifest idempotent.
//   - the fold is gated on `username != ""` exactly, mirroring execution: a
//     password-only config sends no auth header, so it stores no credential and
//     its stray password is dropped.
//   - an absent `username` leaves a preserved `basicAuth` untouched, so an
//     unrelated PATCH keeps the credential.
func (c *HTTPConfig) NormalizeConfig(configMap map[string]any) (map[string]any, error) {
	normalized := make(map[string]any, len(configMap))
	for key, value := range configMap {
		normalized[key] = value
	}

	username, err := stringConfigValue(normalized, configKeyUsername)
	if err != nil {
		return nil, err
	}

	password, err := stringConfigValue(normalized, configKeyPassword)
	if err != nil {
		return nil, err
	}

	delete(normalized, configKeyUsername)
	delete(normalized, configKeyPassword)

	if username == "" {
		return normalized, nil
	}

	// RFC 7617: the user-id must not contain a colon, or the credential
	// decodes ambiguously.
	if strings.Contains(username, basicAuthSeparator) {
		return nil, checkerdef.NewConfigError(configKeyUsername, "must not contain a ':' character")
	}

	normalized[configKeyBasicAuth] = username + basicAuthSeparator + password

	return normalized, nil
}

// BasicAuthCredentials returns the effective basic-auth credential, preferring
// the folded `basicAuth` value and falling back to the legacy
// `username`/`password` pair (which lazily-unmigrated rows still carry). The
// boolean reports whether any credential is configured at all.
func (c *HTTPConfig) BasicAuthCredentials() (string, string, bool) {
	if c.BasicAuth != "" {
		username, password, _ := strings.Cut(c.BasicAuth, basicAuthSeparator)

		return username, password, true
	}

	if c.Username != "" {
		return c.Username, c.Password, true
	}

	return "", "", false
}

// TargetFields lists the config keys that decide where the secrets go: a
// browser-sealed blob is bound to them (spec 2026-11-11-01). The Unix socket
// binds too: a socket config leaves the network target empty or fixed, so
// without it a sealed blob could be pointed at another socket (spec
// 2026-11-24-10).
func (c *HTTPConfig) TargetFields() []string {
	return append(c.LegacyTargetFields(), configKeyUnixSocket)
}

// LegacyTargetFields is the list blobs were bound to before the Unix socket
// was a target field (spec 2026-11-24-10).
func (c *HTTPConfig) LegacyTargetFields() []string {
	return []string{"url"}
}

// ParseAssertionNode parses an assertion tree from its config-map shape. It is
// exported so other check types (mqtt) reuse the http assertion language.
func ParseAssertionNode(raw any) (*AssertionNode, error) {
	return parseAssertionNode(raw)
}

// AssertionToMap serializes an assertion tree back to its config-map shape,
// the inverse of ParseAssertionNode.
func AssertionToMap(node *AssertionNode) (any, bool) {
	return assertionToMap(node)
}
