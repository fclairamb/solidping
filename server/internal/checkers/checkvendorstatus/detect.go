package checkvendorstatus

import (
	"context"
	"errors"
	"regexp"

	"github.com/fclairamb/solidping/server/internal/checkers/checkhttp"
	"github.com/fclairamb/solidping/server/internal/checkers/checkvendorstatus/config"
)

// maxHTMLScan caps how much of the root HTML is searched for the slug.
const maxHTMLScan = 1 << 20

const (
	errUnsupported = "not a supported status page (Statuspage v2, Uptime.com, Instatus, Better Stack, " +
		"Status.io, UptimeRobot, Statuspal, Gatus, Cachet, Uptime Kuma, Google Cloud, AWS, Slack or an RSS/Atom feed)"
	hintClear = "; clear the check's `format` to detect it again"
)

// slugPattern is a valid Uptime.com page slug: it ends up in a request path.
var slugPattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// htmlSlugPattern finds the slug in the root HTML of an Uptime.com page.
var htmlSlugPattern = regexp.MustCompile(`"public_url"\s*:\s*"/statuspage/([^"/]+)"`)

// Patterns that find a page identifier in the root HTML of a hosted page. The
// identifier is validated against its config pattern before it is used: it ends
// up in a request URL.
var (
	htmlStatusIOPattern = regexp.MustCompile(`statuspage_id:\s*"([^"]+)"`)
	htmlUptimeRobotPath = regexp.MustCompile(`pspApiPath\s*=\s*'[^']*/api/getMonitorList/([^'/]+)'`)
	htmlStatuspalPath   = regexp.MustCompile(`statuspal\.(eu|io)/api/v2/status_pages/([a-z0-9-]+)`)
	hostStatuspal       = regexp.MustCompile(`^([a-z0-9][a-z0-9-]*)\.statuspal\.(eu|io)$`)
)

// errNoSlug is the failure of detecting an Uptime.com slug.
var errNoSlug = errors.New("no Uptime.com slug in the page")

// htmlSource fetches the root HTML of a page at most once, whatever the number
// of formats that look in it.
type htmlSource struct {
	loaded bool
	page   *probe
	err    error
}

func (h *htmlSource) load(ctx context.Context, client *checkhttp.HTTPChecker, root string) (*probe, error) {
	if !h.loaded {
		h.loaded = true
		h.page, h.err = get(ctx, client, root+"/", "not a supported status page")
	}

	return h.page, h.err
}

// body returns the (capped) root HTML and an outcome to build on. An outcome
// that is nil or has a problem means there is no usable HTML (nil: no answer).
func (h *htmlSource) body(
	ctx context.Context, client *checkhttp.HTTPChecker, root, format string,
) ([]byte, *fetchOutcome, error) {
	page, err := h.load(ctx, client, root)
	if err != nil || page == nil {
		return nil, nil, err
	}

	outcome := &fetchOutcome{
		httpResult: page.httpResult, reached: page.resp.Reached, problem: page.problem, format: format,
	}

	if page.problem != "" {
		return nil, outcome, nil
	}

	body := page.resp.Body
	if len(body) > maxHTMLScan {
		body = body[:maxHTMLScan]
	}

	return body, outcome, nil
}

// fetchFromHTML finds a page identifier in the root HTML with find, then reads
// the page with read. A page without a valid identifier is "not this format".
func fetchFromHTML(
	ctx context.Context, client *checkhttp.HTTPChecker, root string, html *htmlSource, format string,
	find func(body []byte) string,
	read func(ctx context.Context, client *checkhttp.HTTPChecker, root, id string) (*fetchOutcome, error),
) (*fetchOutcome, error) {
	body, outcome, err := html.body(ctx, client, root, format)
	if outcome == nil || outcome.problem != "" {
		return outcome, err
	}

	id := find(body)
	if id == "" {
		outcome.problem = "no " + format + " page identifier in the page"

		return outcome, nil
	}

	return read(ctx, client, root, id)
}

// submatch returns the group of the first match of re when it fits valid.
func submatch(re, valid *regexp.Regexp, body []byte) string {
	if match := re.FindSubmatch(body); match != nil && valid.Match(match[1]) {
		return string(match[1])
	}

	return ""
}

