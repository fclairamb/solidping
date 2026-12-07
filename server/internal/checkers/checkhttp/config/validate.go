package config

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
)

// ValidateSpec validates a check spec offline: it parses the config, applies every
// rule, and fills in the spec defaults (name, slug) the create path relies on. It
// lives here rather than on the checker so `sp checks validate` reaches it without
// linking the execution client.
//
//nolint:cyclop,funlen,gocognit // Config validation requires checking many fields
func ValidateSpec(spec *checkerdef.CheckSpec) error {
	cfg := &HTTPConfig{}
	if err := cfg.FromMap(spec.Config); err != nil {
		return err
	}

	// Validate URL
	if cfg.URL == "" {
		return checkerdef.NewRequiredConfigError("url")
	}

	if !strings.HasPrefix(cfg.URL, "http://") && !strings.HasPrefix(cfg.URL, "https://") {
		return checkerdef.NewConfigError("url", "must start with http:// or https://")
	}

	parsedURL, err := url.Parse(cfg.URL)
	if err != nil {
		return checkerdef.NewConfigError("url", "invalid URL format")
	}

	// Auto-generate name and slug from URL if not provided
	if spec.Name == "" || spec.Slug == "" {
		// Extract hostname (without port)
		hostname := parsedURL.Hostname()

		// Set name to hostname if empty
		if spec.Name == "" {
			spec.Name = hostname
		}

		// Set slug to hostname with dots replaced by hyphens if empty
		if spec.Slug == "" {
			spec.Slug = "http-" + strings.ReplaceAll(hostname, ".", "-")
		}
	}

	// Validate HTTP method
	if cfg.Method != "" {
		validMethods := map[string]bool{
			http.MethodGet:     true,
			http.MethodPost:    true,
			http.MethodPut:     true,
			http.MethodDelete:  true,
			http.MethodHead:    true,
			http.MethodOptions: true,
			http.MethodPatch:   true,
			methodQuery:        true,
		}

		method := strings.ToUpper(cfg.Method)
		if !validMethods[method] {
			return checkerdef.NewConfigErrorf("method", "invalid HTTP method: %s", cfg.Method)
		}
	}

	// Validate expected status (deprecated, but still supported)
	if cfg.ExpectedStatus != 0 && (cfg.ExpectedStatus < 100 || cfg.ExpectedStatus > 599) {
		return checkerdef.NewConfigErrorf("expected_status", "must be between 100 and 599, got %d", cfg.ExpectedStatus)
	}

	// Validate expected status codes patterns
	for i, pattern := range cfg.ExpectedStatusCodes {
		if err := validateStatusPattern(pattern); err != nil {
			return checkerdef.NewConfigErrorf("expected_status_codes", "element %d: %v", i, err)
		}
	}

	// Compile and validate regex patterns
	if cfg.BodyPattern != "" {
		regex, err := regexp.Compile(cfg.BodyPattern)
		if err != nil {
			return checkerdef.NewConfigErrorf("body_pattern", "invalid regex pattern: %v", err)
		}
		cfg.BodyPatternRegex = regex
	}

	if cfg.BodyPatternReject != "" {
		regex, err := regexp.Compile(cfg.BodyPatternReject)
		if err != nil {
			return checkerdef.NewConfigErrorf("body_pattern_reject", "invalid regex pattern: %v", err)
		}
		cfg.BodyPatternRejectRegex = regex
	}

	if len(cfg.HeadersPattern) > 0 {
		cfg.HeadersPatternRegex = make(map[string]*regexp.Regexp, len(cfg.HeadersPattern))
		for headerName, pattern := range cfg.HeadersPattern {
			regex, err := regexp.Compile(pattern)
			if err != nil {
				return checkerdef.NewConfigErrorf("headers_pattern", "invalid regex pattern for header %q: %v", headerName, err)
			}
			cfg.HeadersPatternRegex[headerName] = regex
		}
	}

	// Validate JSONPath assertions
	if cfg.JSONPathAssertions != nil {
		if err := cfg.JSONPathAssertions.Validate(); err != nil {
			return checkerdef.NewConfigError("json_path_assertions", err.Error())
		}
	}

	// Validate body assertions. ValidateBody is deliberately NOT Validate:
	// it requires no Path and rejects the operators that cannot fail against
	// a raw body (exists/not_exists and the numeric comparisons).
	if cfg.BodyAssertions != nil {
		if err := cfg.BodyAssertions.ValidateBody(); err != nil {
			return checkerdef.NewConfigError("bodyAssertions", err.Error())
		}
	}

	if cfg.HeaderAssertions != nil {
		if err := cfg.HeaderAssertions.ValidateHeaders(); err != nil {
			return checkerdef.NewConfigError("headerAssertions", err.Error())
		}
	}

	// Validate RedirectHostPolicy: an unknown value is a config error rather
	// than a silent fallback to "any" — a typo here is exactly the case where
	// silently disabling the policy would be dangerous.
	switch cfg.RedirectHostPolicy {
	case "", RedirectHostPolicyAny, RedirectHostPolicySameHost:
	default:
		return checkerdef.NewConfigErrorf("redirectHostPolicy",
			"must be %q or %q, got %q", RedirectHostPolicyAny, RedirectHostPolicySameHost, cfg.RedirectHostPolicy)
	}

	if err := validateExpectedFinalURL(cfg); err != nil {
		return err
	}

	if err := validateHTTPVersion(cfg, spec.Config); err != nil {
		return err
	}

	if err := validateUnixSocket(cfg, spec.Config); err != nil {
		return err
	}

	if err := validateReuseConnections(cfg, spec); err != nil {
		return err
	}

	// Validate SecretHeaders names
	for k := range cfg.SecretHeaders {
		if k == "" {
			return checkerdef.NewConfigError("secretHeaders", "header name must not be empty")
		}
	}

	return nil
}

