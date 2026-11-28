package checkvendorstatus

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/fclairamb/solidping/server/internal/checkers/checkhttp"
	"github.com/fclairamb/solidping/server/internal/checkers/checkvendorstatus/config"
)

// Google Cloud serves its whole incident history (~300 KB) in incidents.json.
// The http checker caps a captured body at 10 MB, well above that, so no
// special cap is needed here.
const (
	googleCloudIncidentsPath = "/incidents.json"
	googleCloudProductsPath  = "/products.json"
	googleCloudPageName      = "Google Cloud"
	googleLocationGlobal     = "global"
)

var (
	errNotGoogleIncidents = errors.New("not a Google Cloud incidents document")
	errNotGoogleProducts  = errors.New("not a Google Cloud products document")
)

type googleIncident struct {
	ID               string `json:"id"`
	End              string `json:"end"`
	ExternalDesc     string `json:"external_desc"` //nolint:tagliatelle // Google field name
	StatusImpact     string `json:"status_impact"` //nolint:tagliatelle // Google field name
	URI              string `json:"uri"`
	Modified         string `json:"modified"`
	AffectedProducts []struct {
		ID string `json:"id"`
	} `json:"affected_products"` //nolint:tagliatelle // Google field name
	Locations []struct {
		ID string `json:"id"`
	} `json:"currently_affected_locations"` //nolint:tagliatelle // Google field name
}

// googleStatus maps status_impact to the Statuspage vocabulary. The public page
// draws its icons from status_impact (severity only orders incidents), so it is
// the one read.
func googleStatus(impact string) string {
	switch impact {
	case "SERVICE_OUTAGE":
		return statusMajor
	case "SERVICE_DISRUPTION":
		return statusDegraded
	case "SERVICE_INFORMATION":
		return statusOperational
	default:
		return impact
	}
}

// matches reports whether an incident concerns <productId>[@<location>].
func (g *googleIncident) matches(id string) bool {
	product, location, hasLocation := strings.Cut(id, "@")

	found := false

	for _, affected := range g.AffectedProducts {
		if affected.ID == product {
			found = true

			break
		}
	}

	if !found {
		return false
	}

	if !hasLocation {
		return true
	}

	for _, affected := range g.Locations {
		if affected.ID == location || affected.ID == googleLocationGlobal {
			return true
		}
	}

	return false
}

// parseGoogleCloud decodes incidents.json: the open incidents (no end) are the
// problems. root makes the relative incident uri absolute.
func parseGoogleCloud(body []byte, root string) (*summary, error) {
	var doc []googleIncident
	if err := json.Unmarshal(body, &doc); err != nil || doc == nil {
		return nil, errNotGoogleIncidents
	}

	out := &summary{ProblemList: true}
	out.Page.Name = googleCloudPageName

	for i := range doc {
		incident := &doc[i]
		if incident.ID == "" {
			return nil, errNotGoogleIncidents
		}

		if incident.End != "" {
			continue
		}

		link := incident.URI
		if link != "" && !strings.HasPrefix(link, "http") {
			link = root + "/" + strings.TrimPrefix(link, "/")
		}

		out.Problems = append(out.Problems, openProblem{
			Status: googleStatus(incident.StatusImpact), Title: incident.ExternalDesc,
			Link: link, Updated: incident.Modified, Matches: incident.matches,
		})
	}

	return out, nil
}

// parseGoogleProducts decodes products.json into the components of the page.
func parseGoogleProducts(body []byte) (*summary, error) {
	var doc struct {
		Products []struct {
			ID    string `json:"id"`
			Title string `json:"title"`
		} `json:"products"`
	}

	if err := json.Unmarshal(body, &doc); err != nil || doc.Products == nil {
		return nil, errNotGoogleProducts
	}

	out := &summary{}

	for i := range doc.Products {
		product := &doc.Products[i]
		if product.ID == "" {
			return nil, errNotGoogleProducts
		}

		out.Components = append(out.Components, summaryComponent{
			ID: product.ID, Name: product.Title, Status: statusOperational,
		})
	}

	applyIndicator(out, severityNone)

	return out, nil
}

// fetchGoogleCloud reads the open incidents of a Google Cloud status page.
func fetchGoogleCloud(ctx context.Context, client *checkhttp.HTTPChecker, root string) (*fetchOutcome, error) {
	return fetchDocument(ctx, client, root+googleCloudIncidentsPath, config.FormatGoogleCloud,
		errNotGoogleIncidents.Error(), func(body []byte) (*summary, error) { return parseGoogleCloud(body, root) })
}

// fetchGoogleProducts reads the product list, for the components lookup only.
func fetchGoogleProducts(ctx context.Context, client *checkhttp.HTTPChecker, root string) (*fetchOutcome, error) {
	return fetchDocument(ctx, client, root+googleCloudProductsPath, config.FormatGoogleCloud,
		errNotGoogleProducts.Error(), parseGoogleProducts)
}
