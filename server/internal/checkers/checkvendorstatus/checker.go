// Package checkvendorstatus watches a vendor's public status page (GitHub,
// Cloudflare, OpenAI...) and alerts when it reports a problem. Only the
// Atlassian Statuspage v2 summary (also served by incident.io) and the pages
// hosted by Uptime.com, Instatus and Better Stack are supported; the format is
// detected on the first run.
package checkvendorstatus

import (
	"context"
	"fmt"
	"strings"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkers/checkhttp"
	"github.com/fclairamb/solidping/server/internal/checkers/checkvendorstatus/config"
)

const (
	// maxOutputComponents and maxOutputIncidents cap the result output.
	maxOutputComponents = 200
	maxOutputIncidents  = 20

	outputKeyComponents = "components"
	outputKeyIncidents  = "incidents"
	keyName             = "name"
	keyStatus           = "status"

	incidentResolved   = "resolved"
	incidentPostmortem = "postmortem"
)

// VendorStatusChecker implements the Checker interface for vendor-status checks.
type VendorStatusChecker struct {
	http checkhttp.HTTPChecker
}

// Type returns the check type identifier.
func (c *VendorStatusChecker) Type() checkerdef.CheckType {
	return checkerdef.CheckTypeVendorStatus
}

// Validate checks that the configuration is valid.
func (c *VendorStatusChecker) Validate(spec *checkerdef.CheckSpec) error {
	return config.ValidateSpec(spec)
}

// Execute reads the vendor's summary and judges it.
//
// A vendor that cannot be read (network error, non-200, not a v2 summary) is
// StatusError, never StatusDown: not being able to read a status page is not
// the vendor reporting an outage.
func (c *VendorStatusChecker) Execute(ctx context.Context, cfgIn checkerdef.Config) (*checkerdef.Result, error) {
	cfg, err := checkerdef.AssertConfig[*VendorStatusConfig](cfgIn)
	if err != nil {
		return nil, err
	}

	root := config.NormalizeURLFor(cfg.URL, cfg.Format)

	outcome, err := fetchPage(ctx, &c.http, root, cfg)
	if err != nil || outcome == nil {
		return nil, err
	}

	result := &checkerdef.Result{
		Duration:    outcome.httpResult.Duration,
		Output:      outcome.httpResult.Output,
		Diagnostics: outcome.httpResult.Diagnostics,
	}

	if result.Output == nil {
		result.Output = make(map[string]any)
	}

	if outcome.summary == nil {
		// Keep a non-Down http failure (timeout) as it is, everything else is an error.
		result.Status = checkerdef.StatusError
		if outcome.httpResult.Status == checkerdef.StatusTimeout {
			result.Status = checkerdef.StatusTimeout
		}

		result.Output[checkerdef.OutputKeyError] = outcome.problem

		return result, nil
	}

	judge(cfg, outcome.summary, result)

	if outcome.detected {
		result.ConfigPatch = map[string]any{"url": root, "format": outcome.format}
		if outcome.slug != "" {
			result.ConfigPatch["pageSlug"] = outcome.slug
		}
	}

	if result.Status == checkerdef.StatusUp || result.Status == checkerdef.StatusWarning {
		result.Diagnostics = nil
	}

	return result, nil
}

// judge fills result's status and output from a valid summary.
func judge(cfg *VendorStatusConfig, sum *summary, result *checkerdef.Result) {
	if sum.NoComponents && len(cfg.Components) > 0 {
		result.Status = checkerdef.StatusError
		result.Output[checkerdef.OutputKeyError] = pageName(sum) + " has no components; clear the check's `components`"

		return
	}

	if sum.ProblemList {
		judgeProblemList(cfg, sum, result)

		return
	}

	result.Output[outputKeyComponents] = outputComponents(sum)

	var (
		status   checkerdef.Status
		describe string
		problem  string
	)

	if len(cfg.Components) == 0 {
		status, problem = wholePageStatus(sum.Status.Indicator)
		describe = sum.Status.Description
	} else {
		var missing []string

		status, describe, missing, problem = componentsStatus(cfg.Components, sum)
		if len(missing) > 0 {
			result.Status = checkerdef.StatusError
			result.Output[checkerdef.OutputKeyError] = fmt.Sprintf(
				"%s: component %s not found on the status page (renamed or removed?)",
				pageName(sum), strings.Join(quoteAll(missing), ", "))

			return
		}
	}

	if problem != "" {
		result.Status = checkerdef.StatusError
		result.Output[checkerdef.OutputKeyError] = problem

		return
	}

	incidents := relevantIncidents(cfg.Components, sum)
	result.Output[outputKeyIncidents] = outputIncidents(incidents)
	result.Status = status

	if status == checkerdef.StatusUp {
		return
	}

	if len(incidents) > 0 {
		first := incidents[0]
		parts := []string{fmt.Sprintf("%s: %q", pageName(sum), first.Name)}
		if first.Impact != "" {
			parts = append(parts, "("+first.Impact+")")
		}

		if first.Shortlink != "" {
			parts = append(parts, first.Shortlink)
		}

		result.Output[checkerdef.OutputKeyError] = strings.Join(parts, " ")

		return
	}

	result.Output[checkerdef.OutputKeyError] = fmt.Sprintf("%s: %s", pageName(sum), describe)
}

