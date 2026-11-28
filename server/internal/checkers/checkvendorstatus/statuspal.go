package checkvendorstatus

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/fclairamb/solidping/server/internal/checkers/checkhttp"
	"github.com/fclairamb/solidping/server/internal/checkers/checkvendorstatus/config"
)

// errNotStatuspal is the one answer for a body that is not a Statuspal summary.
var errNotStatuspal = errors.New("not a Statuspal status page document")

// statuspalHosts are the two API hosts of Statuspal, by region. They are
// constants of the product, never taken from the page.
var statuspalHosts = map[string]string{ //nolint:gochecknoglobals // product constant, tests replace it
	"eu": "https://statuspal.eu",
	"io": "https://statuspal.io",
}

// Statuspal incident types.
const (
	statuspalMinor     = "minor"
	statuspalMajor     = "major"
	statuspalScheduled = "scheduled"
)

// StatuspalURL returns the summary URL of a Statuspal slug (<subdomain>@<region>).
func StatuspalURL(slug string) string {
	subdomain, region, _ := strings.Cut(slug, "@")

	return statuspalHosts[region] + "/api/v2/status_pages/" + subdomain + "/summary"
}

type statuspalService struct {
	ID           json.Number        `json:"id"`
	Name         string             `json:"name"`
	IncidentType *string            `json:"current_incident_type"` //nolint:tagliatelle // Statuspal field name
	Children     []statuspalService `json:"children"`
}

// statuspalDoc is the part of the Statuspal summary the check reads.
type statuspalDoc struct {
	Services   *[]statuspalService `json:"services"`
	StatusPage *struct {
		Name string `json:"name"`
	} `json:"status_page"` //nolint:tagliatelle // Statuspal field name
	Incidents []struct {
		Title string `json:"title"`
	} `json:"incidents"`
}

// statuspalStatus translates a current_incident_type to the Statuspage
// vocabulary. An unknown one is kept and judged an error later.
func statuspalStatus(incidentType *string) string {
	if incidentType == nil {
		return statusOperational
	}

	switch *incidentType {
	case "", statuspalScheduled:
		return statusOperational
	case statuspalMinor:
		return statusDegraded
	case statuspalMajor:
		return statusMajor
	default:
		return "incident_" + *incidentType
	}
}

// flattenStatuspal appends a service and its children (the leaves count for the
// page, a parent is a group header).
func flattenStatuspal(out *summary, svc *statuspalService, groupID string, statuses *[]string) {
	id := svc.ID.String()

	if len(svc.Children) == 0 {
		status := statuspalStatus(svc.IncidentType)
		*statuses = append(*statuses, status)
		out.Components = append(out.Components, summaryComponent{ID: id, Name: svc.Name, Status: status, GroupID: groupID})

		return
	}

	out.Components = append(out.Components, summaryComponent{
		ID: id, Name: svc.Name, Status: statuspalStatus(svc.IncidentType), GroupID: groupID, Group: true,
	})

	for i := range svc.Children {
		flattenStatuspal(out, &svc.Children[i], id, statuses)
	}
}

// parseStatuspal decodes a Statuspal summary and refuses any other document.
func parseStatuspal(body []byte) (*summary, error) {
	var doc statuspalDoc
	if err := json.Unmarshal(body, &doc); err != nil || doc.Services == nil || doc.StatusPage == nil {
		return nil, errNotStatuspal
	}

	out := &summary{}
	out.Page.Name = doc.StatusPage.Name

	statuses := make([]string, 0, len(*doc.Services))

	for i := range *doc.Services {
		flattenStatuspal(out, &(*doc.Services)[i], "", &statuses)
	}

	applyIndicator(out, statusSeverityOf(statuses))

	for _, incident := range doc.Incidents {
		if title := strings.TrimSpace(incident.Title); title != "" {
			out.Incidents = append(out.Incidents, summaryIncident{Name: title, Status: incidentInvestigating})
		}
	}

	return out, nil
}

// fetchStatuspal reads the summary of a Statuspal slug.
func fetchStatuspal(
	ctx context.Context, client *checkhttp.HTTPChecker, root, slug string,
) (*fetchOutcome, error) {
	outcome, err := fetchDocument(ctx, client, StatuspalURL(slug), config.FormatStatuspal,
		errNotStatuspal.Error(), parseStatuspal)
	if err != nil || outcome == nil {
		return outcome, err
	}

	outcome.slug = slug

	if outcome.summary != nil && outcome.summary.Page.Name == "" {
		outcome.summary.Page.Name = hostName(root)
	}

	return outcome, nil
}
