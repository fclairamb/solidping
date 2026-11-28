package checkvendorstatus

// The Statuspage vocabulary every format is translated to, so that
// componentStatus and wholePageStatus keep a single mapping.
const (
	statusOperational = "operational"
	statusMaintenance = "under_maintenance"
	statusDegraded    = "degraded_performance"
	statusMajor       = "major_outage"
	statusPartial     = "partial_outage"

	indicatorNone = "none"

	incidentInvestigating = "investigating"
)

// statusSeverity ranks a Statuspage-vocabulary status: an unknown one outranks
// every known one, so that it ends up an error rather than being hidden.
func statusSeverity(status string) int {
	if mapped, ok := componentStatus(status); ok {
		return severity(mapped)
	}

	return severityUnknown
}

// worstStatus returns the worst of statuses (the first one wins a tie), or
// operational when there is none.
func worstStatus(statuses ...string) string {
	worst, rank := statusOperational, severityNone

	for _, status := range statuses {
		if current := statusSeverity(status); current > rank {
			worst, rank = status, current
		}
	}

	return worst
}
