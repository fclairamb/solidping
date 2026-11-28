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
	errUnsupported = "not a supported status page (Statuspage v2, Uptime.com, Instatus or Better Stack)"
	hintClear      = "; clear the check's `format` to detect it again"
)

// slugPattern is a valid Uptime.com page slug: it ends up in a request path.
var slugPattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// htmlSlugPattern finds the slug in the root HTML of an Uptime.com page.
var htmlSlugPattern = regexp.MustCompile(`"public_url"\s*:\s*"/statuspage/([^"/]+)"`)

// errNoSlug is the failure of detecting an Uptime.com slug.
var errNoSlug = errors.New("no Uptime.com slug in the page")

// probeFunc reads a status page in one format: it returns a summary when the
// page is in that format.
type probeFunc func(ctx context.Context, client *checkhttp.HTTPChecker, root, slug string) (*fetchOutcome, error)

// probeFor returns the reader of a format, or nil for an unknown one.
func probeFor(format string) probeFunc {
	switch format {
	case config.FormatStatuspage:
		return func(ctx context.Context, client *checkhttp.HTTPChecker, root, _ string) (*fetchOutcome, error) {
			return fetch(ctx, client, root)
		}
	case config.FormatInstatus:
		return func(ctx context.Context, client *checkhttp.HTTPChecker, root, _ string) (*fetchOutcome, error) {
			return fetchInstatus(ctx, client, root)
		}
	case config.FormatBetterStack:
		return func(ctx context.Context, client *checkhttp.HTTPChecker, root, _ string) (*fetchOutcome, error) {
			return fetchBetterStack(ctx, client, root)
		}
	case config.FormatUptimeCom:
		return readUptimeCom
	default:
		return nil
	}
}

// readUptimeCom reads an Uptime.com page, finding its slug in the root HTML
// when the config does not know it.
func readUptimeCom(
	ctx context.Context, client *checkhttp.HTTPChecker, root, knownSlug string,
) (*fetchOutcome, error) {
	slug := knownSlug

	if slug == "" {
		found, outcome, err := findSlug(ctx, client, root)
		if err != nil || found == "" {
			return outcome, err
		}

		slug = found
	}

	return fetchUptimeCom(ctx, client, root, slug)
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
		return withHint(read(ctx, client, root, cfg.Slug))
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

// detect tries each format of config.Formats in turn, cheapest first, and stops at the first that
// reads. A page that cannot be reached stops it too: that says nothing about
// the format.
func detect(ctx context.Context, client *checkhttp.HTTPChecker, root, knownSlug string) (*fetchOutcome, error) {
	var first *fetchOutcome

	for _, format := range config.Formats() {
		outcome, err := probeFor(format)(ctx, client, root, knownSlug)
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

// findSlug GETs the root HTML and looks for the Uptime.com slug. A nil error
// and an empty slug mean the page is not an Uptime.com one (outcome then says
// whether it was reached).
func findSlug(ctx context.Context, client *checkhttp.HTTPChecker, root string) (string, *fetchOutcome, error) {
	page, err := get(ctx, client, root+"/", "not an Uptime.com page")
	if err != nil || page == nil {
		return "", nil, err
	}

	outcome := &fetchOutcome{
		httpResult: page.httpResult, reached: page.resp.Reached, problem: page.problem, format: config.FormatUptimeCom,
	}

	if page.problem != "" {
		return "", outcome, nil
	}

	body := page.resp.Body
	if len(body) > maxHTMLScan {
		body = body[:maxHTMLScan]
	}

	match := htmlSlugPattern.FindSubmatch(body)
	if match == nil || !slugPattern.Match(match[1]) {
		outcome.problem = errNoSlug.Error()

		return "", outcome, nil
	}

	return string(match[1]), outcome, nil
}
