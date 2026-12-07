// Package slugs builds the URL identifiers SolidPing generates from display
// names, for every resource that derives one (check groups, checks, status
// pages and their sections, SLOs).
//
// The one property that matters: a generated slug always satisfies the rule
// it is generated for. Generate is total over its input, Suffix never pushes a
// slug past the maximum length, and Resolve only ever returns a candidate that
// passed both. Before this package each resource carried its own copy of the
// derivation, and a short or non-Latin name could produce a slug the database
// CHECK constraint rejected, which surfaced as a 500.
package slugs

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// MaxSuffix bounds the -2, -3, ... disambiguation walk. Past it, Resolve gives
// up with ErrExhausted rather than keep probing.
const MaxSuffix = 99

// ErrExhausted is returned by Resolve when base and every suffix up to
// MaxSuffix are taken.
var ErrExhausted = errors.New("no free slug left for this base")

// Rule is the length and shape a slug must have. It mirrors a database CHECK
// constraint, so a slug that passes Valid is one the INSERT will accept.
type Rule struct {
	Min int
	Max int
	// DigitFirst allows a slug to start with a digit (SLOs). Every other
	// resource requires a leading letter.
	DigitFirst bool
}

// Entity is the rule shared by checks, check groups, status pages and status
// page sections: a lowercase letter, then 2-99 lowercase letters, digits or
// hyphens. It mirrors the *_slug_check constraints of migration 009.
func Entity() Rule {
	return Rule{Min: 3, Max: 100}
}

var invalidChars = regexp.MustCompile(`[^a-z0-9-]+`)

// Valid reports whether slug satisfies the rule.
func (r Rule) Valid(slug string) bool {
	if len(slug) < r.Min || len(slug) > r.Max {
		return false
	}

	if invalidChars.MatchString(slug) {
		return false
	}

	first := slug[0]
	if first == '-' {
		return false
	}

	return r.DigitFirst || (first >= 'a' && first <= 'z')
}

// Normalize lowercases s, folds accented letters to their base letter
// ("Été" -> "ete"), turns every other run of unusable characters into a single
// hyphen and trims hyphens at both ends. The result may be empty.
func Normalize(s string) string {
	folded, _, err := transform.String(
		transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC), s)
	if err != nil {
		folded = s
	}

	slug := invalidChars.ReplaceAllString(strings.ToLower(folded), "-")

	for strings.Contains(slug, "--") {
		slug = strings.ReplaceAll(slug, "--", "-")
	}

	return strings.Trim(slug, "-")
}

// Generate derives a slug from a display name. It is total: every input,
// including "" and names made only of punctuation, emoji or non-Latin script,
// yields a slug that satisfies the rule.
//
//   - A name that normalizes to nothing gives fallback ("日本" -> "group").
//   - A name too short for the rule keeps its letters and gets fallback
//     appended ("DE" -> "de-group"), so a short name stays recognizable.
//   - Leading digits are dropped where the rule needs a leading letter
//     ("2024 Recap" -> "recap").
//
// fallback must itself satisfy the rule.
func (r Rule) Generate(name, fallback string) string {
	slug := Normalize(name)

	if !r.DigitFirst {
		slug = strings.TrimLeft(slug, "0123456789-")
	}

	slug = r.truncate(slug, r.Max)

	if slug == "" {
		return fallback
	}

	if len(slug) < r.Min {
		return r.truncate(slug+"-"+fallback, r.Max)
	}

	return slug
}

// Suffix appends "-<n>", shortening base first so the result still fits Max.
func (r Rule) Suffix(base string, n int) string {
	suffix := "-" + strconv.Itoa(n)

	return r.truncate(base, r.Max-len(suffix)) + suffix
}

// Taken reports whether a candidate slug is already used within a scope.
type Taken func(ctx context.Context, slug string) (bool, error)

// Resolve walks base, base-2, base-3, ... base-MaxSuffix and returns the first
// one that is free. Only use it for a slug the server generated: a slug the
// caller typed must collide loudly instead of being silently renamed.
func (r Rule) Resolve(ctx context.Context, base string, taken Taken) (string, error) {
	candidate := base

	for i := 2; i <= MaxSuffix+1; i++ {
		used, err := taken(ctx, candidate)
		if err != nil {
			return "", err
		}

		if !used {
			return candidate, nil
		}

		candidate = r.Suffix(base, i)
	}

	return "", ErrExhausted
}

func (r Rule) truncate(slug string, maxLen int) string {
	if len(slug) <= maxLen {
		return slug
	}

	return strings.TrimRight(slug[:maxLen], "-")
}