// validateHTTPVersion rejects an unknown `httpVersion` and HTTP/3 on a
// tunneled check: the SSH tunnel forwards TCP only, and HTTP/3 runs over UDP.
// It reads the tunnel reference off the raw config map, which is where it
// lives on both the create and the (merged) PATCH path.
func validateHTTPVersion(cfg *HTTPConfig, raw map[string]any) error {
	version, err := checkerdef.ParseHTTPVersion(cfg.HTTPVersion)
	if err != nil {
		return checkerdef.NewConfigError(
			checkerdef.HTTPVersionConfigKey,
			strings.TrimPrefix(err.Error(), checkerdef.ErrInvalidHTTPVersion.Error()+": "),
		)
	}

	if _, tunneled := checkerdef.TunnelCheckUIDFrom(raw); tunneled && version == checkerdef.HTTPVersion3 {
		return checkerdef.NewConfigError(
			checkerdef.HTTPVersionConfigKey,
			"HTTP/3 runs over UDP and an SSH tunnel only carries TCP: use 1.1 or 2, or remove the tunnel",
		)
	}

	return nil
}

// validateExpectedFinalURL checks the `expectedFinalUrl` field: it must
// normalise, it needs followRedirects (otherwise the final URL is always the
// check URL), and under same-host it must stay on the check URL's host.
func validateExpectedFinalURL(cfg *HTTPConfig) error {
	if cfg.ExpectedFinalURL == "" {
		return nil
	}

	expected, err := NormalizeFinalURL(cfg.ExpectedFinalURL)
	if err != nil {
		return checkerdef.NewConfigErrorf("expectedFinalUrl", "invalid URL: %v", err)
	}

	if cfg.SkipRedirects() {
		return checkerdef.NewConfigError("expectedFinalUrl",
			"requires followRedirects: with redirects off the final URL is always the check URL")
	}

	if cfg.SameHostRedirectsOnly() {
		expectedURL, perr := url.Parse(expected)
		checkURL, cerr := url.Parse(cfg.URL)

		if perr == nil && cerr == nil && !strings.EqualFold(expectedURL.Host, checkURL.Host) {
			return checkerdef.NewConfigError("expectedFinalUrl",
				"host differs from the check URL, which redirectHostPolicy same-host can never reach")
		}
	}

	return nil
}

// validateUnixSocket rejects what makes no sense on a local socket: an https
// URL (no TLS over a socket), an IP version pin, HTTP/2 or HTTP/3, and an SSH
// tunnel. The path rules and the allowlist are the save path's (see
// checkerdef.LocalSocketAllowed).
func validateUnixSocket(cfg *HTTPConfig, raw map[string]any) error {
	if cfg.UnixSocket == "" {
		return nil
	}

	if strings.HasPrefix(cfg.URL, "https://") {
		return checkerdef.NewConfigError("url", "must be http:// with unix_socket: there is no TLS over a local socket")
	}

	if version, _ := raw[checkerdef.IPVersionConfigKey].(string); version != "" && version != "auto" {
		return checkerdef.NewConfigError(checkerdef.IPVersionConfigKey, "cannot be combined with unix_socket")
	}

	if cfg.HTTPVersion != "" && cfg.HTTPVersion != "1.1" {
		return checkerdef.NewConfigError(checkerdef.HTTPVersionConfigKey, "only 1.1 is available with unix_socket")
	}

	if _, tunneled := checkerdef.TunnelCheckUIDFrom(raw); tunneled {
		return checkerdef.NewConfigError(checkerdef.TunnelCheckUIDConfigKey,
			checkerdef.ErrLocalSocketTunneled.Error())
	}

	return nil
}

// validateReuseConnections rejects reuseConnections where a kept connection
// would be wrong or useless (issue 1291):
//   - a method other than GET or HEAD: when the target closes an idle
//     connection, net/http silently retries an idempotent request on a new
//     one, but not a POST, which would report a false down;
//   - unix_socket and an SSH tunnel: the socket check and the tunnel are set
//     up per execution, so there is no connection to keep;
//   - a period above MaxReuseConnectionsPeriod, when the spec carries one
//     (the checks service enforces it through MaxPeriodHint otherwise).
func validateReuseConnections(cfg *HTTPConfig, spec *checkerdef.CheckSpec) error {
	if !cfg.ReuseConnections {
		return nil
	}

	if method := strings.ToUpper(cfg.Method); method != "" && method != http.MethodGet && method != http.MethodHead {
		return checkerdef.NewConfigError(ReuseConnectionsConfigKey, "only available with the GET and HEAD methods")
	}

	if cfg.UnixSocket != "" {
		return checkerdef.NewConfigError(ReuseConnectionsConfigKey, "cannot be combined with unix_socket")
	}

	if _, tunneled := checkerdef.TunnelCheckUIDFrom(spec.Config); tunneled {
		return checkerdef.NewConfigError(ReuseConnectionsConfigKey, "cannot be combined with an SSH tunnel")
	}

	if spec.Period > MaxReuseConnectionsPeriod {
		return checkerdef.NewConfigError(ReuseConnectionsConfigKey, "needs a period of at most 90s")
	}

	return nil
}
