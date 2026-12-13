package oauth

import (
	"strings"
	"unicode"
)

// MaxClientNameLength caps the self-declared client_name, in runes, shown on the
// consent screen (spec 2026-12-13-05).
const MaxClientNameLength = 80

// SanitizeClientName cleans a self-declared client_name before it is stored or
// shown on the consent screen: control and format characters (newlines, bidi
// overrides, zero-width joiners) are dropped, whitespace runs collapse to one
// space, the result is trimmed and capped at MaxClientNameLength runes.
func SanitizeClientName(name string) string {
	cleaned := strings.Map(func(char rune) rune {
		switch {
		case unicode.IsSpace(char):
			return ' '
		case unicode.IsControl(char), unicode.Is(unicode.Cf, char):
			return -1
		default:
			return char
		}
	}, name)

	cleaned = strings.Join(strings.Fields(cleaned), " ")

	if runes := []rune(cleaned); len(runes) > MaxClientNameLength {
		cleaned = strings.TrimSpace(string(runes[:MaxClientNameLength]))
	}

	return cleaned
}
