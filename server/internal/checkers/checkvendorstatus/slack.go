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

const (
	slackCurrentPath = "/api/v2.0.0/current"
	slackPageName    = "Slack"
	slackHost        = "slack-status.com"
	slackActive      = "active"
	slackResolved    = "resolved"
)

var errNotSlack = errors.New("not a Slack status document")

// slackServiceNames are the services Slack's incidents list. Slack publishes no
// catalog: this is the set its status page shows, offered to the components
// picker; any other name can be typed and is up while no incident lists it.
func slackServiceNames() []string {
	return []string{
		"Login/SSO", "Connectivity", "Messaging", "Notifications", "Search", "Files",
		"Workspace/Org Administration", "Apps/Integrations/Customizations", "Calls",
		"Huddles", "Canvases", "Link Previews", "Workflows", "Slack AI",
	}
}

// slackServices is the components list of a Slack page, for the lookup only.
func slackServices() *summary {
	out := &summary{}

	for _, name := range slackServiceNames() {
		out.Components = append(out.Components, summaryComponent{ID: name, Name: name, Status: statusOperational})
	}

	applyIndicator(out, severityNone)

	return out
}

type slackIncident struct {
	ID       json.RawMessage `json:"id"`
	Title    string          `json:"title"`
	Type     string          `json:"type"`
	Status   string          `json:"status"`
	URL      string          `json:"url"`
	Updated  string          `json:"date_updated"` //nolint:tagliatelle // Slack field name
	Services []string        `json:"services"`
}

// slackStatus maps an incident type to the Statuspage vocabulary.
func slackStatus(kind string) string {
	switch kind {
	case "outage":
		return statusMajor
	case "incident":
		return statusDegraded
	case "notice":
		return statusOperational
	default:
		return kind
	}
}

// matches reports whether the incident lists a service (case-insensitive).
func (s *slackIncident) matches(id string) bool {
	for _, service := range s.Services {
		if strings.EqualFold(service, id) {
			return true
		}
	}

	return false
}

// parseSlack decodes the current status: each active incident is a problem.
func parseSlack(body []byte) (*summary, error) {
	var doc struct {
		Status    string          `json:"status"`
		Incidents []slackIncident `json:"active_incidents"` //nolint:tagliatelle // Slack field name
	}

	if err := json.Unmarshal(body, &doc); err != nil || doc.Status == "" || doc.Incidents == nil {
		return nil, errNotSlack
	}

	out := &summary{ProblemList: true}
	out.Page.Name = slackPageName

	for i := range doc.Incidents {
		incident := &doc.Incidents[i]

		switch incident.Status {
		case slackResolved:
			continue
		case slackActive:
		default:
			// An unknown state is kept as the status: it ends up an error.
			incident = &slackIncident{
				Title: incident.Title, Type: "unknown status " + incident.Status, URL: incident.URL,
				Updated: incident.Updated, Services: incident.Services,
			}
		}

		out.Problems = append(out.Problems, openProblem{
			Status: slackStatus(incident.Type), Title: incident.Title, Link: incident.URL,
			Updated: incident.Updated, Matches: incident.matches,
		})
	}

	return out, nil
}

// slackBase is the root the API is read from: status.slack.com redirects to
// slack-status.com, so it is read there directly.
func slackBase(root string) string {
	if parsed, err := url.Parse(root); err == nil && strings.EqualFold(parsed.Hostname(), "status.slack.com") {
		return "https://" + slackHost
	}

	return root
}

// fetchSlack reads the active incidents of Slack's status API.
func fetchSlack(ctx context.Context, client *checkhttp.HTTPChecker, root string) (*fetchOutcome, error) {
	return fetchDocument(ctx, client, slackBase(root)+slackCurrentPath, config.FormatSlack,
		errNotSlack.Error(), parseSlack)
}
