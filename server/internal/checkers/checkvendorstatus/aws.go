package checkvendorstatus

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"unicode/utf16"

	"github.com/fclairamb/solidping/server/internal/checkers/checkhttp"
	"github.com/fclairamb/solidping/server/internal/checkers/checkvendorstatus/config"
)

const (
	awsEventsPath = "/public/currentevents"
	awsPageName   = "AWS"
	awsHealthHost = "health.aws.amazon.com"
	awsLink       = "https://health.aws.amazon.com/health/status"
)

var errNotAWS = errors.New("not an AWS Health current events document")

type awsEvent struct {
	Service     string          `json:"service"`
	ServiceName string          `json:"service_name"` //nolint:tagliatelle // AWS field name
	Summary     string          `json:"summary"`
	Date        string          `json:"date"`
	Status      json.RawMessage `json:"status"`
}

// awsStatus maps an event status (a string at the top level, observed "3") to
// the Statuspage vocabulary: 1 informational, 2 degradation, 3 disruption.
func awsStatus(raw json.RawMessage) string {
	value := strings.Trim(strings.TrimSpace(string(raw)), `"`)

	switch value {
	case "1":
		return statusOperational
	case "2":
		return statusDegraded
	case "3":
		return statusMajor
	default:
		return value
	}
}

// matches reports whether an event concerns a service key (ec2-us-east-1) or,
// for a bare region (us-east-1), any service of that region.
func (e *awsEvent) matches(id string) bool {
	if e.Service == id {
		return true
	}

	return config.AWSRegionPattern.MatchString(id) && strings.HasSuffix(e.Service, "-"+id)
}

// decodeUTF16 returns body as UTF-8: the AWS feed is UTF-16 with a BOM. Without
// a BOM, a NUL in the first two bytes betrays UTF-16 too.
func decodeUTF16(body []byte) []byte {
	var order binary.ByteOrder

	switch {
	case bytes.HasPrefix(body, []byte{0xEF, 0xBB, 0xBF}):
		return body[3:]
	case bytes.HasPrefix(body, []byte{0xFE, 0xFF}):
		order, body = binary.BigEndian, body[2:]
	case bytes.HasPrefix(body, []byte{0xFF, 0xFE}):
		order, body = binary.LittleEndian, body[2:]
	case len(body) >= 2 && body[0] == 0 && body[1] != 0:
		order = binary.BigEndian
	case len(body) >= 2 && body[0] != 0 && body[1] == 0:
		order = binary.LittleEndian
	default:
		return body
	}

	units := make([]uint16, len(body)/2)
	for i := range units {
		units[i] = order.Uint16(body[2*i:])
	}

	return []byte(string(utf16.Decode(units)))
}

// parseAWS decodes the current events: each one is a problem, an empty array
// means none.
func parseAWS(body []byte) (*summary, error) {
	var doc []awsEvent
	if err := json.Unmarshal(decodeUTF16(body), &doc); err != nil || doc == nil {
		return nil, errNotAWS
	}

	out := &summary{ProblemList: true}
	out.Page.Name = awsPageName

	for i := range doc {
		event := &doc[i]
		if event.Service == "" || len(event.Status) == 0 {
			return nil, errNotAWS
		}

		title := event.Summary
		if event.ServiceName != "" {
			title = event.ServiceName + ": " + event.Summary
		}

		out.Problems = append(out.Problems, openProblem{
			Status: awsStatus(event.Status), Title: title, Link: awsLink,
			Updated: event.Date, Matches: event.matches,
		})
	}

	return out, nil
}

// awsBase is the root the feed is read from: status.aws.amazon.com redirects to
// the health dashboard, so it is read there directly.
func awsBase(root string) string {
	if parsed, err := url.Parse(root); err == nil && strings.EqualFold(parsed.Hostname(), "status.aws.amazon.com") {
		return "https://" + awsHealthHost
	}

	return root
}

// fetchAWS reads the current events of the AWS Health Dashboard.
func fetchAWS(ctx context.Context, client *checkhttp.HTTPChecker, root string) (*fetchOutcome, error) {
	return fetchDocument(ctx, client, awsBase(root)+awsEventsPath, config.FormatAWS,
		errNotAWS.Error(), parseAWS)
}
