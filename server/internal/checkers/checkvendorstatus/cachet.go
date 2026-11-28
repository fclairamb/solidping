package checkvendorstatus

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/fclairamb/solidping/server/internal/checkers/checkhttp"
	"github.com/fclairamb/solidping/server/internal/checkers/checkvendorstatus/config"
)

// errNotCachet is the one answer for a body that is not a Cachet components list.
var errNotCachet = errors.New("not a Cachet components document")

const (
	cachetComponentsPath = "/api/v1/components"
	cachetIncidentsPath  = "/api/v1/incidents"
	// cachetPerPage is the page size asked from Cachet.
	cachetPerPage = 100
	// cachetMaxPages caps the pages read, so a hostile page cannot keep us busy.
	cachetMaxPages = maxOutputComponents/cachetPerPage + 1

	// Cachet component statuses (1 to 4) and incident statuses (fixed).
	cachetPerformance = 2
	cachetPartial     = 3
	cachetMajor       = 4
	cachetFixed       = 4
)

type cachetComponent struct {
	ID      json.Number `json:"id"`
	Name    string      `json:"name"`
	Status  json.Number `json:"status"`
	GroupID json.Number `json:"group_id"` //nolint:tagliatelle // Cachet field name
	Enabled *bool       `json:"enabled"`
}

type cachetComponents struct {
	Meta struct {
		Pagination struct {
			TotalPages int `json:"total_pages"` //nolint:tagliatelle // Cachet field name
		} `json:"pagination"`
	} `json:"meta"`
	Data *[]cachetComponent `json:"data"`
}

type cachetIncidents struct {
	Data []struct {
		Name        string      `json:"name"`
		Status      json.Number `json:"status"`
		ComponentID json.Number `json:"component_id"` //nolint:tagliatelle // Cachet field name
		Permalink   string      `json:"permalink"`
	} `json:"data"`
}

// cachetStatus translates a component status to the Statuspage vocabulary. An
// unknown one (0 included) is kept and judged an error later.
func cachetStatus(status json.Number) string {
	code, err := status.Int64()
	if err != nil {
		return "status_" + status.String()
	}

	switch code {
	case 1:
		return statusOperational
	case cachetPerformance:
		return statusDegraded
	case cachetPartial, cachetMajor:
		return statusMajor
	default:
		return fmt.Sprintf("status_%d", code)
	}
}

// parseCachetPage decodes one page of components; it returns the page count.
func parseCachetPage(body []byte) ([]cachetComponent, int, error) {
	var doc cachetComponents
	if err := json.Unmarshal(body, &doc); err != nil || doc.Data == nil {
		return nil, 0, errNotCachet
	}

	return *doc.Data, doc.Meta.Pagination.TotalPages, nil
}

// buildCachet turns the components of all pages into a summary. A disabled
// component is skipped.
func buildCachet(components []cachetComponent) *summary {
	out := &summary{}
	statuses := make([]string, 0, len(components))

	for i := range components {
		component := &components[i]
		if component.Enabled != nil && !*component.Enabled {
			continue
		}

		status := cachetStatus(component.Status)
		statuses = append(statuses, status)

		groupID := ""
		if component.GroupID.String() != "" && component.GroupID.String() != "0" {
			groupID = component.GroupID.String()
		}

		out.Components = append(out.Components, summaryComponent{
			ID: component.ID.String(), Name: component.Name, Status: status, GroupID: groupID,
		})
	}

	applyIndicator(out, statusSeverityOf(statuses))

	return out
}

// fetchCachet reads the components of a Cachet instance (all pages) and, when
// one is not up, its open incidents.
func fetchCachet(ctx context.Context, client *checkhttp.HTTPChecker, root string) (*fetchOutcome, error) {
	var (
		outcome    *fetchOutcome
		components []cachetComponent
	)

	for page, pages := 1, 1; page <= pages && page <= cachetMaxPages; page++ {
		target := fmt.Sprintf("%s%s?per_page=%d&page=%d", root, cachetComponentsPath, cachetPerPage, page)

		current, err := fetchDocument(ctx, client, target, config.FormatCachet, errNotCachet.Error(),
			func(body []byte) (*summary, error) {
				list, total, parseErr := parseCachetPage(body)
				if parseErr != nil {
					return nil, parseErr
				}

				components = append(components, list...)
				pages = max(pages, total)

				return &summary{}, nil
			})
		if err != nil || current == nil {
			return current, err
		}

		if outcome == nil {
			outcome = current
		}

		if current.summary == nil {
			outcome.summary, outcome.problem = nil, current.problem

			return outcome, nil
		}
	}

	outcome.summary = buildCachet(components)
	outcome.summary.Page.Name = hostName(root)

	if outcome.summary.Status.Indicator != indicatorNone {
		outcome.summary.Incidents = fetchCachetIncidents(ctx, client, root)
	}

	return outcome, nil
}

// fetchCachetIncidents lists the unresolved incidents. They only enrich the
// output: any failure leaves the list empty.
func fetchCachetIncidents(ctx context.Context, client *checkhttp.HTTPChecker, root string) []summaryIncident {
	page, err := get(ctx, client, root+cachetIncidentsPath, "Cachet incidents")
	if err != nil || page == nil || page.problem != "" {
		return nil
	}

	var doc cachetIncidents
	if json.Unmarshal(page.resp.Body, &doc) != nil {
		return nil
	}

	var out []summaryIncident

	for i := range doc.Data {
		incident := &doc.Data[i]
		if code, convErr := incident.Status.Int64(); convErr != nil || code == cachetFixed {
			continue
		}

		item := summaryIncident{Name: incident.Name, Status: incidentInvestigating, Shortlink: incident.Permalink}
		if id := incident.ComponentID.String(); id != "" && id != "0" {
			item.Components = []struct {
				ID string `json:"id"`
			}{{ID: id}}
		}

		out = append(out, item)
	}

	return out
}
