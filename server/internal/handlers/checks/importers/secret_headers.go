package importers

import (
	"fmt"
	"sort"
	"strings"
)

// secretHeaderNeedles are the lower-cased fragments that make a header name
// credential-bearing. They cover Authorization, Proxy-Authorization, Cookie,
// and every api-key / apikey / x-api-key / token / secret / password variant.
//
//nolint:gochecknoglobals // Effectively a constant list.
var secretHeaderNeedles = []string{"authorization", "cookie", "token", "secret", "password", "key"}

// isSecretHeader reports whether a header name (case-insensitive) looks
// credential-bearing, so its value belongs in the encrypted secretHeaders map
// rather than in the plain config every org member can read.
func isSecretHeader(name string) bool {
	lower := strings.ToLower(name)
	for _, needle := range secretHeaderNeedles {
		if strings.Contains(lower, needle) {
			return true
		}
	}

	return false
}

// applyImportedHeaders is the one place every importer stores source request
// headers (GHSA-jccr-gw48-wq9m): credential headers go to cfg["secretHeaders"],
// which the HTTP checker encrypts at rest and never returns, and the rest to
// cfg["headers"]. Each moved header gets its own warning on field, so the
// operator sees what happened. Headers with an empty name are dropped.
func applyImportedHeaders(cfg map[string]any, source map[string]any, item, field string, warn *warnings) {
	names := make([]string, 0, len(source))
	for name := range source {
		if name != "" {
			names = append(names, name)
		}
	}

	sort.Strings(names)

	headers := map[string]any{}
	secretHeaders := map[string]any{}

	for _, name := range names {
		if !isSecretHeader(name) {
			headers[name] = source[name]

			continue
		}

		secretHeaders[name] = fmt.Sprint(source[name])

		warn.addf(item, field, "header %s was stored as a secret header", name)
	}

	if len(headers) > 0 {
		cfg["headers"] = headers
	}

	if len(secretHeaders) > 0 {
		cfg["secretHeaders"] = secretHeaders
	}
}

// stringHeaders widens a string header map to the map[string]any the helper
// takes.
func stringHeaders(source map[string]string) map[string]any {
	out := make(map[string]any, len(source))
	for name, value := range source {
		out[name] = value
	}

	return out
}
