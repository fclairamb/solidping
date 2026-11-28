package checkvendorstatus

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkers/checkhttp"
	httpconfig "github.com/fclairamb/solidping/server/internal/checkers/checkhttp/config"
	"github.com/fclairamb/solidping/server/internal/checkers/checkvendorstatus/config"
)

// summaryPath is the Statuspage v2 summary, served under the page root.
const summaryPath = "/api/v2/summary.json"

// errNotSummary is the one answer for a body that is not a v2 summary.
var errNotSummary = errors.New("not a Statuspage v2 summary")

// summary is the part of the Statuspage v2 summary the check reads. Pages
// hosted by incident.io serve the same document, minus the incidents key when
// none is open.
type summary struct {
	Page struct {
		Name string `json:"name"`
	} `json:"page"`
	Status struct {
		Indicator   string `json:"indicator"`
		Description string `json:"description"`
	} `json:"status"`
	Components []summaryComponent `json:"components"`
	Incidents  []summaryIncident  `json:"incidents"`
	// ProblemList marks a page that lists open problems instead of components
	// (Google Cloud, AWS): Problems is judged, Components is not.
	ProblemList bool `json:"-"`
	// NoComponents marks a page that has none (a feed): watching one is an error.
	NoComponents bool          `json:"-"`
	Problems     []openProblem `json:"-"`
}

type summaryComponent struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Status  string `json:"status"`
	GroupID string `json:"group_id"` //nolint:tagliatelle // Statuspage field name
	// Group is true for the header that lists child components; it has no
	// status of its own worth watching.
	Group bool `json:"group"`
}

type summaryIncident struct {
	Name       string `json:"name"`
	Impact     string `json:"impact"`
	Status     string `json:"status"`
	Shortlink  string `json:"shortlink"`
	UpdatedAt  string `json:"updated_at"` //nolint:tagliatelle // Statuspage field name
	Components []struct {
		ID string `json:"id"`
	} `json:"components"`
}

// parseSummary decodes a v2 summary and refuses any other document.
func parseSummary(body []byte) (*summary, error) {
	var parsed summary
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, errNotSummary
	}

	var probe struct {
		Page   json.RawMessage `json:"page"`
		Status json.RawMessage `json:"status"`
	}

	if err := json.Unmarshal(body, &probe); err != nil || len(probe.Page) == 0 || len(probe.Status) == 0 ||
		parsed.Status.Indicator == "" {
		return nil, errNotSummary
	}

	return &parsed, nil
}

// SummaryURL returns the summary URL of a status page root.
func SummaryURL(root string) string {
	return root + summaryPath
}

// fetchOutcome is what one read of a status page came to.
type fetchOutcome struct {
	// httpResult is the http probe's result: duration, diagnostics, output.
	httpResult *checkerdef.Result
	// summary is set when the page answered with a valid document.
	summary *summary
	// problem is a one-line reason when summary is nil.
	problem string
	// reached is true when the page answered over HTTP (so a missing summary is
	// a format problem, not a network one).
	reached bool
	// format and slug are what the read used or detected.
	format string
	slug   string
	// detected is true when this run detected the format (the config did not
	// have it yet).
	detected bool
}

// probe is one GET of a status page URL through the http checker.
type probe struct {
	httpResult *checkerdef.Result
	resp       *checkhttp.Response
	// problem is set when the page was unreachable or did not answer 200.
	problem string
}

// get GETs a URL through the http checker, which brings the egress guard,
// tunnels and timeouts with it.
func get(ctx context.Context, client *checkhttp.HTTPChecker, target, what string) (*probe, error) {
	httpResult, resp, err := client.ExecuteCapturingBody(ctx, &httpconfig.HTTPConfig{URL: target})
	if err != nil || httpResult == nil {
		return nil, err
	}

	out := &probe{httpResult: httpResult, resp: resp}

	switch {
	case !resp.Reached:
		// The http result carries the failure; the caller keeps its message.
		out.problem = outputError(httpResult)
		if out.problem == "" {
			out.problem = "status page unreachable"
		}
	case resp.StatusCode != http.StatusOK:
		out.problem = fmt.Sprintf("status page answered HTTP %d: %s", resp.StatusCode, what)
	}

	return out, nil
}

