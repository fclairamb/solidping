package config

import (
	"net/url"
	"strings"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkers/checkvendorstatus/catalog"
)

// NormalizeURL strips a trailing slash and any /api/v2/... suffix from a status
// page URL, leaving the page root.
func NormalizeURL(raw string) string {
	root, _ := SplitURL(raw)

	return root
}

// NormalizeURLFor is NormalizeURL in a format: the url of a feed is the feed
// itself, so its path is kept (only the surrounding spaces go).
func NormalizeURLFor(raw, format string) string {
	if KeepsPath(raw, format) {
		return strings.TrimSpace(raw)
	}

	return NormalizeURL(raw)
}

// KeepsPath reports whether the path of a URL is part of the page address: a
// feed URL, set as such or, with no format yet, the URL of a catalog feed (the
// picker offers it before the format is stored).
func KeepsPath(raw, format string) bool {
	if format != "" {
		return format == FormatFeed
	}

	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")

	entries := catalog.All()
	for i := range entries {
		entry := &entries[i]
		if entry.Format == FormatFeed && strings.TrimRight(entry.URL, "/") == trimmed {
			return true
		}
	}

	return false
}

// SplitURLFor is SplitURL in a format: a feed URL is kept whole.
func SplitURLFor(raw, format string) (string, string) {
	if KeepsPath(raw, format) {
		return strings.TrimSpace(raw), ""
	}

	return SplitURL(raw)
}

// slugPrefixes are the paths under which Uptime.com (/statuspage/<slug>) and
// Uptime Kuma (/status/<slug>) serve a page.
var slugPrefixes = []string{"/statuspage/", "/status/"} //nolint:gochecknoglobals // constants

// SplitURL returns the page root of a status page URL and, when the URL ended
// in an Uptime.com /statuspage/<slug>[/ajax] or Uptime Kuma /status/<slug> suffix, the slug.
func SplitURL(raw string) (string, string) {
	trimmed := strings.TrimSpace(raw)
	if index := strings.Index(trimmed, "/api/v2"); index >= 0 {
		trimmed = trimmed[:index]
	}

	slug := ""

	for _, prefix := range slugPrefixes {
		index := strings.Index(trimmed, prefix)
		if index < 0 {
			continue
		}

		rest := strings.TrimRight(trimmed[index+len(prefix):], "/")
		slug, _, _ = strings.Cut(rest, "/")
		trimmed = trimmed[:index]

		break
	}

	return strings.TrimRight(trimmed, "/"), slug
}

// ValidateSpec validates a vendor-status check spec offline and fills in the
// spec defaults (name, slug). It rewrites config.url to its normalized form.
func ValidateSpec(spec *checkerdef.CheckSpec) error {
	cfg := &VendorStatusConfig{}
	if err := cfg.FromMap(spec.Config); err != nil {
		return err
	}

	var slug string

	cfg.URL, slug = SplitURLFor(cfg.URL, cfg.Format)

	if slug != "" {
		cfg.Slug = slug
		spec.Config[keyPageSlug] = slug
	}

	if err := cfg.Validate(); err != nil {
		return err
	}

	parsed, err := url.Parse(cfg.URL)
	if err != nil || parsed.Hostname() == "" {
		return checkerdef.NewConfigError(keyURL, "invalid URL format")
	}

	if cfg.Provider != "" {
		if _, ok := catalog.Find(cfg.Provider); !ok {
			return checkerdef.NewConfigError(keyProvider, "unknown catalog vendor; omit it for a page that is not "+
				"in the catalog (the page format is set with `format`)")
		}
	}

	spec.Config[keyURL] = cfg.URL

	host := parsed.Hostname()

	if spec.Name == "" {
		label := host
		if entry, ok := catalog.Find(cfg.Provider); ok {
			label = entry.Name
		}

		spec.Name = label + " status"
	}

	if spec.Slug == "" {
		spec.Slug = "vendor-" + strings.ReplaceAll(host, ".", "-")
	}

	return nil
}
