//nolint:gosmopolitan // non-Latin names are the inputs under test
package slugs_test

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/slugs"
)

// entityConstraint is the regex of the *_slug_check database constraints
// (migration 009). The tests check against it, not against Rule.Valid, so a
// bug in Valid cannot hide a bug in Generate.
var errBoom = errors.New("boom")

var entityConstraint = regexp.MustCompile(`^[a-z][a-z0-9-]{2,99}$`)

func hostileNames() []string {
	return []string{
		"", " ", "  \t\n ", "!", "###", "---", "-",
		"a", "A", "DE", "uk", "ok", "1", "42", "2024", "123-456", "9z",
		"日本", "🚀", "🎉 🎉", "Ω≈ç√", "Ü", "Été", "Été 2024", "Ölçüm",
		"Core Services", "  Core   Services  ", "3rd Party APIs", "2024 Recap",
		"a/b\\c:d?e#f", "emoji 🎉 name",
		strings.Repeat("x", 500), strings.Repeat("ab ", 80), strings.Repeat("-", 200),
		strings.Repeat("é", 120),
	}
}

func TestGenerateAlwaysValid(t *testing.T) {
	t.Parallel()

	for _, fallback := range []string{"group", "check", "status-page", "section"} {
		require.Regexp(t, entityConstraint, fallback)

		for _, name := range hostileNames() {
			got := slugs.Entity().Generate(name, fallback)
			require.Regexp(t, entityConstraint, got, "Generate(%q, %q) = %q", name, fallback, got)
			require.True(t, slugs.Entity().Valid(got), "Valid(%q)", got)
		}
	}
}

func TestGenerateDigitFirstRule(t *testing.T) {
	t.Parallel()

	rule := slugs.Rule{Min: 2, Max: 64, DigitFirst: true}
	pattern := regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,63}$`)

	for _, name := range hostileNames() {
		got := rule.Generate(name, "slo")
		require.Regexp(t, pattern, got, "Generate(%q) = %q", name, got)
	}

	require.Equal(t, "99-9-uptime", rule.Generate("99.9 % uptime", "slo"))
	require.Equal(t, "a-slo", rule.Generate("A", "slo"))
}

func TestGenerateReadableForms(t *testing.T) {
	t.Parallel()

	tests := []struct{ in, want string }{
		{"Core Services", "core-services"},
		{"Core   ///   Services", "core-services"},
		{"  -Core Services-  ", "core-services"},
		{"2024 Recap", "recap"},
		{"Region eu 2", "region-eu-2"},
		{"API Gateway", "api-gateway"},
		{"Été", "ete"},
		{"Ölçüm Servisi", "olcum-servisi"},
		{"DE", "de-group"},
		{"A", "a-group"},
		{"ok", "ok-group"},
		{"###", "group"},
		{"日本", "group"},
		{"🚀", "group"},
		{"2024", "group"},
	}

	for _, tt := range tests {
		require.Equal(t, tt.want, slugs.Entity().Generate(tt.in, "group"), "Generate(%q)", tt.in)
	}
}

func TestSuffixRespectsMax(t *testing.T) {
	t.Parallel()

	base := strings.Repeat("a", slugs.Entity().Max)

	for _, n := range []int{2, 9, 10, 99} {
		got := slugs.Entity().Suffix(base, n)
		require.Regexp(t, entityConstraint, got)
		require.LessOrEqual(t, len(got), slugs.Entity().Max)
	}

	require.Equal(t, "core-2", slugs.Entity().Suffix("core", 2))
	// Truncation never leaves a double hyphen before the suffix.
	require.Equal(t, strings.Repeat("a", 97)+"-2", slugs.Entity().Suffix(strings.Repeat("a", 97)+"-bcd", 2))
}

func TestResolve(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	used := map[string]bool{"core": true, "core-2": true}
	taken := func(_ context.Context, slug string) (bool, error) { return used[slug], nil }

	got, err := slugs.Entity().Resolve(ctx, "core", taken)
	require.NoError(t, err)
	require.Equal(t, "core-3", got)

	got, err = slugs.Entity().Resolve(ctx, "free", taken)
	require.NoError(t, err)
	require.Equal(t, "free", got)

	_, err = slugs.Entity().Resolve(ctx, "core", func(context.Context, string) (bool, error) { return true, nil })
	require.ErrorIs(t, err, slugs.ErrExhausted)

	_, err = slugs.Entity().Resolve(ctx, "core", func(context.Context, string) (bool, error) { return false, errBoom })
	require.ErrorIs(t, err, errBoom)
}

func TestValid(t *testing.T) {
	t.Parallel()

	require.True(t, slugs.Entity().Valid("abc"))
	require.False(t, slugs.Entity().Valid("ab"))
	require.False(t, slugs.Entity().Valid("1ab"))
	require.False(t, slugs.Entity().Valid("-ab"))
	require.False(t, slugs.Entity().Valid("aBc"))
	require.False(t, slugs.Entity().Valid(strings.Repeat("a", 101)))
}
