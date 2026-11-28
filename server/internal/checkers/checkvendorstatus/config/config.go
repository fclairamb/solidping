// Package config holds the vendor-status check's configuration: the struct, its
// map parsing and serialization and the offline rule set (ValidateSpec). Like
// the other check types it is free of the execution client.
package config

import (
	"net/url"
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
	// FormatStatusIO is the format of the pages hosted by Status.io.
	FormatStatusIO = "status-io"
	// FormatUptimeRobot is the format of the public pages hosted by UptimeRobot.
	FormatUptimeRobot = "uptimerobot"
	// FormatStatuspal is the format of the pages hosted by Statuspal.
	FormatStatuspal = "statuspal"
	// FormatGatus is the format of a self-hosted Gatus page.
	FormatGatus = "gatus"
	// FormatCachet is the format of a self-hosted Cachet page.
	FormatCachet = "cachet"
	// FormatUptimeKuma is the format of a self-hosted Uptime Kuma status page.
	FormatUptimeKuma = "uptime-kuma"
	// FormatGoogleCloud is the format of status.cloud.google.com, detected by host.
	FormatGoogleCloud = "google-cloud"
	// FormatAWS is the format of the AWS Health Dashboard, detected by host.
	FormatAWS = "aws"
	// FormatSlack is the format of Slack's status API, detected by host.
	FormatSlack = "slack"
	// FormatFeed is a plain RSS 2.0 / Atom feed: a best-effort fallback, tried
	// last. Its url is the feed URL itself.
	FormatFeed = "feed"
)

// Formats lists the accepted values of `format`, in the order a first run tries
// them: the cheapest first (one request each), then the formats that read the
// root HTML to find their page identifier (fetched once for all of them).
func Formats() []string {
	return []string{
		FormatStatuspage, FormatInstatus, FormatBetterStack,
		FormatUptimeCom, FormatStatusIO, FormatUptimeRobot, FormatStatuspal,
		FormatGatus, FormatCachet, FormatUptimeKuma,
		FormatGoogleCloud, FormatAWS, FormatSlack,
		FormatFeed,
	}
}

// HostFormat returns the format of a status page known by its host alone
// (Google Cloud, AWS), or "" for any other: those pages are never probed.
func HostFormat(rawURL string) string {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return ""
	}

	switch strings.ToLower(parsed.Hostname()) {
	case "status.cloud.google.com":
		return FormatGoogleCloud
	case "health.aws.amazon.com", "status.aws.amazon.com":
		return FormatAWS
	case "slack-status.com", "www.slack-status.com", "status.slack.com":
		return FormatSlack
	default:
		return ""
	}
}

// IsHostFormat reports whether a format is only ever detected by host.
func IsHostFormat(format string) bool {
	return format == FormatGoogleCloud || format == FormatAWS || format == FormatSlack
}

var (
	// slugPattern is a valid Uptime.com page slug: it ends up in a request path.
	slugPattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	// StatusIOIDPattern is a valid Status.io page id.
	StatusIOIDPattern = regexp.MustCompile(`^[0-9a-f]{24}$`)
	// UptimeRobotKeyPattern is a valid UptimeRobot page key.
	UptimeRobotKeyPattern = regexp.MustCompile(`^[A-Za-z0-9]{6,32}$`)
	// StatuspalSlugPattern is a valid Statuspal slug: <subdomain>@<region>, the
	// region (eu or io) naming which of the two API hosts serves the page.
	StatuspalSlugPattern = regexp.MustCompile(`^([a-z0-9][a-z0-9-]{0,62})@(eu|io)$`)
	// GoogleCloudComponentPattern is a Google Cloud component id: a product id,
	// optionally followed by @<location id> (europe-west1, global...).
	GoogleCloudComponentPattern = regexp.MustCompile(`^[A-Za-z0-9]{6,40}(@[a-z0-9][a-z0-9-]{1,40})?$`)
	// AWSComponentPattern is an AWS component id: a service key (ec2-us-east-1)
	// or a bare region (us-east-1).
	AWSComponentPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{1,100}$`)
	// SlackComponentPattern is a Slack service name (Messaging, Login/SSO...).
	SlackComponentPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 /&.,_-]{0,60}$`)
	// AWSRegionPattern is a bare AWS region (us-east-1, us-gov-west-1).
	AWSRegionPattern = regexp.MustCompile(`^[a-z]{2}(-[a-z]+)+-[0-9]$`)
)