// findStatuspalSlug derives <subdomain>@<region> from the page host
// (<sub>.statuspal.eu) or, for a custom domain, from the API path in the HTML.
func findStatuspalSlug(root string, body []byte) string {
	if host := hostName(root); hostStatuspal.MatchString(host) {
		match := hostStatuspal.FindStringSubmatch(host)

		return match[1] + "@" + match[2]
	}

	if match := htmlStatuspalPath.FindSubmatch(body); match != nil {
		if slug := string(match[2]) + "@" + string(match[1]); config.StatuspalSlugPattern.MatchString(slug) {
			return slug
		}
	}

	return ""
}

// probeFunc reads a status page in one format: it returns a summary when the
// page is in that format.
type probeFunc func(
	ctx context.Context, client *checkhttp.HTTPChecker, root, slug string, html *htmlSource,
) (*fetchOutcome, error)

// rootOnly adapts a reader that needs neither a slug nor the root HTML.
func rootOnly(read func(context.Context, *checkhttp.HTTPChecker, string) (*fetchOutcome, error)) probeFunc {
	return func(ctx context.Context, client *checkhttp.HTTPChecker, root, _ string, _ *htmlSource) (*fetchOutcome, error) {
		return read(ctx, client, root)
	}
}

// probeFor returns the reader of a format, or nil for an unknown one.
func probeFor(format string) probeFunc {
	switch format {
	case config.FormatStatuspage:
		return rootOnly(fetch)
	case config.FormatInstatus:
		return rootOnly(fetchInstatus)
	case config.FormatBetterStack:
		return rootOnly(fetchBetterStack)
	case config.FormatUptimeCom:
		return readUptimeCom
	case config.FormatStatusIO:
		return readStatusIO
	case config.FormatUptimeRobot:
		return readUptimeRobot
	case config.FormatStatuspal:
		return readStatuspal
	case config.FormatGatus:
		return rootOnly(fetchGatus)
	case config.FormatCachet:
		return rootOnly(fetchCachet)
	case config.FormatUptimeKuma:
		return readUptimeKuma
	default:
		return probeForKnown(format)
	}
}

// probeForKnown returns the reader of a page known by its host, or of a feed.
func probeForKnown(format string) probeFunc {
	switch format {
	case config.FormatGoogleCloud:
		return rootOnly(fetchGoogleCloud)
	case config.FormatAWS:
		return rootOnly(fetchAWS)
	case config.FormatSlack:
		return rootOnly(fetchSlack)
	case config.FormatFeed:
		return rootOnly(fetchFeed)
	default:
		return nil
	}
}

// readUptimeCom reads an Uptime.com page, finding its slug in the root HTML
// when the config does not know it.
func readUptimeCom(
	ctx context.Context, client *checkhttp.HTTPChecker, root, knownSlug string, html *htmlSource,
) (*fetchOutcome, error) {
	slug := knownSlug

	if slug == "" {
		found, outcome, err := findSlug(ctx, client, root, html)
		if err != nil || found == "" {
			return outcome, err
		}

		slug = found
	}

	return fetchUptimeCom(ctx, client, root, slug)
}

// readStatusIO reads a Status.io page, finding its id in the root HTML when the
// config does not know it.
func readStatusIO(
	ctx context.Context, client *checkhttp.HTTPChecker, root, knownID string, html *htmlSource,
) (*fetchOutcome, error) {
	if knownID != "" {
		return fetchStatusIO(ctx, client, root, knownID)
	}

	return fetchFromHTML(ctx, client, root, html, config.FormatStatusIO,
		func(body []byte) string { return submatch(htmlStatusIOPattern, config.StatusIOIDPattern, body) },
		fetchStatusIO)
}

// readUptimeRobot reads an UptimeRobot page, finding its key in the root HTML
// when the config does not know it.
func readUptimeRobot(
	ctx context.Context, client *checkhttp.HTTPChecker, root, knownKey string, html *htmlSource,
) (*fetchOutcome, error) {
	if knownKey != "" {
		return fetchUptimeRobot(ctx, client, root, knownKey)
	}

	return fetchFromHTML(ctx, client, root, html, config.FormatUptimeRobot,
		func(body []byte) string { return submatch(htmlUptimeRobotPath, config.UptimeRobotKeyPattern, body) },
		fetchUptimeRobot)
}

