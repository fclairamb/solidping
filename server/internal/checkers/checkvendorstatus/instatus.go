package checkvendorstatus

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"

	"github.com/fclairamb/solidping/server/internal/checkers/checkhttp"
	"github.com/fclairamb/solidping/server/internal/checkers/checkvendorstatus/config"
)

// errNotInstatus is the one answer for a body that is not an Instatus document.
var errNotInstatus = errors.New("not an Instatus components document")

const (
	instatusComponentsPath = "/v2/components.json"
	instatusSummaryPath    = "/summary.json"
)

// instatusDoc is the part of {root}/v2/components.json the check reads.
type instatusDoc struct {
	Components *[]struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		Status string `json:"status"`
		Group  *struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"group"`
	} `json:"components"`
}

// instatusStatus translates an Instatus component status to the Statuspage
// vocabulary. An unknown one is kept (lower-cased) and judged an error later.
func instatusStatus(status string) string {
	switch status {
	case "OPERATIONAL":
		return statusOperational
	case "UNDERMAINTENANCE":
		return statusMaintenance
	case "DEGRADEDPERFORMANCE":
		return statusDegraded
	case "PARTIALOUTAGE":
		return statusPartial
	case "MAJOROUTAGE":
		return statusMajor
	default:
		return strings.ToLower(status)
	}
}

// parseInstatus decodes the components of an Instatus page into a summary and
// refuses any other document. Group headers are synthesized from `group`.
func parseInstatus(body []byte) (*summary, error) {
	var doc instatusDoc
	if err := json.Unmarshal(body, &doc); err != nil || doc.Components == nil {
		return nil, errNotInstatus
	}

	out := &summary{}
	worst := severityNone
	seenGroups := make(map[string]bool)

	for i := range *doc.Components {
		comp := &(*doc.Components)[i]

		groupID := ""

		if comp.Group != nil && comp.Group.ID != "" {
			groupID = comp.Group.ID

			if !seenGroups[groupID] {
				seenGroups[groupID] = true
				out.Components = append(out.Components, summaryComponent{
					ID: groupID, Name: comp.Group.Name, Group: true,
				})
			}
		}

		status := instatusStatus(comp.Status)

		out.Components = append(out.Components, summaryComponent{
			ID: comp.ID, Name: comp.Name, Status: status, GroupID: groupID,
		})

		mapped, ok := componentStatus(status)
		if !ok {
			worst = max(worst, severityUnknown)
		} else {
			worst = max(worst, severity(mapped))
		}
	}

	applyIndicator(out, worst)

	return out, nil
}

// parseInstatusSummary reads the page name and the active incidents out of
// {root}/summary.json. It is best effort: anything unreadable is ignored.
func parseInstatusSummary(body []byte, out *summary) {
	var doc struct {
		Page struct {
			Name   string `json:"name"`
			Status string `json:"status"`
		} `json:"page"`
		Status          json.RawMessage   `json:"status"`
		ActiveIncidents []json.RawMessage `json:"activeIncidents"`
	}

	if json.Unmarshal(body, &doc) != nil || doc.Page.Status == "" || len(doc.Status) > 0 {
		return
	}

	if name := strings.TrimSpace(doc.Page.Name); name != "" {
		out.Page.Name = name
	}

	for _, raw := range doc.ActiveIncidents {
		var entry map[string]any
		if json.Unmarshal(raw, &entry) != nil {
			continue
		}

		name, _ := entry["name"].(string)
		if name == "" {
			name, _ = entry["title"].(string)
		}

		if name = strings.TrimSpace(name); name != "" {
			incident := summaryIncident{Name: name, Status: incidentInvestigating}
			if link, _ := entry["url"].(string); link != "" {
				incident.Shortlink = link
			}

			out.Incidents = append(out.Incidents, incident)
		}
	}
}

// fetchInstatus reads the components of an Instatus page, and, only when they
// are not all up, its summary for the page name and the open incidents.
func fetchInstatus(ctx context.Context, client *checkhttp.HTTPChecker, root string) (*fetchOutcome, error) {
	outcome, err := fetchDocument(ctx, client, root+instatusComponentsPath, config.FormatInstatus,
		errNotInstatus.Error(), parseInstatus)
	if err != nil || outcome == nil || outcome.summary == nil {
		return outcome, err
	}

	outcome.summary.Page.Name = hostName(root)

	if outcome.summary.Status.Indicator == indicatorNone {
		return outcome, nil
	}

	page, err := get(ctx, client, root+instatusSummaryPath, "Instatus summary")
	if err != nil || page == nil || page.problem != "" {
		return outcome, nil //nolint:nilerr // the incident name is a nicety: the components decide
	}

	parseInstatusSummary(page.resp.Body, outcome.summary)

	return outcome, nil
}

// hostName is the host of a status page root, the name used when the page's own
// is not known.
func hostName(root string) string {
	if parsed, err := url.Parse(root); err == nil && parsed.Host != "" {
		return parsed.Host
	}

	return root
}

// fetchDocument GETs a status page document and parses it with parse.
func fetchDocument(
	ctx context.Context, client *checkhttp.HTTPChecker, target, format, what string,
	parse func([]byte) (*summary, error),
) (*fetchOutcome, error) {
	page, err := get(ctx, client, target, what)
	if err != nil || page == nil {
		return nil, err
	}

	outcome := &fetchOutcome{httpResult: page.httpResult, reached: page.resp.Reached, format: format}

	if page.problem != "" {
		outcome.problem = page.problem

		return outcome, nil
	}

	parsed, parseErr := parse(page.resp.Body)
	if parseErr != nil {
		outcome.problem = parseErr.Error()
	} else {
		outcome.summary = parsed
	}

	return outcome, nil
}
