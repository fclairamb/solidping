package datakey

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
)

// Keys of the JSON objects that hold a sealed envelope as a string: the marker
// of a sealed system parameter, app setting or signing key, and the sealed values of
// a queued email job.
const (
	sealedMarkerKey         = "$sp_sealed"
	sealedTemplateDataKey   = "sealedTemplateData"
	tlsSealedMarkerPrefix   = "$sp_tls_sealed:"
	maxEnvelopeNestingDepth = 8
)

// resealFn re-encrypts one envelope.
type resealFn func(envelope string) (string, bool, error)

// rewriteValue applies reseal to every envelope a stored column value holds: the
// whole value when it is an envelope, or the strings under the sealed marker
// keys of a JSON object. A value that holds none (a legacy plaintext seed, a
// plaintext token, a v3 envelope) comes back unchanged.
func rewriteValue(value string, reseal resealFn) (string, bool, error) {
	trimmed := strings.TrimSpace(value)
	if !strings.HasPrefix(trimmed, "{") {
		return value, false, nil
	}

	if credentials.IsDEKEnvelope(trimmed) {
		return reseal(trimmed)
	}

	decoder := json.NewDecoder(bytes.NewReader([]byte(trimmed)))
	decoder.UseNumber()

	var node any
	if err := decoder.Decode(&node); err != nil {
		return value, false, nil //nolint:nilerr // not JSON: not a sealed value
	}

	changed, err := walk(node, reseal, 0)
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
func walk(node any, reseal resealFn, depth int) (bool, error) {
	if depth > maxEnvelopeNestingDepth {
		return false, nil
	}

	changed := false

	switch typed := node.(type) {
	case map[string]any:
		for key, child := range typed {
			next, did, err := walkEntry(key, child, reseal, depth)
			if err != nil {
				return false, err
			}

			if did {
				typed[key] = next
				changed = true
			}
		}
	case []any:
		for index, child := range typed {
			next, did, err := walkEntry("", child, reseal, depth)
			if err != nil {
				return false, err
			}

			if did {
				typed[index] = next
				changed = true
			}
		}
	}

	return changed, nil
}

// walkEntry rewrites one child of an object (or array, key "") and returns its
// new value when it changed.
func walkEntry(key string, child any, reseal resealFn, depth int) (any, bool, error) {
	if text, isString := child.(string); isString {
		if (key != sealedMarkerKey && key != sealedTemplateDataKey) || !credentials.IsDEKEnvelope(text) {
			return child, false, nil
		}

		return reseal(text)
	}

	did, err := walk(child, reseal, depth+1)

	return child, did, err
}