// wholePageStatus maps the page's overall indicator.
func wholePageStatus(indicator string) (checkerdef.Status, string) {
	switch indicator {
	case indicatorNone, "maintenance":
		return checkerdef.StatusUp, ""
	case "minor":
		return checkerdef.StatusWarning, ""
	case "major", "critical":
		return checkerdef.StatusDown, ""
	default:
		return checkerdef.StatusError, fmt.Sprintf("unknown status indicator %q", indicator)
	}
}

// componentStatus maps one component's status.
func componentStatus(status string) (checkerdef.Status, bool) {
	switch status {
	case statusOperational, statusMaintenance, "notification":
		return checkerdef.StatusUp, true
	case statusDegraded:
		return checkerdef.StatusWarning, true
	case statusPartial, statusMajor:
		return checkerdef.StatusDown, true
	default:
		return checkerdef.StatusError, false
	}
}

const (
	severityWarning = 1
	severityDown    = 2
)

// severity orders the statuses a component can map to: the worst one wins.
func severity(status checkerdef.Status) int {
	if status == checkerdef.StatusDown {
		return severityDown
	}

	if status == checkerdef.StatusWarning {
		return severityWarning
	}

	return 0
}

// componentsStatus judges the selected components, worst one wins. It returns
// the ids missing from the summary, and a problem for an unknown status.
func componentsStatus(
	selected []string, sum *summary,
) (checkerdef.Status, string, []string, string) {
	byID := make(map[string]summaryComponent, len(sum.Components))
	for i := range sum.Components {
		byID[sum.Components[i].ID] = sum.Components[i]
	}

	status := checkerdef.StatusUp
	describe := ""

	var missing []string

	for _, id := range selected {
		component, found := byID[id]
		if !found {
			missing = append(missing, id)

			continue
		}

		componentStatusValue, known := componentStatus(component.Status)
		if !known {
			return status, "", nil, fmt.Sprintf("component %q has unknown status %q", component.Name, component.Status)
		}

		if severity(componentStatusValue) > severity(status) {
			status = componentStatusValue
			describe = fmt.Sprintf("%s is %s", component.Name, strings.ReplaceAll(component.Status, "_", " "))
		}
	}

	return status, describe, missing, ""
}

// relevantIncidents returns the unresolved incidents that touch a selected
// component, or every unresolved one when the whole page is watched.
func relevantIncidents(selected []string, sum *summary) []summaryIncident {
	var out []summaryIncident

	for i := range sum.Incidents {
		incident := &sum.Incidents[i]
		if incident.Status == incidentResolved || incident.Status == incidentPostmortem {
			continue
		}

		if len(selected) > 0 && !touches(incident, selected) {
			continue
		}

		out = append(out, *incident)
	}

	return out
}

func touches(incident *summaryIncident, selected []string) bool {
	for _, affected := range incident.Components {
		for _, id := range selected {
			if affected.ID == id {
				return true
			}
		}
	}

	return false
}

func outputComponents(sum *summary) []map[string]any {
	out := make([]map[string]any, 0, len(sum.Components))

	for i := range sum.Components {
		component := &sum.Components[i]
		if component.Group {
			continue
		}

		if len(out) >= maxOutputComponents {
			break
		}

		out = append(out, map[string]any{"id": component.ID, keyName: component.Name, keyStatus: component.Status})
	}

	return out
}

func outputIncidents(incidents []summaryIncident) []map[string]any {
	out := make([]map[string]any, 0, min(len(incidents), maxOutputIncidents))

	for i := range incidents {
		incident := &incidents[i]
		if len(out) >= maxOutputIncidents {
			break
		}

		out = append(out, map[string]any{
			keyName: incident.Name, "impact": incident.Impact, keyStatus: incident.Status,
			"shortlink": incident.Shortlink, "updatedAt": incident.UpdatedAt,
		})
	}

	return out
}

func pageName(sum *summary) string {
	if sum.Page.Name == "" {
		return "Vendor"
	}

	return sum.Page.Name
}

func quoteAll(values []string) []string {
	out := make([]string, len(values))
	for i, value := range values {
		out[i] = fmt.Sprintf("%q", value)
	}

	return out
}
