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
