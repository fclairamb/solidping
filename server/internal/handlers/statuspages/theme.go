package statuspages

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// Bounds of settings.theme.radius, in px.
const (
	minThemeRadius = 0
	maxThemeRadius = 24
)

var themeColorRegex = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// ThemeValidationError reports an invalid settings.theme value, naming the
// offending field as settings.theme.<mode>.<token>.
type ThemeValidationError struct {
	Field   string
	Message string
}

// Error implements error.
func (e *ThemeValidationError) Error() string {
	return fmt.Sprintf("invalid %s: %s", e.Field, e.Message)
}

// validateThemeSettings checks every color is #rrggbb (rewriting it
// lowercased in place) and the radius is within bounds. nil is valid.
func validateThemeSettings(theme *models.ThemeSettings) error {
	if theme == nil {
		return nil
	}

	if theme.Radius != nil && (*theme.Radius < minThemeRadius || *theme.Radius > maxThemeRadius) {
		return &ThemeValidationError{
			Field:   "settings.theme.radius",
			Message: "radius must be between 0 and 24",
		}
	}

	if err := validateThemeTokens("light", theme.Light); err != nil {
		return err
	}

	return validateThemeTokens("dark", theme.Dark)
}

func validateThemeTokens(mode string, tokens *models.ThemeTokens) error {
	if tokens == nil {
		return nil
	}

	fields := []struct {
		name  string
		value **string
	}{
		{"brand", &tokens.Brand},
		{"primary", &tokens.Primary},
		{"background", &tokens.Background},
		{"foreground", &tokens.Foreground},
		{"card", &tokens.Card},
		{"cardForeground", &tokens.CardForeground},
		{"border", &tokens.Border},
		{"statusOk", &tokens.StatusOk},
		{"statusWarning", &tokens.StatusWarning},
		{"statusPartial", &tokens.StatusPartial},
		{"statusError", &tokens.StatusError},
	}

	for _, field := range fields {
		if *field.value == nil {
			continue
		}

		if !themeColorRegex.MatchString(**field.value) {
			return &ThemeValidationError{
				Field:   "settings.theme." + mode + "." + field.name,
				Message: "must be a #rrggbb color",
			}
		}

		lowered := strings.ToLower(**field.value)
		*field.value = &lowered
	}

	return nil
}
