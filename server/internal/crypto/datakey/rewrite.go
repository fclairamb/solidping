package datakey

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
)

// Keys of the JSON objects that hold a sealed envelope as a string: the marker
// of a sealed system parameter, app setting or JWT key, and the sealed values of
// a queued email job.
const (
	sealedMarkerKey         = "$sp_sealed"
	sealedTemplateDataKey   = "sealedTemplateData"
	tlsSealedMarkerPrefix   = "$sp_tls_sealed:"
	maxEnvelopeNestingDepth = 8
)

// resealFn re-encrypts one envelope.
type resealFn func(envelope string) (string, bool, error)

// rewriteValue applies fn to every envelope a stored column value holds: the
// whole value when it is an envelope, or the strings under the sealed marker
// keys of a JSON object. A value that holds none (a legacy plaintext seed, a
// plaintext token, a v3 envelope) comes back unchanged.
func rewriteValue(value string, fn resealFn) (string, bool, error) {
	trimmed := strings.TrimSpace(value)
	if !strings.HasPrefix(trimmed, "{") {
		return value, false, nil
	}

	if credentials.IsDEKEnvelope(trimmed) {
		return fn(trimmed)
	}

	decoder := json.NewDecoder(bytes.NewReader([]byte(trimmed)))
	decoder.UseNumber()

	var node any
	if err := decoder.Decode(&node); err != nil {
		return value, false, nil //nolint:nilerr // not JSON: not a sealed value
	}

	changed, err := walk(node, fn, 0)
	if err != nil || !changed {
		return value, false, err
	}

	out, err := json.Marshal(node)
	if err != nil {
		return "", false, fmt.Errorf("encode value: %w", err)
	}

	return string(out), true, nil
}

// walk rewrites the sealed strings of a decoded JSON node in place.
func walk(node any, fn resealFn, depth int) (bool, error) {
	if depth > maxEnvelopeNestingDepth {
		return false, nil
	}

	changed := false

	switch typed := node.(type) {
	case map[string]any:
		for key, child := range typed {
			if text, isString := child.(string); isString &&
				(key == sealedMarkerKey || key == sealedTemplateDataKey) && credentials.IsDEKEnvelope(text) {
				next, did, err := fn(text)
				if err != nil {
					return false, err
				}

				if did {
					typed[key] = next
					changed = true
				}

				continue
			}

			did, err := walk(child, fn, depth+1)
			if err != nil {
				return false, err
			}

			changed = changed || did
		}
	case []any:
		for _, child := range typed {
			did, err := walk(child, fn, depth+1)
			if err != nil {
				return false, err
			}

			changed = changed || did
		}
	}

	return changed, nil
}