// fetch GETs the Statuspage v2 summary of a status page root.
func fetch(ctx context.Context, client *checkhttp.HTTPChecker, root string) (*fetchOutcome, error) {
	page, err := get(ctx, client, SummaryURL(root), errNotSummary.Error())
	if err != nil || page == nil {
		return nil, err
	}

	outcome := &fetchOutcome{httpResult: page.httpResult, reached: page.resp.Reached, format: config.FormatStatuspage}

	if page.problem != "" {
		outcome.problem = page.problem

		return outcome, nil
	}

	parsed, parseErr := parseSummary(page.resp.Body)
	if parseErr != nil {
		outcome.problem = parseErr.Error()
	} else {
		outcome.summary = parsed
	}

	return outcome, nil
}

func outputError(result *checkerdef.Result) string {
	text, _ := result.Output[checkerdef.OutputKeyError].(string)

	return text
}

// Component is a component of a status page, as the form lists it.
type Component struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Group string `json:"group,omitempty"`
}

// ErrFetch wraps the reason a status page's components could not be listed.
var ErrFetch = errors.New("cannot read the status page")

// ErrUnsupported reports a page that answered but is in no supported format.
var ErrUnsupported = errors.New(errUnsupported)

// Listing is what the components lookup returns: the leaf components of a
// status page and the format and slug it detected, for the form to store.
type Listing struct {
	Components []Component
	Format     string
	Slug       string
}

// fetchListing reads what the components lookup lists. Google Cloud lists its
// products (a document the check itself never reads); AWS has no public service
// catalog, so nothing is fetched and the form lets the user type the id.
func fetchListing(
	ctx context.Context, client *checkhttp.HTTPChecker, root, slug string,
) (*fetchOutcome, error) {
	switch config.HostFormat(root) {
	case config.FormatGoogleCloud:
		return fetchGoogleProducts(ctx, client, root)
	case config.FormatSlack:
		return &fetchOutcome{
			httpResult: &checkerdef.Result{}, reached: true, format: config.FormatSlack, summary: slackServices(),
		}, nil
	case config.FormatAWS:
		return &fetchOutcome{
			httpResult: &checkerdef.Result{}, reached: true, format: config.FormatAWS, summary: &summary{},
		}, nil
	default:
		return fetchPage(ctx, client, root, &VendorStatusConfig{URL: root, Slug: slug})
	}
}

// ListComponents fetches a status page, detecting its format as a check run
// does, and returns its components, leaving out the group headers. It goes
// through the same egress-guarded fetch as the check, so ctx carries the guard.
func ListComponents(ctx context.Context, raw string) (*Listing, error) {
	root, slug := config.SplitURLFor(raw, "")

	outcome, err := fetchListing(ctx, &checkhttp.HTTPChecker{}, root, slug)
	if err != nil {
		return nil, err
	}

	if outcome == nil {
		return nil, fmt.Errorf("%w: no answer", ErrFetch)
	}

	if outcome.summary == nil {
		if outcome.reached && strings.HasPrefix(outcome.problem, errUnsupported) {
			return nil, ErrUnsupported
		}

		return nil, fmt.Errorf("%w: %s", ErrFetch, outcome.problem)
	}

	groups := make(map[string]string)

	for i := range outcome.summary.Components {
		component := &outcome.summary.Components[i]
		if component.Group {
			groups[component.ID] = component.Name
		}
	}

	components := make([]Component, 0, len(outcome.summary.Components))

	for i := range outcome.summary.Components {
		component := &outcome.summary.Components[i]
		if component.Group {
			continue
		}

		components = append(components, Component{
			ID: component.ID, Name: component.Name, Group: groups[component.GroupID],
		})
	}

	return &Listing{Components: components, Format: outcome.format, Slug: outcome.slug}, nil
}
