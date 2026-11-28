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
	errUnsupported = "not a supported status page (Statuspage v2 or Uptime.com)"
	hintClear      = "; clear the check's `format` to detect it again"
)

// slugPattern is a valid Uptime.com page slug: it ends up in a request path.
var slugPattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// htmlSlugPattern finds the slug in the root HTML of an Uptime.com page.
var htmlSlugPattern = regexp.MustCompile(`"public_url"\s*:\s*"/statuspage/([^"/]+)"`)

// errNoSlug is the failure of detecting an Uptime.com slug.
var errNoSlug = errors.New("no Uptime.com slug in the page")

// fetchPage reads a status page in the format the config names, or detects it
// when the config has none. A detected format is returned with detected set so
// the caller can store it.
func fetchPage(
	ctx context.Context, client *checkhttp.HTTPChecker, root string, cfg *VendorStatusConfig,
) (*fetchOutcome, error) {
	switch cfg.Format {
	case config.FormatStatuspage:
		return withHint(fetch(ctx, client, root))
	case config.FormatUptimeCom:
		slug := cfg.Slug
		if slug == "" {
			found, outcome, err := findSlug(ctx, client, root)
			if err != nil || found == "" {
				return withHint(outcome, err)
			}

			slug = found
		}

		return withHint(fetchUptimeCom(ctx, client, root, slug))
	default:
		return detect(ctx, client, root, cfg.Slug)
	}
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

// detect tries the Statuspage summary, then the Uptime.com endpoint.
func detect(ctx context.Context, client *checkhttp.HTTPChecker, root, knownSlug string) (*fetchOutcome, error) {
	outcome, err := fetch(ctx, client, root)
	if err != nil || outcome == nil || outcome.summary != nil {
		if outcome != nil {
			outcome.detected = outcome.summary != nil
		}

		return outcome, err
	}

	if !outcome.reached {
		return outcome, nil
	}

	summaryProblem := errUnsupported + ": " + outcome.problem
	slug := knownSlug

	if slug == "" {
		found, htmlOutcome, htmlErr := findSlug(ctx, client, root)
		if htmlErr != nil || found == "" {
			if htmlOutcome != nil && !htmlOutcome.reached {
				return htmlOutcome, nil
			}

			outcome.problem = summaryProblem

			return outcome, htmlErr
		}

		slug = found
	}

	uptime, err := fetchUptimeCom(ctx, client, root, slug)
	if err != nil || uptime == nil {
		return uptime, err
	}

	uptime.detected = uptime.summary != nil
	if uptime.summary == nil && uptime.reached {
		uptime.problem = summaryProblem
	}

	return uptime, nil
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
