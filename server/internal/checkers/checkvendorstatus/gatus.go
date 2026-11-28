package checkvendorstatus

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/fclairamb/solidping/server/internal/checkers/checkhttp"
	"github.com/fclairamb/solidping/server/internal/checkers/checkvendorstatus/config"
)

// errNotGatus is the one answer for a body that is not a Gatus statuses document.
var errNotGatus = errors.New("not a Gatus status document")

// statusNoResult is the status of a component the page has no state for: it is
// unknown, so it ends up an error rather than up.
const statusNoResult = "no_result"

// gatusPath is the Gatus endpoint statuses, served under the page root.
const gatusPath = "/api/v1/endpoints/statuses"

type gatusEndpoint struct {
	Name    string `json:"name"`
	Group   string `json:"group"`
	Key     string `json:"key"`
	Results []struct {
		Success bool `json:"success"`
	} `json:"results"`
}

// gatusGroupID is the id of the header component of a Gatus group.
func gatusGroupID(group string) string { return "group:" + group }

// parseGatus decodes the statuses of a Gatus instance into a summary and
// refuses any other document. Each endpoint is a component, its id is its key.
func parseGatus(body []byte) (*summary, error) {
	var doc []gatusEndpoint
	if err := json.Unmarshal(body, &doc); err != nil || doc == nil {
		return nil, errNotGatus
	}

	out := &summary{}
	statuses := make([]string, 0, len(doc))
	groups := make(map[string]bool)

	for i := range doc {
		endpoint := &doc[i]
		if endpoint.Key == "" {
			return nil, errNotGatus
		}

		status := statusNoResult

		if count := len(endpoint.Results); count > 0 {
			status = statusMajor
			if endpoint.Results[count-1].Success {
				status = statusOperational
			}
		}

		groupID := ""

		if endpoint.Group != "" {
			groupID = gatusGroupID(endpoint.Group)

			if !groups[groupID] {
				groups[groupID] = true
				out.Components = append(out.Components, summaryComponent{
					ID: groupID, Name: endpoint.Group, Group: true,
				})
			}
		}

		statuses = append(statuses, status)
		out.Components = append(out.Components, summaryComponent{
			ID: endpoint.Key, Name: endpoint.Name, Status: status, GroupID: groupID,
		})
	}

	applyIndicator(out, statusSeverityOf(statuses))

	return out, nil
}

// fetchGatus reads the endpoint statuses of a Gatus instance.
func fetchGatus(ctx context.Context, client *checkhttp.HTTPChecker, root string) (*fetchOutcome, error) {
	outcome, err := fetchDocument(ctx, client, root+gatusPath, config.FormatGatus,
		errNotGatus.Error(), parseGatus)
	if err != nil || outcome == nil {
		return outcome, err
	}

	if outcome.summary != nil {
		outcome.summary.Page.Name = hostName(root)
	}

	return outcome, nil
}