// readStatuspal reads a Statuspal page. The subdomain comes from the page host
// when it is <sub>.statuspal.eu|io (no HTML needed), else from the root HTML.
func readStatuspal(
	ctx context.Context, client *checkhttp.HTTPChecker, root, knownSlug string, html *htmlSource,
) (*fetchOutcome, error) {
	if knownSlug != "" {
		return fetchStatuspal(ctx, client, root, knownSlug)
	}

	if slug := findStatuspalSlug(root, nil); slug != "" {
		return fetchStatuspal(ctx, client, root, slug)
	}

	return fetchFromHTML(ctx, client, root, html, config.FormatStatuspal,
		func(body []byte) string { return findStatuspalSlug(root, body) },
		fetchStatuspal)
}

// fetchPage reads a status page in the format the config names, or detects it
// when the config has none. A detected format is returned with detected set so
// the caller can store it.
func fetchPage(
	ctx context.Context, client *checkhttp.HTTPChecker, root string, cfg *VendorStatusConfig,
) (*fetchOutcome, error) {
	if cfg.Format == "" {
		return detect(ctx, client, root, cfg.Slug)
	}

	if read := probeFor(cfg.Format); read != nil {
		return withHint(read(ctx, client, root, cfg.Slug, &htmlSource{}))
	}

	return detect(ctx, client, root, cfg.Slug)
}

// withHint tells the user how to recover from a saved format that no longer
// matches the page: only when the page answered, since a network failure says
// nothing about the format.
func withHint(outcome *fetchOutcome, err error) (*fetchOutcome, error) {
	if err == nil && outcome != nil && outcome.summary == nil && outcome.reached {
		outcome.problem += hintClear
	}

	return outcome, err
}

// knownFormat returns the format of a page known by its host (Google Cloud,
// AWS, Slack: read as such, never probed) or the feed of a catalog entry (whose
// URL is the feed itself, nothing else to try).
func knownFormat(root string) string {
	if format := config.HostFormat(root); format != "" {
		return format
	}

	if config.KeepsPath(root, "") {
		return config.FormatFeed
	}

	return ""
}

// detect tries each format of config.Formats in turn, cheapest first, and stops at the first that
// reads. A page that cannot be reached stops it too: that says nothing about
// the format.
func detect(ctx context.Context, client *checkhttp.HTTPChecker, root, knownSlug string) (*fetchOutcome, error) {
	if format := knownFormat(root); format != "" {
		outcome, err := probeFor(format)(ctx, client, root, "", &htmlSource{})
		if outcome != nil && outcome.summary != nil {
			outcome.detected = true
		}

		return outcome, err
	}

	var first *fetchOutcome

	html := &htmlSource{}

	for _, format := range config.Formats() {
		if config.IsHostFormat(format) {
			continue
		}

		// The slug of the URL is an Uptime.com or Uptime Kuma one: no other
		// format may use it.
		slug := ""
		if format == config.FormatUptimeCom || format == config.FormatUptimeKuma {
			slug = knownSlug
		}

		outcome, err := probeFor(format)(ctx, client, root, slug, html)
		if err != nil || outcome == nil {
			return outcome, err
		}

		if outcome.summary != nil {
			outcome.detected = true

			return outcome, nil
		}

		if !outcome.reached {
			return outcome, nil
		}

		if first == nil {
			first = outcome
			first.problem = errUnsupported + ": " + outcome.problem
		}
	}

	return first, nil
}

// findSlug looks for the Uptime.com slug in the root HTML. A nil error and an
// empty slug mean the page is not an Uptime.com one (outcome then says whether
// it was reached).
func findSlug(
	ctx context.Context, client *checkhttp.HTTPChecker, root string, html *htmlSource,
) (string, *fetchOutcome, error) {
	body, outcome, err := html.body(ctx, client, root, config.FormatUptimeCom)
	if outcome == nil || outcome.problem != "" {
		return "", outcome, err
	}

	match := htmlSlugPattern.FindSubmatch(body)
	if match == nil || !slugPattern.Match(match[1]) {
		outcome.problem = errNoSlug.Error()

		return "", outcome, nil
	}

	return string(match[1]), outcome, nil
}
