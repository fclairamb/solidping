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

// errNotStatusIO is the one answer for a body that is not a Status.io document.
var errNotStatusIO = errors.New("not a Status.io status document")

// statusIOBase is the API host of Status.io. It is a constant of the product,
// never taken from the page.
var statusIOBase = "https://api.status.io" //nolint:gochecknoglobals // product constant, tests replace it

// Status.io status codes.
const (
	statusIOOperational = 100
	statusIOMaintenance = 200
	statusIODegraded    = 300
	statusIOPartial     = 400
	statusIOMajor       = 500
	statusIOSecurity    = 600
)

// StatusIOURL returns the public API URL of a Status.io page id.
func StatusIOURL(id string) string {
	return statusIOBase + "/1.0/status/" + id
}

type statusIOItem struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	StatusCode int    `json:"status_code"` //nolint:tagliatelle // Status.io field name
	Containers []struct {
		StatusCode int `json:"status_code"` //nolint:tagliatelle // Status.io field name
	} `json:"containers"`
}

// statusIODoc is the part of api.status.io/1.0/status/<id> the check reads.
type statusIODoc struct {
	Result *struct {
		Overall *struct {
			StatusCode int `json:"status_code"` //nolint:tagliatelle // Status.io field name
		} `json:"status_overall"` //nolint:tagliatelle // Status.io field name
		Status    *[]statusIOItem `json:"status"`
		Incidents []struct {
			Name string `json:"name"`
		} `json:"incidents"`
	} `json:"result"`
}

// statusIOStatus translates a Status.io status code to the Statuspage
// vocabulary. An unknown code is kept and judged an error later.
func statusIOStatus(code int) string {
	switch code {
	case statusIOOperational:
		return statusOperational
	case statusIOMaintenance:
		return statusMaintenance
	case statusIODegraded:
		return statusDegraded
	case statusIOPartial:
		return statusPartial
	case statusIOMajor, statusIOSecurity:
		return statusMajor
	default:
		return fmt.Sprintf("status_code_%d", code)
	}
}

// parseStatusIO decodes a Status.io document into a summary and refuses any
// other. A component with locations (containers) is as bad as its worst one.
func parseStatusIO(body []byte) (*summary, error) {
	var doc statusIODoc
	if err := json.Unmarshal(body, &doc); err != nil || doc.Result == nil || doc.Result.Overall == nil ||
		doc.Result.Status == nil {
		return nil, errNotStatusIO
	}

	out := &summary{}
	statuses := make([]string, 0, len(*doc.Result.Status))

	for i := range *doc.Result.Status {
		item := &(*doc.Result.Status)[i]
		list := []string{statusIOStatus(item.StatusCode)}

		for _, container := range item.Containers {
			list = append(list, statusIOStatus(container.StatusCode))
		}

		status := worstStatus(list...)
		statuses = append(statuses, status)
		out.Components = append(out.Components, summaryComponent{ID: item.ID, Name: item.Name, Status: status})
	}

	applyIndicator(out, statusSeverityOf(statuses))

	for _, incident := range doc.Result.Incidents {
		if name := strings.TrimSpace(incident.Name); name != "" {
			out.Incidents = append(out.Incidents, summaryIncident{Name: name, Status: incidentInvestigating})
		}
	}

	return out, nil
}

// statusSeverityOf is the severity of the worst of statuses.
func statusSeverityOf(statuses []string) int {
	return statusSeverity(worstStatus(statuses...))
}

// fetchStatusIO reads the Status.io document of a page id.
func fetchStatusIO(
	ctx context.Context, client *checkhttp.HTTPChecker, root, id string,
) (*fetchOutcome, error) {
	outcome, err := fetchDocument(ctx, client, StatusIOURL(id), config.FormatStatusIO,
		errNotStatusIO.Error(), parseStatusIO)
	if err != nil || outcome == nil {
		return outcome, err
	}

	outcome.slug = id

	if outcome.summary != nil {
		outcome.summary.Page.Name = hostName(root)
	}

	return outcome, nil
}
