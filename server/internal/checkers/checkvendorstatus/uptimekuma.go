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

// errNotUptimeKuma is the one answer for a body that is not an Uptime Kuma document.
var errNotUptimeKuma = errors.New("not an Uptime Kuma status page document")

// kumaDefaultSlug is the page slug used when the URL has none.
const kumaDefaultSlug = "default"

// Uptime Kuma heartbeat statuses (0 is down, 1 up).
const (
	kumaUp          = 1
	kumaPending     = 2
	kumaMaintenance = 3
)

type kumaPageDoc struct {
	Config struct {
		Title string `json:"title"`
	} `json:"config"`
	Incident *struct {
		Title string `json:"title"`
	} `json:"incident"`
	Groups *[]struct {
		ID       json.Number `json:"id"`
		Name     string      `json:"name"`
		Monitors []struct {
			ID   json.Number `json:"id"`
			Name string      `json:"name"`
		} `json:"monitorList"`
	} `json:"publicGroupList"`
}

type kumaHeartbeatDoc struct {
	Lists map[string][]struct {
		Status json.Number `json:"status"`
	} `json:"heartbeatList"`
}

// kumaStatus translates a heartbeat status to the Statuspage vocabulary. An
// unknown one is kept and judged an error later.
func kumaStatus(status json.Number) string {
	code, err := status.Int64()
	if err != nil {
		return "status_" + status.String()
	}

	switch code {
	case 0:
		return statusMajor
	case kumaUp:
		return statusOperational
	case kumaPending:
		return statusDegraded
	case kumaMaintenance:
		return statusMaintenance
	default:
		return fmt.Sprintf("status_%d", code)
	}
}

// parseUptimeKuma joins the page document (names) and the heartbeat document
// (states) into a summary, and refuses any other document. A monitor without
// heartbeat has no known state: it is an error, not up.
func parseUptimeKuma(page, heartbeat []byte) (*summary, error) {
	var (
		pageDoc kumaPageDoc
		beats   kumaHeartbeatDoc
	)

	if json.Unmarshal(page, &pageDoc) != nil || pageDoc.Groups == nil ||
		json.Unmarshal(heartbeat, &beats) != nil || beats.Lists == nil {
		return nil, errNotUptimeKuma
	}

	out := &summary{}
	out.Page.Name = pageDoc.Config.Title

	var statuses []string

	for g := range *pageDoc.Groups {
		group := &(*pageDoc.Groups)[g]
		groupID := "group:" + group.ID.String()
		out.Components = append(out.Components, summaryComponent{ID: groupID, Name: group.Name, Group: true})

		for m := range group.Monitors {
			monitor := &group.Monitors[m]
			status := statusNoResult

			if list := beats.Lists[monitor.ID.String()]; len(list) > 0 {
				status = kumaStatus(list[len(list)-1].Status)
			}

			statuses = append(statuses, status)
			out.Components = append(out.Components, summaryComponent{
				ID: monitor.ID.String(), Name: monitor.Name, Status: status, GroupID: groupID,
			})
		}
	}

	applyIndicator(out, statusSeverityOf(statuses))

	if pageDoc.Incident != nil {
		if title := strings.TrimSpace(pageDoc.Incident.Title); title != "" {
			out.Incidents = append(out.Incidents, summaryIncident{Name: title, Status: incidentInvestigating})
		}
	}

	return out, nil
}

// readUptimeKuma reads an Uptime Kuma page; without a slug it reads "default".
func readUptimeKuma(
	ctx context.Context, client *checkhttp.HTTPChecker, root, slug string, _ *htmlSource,
) (*fetchOutcome, error) {
	if slug == "" {
		slug = kumaDefaultSlug
	}

	return fetchUptimeKuma(ctx, client, root, slug)
}

// fetchUptimeKuma makes the two requests of a run: the page, then the heartbeats.
func fetchUptimeKuma(
	ctx context.Context, client *checkhttp.HTTPChecker, root, slug string,
) (*fetchOutcome, error) {
	base := root + "/api/status-page/"

	var pageBody []byte

	outcome, err := fetchDocument(ctx, client, base+url.PathEscape(slug), config.FormatUptimeKuma,
		errNotUptimeKuma.Error(), func(body []byte) (*summary, error) {
			var doc kumaPageDoc
			if json.Unmarshal(body, &doc) != nil || doc.Groups == nil {
				return nil, errNotUptimeKuma
			}

			pageBody = body

			return &summary{}, nil
		})
	if err != nil || outcome == nil || outcome.summary == nil {
		return outcome, err
	}

	outcome.summary = nil
	outcome.slug = slug

	beats, err := fetchDocument(ctx, client, base+"heartbeat/"+url.PathEscape(slug), config.FormatUptimeKuma,
		errNotUptimeKuma.Error(), func(body []byte) (*summary, error) { return parseUptimeKuma(pageBody, body) })
	if err != nil || beats == nil {
		return beats, err
	}

	outcome.summary, outcome.problem = beats.summary, beats.problem

	if outcome.summary != nil && outcome.summary.Page.Name == "" {
		outcome.summary.Page.Name = hostName(root)
	}

	return outcome, nil
}
