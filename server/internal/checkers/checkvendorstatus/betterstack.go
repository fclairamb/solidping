package checkvendorstatus

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/fclairamb/solidping/server/internal/checkers/checkhttp"
	"github.com/fclairamb/solidping/server/internal/checkers/checkvendorstatus/config"
)

// errNotBetterStack is the one answer for a body that is not a Better Stack page.
var errNotBetterStack = errors.New("not a Better Stack status page document")

const (
	betterStackPath = "/index.json"

	reportTypeMaintenance = "maintenance"
	sectionPrefix         = "section-"
)

// betterStackDoc is the part of {root}/index.json (JSON:API) the check reads.
type betterStackDoc struct {
	Data *struct {
		Type       string `json:"type"`
		Attributes struct {
			CompanyName string `json:"company_name"` //nolint:tagliatelle // Better Stack field name
		} `json:"attributes"`
	} `json:"data"`
	Included []struct {
		ID         string          `json:"id"`
		Type       string          `json:"type"`
		Attributes json.RawMessage `json:"attributes"`
	} `json:"included"`
}

type betterStackResource struct {
	PublicName string `json:"public_name"` //nolint:tagliatelle // Better Stack field name
	Status     string `json:"status"`
	SectionID  any    `json:"status_page_section_id"` //nolint:tagliatelle // Better Stack field name
}

type betterStackReport struct {
	Title             string  `json:"title"`
	ReportType        string  `json:"report_type"` //nolint:tagliatelle // Better Stack field name
	EndsAt            *string `json:"ends_at"`     //nolint:tagliatelle // Better Stack field name
	StartsAt          string  `json:"starts_at"`   //nolint:tagliatelle // Better Stack field name
	AffectedResources []struct {
		ResourceID any `json:"status_page_resource_id"` //nolint:tagliatelle // Better Stack field name
	} `json:"affected_resources"` //nolint:tagliatelle // Better Stack field name
}

// betterStackStatus translates a Better Stack resource status to the
// Statuspage vocabulary. An unknown one is kept and judged an error later.
func betterStackStatus(status string) string {
	switch status {
	case "operational":
		return statusOperational
	case "maintenance":
		return statusMaintenance
	case "degraded":
		return statusDegraded
	case "downtime":
		return statusMajor
	default:
		return strings.ToLower(status)
	}
}

// idString renders a JSON:API reference, a string or a number, as an id.
func idString(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	case float64:
		return fmt.Sprintf("%.0f", typed)
	default:
		return fmt.Sprint(typed)
	}
}

// parseBetterStack decodes a Better Stack index.json into a summary and refuses
// any other document. The content decides, not the Content-Type (served as
// text/html).
func parseBetterStack(body []byte) (*summary, error) {
	var doc betterStackDoc
	if err := json.Unmarshal(body, &doc); err != nil || doc.Data == nil || doc.Data.Type != "status_page" {
		return nil, errNotBetterStack
	}

	out := &summary{}
	out.Page.Name = doc.Data.Attributes.CompanyName

	if err := addBetterStackComponents(out, &doc); err != nil {
		return nil, err
	}

	addBetterStackIncidents(out, &doc)

	return out, nil
}

// addBetterStackComponents lists the resources (sections become group headers)
// and derives the page indicator from the worst of them.
func addBetterStackComponents(out *summary, doc *betterStackDoc) error {
	sections := make(map[string]string)

	for i := range doc.Included {
		if item := &doc.Included[i]; item.Type == "status_page_section" {
			var attrs struct {
				Name string `json:"name"`
			}

			_ = json.Unmarshal(item.Attributes, &attrs)
			sections[item.ID] = attrs.Name
		}
	}

	headers := make(map[string]bool)
	worst := severityNone

	for i := range doc.Included {
		item := &doc.Included[i]
		if item.Type != "status_page_resource" {
			continue
		}

		var res betterStackResource
		if err := json.Unmarshal(item.Attributes, &res); err != nil {
			return errNotBetterStack
		}

		groupID := ""

		if section := idString(res.SectionID); sections[section] != "" {
			groupID = sectionPrefix + section

			if !headers[groupID] {
				headers[groupID] = true
				out.Components = append(out.Components, summaryComponent{ID: groupID, Name: sections[section], Group: true})
			}
		}

		status := betterStackStatus(res.Status)
		out.Components = append(out.Components, summaryComponent{
			ID: item.ID, Name: res.PublicName, Status: status, GroupID: groupID,
		})

		if mapped, ok := componentStatus(status); ok {
			worst = max(worst, severity(mapped))
		} else {
			worst = max(worst, severityUnknown)
		}
	}

	applyIndicator(out, worst)

	return nil
}

// addBetterStackIncidents lists the open reports that are not maintenance.
func addBetterStackIncidents(out *summary, doc *betterStackDoc) {
	for i := range doc.Included {
		item := &doc.Included[i]
		if item.Type != "status_report" {
			continue
		}

		var report betterStackReport
		if json.Unmarshal(item.Attributes, &report) != nil || report.EndsAt != nil ||
			report.ReportType == reportTypeMaintenance || strings.TrimSpace(report.Title) == "" {
			continue
		}

		incident := summaryIncident{
			Name: strings.TrimSpace(report.Title), Status: incidentInvestigating, UpdatedAt: report.StartsAt,
		}

		for _, affected := range report.AffectedResources {
			incident.Components = append(incident.Components, struct {
				ID string `json:"id"`
			}{ID: idString(affected.ResourceID)})
		}

		out.Incidents = append(out.Incidents, incident)
	}
}

// fetchBetterStack reads the index.json of a Better Stack page.
func fetchBetterStack(ctx context.Context, client *checkhttp.HTTPChecker, root string) (*fetchOutcome, error) {
	outcome, err := fetchDocument(ctx, client, root+betterStackPath, config.FormatBetterStack,
		errNotBetterStack.Error(), parseBetterStack)
	if err == nil && outcome != nil && outcome.summary != nil && outcome.summary.Page.Name == "" {
		outcome.summary.Page.Name = hostName(root)
	}

	return outcome, err
}
