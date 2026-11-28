// Package config holds the vendor-status check's configuration: the struct, its
// map parsing and serialization and the offline rule set (ValidateSpec). Like
// the other check types it is free of the execution client.
package config

import (
	"regexp"
	"slices"
	"strings"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
)

const (
	// MaxComponents caps the `components` list.
	MaxComponents = 100

	keyURL        = "url"
	keyComponents = "components"
	keyProvider   = "provider"
	keyFormat     = "format"
	keyPageSlug   = "pageSlug"

	// FormatStatuspage is the Atlassian Statuspage v2 summary format. An empty
	// format means "not detected yet".
	FormatStatuspage = "statuspage"
	// FormatUptimeCom is the format of the pages hosted by Uptime.com.
	FormatUptimeCom = "uptime-com"
	// FormatInstatus is the format of the pages hosted by Instatus.
	FormatInstatus = "instatus"
	// FormatBetterStack is the format of the pages hosted by Better Stack.
	FormatBetterStack = "better-stack"
)

// Formats lists the accepted values of `format`, in the order a first run tries
// them: the cheapest first (one request each), Uptime.com last since it reads
// the root HTML to find its slug.
func Formats() []string {
	return []string{FormatStatuspage, FormatInstatus, FormatBetterStack, FormatUptimeCom}
}

// slugPattern is a valid Uptime.com page slug: it ends up in a request path.
var slugPattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// VendorStatusConfig is the configuration of a vendor-status check.
type VendorStatusConfig struct {
	// URL is the status page root, e.g. https://www.githubstatus.com.
	URL string `json:"url"`
	// Components lists the ids of the components that are watched. Empty means
	// the whole page (its overall indicator).
	Components []string `json:"components,omitempty"`
	// Provider is the catalog slug the page was picked from. Informational only.
	Provider string `json:"provider,omitempty"`
	// Format is the status page format, one of Formats().
	// Empty means not detected yet: the first run detects it and stores it.
	Format string `json:"format,omitempty"`
	// Slug is the Uptime.com page slug (/statuspage/<slug>), kept next to the
	// page root. Only used by the uptime-com format.
	Slug string `json:"pageSlug,omitempty"`
}

// FromMap populates the configuration from a map.
func (c *VendorStatusConfig) FromMap(configMap map[string]any) error {
	for key, target := range map[string]*string{
		keyURL: &c.URL, keyProvider: &c.Provider, keyFormat: &c.Format, keyPageSlug: &c.Slug,
	} {
		raw, ok := configMap[key]
		if !ok || raw == nil {
			continue
		}

		text, isString := raw.(string)
		if !isString {
			return checkerdef.NewConfigError(key, "must be a string")
		}

		*target = text
	}

	switch value := configMap[keyComponents].(type) {
	case nil:
		c.Components = nil
	case []string:
		c.Components = slices.Clone(value)
	case []any:
		c.Components = make([]string, 0, len(value))

		for _, item := range value {
			text, ok := item.(string)
			if !ok {
				return checkerdef.NewConfigError(keyComponents, "must be a list of strings")
			}

			c.Components = append(c.Components, text)
		}
	default:
		return checkerdef.NewConfigError(keyComponents, "must be a list of strings")
	}

	return nil
}

// GetConfig returns the configuration as a map.
func (c *VendorStatusConfig) GetConfig() map[string]any {
	cfg := map[string]any{keyURL: c.URL}

	if len(c.Components) > 0 {
		components := make([]any, len(c.Components))
		for i, id := range c.Components {
			components[i] = id
		}

		cfg[keyComponents] = components
	}

	if c.Provider != "" {
		cfg[keyProvider] = c.Provider
	}

	if c.Format != "" {
		cfg[keyFormat] = c.Format
	}

	if c.Slug != "" {
		cfg[keyPageSlug] = c.Slug
	}

	return cfg
}

// Validate applies the vendor-status rules.
func (c *VendorStatusConfig) Validate() error {
	if c.URL == "" {
		return checkerdef.NewRequiredConfigError(keyURL)
	}

	if !strings.HasPrefix(c.URL, "https://") {
		return checkerdef.NewConfigError(keyURL, "must start with https://")
	}

	if c.Format != "" && !slices.Contains(Formats(), c.Format) {
		return checkerdef.NewConfigErrorf(keyFormat, "must be one of %s", strings.Join(Formats(), ", "))
	}

	if c.Slug != "" && !slugPattern.MatchString(c.Slug) {
		return checkerdef.NewConfigError(keyPageSlug, "must only hold letters, digits, '-' and '_'")
	}

	if len(c.Components) > MaxComponents {
		return checkerdef.NewConfigErrorf(keyComponents, "at most %d components can be watched", MaxComponents)
	}

	for _, id := range c.Components {
		if id == "" {
			return checkerdef.NewConfigError(keyComponents, "component ids must not be empty")
		}
	}

	return nil
}

// SchemaNotes implements checkerdef.SchemaNoter.
func (c *VendorStatusConfig) SchemaNotes() []string {
	return []string{
		"url is the status page root (https only). A trailing slash, an /api/v2/... suffix and an " +
			"Uptime.com /statuspage/<slug> suffix are stripped (the slug moves to pageSlug).",
		"format is statuspage (Atlassian Statuspage v2 summary, also served by incident.io) or uptime-com " +
			"(Uptime.com hosted pages), instatus or better-stack (pages hosted by those products). " +
			"Empty detects it on the first run and stores it. To detect again, clear it.",
		"provider is the slug of a built-in catalog vendor and only names the check; it does not select " +
			"the page format (that is format). An unknown slug is rejected; omit it for a page that is not in the catalog.",
		"components lists component ids; empty watches the whole page. A listed id that the page no " +
			"longer has makes the check error.",
	}
}
