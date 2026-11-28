package checkvendorstatus

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"

	"github.com/fclairamb/solidping/server/internal/checkers/checkhttp"
	"github.com/fclairamb/solidping/server/internal/checkers/checkvendorstatus/config"
)

// errNotUptimeRobot is the one answer for a body that is not an UptimeRobot document.
var errNotUptimeRobot = errors.New("not an UptimeRobot status page document")

// UptimeRobotURL returns the monitor list endpoint of an UptimeRobot page,
// served under the page root.
func UptimeRobotURL(root, key string) string {
	return root + "/api/getMonitorList/" + url.PathEscape(key)
}

// uptimeRobotDoc is the part of {root}/api/getMonitorList/<key> the check reads.
type uptimeRobotDoc struct {
	Status string `json:"status"`
	PSP    *struct {
		Name string `json:"name"`
	} `json:"psp"`
	Data *[]struct {
		ID          json.Number `json:"monitorId"`
		Name        string      `json:"name"`
		StatusClass string      `json:"statusClass"`
		GroupName   string      `json:"groupName"`
	} `json:"data"`
}

// uptimeRobotStatus translates the statusClass of a monitor to the Statuspage
// vocabulary. A paused or not yet checked monitor is not an outage. An
// unknown class is kept and judged an error later.
func uptimeRobotStatus(class string) string {
	switch class {
	case "success", "black", "paused", "dark", "":
		return statusOperational
	case "warning":
		return statusDegraded
	case "danger":
		return statusMajor
	default:
		return "class_" + class
	}
}

// parseUptimeRobot decodes the monitor list of an UptimeRobot page into a
// summary and refuses any other document. Each monitor is a component.
func parseUptimeRobot(body []byte) (*summary, error) {
	var doc uptimeRobotDoc
	if err := json.Unmarshal(body, &doc); err != nil || doc.Status != "ok" || doc.Data == nil {
		return nil, errNotUptimeRobot
	}

	out := &summary{}
	if doc.PSP != nil {
		out.Page.Name = doc.PSP.Name
	}

	statuses := make([]string, 0, len(*doc.Data))

	for i := range *doc.Data {
		monitor := &(*doc.Data)[i]
		status := uptimeRobotStatus(monitor.StatusClass)
		statuses = append(statuses, status)
		out.Components = append(out.Components, summaryComponent{
			ID: monitor.ID.String(), Name: monitor.Name, Status: status,
		})
	}

	applyIndicator(out, statusSeverityOf(statuses))

	return out, nil
}

// fetchUptimeRobot reads the monitor list of an UptimeRobot page.
func fetchUptimeRobot(
	ctx context.Context, client *checkhttp.HTTPChecker, root, key string,
) (*fetchOutcome, error) {
	outcome, err := fetchDocument(ctx, client, UptimeRobotURL(root, key), config.FormatUptimeRobot,
		errNotUptimeRobot.Error(), parseUptimeRobot)
	if err != nil || outcome == nil {
		return outcome, err
	}

	outcome.slug = key

	if outcome.summary != nil && outcome.summary.Page.Name == "" {
		outcome.summary.Page.Name = hostName(root)
	}

	return outcome, nil
}
