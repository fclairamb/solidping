package checkvendorstatus

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/fclairamb/solidping/server/internal/checkers/checkhttp"
	"github.com/fclairamb/solidping/server/internal/checkers/checkvendorstatus/config"
)

// errNotUptimeCom is the one answer for a body that is not an Uptime.com page.
var errNotUptimeCom = errors.New("not an Uptime.com status page document")

// UptimeComURL returns the JSON endpoint of an Uptime.com hosted page: the one
// the page's own front-end polls (not a documented API).
func UptimeComURL(root, slug string) string {
	return root + "/statuspage/" + url.PathEscape(slug) + "/ajax"
}

// uptimeDoc is the part of the Uptime.com document the check reads.
type uptimeDoc struct {
	Data *struct {
		Name            string            `json:"name"`
		Components      *[]uptimeComp     `json:"components"`
		ActiveIncidents []json.RawMessage `json:"active_incidents"` //nolint:tagliatelle // Uptime.com field name
	} `json:"data"`
}

type uptimeComp struct {
	ID            json.Number  `json:"id"`
	IsGroup       bool         `json:"is_group"` //nolint:tagliatelle // Uptime.com field name
	Name          string       `json:"name"`
	Status        string       `json:"status"`
	Subcomponents []uptimeComp `json:"subcomponents"`
}

// parseUptimeCom decodes an Uptime.com page document into the Statuspage
// summary the rest of the check judges, and refuses any other document.
func parseUptimeCom(body []byte) (*summary, error) {
	var doc uptimeDoc
	if err := json.Unmarshal(body, &doc); err != nil || doc.Data == nil || doc.Data.Components == nil {
		return nil, errNotUptimeCom
	}

	out := &summary{}
	out.Page.Name = doc.Data.Name

	worst := severityNone

	for i := range *doc.Data.Components {
		worst = max(worst, flatten(out, &(*doc.Data.Components)[i], ""))
	}

	applyIndicator(out, worst)

	for _, raw := range doc.Data.ActiveIncidents {
		var entry map[string]any
		if json.Unmarshal(raw, &entry) != nil {
			continue
		}

		name, _ := entry["name"].(string)
		if name == "" {
			name, _ = entry["title"].(string)
		}

		if name = strings.TrimSpace(name); name != "" {
			out.Incidents = append(out.Incidents, summaryIncident{Name: name, Status: incidentInvestigating})
		}
	}

	return out, nil
}

// severityNone and severityUnknown complete the severity scale of checker.go
// for the page indicator: an unreadable status outranks everything.
const (
	severityNone    = 0
	severityUnknown = 3
)

// flatten appends a component and its subcomponents to out, and returns the
// worst severity among the leaves it holds.
func flatten(out *summary, comp *uptimeComp, groupID string) int {
	id := comp.ID.String()

	out.Components = append(out.Components, summaryComponent{
		ID: id, Name: comp.Name, Status: statuspageStatus(comp.Status), GroupID: groupID, Group: comp.IsGroup,
	})

	if comp.IsGroup {
		worst := severityNone

		for i := range comp.Subcomponents {
			worst = max(worst, flatten(out, &comp.Subcomponents[i], id))
		}

		return worst
	}

	status, known := componentStatus(statuspageStatus(comp.Status))
	if !known {
		return severityUnknown
	}

	return severity(status)
}

// statuspageStatus translates an Uptime.com component status to the Statuspage
// vocabulary, so componentStatus keeps a single mapping.
func statuspageStatus(status string) string {
	return strings.ReplaceAll(status, "-", "_")
}

// fetchUptimeCom reads the Uptime.com document of a page.
func fetchUptimeCom(ctx context.Context, client *checkhttp.HTTPChecker, root, slug string) (*fetchOutcome, error) {
	page, err := get(ctx, client, UptimeComURL(root, slug), errNotUptimeCom.Error())
	if err != nil || page == nil {
		return nil, err
	}

	outcome := &fetchOutcome{
		httpResult: page.httpResult, reached: page.resp.Reached, format: config.FormatUptimeCom, slug: slug,
	}

	if page.problem != "" {
		outcome.problem = page.problem

		return outcome, nil
	}

	parsed, parseErr := parseUptimeCom(page.resp.Body)
	if parseErr != nil {
		outcome.problem = fmt.Sprintf("%s (%s)", parseErr, "HTTP 200")
	} else {
		outcome.summary = parsed
	}

	return outcome, nil
}

// applyIndicator derives the page indicator from the worst component severity,
// for the formats that do not serve a page-level one.
func applyIndicator(out *summary, worst int) {
	switch worst {
	case severityNone:
		out.Status.Indicator = indicatorNone
		out.Status.Description = "All Systems Operational"
	case severityWarning:
		out.Status.Indicator = "minor"
		out.Status.Description = "Degraded performance"
	case severityDown:
		out.Status.Indicator = "major"
		out.Status.Description = "Service disruption"
	default:
		out.Status.Indicator = "unknown"
	}
}