// slugPatternFor returns the pattern a pageSlug must match in a format.
func slugPatternFor(format string) *regexp.Regexp {
	switch format {
	case FormatStatusIO:
		return StatusIOIDPattern
	case FormatUptimeRobot:
		return UptimeRobotKeyPattern
	case FormatStatuspal:
		return StatuspalSlugPattern
	default:
		return slugPattern
	}
}

// componentPatternFor returns the pattern a component id must match in a
// format, or nil when the page's own ids are free-form.
func componentPatternFor(format string) *regexp.Regexp {
	switch format {
	case FormatGoogleCloud:
		return GoogleCloudComponentPattern
	case FormatAWS:
		return AWSComponentPattern
	case FormatSlack:
		return SlackComponentPattern
	default:
		return nil
	}
}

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
	// Slug is the page identifier of the formats that need one, kept next to the
	// page root: the Uptime.com slug, the Status.io page id, the UptimeRobot key
	// the Statuspal <subdomain>@<region> or the Uptime Kuma page slug.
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

func (c *VendorStatusConfig) formatName() string {
	if c.Format == "" {
		return "Uptime.com"
	}

	return c.Format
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

	if c.Slug != "" && !slugPatternFor(c.Format).MatchString(c.Slug) {
		return checkerdef.NewConfigError(keyPageSlug, "is not a valid page identifier for the "+c.formatName()+" format")
	}

	if len(c.Components) > MaxComponents {
		return checkerdef.NewConfigErrorf(keyComponents, "at most %d components can be watched", MaxComponents)
	}

	if c.Format == FormatFeed && len(c.Components) > 0 {
		return checkerdef.NewConfigError(keyComponents, "a feed has no components; leave the list empty")
	}

	idPattern := componentPatternFor(c.Format)
	if c.Format == "" {
		idPattern = componentPatternFor(HostFormat(c.URL))
	}

	for _, id := range c.Components {
		if id == "" {
			return checkerdef.NewConfigError(keyComponents, "component ids must not be empty")
		}

		if idPattern != nil && !idPattern.MatchString(id) {
			return checkerdef.NewConfigErrorf(keyComponents, "%q is not a valid component id for this status page", id)
		}
	}

	return nil
}

// SchemaNotes implements checkerdef.SchemaNoter.
func (c *VendorStatusConfig) SchemaNotes() []string {
	return []string{
		"url is the status page root (https only). A trailing slash, an /api/v2/... suffix and an " +
			"Uptime.com /statuspage/<slug> or Uptime Kuma /status/<slug> suffix are stripped (the slug moves to pageSlug).",
		"format is statuspage (Atlassian Statuspage v2 summary, also served by incident.io) or uptime-com " +
			"(Uptime.com hosted pages), instatus, better-stack, status-io, uptimerobot or statuspal " +
			"(pages hosted by those products) or the self-hosted gatus, cachet and uptime-kuma. " +
			"Empty detects it on the first run and stores it. To detect again, clear it. The Google Cloud " +
			"(status.cloud.google.com) and AWS (health.aws.amazon.com) pages are known by host: google-cloud and aws. " +
			"Their components are a product id (optionally <productId>@<location>) and an AWS service key " +
			"(ec2-us-east-1) or bare region (us-east-1); one that no open incident mentions is up. Slack " +
			"(slack-status.com) is known by host too: slack, its components are Slack's service names (Messaging...). " +
			"feed is a best-effort fallback for a plain RSS 2.0 / Atom feed (url is the feed URL, no components): " +
			"an entry newer than 24 h with no resolution word is a warning, never down.",
		"provider is the slug of a built-in catalog vendor and only names the check; it does not select " +
			"the page format (that is format). An unknown slug is rejected; omit it for a page that is not in the catalog.",
		"components lists component ids; empty watches the whole page. A listed id that the page no " +
			"longer has makes the check error.",
	}
}
